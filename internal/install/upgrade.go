package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const upgradeNotice = "Pre-0.3 installations switch to Allow all. Existing pairings and messages stay in place."

func (w *wizard) upgradeNative() error {
	dir, err := toolsDir()
	if err != nil {
		return err
	}
	bin := filepath.Join(dir, "bin")
	dst := filepath.Join(bin, "switchboard")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	info, err := os.Lstat(dst)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a wizard-installed binary")
	}
	fmt.Fprintln(w.out, upgradeNotice)
	if ok, err := w.confirm("Stop the hub first. Back up and update " + dst + "?"); err != nil || !ok {
		return err
	}
	if err = privateDir(dir); err != nil {
		return err
	}
	if err = privateDir(bin); err != nil {
		return err
	}
	if err = w.exec(dst, "backup"); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(bin, "upgrade-")
	if err != nil {
		return err
	}
	next := filepath.Join(stage, filepath.Base(dst))
	if err = copyBinary(w.exe, next); err != nil {
		return err
	}
	if err = swap(dst, next, stage, func() error { return w.exec(dst, "migrate") }); err != nil {
		return err
	}
	fmt.Fprintln(w.out, "Start the updated hub:", dst, "serve")
	return nil
}

func (w *wizard) upgradePlugin(src, dst string) error {
	const id = "paseo-switchboard"
	if os.Getenv("PASEO_HOST") != "" {
		return errors.New("use the local Paseo daemon to upgrade")
	}
	raw, err := w.output("paseo", "plugin", "ls", id, "--json")
	if err != nil {
		return err
	}
	var plugins []struct {
		ID, Path, Status string
		Enabled          bool
	}
	if err = json.Unmarshal([]byte(raw), &plugins); err != nil {
		return err
	}
	if len(plugins) != 1 || plugins[0].ID != id || filepath.Clean(plugins[0].Path) != dst || !plugins[0].Enabled || plugins[0].Status == "disabled" {
		return errors.New("expected an enabled wizard installation on the local daemon")
	}
	if err = privateDir(dst); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), "plugin-upgrade-")
	if err != nil {
		return err
	}
	next := filepath.Join(stage, id)
	if err = os.CopyFS(next, os.DirFS(src)); err != nil {
		return err
	}
	return swap(dst, next, stage, func() error {
		return w.exec("paseo", "plugin", "reload", id)
	})
}

// Keep the original beside the replacement for manual rollback.
func swap(dst, next, stage string, activate func() error) error {
	previous := filepath.Join(stage, "previous")
	if err := os.Rename(dst, previous); err != nil {
		return err
	}
	fmt.Println("Previous installation:", previous)
	if err := os.Rename(next, dst); err != nil {
		return errors.Join(err, os.Rename(previous, dst))
	}
	if err := activate(); err != nil {
		if move := os.Rename(dst, next); move != nil {
			return errors.Join(err, move)
		}
		if restore := os.Rename(previous, dst); restore != nil {
			return errors.Join(err, restore)
		}
		return errors.Join(err, errors.New("previous installation restored; restart it before retrying"))
	}
	return nil
}

func (g guest) upgrade() error {
	fmt.Fprintln(g.out, upgradeNotice)
	if ok, err := g.confirm("Back up and update CT " + g.id + "?"); err != nil || !ok {
		return err
	}
	if err := g.switchboard("backup"); err != nil {
		return err
	}
	if err := g.inside("test", "!", "-e", guestBinary+".new"); err != nil {
		return err
	}
	if err := g.exec("pct", "push", g.id, g.exe, guestBinary+".new", "--perms", "0755"); err != nil {
		return err
	}
	if err := g.inside("mv", guestBinary+".new", guestBinary); err != nil {
		return err
	}
	if err := g.inside("systemctl", "restart", "switchboard.service"); err != nil {
		return err
	}
	return g.inside("systemctl", "is-active", "switchboard.service")
}
