package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

const (
	guestData     = "/var/lib/switchboard"
	guestBinary   = "/usr/local/bin/switchboard"
	guestUnit     = "/etc/systemd/system/switchboard.service"
	guestListen   = "127.0.0.1:8787"
	guestUpstream = "http://" + guestListen
	unit          = `[Unit]
Description=Switchboard hub
After=network.target

[Service]
User=switchboard
Group=switchboard
WorkingDirectory=/var/lib/switchboard
Environment=HOME=/var/lib/switchboard SWITCHBOARD_DATA=/var/lib/switchboard
ExecStart=/usr/local/bin/switchboard serve
UMask=0077
NoNewPrivileges=yes
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
`
)

func (g guest) inside(args ...string) error {
	return g.exec("pct", append([]string{"exec", g.id, "--keep-env", "0", "--"}, args...)...)
}

func (g guest) switchboard(args ...string) error {
	base := []string{"runuser", "-u", "switchboard", "--", "env", "--chdir=" + guestData, "HOME=" + guestData, "SWITCHBOARD_DATA=" + guestData, guestBinary}
	return g.inside(append(base, args...)...)
}

func (g guest) deploy(binary, origin, access, listen string) error {
	dir, err := os.MkdirTemp("", "switchboard-service-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	service := filepath.Join(dir, "switchboard.service")
	if err = os.WriteFile(service, []byte(unit), 0600); err != nil {
		return err
	}
	for _, command := range [][]string{
		{"test", "!", "-e", guestBinary},
		{"test", "!", "-e", guestUnit},
		{"useradd", "--system", "--user-group", "--home-dir", guestData, "--no-create-home", "--shell", "/usr/sbin/nologin", "switchboard"},
		{"mkdir", "-m", "0700", guestData},
		{"chown", "switchboard:switchboard", guestData},
	} {
		if err = g.inside(command...); err != nil {
			return err
		}
	}
	if err = g.exec("pct", "push", g.id, binary, guestBinary, "--perms", "0755"); err != nil {
		return err
	}
	if err = g.exec("pct", "push", g.id, service, guestUnit, "--perms", "0644"); err != nil {
		return err
	}
	if err = g.switchboard("setup", "--url", origin, "--listen", listen, access); err != nil {
		return err
	}
	if err = g.inside("systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err = g.inside("systemctl", "enable", "--now", "switchboard.service"); err != nil {
		return err
	}
	if err = g.inside("systemctl", "is-active", "switchboard.service"); err != nil {
		return err
	}
	fmt.Fprintf(g.out, "Run the proxy or tunnel inside CT %s. Generated files stay under /root in that guest.\n", g.id)
	return g.inside("env", "--chdir=/root", "HOME=/root", guestBinary, "edge", origin, (console.Config{Listen: listen}).Upstream())
}

func (g guest) manage() error {
	if err := g.verify(); err != nil {
		return err
	}
	state, err := g.output("pct", "status", g.id)
	if err != nil {
		return err
	}
	fmt.Fprintf(g.out, "CT %s %s\nActions apply to the Switchboard service. Start also boots a stopped guest.\n", g.id, state)
	action := "update"
	if g.mode == "" {
		action, err = g.action("start", "stop", "restart", "update", "pair-admin")
		if err != nil {
			return err
		}
	}
	switch state {
	case "status: stopped":
		if action == "status" {
			return nil
		}
		if action != "start" {
			return errors.New("start the guest first")
		}
		if err = g.exec("pct", "start", g.id); err != nil {
			return err
		}
	case "status: running":
	default:
		return fmt.Errorf("unexpected CT state: %s", state)
	}
	installed, err := g.output("pct", "exec", g.id, "--keep-env", "0", "--", "cat", guestUnit)
	if err != nil {
		return err
	}
	if installed != strings.TrimSpace(unit) {
		return errors.New("the guest service does not match this Switchboard installation")
	}
	switch action {
	case "update":
		return g.upgrade()
	case "start", "stop", "restart":
		return g.inside("systemctl", action, "switchboard.service")
	case "status":
		if err = g.inside("systemctl", "show", "--property=ActiveState", "switchboard.service"); err != nil {
			return err
		}
	case "backup":
		fmt.Fprintln(g.out, "Copy the printed backup directory out of the guest for safekeeping.")
	}
	return g.switchboard(action)
}
