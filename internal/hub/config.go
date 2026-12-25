package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func Validate(c console.Config) error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.ContainsAny(c.URL, "#? ") || u.Host != strings.ToLower(u.Host) {
		return errors.New("use a lowercase hub origin without a path")
	}
	bind, port, err := net.SplitHostPort(c.Listen)
	value, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || value < 1 || value > 65535 || strconv.Itoa(value) != port {
		return errors.New("provide the listen address as host:port")
	}
	if u.Port() != "" {
		p, err := strconv.Atoi(u.Port())
		if err != nil || p < 1 || p > 65535 || strconv.Itoa(p) != u.Port() || (u.Scheme == "https" && p == 443) || (u.Scheme == "http" && p == 80) {
			return errors.New("use a valid port and omit default ports from the URL")
		}
	}
	if strings.HasSuffix(c.URL, ":") || u.Scheme+"://"+u.Host != c.URL {
		return errors.New("use a canonical hub origin")
	}
	if c.AutoTLS {
		if u.Scheme != "https" || u.Port() != "" || net.ParseIP(u.Hostname()) != nil || port != "443" {
			return errors.New("automatic HTTPS needs a domain on port 443")
		}
	} else if u.Scheme == "https" {
		ip := net.ParseIP(bind)
		container := os.Getenv("SWITCHBOARD_CONTAINER") == "1" && c.Listen == ":8787"
		if !container && bind != "localhost" && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified() {
			return errors.New("use loopback, a private IP or an explicit wildcard like 0.0.0.0")
		}
	} else {
		ip := net.ParseIP(bind)
		localBind := bind == "localhost" || bind == "" || ip.IsLoopback() || ip.IsUnspecified()
		if u.Scheme != "http" || !localBind || (!net.ParseIP(u.Hostname()).IsLoopback() && u.Hostname() != "localhost") {
			return errors.New("use HTTPS outside localhost")
		}
	}
	return nil
}

func SaveConfig(dir string, c console.Config) error {
	if err := Validate(c); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if c.BackupDir == "" {
		c.BackupDir = filepath.Join(dir, "backups")
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "config-"+fresh())
	if err = os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, filepath.Join(dir, "config.json"))
}
func ReadConfig(dir string) (console.Config, error) {
	var c console.Config
	path := filepath.Join(dir, "config.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return c, fmt.Errorf("read configuration: %w", err)
	}
	return c, Validate(c)
}

// Restores go into a new directory so the previous store is always recoverable.
func Restore(src, dest string) error {
	cfg, err := ReadConfig(src)
	if err != nil {
		return err
	}
	if err = os.Mkdir(dest, 0700); err != nil {
		return fmt.Errorf("restore requires a new data directory: %w", err)
	}
	data, err := os.Open(filepath.Join(src, "hub.db"))
	if err != nil {
		return err
	}
	defer data.Close()
	out, err := os.OpenFile(filepath.Join(dest, "hub.db"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, data)
	if err = out.Close(); err != nil {
		return err
	}
	if copyErr != nil {
		return copyErr
	}
	h, err := Open(dest, cfg)
	if err != nil {
		return err
	}
	defer h.Close()
	var result string
	if err = h.db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("backup failed integrity check")
	}
	if _, err = h.Do(console.Command{Action: "lock"}); err != nil {
		return err
	}
	if _, err = h.db.Exec("UPDATE policy SET recovery=1"); err != nil {
		return err
	}
	cfg.BackupDir = ""
	return SaveConfig(dest, cfg)
}
