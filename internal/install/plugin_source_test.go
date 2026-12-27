package install

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

func writePlugin(t *testing.T, dir, version string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	writeFile(t, filepath.Join(dir, "package.json"), `{"name":"paseo-switchboard","version":"`+version+`"}`)
	writeFile(t, filepath.Join(dir, "index.server.ts"), "kit "+version)
	writeFile(t, filepath.Join(dir, "index.client.tsx"), "kit "+version)
}

func TestPluginInstallUsesNewestSource(t *testing.T) {
	for _, tc := range []struct {
		name, kit, want string
		online          bool
	}{
		{"newer release", "1.9.0", "synthetic", true},
		{"newer kit", "2.0.0", "kit 2.0.0", true},
		{"offline", "1.9.0", "kit 1.9.0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := testWizard(t, "2", "TRUST", "")
			t.Setenv("PASEO_HOST", "")
			if tc.online {
				f.transport = fixtureRelease(t, "")
			}
			writePlugin(t, filepath.Join(f.root, pluginID), tc.kit)
			dst := filepath.Join(f.home, ".switchboard-tools", pluginID)
			if err := f.start(); err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(filepath.Join(dst, "index.server.ts"))
			if err != nil || string(body) != tc.want {
				t.Fatalf("installed %q, %v; want %q", body, err, tc.want)
			}
			f.expect(t, "paseo plugin add "+dst, "paseo plugin ls paseo-switchboard")
		})
	}
}

func TestPluginUpgradeRefusesDowngrade(t *testing.T) {
	t.Setenv("PASEO_HOST", "")
	f := testWizard(t, "6", "TRUST")
	f.transport = fixtureRelease(t, "")
	writePlugin(t, filepath.Join(f.root, pluginID), "1.0.0")
	dst := filepath.Join(f.home, ".switchboard-tools", pluginID)
	writePlugin(t, dst, "2.0.0")
	f.respond = func(c *exec.Cmd) (string, error) {
		t.Fatal("unexpected command", c.Args)
		return "", nil
	}
	if err := f.start(); err == nil || !strings.Contains(err.Error(), "2.0.0 is newer than 1.10.0") {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(filepath.Join(dst, "index.server.ts")); string(body) != "kit 2.0.0" {
		t.Fatalf("installed plugin changed: %q", body)
	}
}
