package install

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yannelli/paseo-switchboard-hub/internal/hub"
)

const pluginID = "paseo-switchboard"

func nativePaths(tools string) (string, string, error) {
	dst := filepath.Join(tools, "bin", "switchboard")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	data := os.Getenv("SWITCHBOARD_DATA")
	if data == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", "", err
		}
		data = filepath.Join(base, "switchboard")
	}
	data, err := filepath.Abs(data)
	return dst, data, err
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func (w *wizard) remember(kind, id string) error {
	tools, err := toolsDir()
	if err != nil {
		return err
	}
	if err = privateDir(tools); err != nil {
		return err
	}
	path := filepath.Join(tools, kind)
	if old, err := os.ReadFile(path); err == nil && string(old) != id {
		return os.WriteFile(path, []byte("multiple"), 0600)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(path, []byte(id), 0600)
}

func (w *wizard) maintain() error {
	tools, err := toolsDir()
	if err != nil {
		return err
	}
	dst, data, err := nativePaths(tools)
	if err != nil {
		return err
	}
	binary, err := exists(dst)
	if err != nil {
		return err
	}
	config, err := exists(filepath.Join(data, "config.json"))
	if err != nil {
		return err
	}
	plugin, err := exists(filepath.Join(tools, pluginID))
	if err != nil {
		return err
	}
	if !plugin && w.mode == "repair" {
		plugin, err = exists(filepath.Join(tools, "plugin-installed"))
		if err != nil {
			return err
		}
	}
	targets := map[string]string{"docker": os.Getenv("SWITCHBOARD_PROJECT"), "proxmox": os.Getenv("SWITCHBOARD_CT")}
	selected := targets["docker"] != "" || targets["proxmox"] != ""
	if !selected {
		for kind := range targets {
			id, err := os.ReadFile(filepath.Join(tools, kind))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			if string(id) == "multiple" {
				return fmt.Errorf("multiple %s installations: choose Manage a server", kind)
			}
			targets[kind] = string(id)
		}
		if !binary && !config && !plugin && targets["docker"] == "" && targets["proxmox"] == "" {
			if _, err := exec.LookPath("docker"); err == nil {
				if err = w.localDocker(); err != nil {
					return err
				}
				names, err := w.output("docker", "ps", "-a", "--filter", "label=com.docker.compose.service=switchboard", "--format", `{{.Label "com.docker.compose.project"}}`)
				if err != nil {
					return err
				}
				targets["docker"] = strings.TrimSpace(names)
			}
		}
	}
	if id := targets["docker"]; id != "" {
		if !projectName.MatchString(id) {
			return errors.New("select one Docker project with SWITCHBOARD_PROJECT")
		}
		p := project{wizard: w, name: id}
		if err = p.manage(); err != nil {
			return err
		}
	}
	if id := targets["proxmox"]; id != "" {
		if !guestID.MatchString(id) {
			return errors.New("select one guest with SWITCHBOARD_CT")
		}
		if err = (guest{wizard: w, id: id}).manage(); err != nil {
			return err
		}
	}
	if !selected && (binary || config) {
		if !config {
			return errors.New("hub configuration missing; check SWITCHBOARD_DATA or run setup")
		}
		if err = w.upgradeNative(); err != nil {
			return err
		}
	}
	if !selected && plugin {
		if err = w.plugin(true); err != nil {
			return err
		}
	}
	if !binary && !config && !plugin && targets["docker"] == "" && targets["proxmox"] == "" {
		return errors.New("no installation found; choose Setup or set SWITCHBOARD_PROJECT or SWITCHBOARD_CT")
	}
	fmt.Fprintln(w.out, "Switchboard", w.mode, "complete.")
	return nil
}

func (w *wizard) prepareNative(dir string) (bool, error) {
	cfg, err := hub.ReadConfig(dir)
	if err != nil {
		return false, err
	}
	managed, err := exists(filepath.Join(dir, "running"))
	if err != nil {
		return false, err
	}
	backup, err := hub.BackupBeforeUpgrade(dir, cfg)
	if err != nil {
		return false, err
	}
	fmt.Fprintln(w.out, "Backup:", backup)
	if managed {
		if err = w.exec(w.exe, "stop"); err != nil {
			return false, err
		}
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return false, errors.New("stop the foreground hub or existing service first, then retry")
	}
	if err = ln.Close(); err != nil {
		return false, err
	}
	return managed, nil
}
