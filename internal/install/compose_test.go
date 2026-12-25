package install

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const origin = "https://hub.example.com"
const localSocket = "unix:///var/run/docker.sock"

func composeConfig(project, port string) string {
	return fmt.Sprintf(`{
		"name":"%[1]s",
		"services":{"switchboard":{
			"ports":[{"host_ip":"127.0.0.1","target":8787,"published":"%[2]s"}],
			"volumes":[{"type":"volume","source":"switchboard","target":"/data"}]
		}},
		"volumes":{"switchboard":{"name":"%[1]s_switchboard"}}
	}`, project, port)
}

const existing = `[{
	"Config":{"Labels":{"com.docker.compose.project":"desk","com.docker.compose.service":"switchboard"},"Entrypoint":["/bin/switchboard"]},
	"Mounts":[{"Type":"volume","Name":"desk_switchboard","Destination":"/data"}],
	"HostConfig":{"PortBindings":{"8787/tcp":[{"HostIp":"127.0.0.1","HostPort":"9191"}]}},
	"State":{"Running":true}
}]`

func TestComposeInstall(t *testing.T) {
	f := testWizard(t, "1", "2", "", "", origin+"/", "", "y")
	base := "docker compose --project-name switchboard --file " + filepath.Join(f.root, "compose.yaml")
	f.respond = func(c *exec.Cmd) (string, error) {
		if c.Args[1] == "context" {
			return localSocket, nil
		}
		if c.Args[0] == "docker" && c.Stdin != nil {
			t.Fatal("noninteractive Docker call could consume the next answer")
		}
		if c.Args[1] == "compose" && !slices.Contains(c.Env, "SWITCHBOARD_PORT=8787") {
			t.Fatal("port not pinned")
		}
		if slices.Contains(c.Args, "config") {
			return composeConfig("switchboard", "8787"), nil
		}
		return "", nil
	}
	if err := f.start(); err != nil {
		t.Fatal(err)
	}
	f.expect(t,
		"docker context inspect --format {{.Endpoints.docker.Host}}",
		"docker ps -aq --filter label=com.docker.compose.project=switchboard",
		"docker volume ls -q --filter name=^switchboard_switchboard$",
		"docker network ls -q --filter name=^switchboard_default$",
		"docker image ls -q switchboard-switchboard:latest",
		base+" config --format json",
		base+" up -d --build --no-recreate switchboard",
		base+" exec -T switchboard switchboard setup --url "+origin+" --listen :8787 --strict=false",
		f.exe+" edge "+origin+" http://127.0.0.1:8787")
}

func TestComposeRefusals(t *testing.T) {
	for _, args := range [][]string{{"--project-name"}, {"a;test"}, {"", "65536", origin}, {"", "0", origin}, {"", "192.168.1.5:8787", "", "", "y"}, {"", "", "http://hub.example.com"}, {"", "", "https://hub.example.com;whoami"}} {
		f := testWizard(t, append([]string{"1", "2"}, args...)...)
		if err := f.start(); err == nil {
			t.Errorf("accepted %q", args)
		}
		f.expect(t)
	}
	for _, conflict := range []string{"ps", "volume", "network", "image", "daemon", "config", "port", "remote"} {
		t.Run(conflict, func(t *testing.T) {
			f := testWizard(t, "1", "2", "other", "9001", origin, "", "y")
			if conflict == "port" {
				f.checkPort = func(string) error { return errors.New("port in use") }
			}
			f.respond = func(c *exec.Cmd) (string, error) {
				if c.Args[1] == "context" {
					if conflict == "remote" {
						return "ssh://remote.example.com", nil
					}
					return localSocket, nil
				}
				if conflict == "daemon" {
					return "", errors.New("daemon unavailable")
				}
				if c.Args[1] == conflict {
					return "occupied", nil
				}
				if slices.Contains(c.Args, "config") {
					return strings.ReplaceAll(composeConfig("other", "9001"), "127.0.0.1", "0.0.0.0"), nil
				}
				return "", nil
			}
			if err := f.start(); err == nil || strings.Contains(strings.Join(f.calls, "\n"), " up ") {
				t.Fatalf("expected refusal before up; err=%v commands=%q", err, f.calls)
			}
		})
	}
}

func TestComposeManagement(t *testing.T) {
	for _, test := range []struct {
		action, confirm, end string
	}{
		{"1", "", "exec switchboard switchboard manage"},
		{"2", "", "exec -T switchboard switchboard status"},
		{"3", "", "exec -T switchboard switchboard backup"},
		{"4", "", "start switchboard"},
		{"5", "", "stop switchboard"},
		{"6", "", "restart switchboard"},
		{"7", "n", ""},
		{"7", "yes", "up -d --build switchboard"},
	} {
		t.Run(test.action+test.confirm, func(t *testing.T) {
			f := testWizard(t, "7", "2", "desk", test.action, test.confirm)
			f.respond = func(c *exec.Cmd) (string, error) {
				switch c.Args[1] {
				case "context":
					return "npipe:////./pipe/docker_engine", nil
				case "ps":
					return "abc123", nil
				case "container":
					return existing, nil
				}
				if !slices.Contains(c.Env, "SWITCHBOARD_PORT=9191") || !slices.Contains(c.Args, "desk") {
					t.Fatalf("lost project or published port: %q", c.Args)
				}
				if slices.Contains(c.Args, "config") {
					return composeConfig("desk", "9191"), nil
				}
				return "", nil
			}
			if err := f.start(); err != nil {
				t.Fatal(err)
			}
			if test.end == "" && len(f.calls) != 3 || !strings.HasSuffix(f.calls[len(f.calls)-1], test.end) {
				t.Fatalf("unexpected management commands: %q", f.calls)
			}
		})
	}
}

func TestComposeRejectsUnrelatedProject(t *testing.T) {
	f := testWizard(t, "7", "2", "desk", "5")
	f.respond = func(c *exec.Cmd) (string, error) {
		if c.Args[1] == "context" {
			return localSocket, nil
		}
		if c.Args[1] == "ps" {
			return "abc123", nil
		}
		return strings.ReplaceAll(existing, "/bin/switchboard", "/bin/something-else"), nil
	}
	if err := f.start(); err == nil || len(f.calls) != 3 {
		t.Fatalf("expected refusal; err=%v commands=%q", err, f.calls)
	}
}
