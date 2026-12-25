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
	f := testWizard(t, "7", "1", "6", "y")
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

func TestRepairPluginDirectory(t *testing.T) {
	for _, installed := range []bool{false, true} {
		f := testWizard(t, "9")
		for _, key := range []string{"PASEO_HOST", "SWITCHBOARD_PROJECT", "SWITCHBOARD_CT", "PATH"} {
			t.Setenv(key, "")
		}
		t.Setenv("PASEO_HOME", filepath.Join(f.home, "other"))
		writeFile(t, filepath.Join(os.Getenv("PASEO_HOME"), "plugin-data", pluginID, "host.json"), "unrelated")
		writeFile(t, filepath.Join(f.root, pluginID, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
		if installed {
			if err := f.remember("plugin-installed", pluginID); err != nil {
				t.Fatal(err)
			}
		}
		dst := filepath.Join(f.home, ".switchboard-tools", pluginID)
		f.respond = func(c *exec.Cmd) (string, error) {
			if c.Args[2] == "ls" {
				return `[{"id":"paseo-switchboard","enabled":true,"status":"error","path":"` + strings.ReplaceAll(dst, `\`, `\\`) + `"}]`, nil
			}
			return "", nil
		}
		err := f.start()
		if !installed {
			if err == nil || !strings.Contains(err.Error(), "no installation found") {
				t.Fatal(err)
			}
			f.expect(t)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		f.expect(t, "paseo plugin ls --json", "paseo plugin reload paseo-switchboard")
		if _, err := os.Stat(filepath.Join(dst, "paseo-plugin.json")); err != nil {
			t.Fatal(err)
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
