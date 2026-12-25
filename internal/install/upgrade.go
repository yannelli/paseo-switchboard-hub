package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const upgradeNotice = "Pre-0.3 installations switch to Allow all. Existing pairings and messages stay in place."

func (w *wizard) upgradeNative() error {
	dir, err := toolsDir()
	if err != nil {
		return err
	}
	dst, data, err := nativePaths(dir)
	if err != nil {
		return err
	}
	bin := filepath.Dir(dst)
	info, err := os.Lstat(dst)
	missing := os.IsNotExist(err) && w.mode != ""
	if err != nil && !missing {
		return err
	}
	if !missing && !info.Mode().IsRegular() {
		return errors.New("expected a wizard-installed binary")
	}
	fmt.Fprintln(w.out, upgradeNotice)
	if w.mode == "" {
		if ok, err := w.confirm("Stop the hub first. Back up and update " + dst + "?"); err != nil || !ok {
			return err
		}
	}
	if err = privateDir(dir); err != nil {
		return err
	}
	if err = privateDir(bin); err != nil {
		return err
	}
	restart := false
	if w.mode != "" {
		restart, err = w.prepareNative(data)
	} else {
		err = w.exec(dst, "backup")
	}
	if err != nil {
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
	activate := func() error {
		if err := w.exec(dst, "migrate"); err != nil {
			return err
		}
		if restart {
			return w.exec(dst, "start")
		}
		return nil
	}
	if missing {
		if err = os.Rename(next, dst); err != nil {
			return err
		}
		err = activate()
	} else {
		err = swap(dst, next, stage, activate)
	}
	if err != nil {
		return err
	}
	if restart {
		return nil
	}
	fmt.Fprintln(w.out, "Start the updated hub:", dst, "serve")
	return nil
}

func (w *wizard) upgradePlugin(src, dst string) error {
	const id = "paseo-switchboard"
	if os.Getenv("PASEO_HOST") != "" {
		return errors.New("use the local Paseo daemon to upgrade")
	}
	args := []string{"plugin", "ls", id, "--json"}
	if w.mode == "repair" {
		args = []string{"plugin", "ls", "--json"}
	}
	raw, err := w.output("paseo", args...)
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
	add := true
	for _, p := range plugins {
		if p.ID != id {
			continue
		}
		if filepath.Clean(p.Path) != dst || !p.Enabled || strings.EqualFold(p.Status, "disabled") {
			return errors.New("expected an enabled wizard installation on the local daemon")
		}
		add = false
	}
	if add && w.mode != "repair" {
		return errors.New("expected an enabled wizard installation on the local daemon")
	}
	if add {
		answer, e := w.ask("Registration missing. Type TRUST to register this plugin again", "")
		if e != nil {
			return e
		}
		if answer != "TRUST" {
			return errors.New("repair canceled")
		}
	}
	present, err := exists(dst)
	if err != nil {
		return err
	}
	if !present && w.mode != "repair" {
		return errors.New("missing plugin; run repair")
	}
	if present {
		if err = privateDir(dst); err != nil {
			return err
		}
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), "plugin-upgrade-")
	if err != nil {
		return err
	}
	next := filepath.Join(stage, id)
	if err = os.CopyFS(next, os.DirFS(src)); err != nil {
		return err
	}
	activate := func() error {
		if add {
			return w.exec("paseo", "plugin", "add", dst)
		}
		return w.exec("paseo", "plugin", "reload", id)
	}
	if !present {
		if err = os.Rename(next, dst); err != nil {
			return err
		}
		return activate()
	}
	return swap(dst, next, stage, activate)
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
	if g.mode == "" {
		if ok, err := g.confirm("Back up and update CT " + g.id + "?"); err != nil || !ok {
			return err
		}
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
