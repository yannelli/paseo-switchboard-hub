package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUpgradeNative(t *testing.T) {
	f := testWizard(t, "2", "1", "6", "y")
	dst := filepath.Join(f.home, ".switchboard-tools", "bin", "switchboard")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	writeFile(t, dst, "old")
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t, dst+" backup", dst+" migrate")
	if body, err := os.ReadFile(dst); err != nil || string(body) != "test binary" {
		t.Fatal(string(body), err)
	}
}

func TestUpgradePlugin(t *testing.T) {
	t.Setenv("PASEO_HOST", "")
	for _, result := range []string{"ok", "failed", "other"} {
		f := testWizard(t, "6", "TRUST")
		dst := filepath.Join(f.home, ".switchboard-tools", "paseo-switchboard")
		src := filepath.Join(f.root, "paseo-switchboard")
		writeFile(t, filepath.Join(src, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
		writeFile(t, filepath.Join(src, "index.server.ts"), "new")
		path := filepath.Join(dst, "index.server.ts")
		writeFile(t, path, "old")
		f.respond = func(c *exec.Cmd) (string, error) {
			if c.Args[2] == "ls" {
				registered := dst
				if result == "other" {
					registered += "other"
				}
				return `[{"id":"paseo-switchboard","enabled":true,"status":"running","path":"` + strings.ReplaceAll(registered, `\`, `\\`) + `"}]`, nil
			}
			if result == "failed" {
				return "", errors.New("reload failed")
			}
			return "", nil
		}
		if err := f.start(); (err == nil) != (result == "ok") {
			t.Fatal(result, err)
		}
		body, err := os.ReadFile(path)
		if err != nil || result == "ok" && string(body) != "new" || result != "ok" && string(body) != "old" {
			t.Fatal(result, err, string(body))
		}
	}
}

func TestUpgradeGuest(t *testing.T) {
	f := testWizard(t, "105", "7", "yes")
	f.respond = mockPVE
	if err := f.lxc(true); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(f.calls, "\n")
	for _, want := range []string{"switchboard backup", "pct push 105 " + f.exe + " " + guestBinary + ".new", "systemctl restart switchboard.service", "systemctl is-active switchboard.service"} {
		if !strings.Contains(calls, want) {
			t.Fatal(want, calls)
		}
	}
}
