package install

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

type project struct {
	*wizard
	name, port string
	running    bool
}

func (w *wizard) compose(manage bool) error {
	name, err := w.ask("Local Compose project", "switchboard")
	if err != nil {
		return err
	}
	if !projectName.MatchString(name) {
		return errors.New("use a lowercase project name starting with a letter or digit")
	}
	p := project{wizard: w, name: name}
	if manage {
		return p.manage()
	}
	p.port, err = w.ask("Loopback port", cmp.Or(os.Getenv("SWITCHBOARD_PORT"), "8787"))
	if err != nil {
		return err
	}
	upstream := "http://127.0.0.1:" + p.port
	origin, err := w.origin(upstream)
	if err != nil {
		return err
	}
	access, err := w.access()
	if err != nil {
		return err
	}
	fmt.Fprintf(w.out, "Project: %s\nVolume: %s_switchboard\n%s → %s\n", name, name, origin, upstream)
	if ok, err := w.confirm("Build and start on this Docker host?"); err != nil || !ok {
		return err
	}
	if err = p.checkUnused(); err != nil {
		return err
	}
	if err = p.checkConfig(); err != nil {
		return err
	}
	if err = p.invoke("up", "-d", "--build", "--no-recreate", "switchboard"); err != nil {
		return err
	}
	if err = p.invoke("exec", "-T", "switchboard", "switchboard", "setup", "--url", origin, "--listen", ":8787", access); err != nil {
		return err
	}
	return w.exec(w.exe, "edge", origin, upstream)
}

func (p *project) command(args ...string) *exec.Cmd {
	base := []string{"compose", "--project-name", p.name, "--file", filepath.Join(p.root, "compose.yaml")}
	c := exec.Command("docker", append(base, args...)...)
	c.Env = append(os.Environ(), "SWITCHBOARD_PORT="+p.port, "COMPOSE_DISABLE_ENV_FILE=1", "COMPOSE_REMOVE_ORPHANS=0")
	return c
}

func (p *project) invoke(args ...string) error {
	return p.call(p.command(args...))
}

func (p *project) containers() (string, error) {
	endpoint, err := p.output("docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(endpoint, "unix:///") && !strings.HasPrefix(endpoint, "npipe:////./pipe/") {
		return "", errors.New("choose a local Docker socket or Windows named pipe before continuing")
	}
	return p.output("docker", "ps", "-aq", "--filter", "label=com.docker.compose.project="+p.name)
}

func checkPort(port string) error {
	ln, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		return fmt.Errorf("loopback port unavailable: %w", err)
	}
	return ln.Close()
}

func (p *project) checkUnused() error {
	ids, err := p.containers()
	if err != nil {
		return err
	}
	if ids != "" {
		return errors.New("project already exists; use Manage or choose a different name")
	}
	// An old volume can survive the removal of every container in a project.
	for _, args := range [][]string{
		{"volume", "ls", "-q", "--filter", "name=^" + p.name + "_switchboard$"},
		{"network", "ls", "-q", "--filter", "name=^" + p.name + "_default$"},
		{"image", "ls", "-q", p.name + "-switchboard:latest"},
	} {
		found, err := p.output("docker", args...)
		if err != nil {
			return err
		}
		if found != "" {
			return fmt.Errorf("Docker %s already exists for %s; choose a different project name", args[0], p.name)
		}
	}
	return p.checkPort(p.port)
}

func (p *project) checkConfig() error {
	var out strings.Builder
	c := p.command("config", "--format", "json")
	c.Stdout = &out
	if err := p.call(c); err != nil {
		return err
	}
	var config struct {
		Name     string
		Services map[string]struct {
			Ports []struct {
				IP        string `json:"host_ip"`
				Published string
				Target    int
			}
			Volumes []struct{ Type, Source, Target string }
		}
		Volumes map[string]struct{ Name string }
	}
	if err := json.Unmarshal([]byte(out.String()), &config); err != nil {
		return fmt.Errorf("read Compose configuration: %w", err)
	}
	s := config.Services["switchboard"]
	if config.Name != p.name || len(config.Services) != 1 || len(s.Ports) != 1 || s.Ports[0].IP != "127.0.0.1" ||
		s.Ports[0].Published != p.port || s.Ports[0].Target != 8787 || len(s.Volumes) != 1 || s.Volumes[0].Type != "volume" ||
		s.Volumes[0].Source != "switchboard" || s.Volumes[0].Target != "/data" || config.Volumes["switchboard"].Name != p.name+"_switchboard" {
		return errors.New("expected the kit's loopback port and named Switchboard data volume")
	}
	return nil
}

func (p *project) inspect() error {
	id, err := p.containers()
	if err != nil {
		return err
	}
	if len(strings.Fields(id)) != 1 {
		return fmt.Errorf("expected one Switchboard container in project %s", p.name)
	}
	raw, err := p.output("docker", "container", "inspect", id)
	if err != nil {
		return err
	}
	var containers []struct {
		Config struct {
			Labels     map[string]string
			Entrypoint []string
		}
		Mounts     []struct{ Type, Name, Destination string }
		HostConfig struct {
			PortBindings map[string][]struct{ HostIP, HostPort string }
		}
		State struct{ Running bool }
	}
	if err = json.Unmarshal([]byte(raw), &containers); err != nil {
		return fmt.Errorf("read Docker container: %w", err)
	}
	if len(containers) != 1 {
		return errors.New("expected one Switchboard container")
	}
	c := containers[0]
	ports := c.HostConfig.PortBindings["8787/tcp"]
	if c.Config.Labels["com.docker.compose.project"] != p.name || c.Config.Labels["com.docker.compose.service"] != "switchboard" ||
		len(c.Config.Entrypoint) != 1 || c.Config.Entrypoint[0] != "/bin/switchboard" || len(c.Mounts) != 1 || c.Mounts[0].Type != "volume" ||
		c.Mounts[0].Destination != "/data" || c.Mounts[0].Name != p.name+"_switchboard" || len(ports) != 1 || ports[0].HostIP != "127.0.0.1" {
		return errors.New("project does not match a local Switchboard deployment")
	}
	p.port, p.running = ports[0].HostPort, c.State.Running
	port, err := strconv.Atoi(p.port)
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != p.port {
		return errors.New("expected a numeric Switchboard port")
	}
	return nil
}

func (p *project) manage() error {
	if err := p.inspect(); err != nil {
		return err
	}
	fmt.Fprintf(p.out, "Project: %s\nVolume: %s_switchboard\nLoopback: 127.0.0.1:%s\n", p.name, p.name, p.port)
	action, err := p.action("start", "stop", "restart", "update", "pair-admin")
	if err != nil {
		return err
	}
	switch action {
	case "start", "stop", "restart":
		return p.invoke(action, "switchboard")
	case "update":
		fmt.Fprintln(p.out, "Back up first. Updates keep the volume. Pre-0.3 installs switch to Allow all.")
		if ok, err := p.confirm("Update and start " + p.name + "?"); err != nil || !ok {
			return err
		}
		if err = p.checkConfig(); err != nil {
			return err
		}
		return p.invoke("up", "-d", "--build", "switchboard")
	case "manage":
		cmd := p.command("exec", "switchboard", "switchboard", action)
		cmd.Stdin = p.in
		return p.call(cmd)
	case "status":
		if err = p.invoke("ps", "--all", "switchboard"); err != nil || !p.running {
			return err
		}
	case "backup":
		fmt.Fprintln(p.out, "Copy the printed backup directory out of the volume for safekeeping.")
	}
	return p.invoke("exec", "-T", "switchboard", "switchboard", action)
}
