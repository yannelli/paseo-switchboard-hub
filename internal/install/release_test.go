package install

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type releaseFixture struct {
	data                       []byte
	meta, redirect, hubVersion string
}

func fixtureRelease(t *testing.T, extra string) *releaseFixture {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := map[string]string{"package.json": `{"name":"paseo-switchboard","version":"1.10.0"}`, "paseo-plugin.json": `{"id":"paseo-switchboard"}`, "index.server.ts": "synthetic", "index.client.tsx": "synthetic"}
	if extra != "" {
		files[extra] = "extra"
	}
	for k, v := range files {
		entry, e := z.Create(pluginID + "/" + k)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = io.WriteString(entry, v); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return &releaseFixture{data: buf.Bytes(), meta: fmt.Sprintf(`{"tag_name":"v1.10.0","html_url":"%stag/v1.10.0","draft":false,"prerelease":false,"assets":[{"name":"paseo-switchboard.zip","state":"uploaded","size":%d,"digest":"sha256:%x","browser_download_url":"%sdownload/v1.10.0/paseo-switchboard.zip"}]}`, releaseRoot, buf.Len(), sha256.Sum256(buf.Bytes()), releaseRoot)}
}

func (f *releaseFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "GET" || r.Header.Get("Authorization") != "" {
		return nil, badRelease
	}
	res := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(f.data)), Request: r}
	switch r.URL.String() {
	case hubURL:
		version := f.hubVersion
		if version == "" {
			version = "0.0.1"
		}
		res.Body = io.NopCloser(strings.NewReader(strings.NewReplacer(releaseRoot, hubRoot, pluginZip, "switchboard-setup.zip", "v1.10.0", "v"+version).Replace(f.meta)))
	case latestURL:
		res.Body = io.NopCloser(strings.NewReader(f.meta))
	case releaseRoot + "download/v1.10.0/" + pluginZip:
		if f.redirect != "" {
			res.StatusCode = 302
			res.Header.Set("Location", f.redirect)
		}
	case "https://release-assets.githubusercontent.com/fixture":
	default:
		return nil, badRelease
	}
	return res, nil
}

func TestOfficialStable(t *testing.T) {
	ctx := context.Background()
	f := fixtureRelease(t, "")
	for _, replace := range [][2]string{{"v1.10.0", "v1.10.0-rc1"}, {"v1.10.0", "v1.010.0"}, {"draft\":false", "draft\":true"}, {"prerelease\":false", "prerelease\":true"}, {"yannelli", "other"}, {"sha256:", ""}, {"uploaded", "deleted"}, {"github.com", "github.com.invalid"}} {
		bad := *f
		bad.meta = strings.ReplaceAll(f.meta, replace[0], replace[1])
		if _, err := latestPlugin(ctx, &bad); err == nil {
			t.Fatal(replace)
		}
	}
	r, err := latestPlugin(ctx, f)
	if err != nil || !newer(r.version, "1.9.9") || newer(r.version, "1.10.0") || newer(r.version, "2.0.0") {
		t.Fatal(err, r)
	}
	f.redirect = "https://release-assets.githubusercontent.com/fixture"
	if err = r.stage(ctx, f, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	f.redirect = "https://release-assets.githubusercontent.com.invalid/fixture"
	if err = r.stage(ctx, f, t.TempDir()); err == nil {
		t.Fatal("redirect")
	}
	f.redirect = ""
	f.data[10] ^= 1
	if err = r.stage(ctx, f, t.TempDir()); err == nil {
		t.Fatal("tamper")
	}
	for _, name := range []string{"../escaped", "a/../../evil", "dir\\x", "/abs"} {
		f = fixtureRelease(t, name)
		r, err = latestPlugin(ctx, f)
		if err != nil || r.stage(ctx, f, t.TempDir()) == nil {
			t.Fatal(name, err)
		}
	}
}
