package install

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func downloadWizard(t *testing.T, defect string, answers ...string) *fixture {
	t.Helper()
	f := testWizard(t, answers...)
	home := filepath.Join(f.home, "home with spaces")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SWITCHBOARD_PROJECT", "desk")
	t.Setenv("SWITCHBOARD_CT", "")
	var buf bytes.Buffer
	kit := zip.NewWriter(&buf)
	for _, name := range []string{"compose.yaml", "Dockerfile", ".dockerignore", "docker/data/.keep", "dist/linux-arm64/switchboard", "dist/linux-amd64/switchboard", "unrelated"} {
		header := zip.FileHeader{Name: "switchboard/" + name}
		if name == "Dockerfile" {
			switch defect {
			case "missing input":
				continue
			case "linked input":
				header.SetMode(os.ModeSymlink | 0777)
			}
		}
		file, err := kit.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if name != "docker/data/.keep" {
			if _, err := file.Write([]byte(name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := kit.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWITCHBOARD_DOWNLOAD_SHA256", fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())))
	if defect == "checksum" {
		buf.WriteString("changed")
	}
	writeFile(t, filepath.Join(f.home, "switchboard-setup.zip"), buf.String())
	writeFile(t, filepath.Join(f.root, "Dockerfile"), "modified after extraction")
	return f
}

func TestDownloadedComposeInstall(t *testing.T) {
	f := downloadWizard(t, "", "1", "2", "desk", "9191", "", "", "y")
	var source string
	f.respond = func(c *exec.Cmd) (string, error) {
		switch c.Args[1] {
		case "context":
			return localSocket, nil
		case "compose":
			if source == "" {
				source = filepath.Dir(c.Args[5])
			}
			if c.Args[5] != filepath.Join(source, "compose.yaml") {
				t.Fatal("changed Compose paths during installation")
			}
			if c.Args[6] == "config" {
				return composeConfig("desk", "9191"), nil
			}
		}
		return "", nil
	}
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(f.root); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.home, "switchboard-setup.zip")); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(source) != filepath.Join(os.Getenv("HOME"), ".switchboard-tools") {
		t.Fatal("expected a persistent private context")
	}
	info, err := os.Stat(source)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0700 {
		t.Fatal("insecure context", err)
	}
	for _, name := range []string{"compose.yaml", "Dockerfile", ".dockerignore", "docker/data/.keep", "dist/linux-arm64/switchboard", "dist/linux-amd64/switchboard"} {
		path := filepath.Join(source, name)
		body, err := os.ReadFile(path)
		if err != nil || name != "docker/data/.keep" && string(body) != name {
			t.Fatalf("incorrect retained %s: %v", name, err)
		}
		if strings.HasPrefix(name, "dist/") && runtime.GOOS != "windows" {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0755 {
				t.Fatal("image binary not executable", err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(source, "unrelated")); !os.IsNotExist(err) {
		t.Fatal("unrelated kit files retained")
	}
}

func TestDownloadedComposeUpdate(t *testing.T) {
	for _, test := range []string{"upgrade", "repair", "manage", "checksum", "missing input", "linked input", "missing original", "override", "custom", "hash", "backup", "up"} {
		t.Run(test, func(t *testing.T) {
			f := downloadWizard(t, test, "7", "2", "desk", "7", "y")
			original := filepath.Join(f.home, "previous source")
			for _, name := range composeFiles {
				writeFile(t, filepath.Join(original, name), name)
			}
			source := filepath.Join(original, "compose.yaml")
			switch test {
			case "missing original":
				source = filepath.Join(f.home, "lost", "compose.yaml")
			case "override":
				source += ",override.yaml"
			case "custom":
				writeFile(t, filepath.Join(original, "Dockerfile"), "dockerfile")
			}
			var backedUp, attempted bool
			f.respond = func(c *exec.Cmd) (string, error) {
				switch c.Args[1] {
				case "context":
					return localSocket, nil
				case "ps":
					return "abc", nil
				case "container":
					labels := fmt.Sprintf(`"com.docker.compose.project.config_files":%q,"com.docker.compose.config-hash":"stock",`, source)
					return strings.Replace(existing, `"Labels":{`, `"Labels":{`+labels, 1), nil
				}
				if c.Args[5] == source || filepath.Dir(c.Args[5]) == f.root {
					t.Fatal("reused original or temporary context")
				}
				switch c.Args[6] {
				case "config":
					if slices.Contains(c.Args, "--hash") {
						if test == "hash" {
							return "switchboard custom", nil
						}
						return "switchboard stock", nil
					}
					return composeConfig("desk", "9191"), nil
				case "exec":
					if test == "backup" {
						return "", errors.New("backup failed")
					}
					backedUp = slices.Contains(c.Args, "backup")
				case "up":
					if !backedUp || !slices.Contains(c.Args, "--force-recreate") {
						t.Fatal("missing backup or label refresh")
					}
					attempted = true
					if test == "up" {
						return "", errors.New("partial deployment")
					}
				}
				return "", nil
			}
			var err error
			if test == "manage" {
				err = f.start()
			} else {
				f.mode = "upgrade"
				if test == "repair" {
					f.mode = test
				}
				err = f.maintain()
			}
			success := test == "upgrade" || test == "repair" || test == "manage"
			if (err == nil) != success || attempted != (success || test == "up") || backedUp != attempted {
				t.Fatalf("backup=%t up=%t error=%v", backedUp, attempted, err)
			}
			staged, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".switchboard-tools", "compose-*"))
			if err != nil || attempted && len(staged) != 1 || !attempted && len(staged) != 0 {
				t.Fatalf("unexpected retained sources: %v %v", staged, err)
			}
			body, err := os.ReadFile(filepath.Join(original, "Dockerfile"))
			if err != nil || test == "custom" && string(body) != "dockerfile" || test != "custom" && string(body) != "Dockerfile" {
				t.Fatal("original sources changed")
			}
			if _, err := os.Stat(filepath.Join(f.home, "lost")); !os.IsNotExist(err) {
				t.Fatal("recreated missing path")
			}
		})
	}
}

func TestDownloadWithoutDockerBuild(t *testing.T) {
	for _, answers := range [][]string{{"4"}, {"1", "2", "desk", "9191", "", "", "n"}} {
		f := downloadWizard(t, "checksum", answers...)
		if err := f.start(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".switchboard-tools")); !os.IsNotExist(err) {
			t.Fatal("unnecessary files persisted")
		}
	}
}
