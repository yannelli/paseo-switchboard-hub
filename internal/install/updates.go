package install

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

var unmanaged = errors.New("use a private non-elevated wizard installation and an enabled local plugin; run setup or repair locally")
var interrupted = errors.New("interrupted update: inspect update-active and run updates recover locally")

type pairing struct{ ID, URL, Token, Kind string }
type enrollment struct{ ID, URL, Generation string }

func privateJSON(path string, v any) error {
	if err := ownerFile(path, false, true); err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func (w *worker) pairing() (pairing, error) {
	var data struct {
		Credentials pairing
		Paused      bool
	}
	dir := filepath.Join(w.home, "plugin-data", pluginID)
	if err := ownerFile(dir, true, true); err != nil {
		return pairing{}, err
	}
	if err := privateJSON(filepath.Join(dir, "host.json"), &data); err != nil {
		return pairing{}, err
	}
	p := data.Credentials
	u, err := url.Parse(p.URL)
	if data.Paused || p.Kind != "host" || !update.Digest.MatchString(p.ID) || p.Token == "" || err != nil || u.Hostname() == "" ||
		p.URL != u.Scheme+"://"+u.Host || u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return pairing{}, errors.New("resume or pair this host with a trusted HTTPS hub")
	}
	return p, nil
}

func (w *worker) authorize() (pairing, error) {
	var e enrollment
	if err := privateJSON(w.consent(), &e); err != nil {
		return pairing{}, err
	}
	p, err := w.pairing()
	if err != nil {
		return pairing{}, err
	}
	if e != w.owner || e.ID != p.ID || e.URL != p.URL || e.Generation == "" {
		return pairing{}, errors.New("pairing changed; enroll locally again")
	}
	return p, nil
}

func (w *worker) consent() string { return filepath.Join(w.tools, "plugin-updates.json") }
func (w *worker) active() string  { return filepath.Join(w.tools, "update-active") }
func (w *worker) dst() string     { return filepath.Join(w.tools, pluginID) }

func (w *worker) receipt() error {
	if err := ownerFile(w.tools, true, true); err != nil {
		return err
	}
	receipt := filepath.Join(w.tools, "plugin-installed")
	if err := ownerFile(receipt, false, true); err != nil {
		return err
	}
	raw, err := os.ReadFile(receipt)
	if err != nil || string(raw) != pluginID {
		return unmanaged
	}
	return nil
}

func (w *worker) managed() (string, error) {
	if err := w.receipt(); err != nil {
		return "", err
	}
	if err := checkTree(w.dst()); err != nil {
		return "", err
	}
	return pluginVersion(w.dst())
}

func checkTree(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return ownerFile(path, d.IsDir(), false)
	})
}

func (w *worker) enroll(prompt *wizard) error {
	if _, err := w.managed(); err != nil {
		return err
	}
	if err := w.registered(true); err != nil {
		return err
	}
	p, err := w.pairing()
	if err != nil {
		return err
	}
	fmt.Fprintf(prompt.out, "Allow administrators at %s to update this account's Switchboard plugin unattended from official stable releases.\n", p.URL)
	answer, err := prompt.ask("Type ALLOW to enroll", "")
	if err != nil || answer != "ALLOW" {
		return errors.New("not enrolled")
	}
	w.owner = enrollment{p.ID, p.URL, rand.Text()}
	f, err := os.OpenFile(w.consent(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = errors.Join(json.NewEncoder(f).Encode(w.owner), f.Sync(), f.Close()); err != nil {
		return err
	}
	fmt.Fprintln(prompt.out, "Enrolled locally.")
	return nil
}

const updateUsage = "use updates enroll, start, run, disable or recover"

func Updates(args []string) error {
	if len(args) != 1 {
		return errors.New(updateUsage)
	}
	tools, err := toolsDir()
	if err != nil {
		return err
	}
	if !standardAccount() || os.Getenv("PASEO_HOST") != "" || os.Getenv("SWITCHBOARD_CONTAINER") != "" {
		return unmanaged
	}
	if err = ownerFile(tools, true, true); err != nil {
		return err
	}
	home := os.Getenv("PASEO_HOME")
	if home == "" {
		home = filepath.Join(filepath.Dir(tools), ".paseo")
	}
	if !filepath.IsAbs(home) {
		return unmanaged
	}
	w := worker{tools: tools, home: home}
	if args[0] == "disable" {
		if err = privateJSON(w.consent(), &w.owner); err != nil {
			return err
		}
		p, pairErr := w.authorize()
		if err = os.Remove(w.consent()); err != nil {
			return err
		}
		fmt.Println("Disabled locally.")
		if pairErr != nil {
			return pairErr
		}
		_, err = w.send(context.Background(), p, update.Report{Phase: "disabled"})
		return err
	}
	if args[0] == "start" {
		if err = privateJSON(w.consent(), &w.owner); err != nil {
			return fmt.Errorf("enroll locally first: %w", err)
		}
		if _, err = w.authorize(); err != nil {
			return err
		}
		return w.background()
	}
	lock, err := lockUpdater(tools)
	if err != nil {
		return fmt.Errorf("stop the other updater: %w", err)
	}
	defer lock.Close()
	cli, prefix, err := localPaseo()
	if err != nil {
		return err
	}
	w.cli = func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, cli, append(append(prefix, args...), "--home", home)...)
		cmd.Dir = tools
		return cmd.Output()
	}
	active, err := exists(w.active())
	if err != nil {
		return err
	}
	if args[0] == "recover" {
		return w.recover()
	}
	if active {
		return interrupted
	}
	switch args[0] {
	case "enroll":
		return w.enroll(&wizard{in: os.Stdin, out: os.Stdout})
	case "run":
		if err = privateJSON(w.consent(), &w.owner); err != nil {
			return fmt.Errorf("enroll locally first: %w", err)
		}
		if _, err = w.authorize(); err != nil {
			return err
		}
		if _, err = w.managed(); err != nil {
			return err
		}
		if err = w.registered(true); err != nil {
			return err
		}
		if err = w.started(); err != nil {
			return err
		}
		for {
			if _, err = w.authorize(); err != nil {
				return err
			}
			if err = w.tick(); err != nil {
				fmt.Fprintln(os.Stderr, "Plugin updates:", err)
			}
			if active, err = exists(w.active()); err != nil || active {
				return errors.Join(err, interrupted)
			}
			time.Sleep(15 * time.Second)
		}
	default:
		return errors.New(updateUsage)
	}
}
