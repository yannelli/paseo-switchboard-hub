package install

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type fixture struct {
	*wizard
	home    string
	log     strings.Builder
	calls   []string
	respond func(*exec.Cmd) (string, error)
}

func testWizard(t *testing.T, answers ...string) *fixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SWITCHBOARD_DATA", filepath.Join(home, "my data"))
	t.Setenv("SWITCHBOARD_PORT", "")
	root := filepath.Join(home, "kit with spaces")
	binary := filepath.Join(root, "dist", "linux-"+runtime.GOARCH, "switchboard")
	writeFile(t, binary, "test binary")
	f := &fixture{wizard: &wizard{root: root, exe: binary, transport: offline{}}, home: home}
	f.in = strings.NewReader(strings.Join(answers, "\n") + "\n")
	f.out = &f.log
	f.checkPort = func(string) error { return nil }
	f.run = func(c *exec.Cmd) error {
		f.calls = append(f.calls, strings.Join(c.Args, " "))
		if f.respond == nil {
			return nil
		}
		output, err := f.respond(c)
		if err != nil {
			return err
		}
		_, err = io.WriteString(c.Stdout, output)
		return err
	}
	return f
}

func writeFile(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) expect(t *testing.T, calls ...string) {
	t.Helper()
	if !slices.Equal(f.calls, calls) {
		t.Fatalf("commands = %q; want %q", f.calls, calls)
	}
}

func TestRoles(t *testing.T) {
	if err := Launch("relative", "install"); err == nil {
		t.Fatal("relative kit root accepted")
	}
	f := testWizard(t, "4")
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t)
	for _, text := range []string{"Add to Home Screen", "Add to Dock", "fingerprints"} {
		if !strings.Contains(f.log.String(), text) {
			t.Errorf("missing %q", text)
		}
	}
	f = testWizard(t, "5\r", "next input")
	f.respond = func(c *exec.Cmd) (string, error) {
		remaining, err := io.ReadAll(c.Stdin)
		if string(remaining) != "next input\n" {
			t.Errorf("child stdin = %q", remaining)
		}
		return "", err
	}
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t, f.exe+" terminal")
	for _, answers := range [][]string{{"2", "yes"}, {"1", "1", "n"}, {"0"}} {
		f = testWizard(t, answers...)
		if err := f.start(); err != nil {
			t.Fatal(err)
		}
		f.expect(t)
		if _, err := os.Stat(filepath.Join(f.home, ".switchboard-tools")); !os.IsNotExist(err) {
			t.Fatal("cancellation modified home")
		}
	}
}

func TestNativeInstall(t *testing.T) {
	f := testWizard(t, "1", "1", "yes", "y")
	dst := filepath.Join(f.home, ".switchboard-tools", "bin", "switchboard")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t, dst+" setup", dst+" start")
	writeFile(t, f.exe, "different binary")
	f.in = strings.NewReader("1\n1\ny\nn\n")
	if err := f.start(); err != nil {
		t.Fatalf("repeat install: %v", err)
	}
	if body, err := os.ReadFile(dst); err != nil || string(body) != "test binary" {
		t.Fatalf("installed file = %q, %v", body, err)
	}
	f.expect(t, dst+" setup", dst+" start")
}

func TestExistingNativeConfig(t *testing.T) {
	f := testWizard(t, "1", "1", "y", "n")
	config := filepath.Join(os.Getenv("SWITCHBOARD_DATA"), "config.json")
	writeFile(t, config, "existing")
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t)
	if body, err := os.ReadFile(config); err != nil || string(body) != "existing" {
		t.Fatalf("config = %q, %v", body, err)
	}
	f.in = strings.NewReader("7\n1\n3\n")
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t, f.exe+" backup")
}

