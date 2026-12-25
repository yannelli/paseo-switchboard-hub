package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func paseoHome() (string, error) {
	if home := os.Getenv("PASEO_HOME"); home != "" {
		return filepath.Abs(home)
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".paseo"), err
}

func (w *wizard) pairPlugin() error {
	fmt.Fprintln(w.out, "Pair now or press Enter at the code prompt to pair later in Paseo.")
	url, err := w.ask("Hub URL", w.originURL)
	if err != nil || url == "" {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	name, err := w.ask("Host name", strings.Split(host, ".")[0])
	if err != nil {
		return err
	}
	if !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]{0,39}$").MatchString(name) {
		return errors.New("use up to 40 letters, digits or hyphens; start with a letter or digit")
	}
	code, err := w.ask("Pairing or admin code", "")
	if err != nil || code == "" {
		return err
	}
	if !regexp.MustCompile("^[0-9]{4}-?[0-9]{4}$").MatchString(code) {
		return errors.New("expected an eight-digit code")
	}
	home, err := paseoHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, "plugin-data", pluginID)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return errors.New("open Switchboard on this local daemon first or check PASEO_HOME")
	}
	// The plugin generates and stores its own keys. Never pass codes in argv.
	tmp := filepath.Join(dir, "setup")
	if err = os.Mkdir(tmp, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	raw, err := json.Marshal(map[string]any{"action": "pair", "url": url, "name": name, "code": code})
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(tmp, "request"), raw, 0600); err != nil {
		return err
	}
	if err = w.exec("paseo", "plugin", "reload", pluginID); err != nil {
		return err
	}
	for i := 0; i < 160; i++ {
		b, err := os.ReadFile(filepath.Join(tmp, "result"))
		if os.IsNotExist(err) {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if err != nil {
			return err
		}
		switch string(b) {
		case "paired":
			fmt.Fprintln(w.out, "Paired. Open Switchboard in Paseo.")
			return nil
		case "pending":
			fmt.Fprintln(w.out, "Paired. Awaiting strict approval in Manage hub.")
			return nil
		default:
			return errors.New("could not confirm pairing; open Switchboard in Paseo to check the URL, name and code")
		}
	}
	return errors.New("pairing unconfirmed; check Switchboard in Paseo")
}
