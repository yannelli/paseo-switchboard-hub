//go:build linux

package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

func (w *worker) registered(running bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := w.cli(ctx, "plugin", "ls", pluginID, "--json")
	if err != nil {
		return err
	}
	var plugins []struct {
		ID, Path, Status  string
		Enabled, Required bool
		Source            string
		Npm               json.RawMessage
		Installation      *struct{ Identity struct{ Kind string } }
	}
	if json.Unmarshal(raw, &plugins) != nil || len(plugins) != 1 {
		return unmanaged
	}
	p := plugins[0]
	if p.ID != pluginID || p.Path != w.dst() || !p.Enabled || p.Required ||
		p.Source != "" && p.Source != "directory" || len(p.Npm) > 0 ||
		p.Installation != nil && p.Installation.Identity.Kind != "directory" ||
		p.Status != "running" && (running || p.Status != "failed") {
		return unmanaged
	}
	return nil
}

func (w *worker) reload() error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if _, err := w.cli(ctx, "plugin", "reload", pluginID); err != nil {
		return err
	}
	return w.registered(true)
}

func (w *worker) archive() error {
	dir, err := os.MkdirTemp(w.tools, "plugin-upgrade-")
	if err != nil {
		return err
	}
	if err = os.Rename(w.active(), filepath.Join(dir, "snapshot")); err != nil {
		return err
	}
	fmt.Println("Upgrade files:", dir)
	return nil
}

func (w *worker) activate(ctx context.Context, j update.Reply, next string) (string, error) {
	// The original tree remains in update-active/previous until a new process
	// has both loaded in Paseo and authenticated to this pairing.
	err := swap(w.dst(), filepath.Join(w.active(), pluginID), w.active(), func() error {
		if _, err := w.report(ctx, update.Report{Job: j.Job, Phase: "health"}); err != nil {
			return err
		}
		if err := w.reload(); err != nil {
			return err
		}
		health, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		for {
			v, err := w.report(health, update.Report{Job: j.Job, Phase: "probe"})
			if err != nil {
				return err
			}
			if v.Version == next && v.Boot != "" && v.Boot != j.Boot {
				return nil
			}
			select {
			case <-health.Done():
				return errors.New("updated plugin did not reconnect")
			case <-time.After(time.Second):
			}
		}
	})
	if err != nil {
		v, e := w.managed()
		if e != nil || v != j.Version {
			return "repair", errors.Join(err, e, interrupted)
		}
		if e = w.reload(); e != nil {
			return "repair", errors.Join(err, e)
		}
		if e = w.archive(); e != nil {
			return "repair", errors.Join(err, e)
		}
		return "rollback", err
	}
	if err = w.archive(); err != nil {
		return "repair", err
	}
	return "updated", nil
}

// Recovery is deliberately local. Never select a backup from a remote request.
func (w *worker) recover() error {
	if err := ownerFile(w.active(), true, true); err != nil {
		return err
	}
	if err := w.receipt(); err != nil {
		return err
	}
	if err := w.registered(false); err != nil {
		return err
	}
	previous := filepath.Join(w.active(), "previous")
	saved, err := exists(previous)
	if err != nil {
		return err
	}
	if saved {
		if err = checkTree(previous); err != nil {
			return err
		}
		if _, err = pluginVersion(previous); err != nil {
			return err
		}
		present, err := exists(w.dst())
		if err != nil {
			return err
		}
		if present {
			if err = checkTree(w.dst()); err != nil {
				return err
			}
			if err = os.Rename(w.dst(), filepath.Join(w.active(), "failed")); err != nil {
				return err
			}
		}
		if err = os.Rename(previous, w.dst()); err != nil {
			return err
		}
	}
	if _, err = w.managed(); err != nil {
		return err
	}
	if err = w.reload(); err != nil {
		return err
	}
	return w.archive()
}