func TestTrustedPlugin(t *testing.T) {
	f := testWizard(t, "2", "TRUST", "")
	src := filepath.Join(f.root, "paseo-switchboard")
	dst := filepath.Join(f.home, ".switchboard-tools", "paseo-switchboard")
	writeFile(t, filepath.Join(src, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	writeFile(t, filepath.Join(src, "server", "plugin.js"), "original")
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(src, "server", "plugin.js"), "edited")
	f.in = strings.NewReader("2\nTRUST\nn\n")
	if err := f.start(); err != nil {
		t.Fatalf("repeat plugin install: %v", err)
	}
	if body, err := os.ReadFile(filepath.Join(dst, "server", "plugin.js")); err != nil || string(body) != "original" {
		t.Fatalf("permanent plugin = %q, %v", body, err)
	}
	f.expect(t, "paseo plugin add "+dst, "paseo plugin ls paseo-switchboard")
}

func TestBothPairsDuringSetup(t *testing.T) {
	f := testWizard(t, "3", "1", "y", "TRUST", "", "studio", "12345678")
	t.Setenv("PASEO_HOST", "")
	t.Setenv("PASEO_HOME", filepath.Join(f.home, "Paseo home"))
	dst := filepath.Join(f.home, ".switchboard-tools", pluginID)
	writeFile(t, filepath.Join(f.root, pluginID, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	dir := filepath.Join(os.Getenv("PASEO_HOME"), "plugin-data", pluginID)
	f.respond = func(c *exec.Cmd) (string, error) {
		switch c.Args[1] {
		case "setup":
			writeFile(t, filepath.Join(os.Getenv("SWITCHBOARD_DATA"), "config.json"), `{"URL":"http://localhost:9988","Listen":"0.0.0.0:9988"}`)
		case "plugin":
			switch c.Args[2] {
			case "add":
				if c.Args[3] != dst {
					t.Fatal(c.Args)
				}
				return "", os.MkdirAll(dir, 0700)
			case "reload":
				raw, err := os.ReadFile(filepath.Join(dir, "setup", "request"))
				if err != nil {
					return "", err
				}
				var req struct{ Action, URL, Name, Code string }
				if err = json.Unmarshal(raw, &req); err != nil {
					return "", err
				}
				if req.Action != "pair" || req.URL != "http://localhost:9988" || req.Name != "studio" || req.Code != "12345678" {
					t.Fatal("bad pairing request")
				}
				writeFile(t, filepath.Join(dir, "setup", "result"), "paired")
			}
		}
		return "", nil
	}
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.log.String(), "Paired.") || strings.Contains(f.log.String()+strings.Join(f.calls, " "), "12345678") {
		t.Fatal("expected private pairing")
	}
	if _, err := os.Lstat(filepath.Join(dir, "setup")); !os.IsNotExist(err) {
		t.Fatal("setup request left on disk")
	}
}

func TestPluginRejectsLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require additional Windows privileges")
	}
	f := testWizard(t, "2", "TRUST")
	src := filepath.Join(f.root, "paseo-switchboard")
	writeFile(t, filepath.Join(src, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	if err := os.Symlink(f.exe, filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if err := f.start(); err == nil {
		t.Fatal("plugin with symlink accepted")
	}
	f.expect(t)
}

func TestReplaceInstall(t *testing.T) {
	f := testWizard(t, "1", "1", "y", "y", "n")
	dst, _, _ := nativePaths(filepath.Join(f.home, ".switchboard-tools"))
	writeFile(t, dst, "old")
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t, dst+" setup")
	if data, _ := os.ReadFile(dst); string(data) != "test binary" {
		t.Fatal("binary not replaced")
	}
	f.in = strings.NewReader("2\nTRUST\ny\nTRUST\n")
	plugin := filepath.Join(f.home, ".switchboard-tools", pluginID)
	writeFile(t, filepath.Join(plugin, "old"), "backup")
	writeFile(t, filepath.Join(f.root, pluginID, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	f.respond = func(c *exec.Cmd) (string, error) { return "[]", nil }
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t, dst+" setup", "paseo plugin ls --json", "paseo plugin add "+plugin)
	if _, err := os.Stat(filepath.Join(plugin, "paseo-plugin.json")); err != nil {
		t.Fatal(err)
	}
}
