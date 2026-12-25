package install

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

const (
	hubURL      = "https://api.github.com/repos/yannelli/paseo-switchboard-hub/releases/latest"
	hubRoot     = "https://github.com/yannelli/paseo-switchboard-hub/releases/"
	latestURL   = "https://api.github.com/repos/yannelli/paseo-switchboard/releases/latest"
	releaseRoot = "https://github.com/yannelli/paseo-switchboard/releases/"
	pluginZip   = pluginID + ".zip"
	maxArchive  = 8 << 20
)

var badRelease = errors.New("expected official stable Switchboard release with SHA-256")

type release struct {
	version, digest string
	size            int64
}

func fetchRelease(ctx context.Context, transport http.RoundTripper, location string, limit int64) ([]byte, error) {
	client := http.Client{Transport: transport, Timeout: 45 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if location == latestURL || location == hubURL || len(via) != 1 || r.URL.Scheme != "https" || r.URL.Host != "release-assets.githubusercontent.com" || r.URL.User != nil {
			return badRelease
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, err
	}
	if location == latestURL || location == hubURL {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("GitHub release request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub release HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, badRelease
	}
	return data, nil
}

func latestPlugin(ctx context.Context, transport http.RoundTripper) (release, error) {
	return latestAsset(ctx, transport, latestURL, releaseRoot, pluginZip, maxArchive)
}

func latestAsset(ctx context.Context, transport http.RoundTripper, api, root, name string, limit int64) (release, error) {
	raw, err := fetchRelease(ctx, transport, api, 1<<20)
	if err != nil {
		return release{}, err
	}
	var meta struct {
		Tag               string `json:"tag_name"`
		HTML              string `json:"html_url"`
		Draft, Prerelease *bool
		Assets            []struct {
			Name, Digest, State string
			Size                int64
			URL                 string `json:"browser_download_url"`
		}
	}
	if json.Unmarshal(raw, &meta) != nil || meta.Draft == nil || *meta.Draft || meta.Prerelease == nil || *meta.Prerelease ||
		!strings.HasPrefix(meta.Tag, "v") || !update.Stable.MatchString(meta.Tag[1:]) || meta.HTML != root+"tag/"+meta.Tag {
		return release{}, badRelease
	}
	var r release
	for _, a := range meta.Assets {
		if a.Name != name {
			continue
		}
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		if r.version != "" || a.State != "uploaded" || !ok || !update.Digest.MatchString(digest) || a.Size < 1 || a.Size > limit ||
			a.URL != root+"download/"+meta.Tag+"/"+name {
			return release{}, badRelease
		}
		r = release{meta.Tag[1:], digest, a.Size}
	}
	if r.version == "" {
		return release{}, badRelease
	}
	return r, nil
}

// Both arguments must have passed update.Stable.
func newer(next, current string) bool {
	parts := strings.Split(current, ".")
	for i, n := range strings.Split(next, ".") {
		a, _ := strconv.Atoi(n)
		b, _ := strconv.Atoi(parts[i])
		if a != b {
			return a > b
		}
	}
	return false
}

func (r release) stage(ctx context.Context, transport http.RoundTripper, stage string) error {
	raw, err := fetchRelease(ctx, transport, releaseRoot+"download/v"+r.version+"/"+pluginZip, r.size)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != r.size || hex.EncodeToString(sum[:]) != r.digest {
		return badRelease
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), r.size)
	if err != nil || len(archive.File) > 512 {
		return badRelease
	}
	left := int64(24 << 20)
	for _, f := range archive.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !strings.HasPrefix(f.Name, pluginID+"/") {
			return badRelease
		}
		if f.Mode().IsDir() {
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(left) {
			return badRelease
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(in, left+1))
		if err = errors.Join(err, in.Close()); err != nil {
			return err
		}
		left -= int64(len(data))
		if left < 0 {
			return badRelease
		}
		if !filepath.IsLocal(name) {
			return badRelease
		}
		dst := filepath.Join(stage, name)
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
			return err
		}
		if err = markDownload(dst); err != nil {
			return err
		}
	}
	version, err := pluginVersion(filepath.Join(stage, pluginID))
	if err != nil || version != r.version {
		return badRelease
	}
	return nil
}

func pluginVersion(dir string) (string, error) {
	var manifest struct{ ID string }
	var pkg struct{ Name, Version string }
	for file, dst := range map[string]any{"paseo-plugin.json": &manifest, "package.json": &pkg} {
		raw, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return "", err
		}
		if err = json.Unmarshal(raw, dst); err != nil {
			return "", err
		}
	}
	if manifest.ID != pluginID || pkg.Name != pluginID || !update.Stable.MatchString(pkg.Version) {
		return "", badRelease
	}
	for _, file := range []string{"index.server.ts", "index.client.tsx"} {
		if stat, err := os.Lstat(filepath.Join(dir, file)); err != nil || !stat.Mode().IsRegular() {
			return "", badRelease
		}
	}
	return pkg.Version, nil
}
