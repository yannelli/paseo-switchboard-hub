package install

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
	"github.com/yannelli/paseo-switchboard-hub/internal/hub"
	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

const fixtureOrigin = "http://127.0.0.1:18181"

type lab struct {
	t                         *testing.T
	w                         worker
	h                         *hub.Hub
	release                   *releaseFixture
	host                      pairing
	reloads                   int
	fail, required, unhealthy bool
}

func (l *lab) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "127.0.0.1:18181" {
		return l.release.RoundTrip(r)
	}
	if l.unhealthy && r.URL.Path == "/health" {
		return nil, errors.New("health failed")
	}
	out := httptest.NewRecorder()
	l.h.Handler(nil).ServeHTTP(out, r)
	return out.Result(), nil
}
func (l *lab) post(op string, data any, dst any) {
	l.t.Helper()
	raw, e := json.Marshal(data)
	if e != nil {
		l.t.Fatal(e)
	}
	r := httptest.NewRequest("POST", fixtureOrigin+"/api/"+op, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+l.host.Token)
	res, e := l.RoundTrip(r)
	if e != nil {
		l.t.Fatal(e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		l.t.Fatal(op, res.StatusCode)
	}
	if dst != nil {
		if e = json.NewDecoder(res.Body).Decode(dst); e != nil {
			l.t.Fatal(e)
		}
	}
}
func (l *lab) cli(_ context.Context, args ...string) ([]byte, error) {
	switch strings.Join(args, " ") {
	case "plugin ls paseo-switchboard --json":
		return []byte(fmt.Sprintf(`[{"id":"paseo-switchboard","path":%q,"enabled":true,"status":"running","required":%t}]`, l.w.dst(), l.required)), nil
	case "plugin reload paseo-switchboard":
		l.reloads++
		if l.fail && l.reloads == 1 {
			return nil, errors.New("synthetic failure")
		}
		v, e := pluginVersion(l.w.dst())
		if e != nil {
			return nil, e
		}
		l.post("update-version", update.Version{Version: v, Platform: "linux", Boot: fmt.Sprintf("restart-%d", l.reloads)}, nil)
		return nil, nil
	default:
		l.t.Fatalf("unexpected command %q", args)
		return nil, nil
	}
}
func setupLab(t *testing.T) *lab {
	home := t.TempDir()
	h, e := hub.Open(t.TempDir(), console.Config{URL: fixtureOrigin})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := h.Close(); e != nil {
			t.Error(e)
		}
	})
	l := &lab{t: t, h: h, release: fixtureRelease(t, "")}
	code, e := h.Do(console.Command{Action: "pair-admin"})
	if e != nil {
		t.Fatal(e)
	}
	key, e := ecdh.P256().GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	l.post("pair", map[string]string{"name": "fixture", "kind": "host", "code": code, "key": base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())}, &l.host)
	l.host.Kind = "host"
	l.host.URL = fixtureOrigin
	l.post("update-version", update.Version{Version: "1.9.0", Platform: "linux", Boot: "previous"}, nil)
	l.w = worker{tools: filepath.Join(home, ".switchboard-tools"), home: filepath.Join(home, ".paseo"), transport: l, cli: l.cli, owner: enrollment{l.host.ID, fixtureOrigin, "synthetic"}}
	w := &l.w
	writeFile(t, filepath.Join(w.tools, "plugin-installed"), pluginID)
	writeFile(t, filepath.Join(w.dst(), "package.json"), `{"name":"paseo-switchboard","version":"1.9.0"}`)
	writeFile(t, filepath.Join(w.dst(), "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	for _, name := range []string{"index.server.ts", "index.client.tsx"} {
		writeFile(t, filepath.Join(w.dst(), name), "previous")
	}
	raw, e := json.Marshal(l.host)
	if e != nil {
		t.Fatal(e)
	}
	writeFile(t, filepath.Join(w.home, "plugin-data", pluginID, "host.json"), `{"credentials":`+string(raw)+"}")
	if e = w.enroll(&wizard{in: strings.NewReader("no\n"), out: io.Discard}); e == nil {
		t.Fatal("owner declined")
	}
	if _, e = os.Stat(w.consent()); !os.IsNotExist(e) {
		t.Fatal("unexpected consent", e)
	}
	if e = w.enroll(&wizard{in: strings.NewReader("ALLOW\n"), out: io.Discard}); e != nil {
		t.Fatal(e)
	}
	raw, e = os.ReadFile(w.consent())
	if e != nil || bytes.Contains(raw, []byte(l.host.Token)) {
		t.Fatal("consent receipt", e)
	}
	if e = w.tick(); e != nil {
		t.Fatal(e)
	}
	return l
}
func (l *lab) run(op, want string) {
	l.t.Helper()
	s, e := l.h.Snapshot()
	if e != nil {
		l.t.Fatal(e)
	}
	l.post("manage", map[string]any{"action": "update-" + op, "nodes": []string{l.host.ID}, "revision": s.Revision}, nil)
	e = l.w.tick()
	var view struct {
		Updates map[string]struct{ Phase string }
	}
	l.post("manage", map[string]string{"action": "view"}, &view)
	if view.Updates[l.host.ID].Phase != want {
		l.t.Fatal(view, e)
	}
}
func TestPluginLifecycle(t *testing.T) {
	l := setupLab(t)
	l.run("check", "checked")
	l.release.hubVersion = "999.0.0"
	l.run("install", "hub-first")
	l.release.hubVersion = hub.Version
	l.unhealthy = true
	l.run("install", "hub-first")
	l.unhealthy = false
	l.required = true
	l.run("install", "unmanaged")
	l.required = false
	l.release.data[1] ^= 1
	l.run("install", "integrity")
	if l.reloads != 0 {
		t.Fatal("unverified reload")
	}
	l.release.data[1] ^= 1
	l.fail = true
	l.run("install", "rollback")
	if v, e := l.w.managed(); e != nil || v != "1.9.0" || l.reloads != 2 {
		t.Fatal(v, e, l.reloads)
	}
	l.run("install", "updated")
	l.run("install", "current")
	if v, e := l.w.managed(); e != nil || v != "1.10.0" || l.reloads != 3 {
		t.Fatal(v, e, l.reloads)
	}
	saved, e := filepath.Glob(filepath.Join(l.w.tools, "plugin-upgrade-*", "snapshot", "previous"))
	if e != nil || len(saved) != 1 {
		t.Fatal(saved, e)
	}
	if v, e := pluginVersion(saved[0]); e != nil || v != "1.9.0" {
		t.Fatal(v, e)
	}
}
func TestPluginRecovery(t *testing.T) {
	l := setupLab(t)
	w := &l.w
	if e := os.Mkdir(w.active(), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(w.dst(), filepath.Join(w.active(), "previous")); e != nil {
		t.Fatal(e)
	}
	if e := w.recover(); e != nil {
		t.Fatal(e)
	}
	if v, e := w.managed(); e != nil || v != "1.9.0" {
		t.Fatal(v, e)
	}
	if runtime.GOOS != "windows" {
		if e := os.Symlink(w.consent(), filepath.Join(w.dst(), "link")); e != nil {
			t.Fatal(e)
		}
		if _, e := w.managed(); e == nil {
			t.Fatal("symlink")
		}
	}
	if e := os.Remove(w.consent()); e != nil {
		t.Fatal(e)
	}
	if e := w.tick(); e == nil {
		t.Fatal("missing consent")
	}
}
