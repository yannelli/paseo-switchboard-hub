package console

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type setupMode int

const (
	local setupMode = iota
	proxy
	cloudflare
	automatic
	loopback = "127.0.0.1:8787"
)

var modes = []string{"Localhost", "Reverse proxy / private HTTPS", "Cloudflare Tunnel", "Automatic HTTPS"}

type wizard struct {
	screen
	container bool
	mode      setupMode
	step      int
	config    Config
	field     field
	problem   string
	finished  bool
}

func newWizard(container bool) *wizard {
	w := &wizard{screen: screen{80, 24}, container: container}
	if container {
		w.mode = proxy
		w.start()
	}
	return w
}

func Setup() (Config, error) {
	w := newWizard(os.Getenv("SWITCHBOARD_CONTAINER") == "1")
	if _, err := tea.NewProgram(w).Run(); err != nil {
		return Config{}, err
	}
	if !w.finished {
		return Config{}, errors.New("setup canceled")
	}
	return w.config, nil
}

func (w *wizard) Init() tea.Cmd { return nil }

func (w *wizard) start() {
	w.config = Config{Listen: loopback}
	if w.container {
		w.config.Listen = ":8787"
	}
	switch w.mode {
	case local:
		w.config.URL = "http://localhost:8787"
	case cloudflare:
		w.config.Cloudflare = true
	case automatic:
		w.config.Listen = ":443"
		w.config.AutoTLS = true
	}
	w.goTo(1)
}

func (w *wizard) steps() []string {
	steps := []string{"Connection"}
	switch w.mode {
	case local:
		steps = append(steps, "Listen address")
	case proxy, cloudflare:
		steps = append(steps, "HTTPS URL")
		if !w.container {
			steps = append(steps, "Listen address")
		}
	case automatic:
		steps = append(steps, "Domain", "Email")
	}
	return append(steps, "Backup directory", "Access", "Review")
}

func (w *wizard) goTo(step int) {
	w.step = step
	v := map[string]string{
		"HTTPS URL": w.config.URL, "Domain": strings.TrimPrefix(w.config.URL, "https://"),
		"Listen address": w.config.Listen, "Email": w.config.Email, "Backup directory": w.config.BackupDir,
	}
	w.field = input(v[w.steps()[step]])
}

func (w *wizard) advance() tea.Cmd {
	v := strings.TrimSpace(string(w.field.text))
	switch w.steps()[w.step] {
	case "Connection":
		w.start()
		return nil
	case "HTTPS URL":
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || strings.ContainsAny(v, "?#") {
			w.problem = "Enter an HTTPS URL without a path."
			return nil
		}
		w.config.URL = strings.TrimSuffix(v, "/")
	case "Domain":
		host := strings.TrimPrefix(strings.ToLower(v), "https://")
		if host == "" || strings.ContainsAny(host, ":/?#@ ") {
			w.problem = "Enter a hostname without a port or path."
			return nil
		}
		w.config.URL = "https://" + host
	case "Listen address":
		if v == "" {
			v = loopback
		}
		if net.ParseIP(v) != nil || v == "localhost" {
			v = net.JoinHostPort(v, "8787")
		}
		host, port, err := net.SplitHostPort(v)
		n, e := strconv.Atoi(port)
		ip := net.ParseIP(host)
		if err != nil || e != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port || !(ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || host == "localhost") {
			w.problem = "Enter a local IP and port, e.g. 0.0.0.0:8787."
			return nil
		}
		if w.mode == local {
			if !ip.IsUnspecified() && !ip.IsLoopback() && host != "localhost" {
				w.problem = "Use loopback or 0.0.0.0 here. Use HTTPS for LAN access."
				return nil
			}
			w.config.URL = "http://localhost"
			if port != "80" {
				w.config.URL += ":" + port
			}
		}
		w.config.Listen = v
	case "Email":
		w.config.Email = v
	case "Backup directory":
		w.config.BackupDir = v
	case "Review":
		w.finished = true
		return tea.Quit
	}
	w.goTo(w.step + 1)
	return nil
}

func (w *wizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		w.screen = screen{size.Width, size.Height}
		return w, nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if ok && k.String() == "ctrl+c" {
		return w, tea.Quit
	}
	_, paste := msg.(tea.PasteMsg)
	if w.small() || !ok && !paste {
		return w, nil
	}
	w.problem = ""
	if ok {
		switch k.String() {
		case "esc":
			if w.step == 0 || (w.container && w.step == 1) {
				return w, tea.Quit
			}
			w.goTo(w.step - 1)
			return w, nil
		case "enter":
			return w, w.advance()
		}
	}
	if w.step == 0 {
		switch k.String() {
		case "up", "k", "shift+tab":
			w.mode = (w.mode + setupMode(len(modes)) - 1) % setupMode(len(modes))
		case "down", "j", "tab":
			w.mode = (w.mode + 1) % setupMode(len(modes))
		}
	} else if w.steps()[w.step] == "Access" {
		switch k.String() {
		case "up", "down", "j", "k", "tab", "shift+tab":
			w.config.Strict = !w.config.Strict
		}
	} else if w.step < len(w.steps())-1 {
		w.field.edit(msg)
	}
	return w, nil
}

func (w *wizard) View() tea.View {
	steps := w.steps()
	label := steps[w.step]
	skip := 0
	if w.container {
		skip = 1
	}
	title := fmt.Sprintf("Setup   %d / %d", w.step+1-skip, len(steps)-skip)
	body := bold.Render(label) + "\n\n"
	keys := "Enter  next   Esc  back   Ctrl+C  cancel"
	var hint string
	switch label {
	case "Connection":
		for i, mode := range modes {
			body += option(w.mode == setupMode(i), mode) + "\n"
		}
		hint = []string{"Local only · http://localhost:8787", "Caddy, nginx or existing HTTPS.", "Outbound only · keep port 8787 private.", "Ports 443 and 80. Accepts Let’s Encrypt terms."}[w.mode]
		keys = "↑↓  choose   Enter  next   Esc  cancel"
	case "Access":
		body += option(!w.config.Strict, "Allow all") + "\n" + option(w.config.Strict, "Strict mode") + "\n"
		hint = "All projects, agent prompts and remote controls."
		if w.config.Strict {
			hint = "Approve devices and choose access per project."
		}
		keys = "↑↓  choose   Enter  next   Esc  back"
	case "Review":
		c := w.config
		body += accent.Render(modes[w.mode]) + "\n" + c.URL + "\nListen   " + c.Listen
		if c.Strict {
			body += "\nAccess   Strict mode"
		} else {
			body += "\nAccess   Allow all"
		}
		if c.Email != "" {
			body += "\nEmail    " + c.Email
		}
		if c.BackupDir != "" {
			body += "\nBackups  " + c.BackupDir
		}
		keys = "Enter  finish setup   Esc  back"
	case "Domain":
		hint = "Example: hub.example.com · ports 80, 443"
	case "HTTPS URL":
		hint = "Required · https://hub.example.com"
		if w.container {
			keys = "Enter  next   Esc  cancel"
		}
	case "Listen address":
		hint = "IP:port · 0.0.0.0 listens on all interfaces."
	case "Email":
		hint = "Optional · certificate contact"
	case "Backup directory":
		hint = "Optional · leave blank for the default."
	}
	if label != "Review" && label != "Access" && w.step != 0 {
		body += w.field.render(w.cols()) + "\n"
	}
	if hint != "" {
		body += "\n" + muted.Render(hint)
	}
	return w.frame(title, body, warn.Render(w.problem), keys)
}
