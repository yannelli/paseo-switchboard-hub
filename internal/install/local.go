package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/yannelli/paseo-switchboard-hub/internal/hub"
)

func toolsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("expected an absolute home directory")
	}
	return filepath.Join(home, ".switchboard-tools"), nil
}

func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0) {
		return fmt.Errorf("expected a private directory at %s", path)
	}
	return nil
}

func copyBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0700)
	if err != nil {
		return fmt.Errorf("cannot install a new binary: %w", err)
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func (w *wizard) native(manage bool) error {
	if manage {
		action, err := w.action("serve", "setup", "update", "pair-admin", "start", "stop", "master-code")
		if err != nil {
			return err
		}
		if action == "start" {
			dir, err := toolsDir()
			if err != nil {
				return err
			}
			dst, _, err := nativePaths(dir)
			if err != nil {
				return err
			}
			return w.exec(dst, action)
		}
		if action == "update" {
			return w.upgradeNative()
		}
		return w.exec(w.exe, action)
	}
	tools, err := toolsDir()
	if err != nil {
		return err
	}
	dst, data, err := nativePaths(tools)
	if err != nil {
		return err
	}
	bin := filepath.Dir(dst)
	_, err = os.Lstat(filepath.Join(data, "config.json"))
	setup := errors.Is(err, fs.ErrNotExist)
	if err != nil && !setup {
		return err
	}
	fmt.Fprintf(w.out, "Binary: %s\nData: %s\n", dst, data)
	if !setup {
		fmt.Fprintln(w.out, "Keeping the existing configuration. Skipping setup.")
	}
	if ok, err := w.confirm("Install for this account?"); err != nil || !ok {
		return err
	}
	if err = privateDir(tools); err != nil {
		return err
	}
	if err = privateDir(bin); err != nil {
		return err
	}
	if info, e := os.Lstat(dst); e == nil {
		if !info.Mode().IsRegular() {
			return errors.New("expected a regular hub binary")
		}
		if ok, e := w.confirm("Back up and replace the existing hub binary?"); e != nil || !ok {
			return e
		}
		if !setup {
			upgrade := *w
			upgrade.mode = "upgrade"
			if err = upgrade.upgradeNative(); err != nil {
				return err
			}
			cfg, err := hub.ReadConfig(data)
			if err != nil {
				return err
			}
			if w.both {
				w.originURL = cfg.URL
			}
			if running, err := exists(filepath.Join(data, "running")); err != nil || running {
				return err
			}
		} else {
			stage, err := os.MkdirTemp(bin, "reinstall-")
			if err != nil {
				return err
			}
			next := filepath.Join(stage, filepath.Base(dst))
			if err = copyBinary(w.exe, next); err != nil {
				return err
			}
			if err = swap(dst, next, stage, func() error { return w.exec(dst, "setup") }); err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(e) {
		return e
	} else if err = copyBinary(w.exe, dst); err != nil {
		return err
	} else if setup {
		if err = w.exec(dst, "setup"); err != nil {
			if _, e := os.Stat(filepath.Join(data, "config.json")); os.IsNotExist(e) {
				return errors.Join(err, os.Remove(dst))
			}
			return err
		}
	}
	if w.both {
		cfg, err := hub.ReadConfig(data)
		if err != nil {
			return err
		}
		if err = w.exec(dst, "start"); err != nil {
			return err
		}
		w.originURL = cfg.URL
		return nil
	}
	fmt.Fprintf(w.out, "Run %s start for background service or %s for the console.\n", dst, dst)
	if ok, err := w.confirm("Run now?"); err != nil || !ok {
		return err
	}
	return w.exec(dst, "start")
}

func (w *wizard) plugin(upgrade bool) error {
	const id = "paseo-switchboard"
	tools, err := toolsDir()
	if err != nil {
		return err
	}
	dst := filepath.Join(tools, id)
	if os.Getenv("PASEO_HOST") != "" {
		return errors.New("use the local Paseo daemon")
	}
	src, version, cleanup := w.pluginSource(filepath.Join(w.root, id))
	defer cleanup()
	label := "Trusted plugin"
	if version != "" {
		label += " " + version
	}
	fmt.Fprintf(w.out, "%s: %s → %s\nRuns with the Paseo daemon's OS permissions.\n", label, src, dst)
	if upgrade {
		if installed, older := olderThanInstalled(version, dst); older {
			return fmt.Errorf("installed plugin %s is newer than %s", installed, version)
		}
		fmt.Fprintln(w.out, "Upgrade the wizard installation in place and reload it. Pairings stay intact.")
	}
	if w.mode == "" {
		answer, err := w.ask("Type TRUST to continue", "")
		if err != nil || answer != "TRUST" {
			return err
		}
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("unexpected plugin file: %s", path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join(src, "paseo-plugin.json"))
	if err != nil {
		return err
	}
	var plugin struct{ ID string }
	if err = json.Unmarshal(manifest, &plugin); err != nil {
		return err
	}
	if plugin.ID != id {
		return errors.New("expected the paseo-switchboard plugin")
	}
	if err = privateDir(tools); err != nil {
		return err
	}
	if !upgrade {
		present, e := exists(dst)
		if e != nil {
			return e
		}
		receipt, e := exists(filepath.Join(tools, "plugin-installed"))
		if e != nil {
			return e
		}
		if present || receipt {
			if ok, e := w.confirm("Back up and replace the plugin files at " + dst + "?"); e != nil || !ok {
				return e
			}
			repair := *w
			repair.mode = "repair"
			return repair.plugin(true)
		}
	}
	if upgrade {
		if enrolled, e := exists(filepath.Join(tools, "plugin-updates.json")); e != nil {
			return e
		} else if enrolled {
			return errors.New("disable plugin updates with setup option 12 before a manual upgrade")
		}
		if active, e := exists(filepath.Join(tools, "update-active")); e != nil {
			return e
		} else if active {
			return interrupted
		}
		if err = w.upgradePlugin(src, dst); err != nil {
			return err
		}
		return w.remember("plugin-installed", pluginID)
	}
	if err = os.Mkdir(dst, 0700); err != nil {
		return fmt.Errorf("need a new plugin directory: %w", err)
	}
	if err = os.CopyFS(dst, os.DirFS(src)); err != nil {
		return err
	}
	if err = w.exec("paseo", "plugin", "add", dst); err != nil {
		return err
	}
	if err = w.exec("paseo", "plugin", "ls", id); err != nil {
		return err
	}
	if err = w.remember("plugin-installed", pluginID); err != nil {
		return err
	}
	return w.pairPlugin()
}
