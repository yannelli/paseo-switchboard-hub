package console

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	qrcode "github.com/skip2/go-qrcode"
)

func press(m tea.Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, key := range keys {
		var msg tea.Msg = tea.KeyPressMsg{Text: key}
		switch key {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEsc}
		case "clear":
			msg = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
		default:
			if len(key) > 1 {
				msg = tea.PasteMsg{Content: key}
			}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func TestSetup(t *testing.T) {
	for _, tc := range []struct {
		container bool
		keys      []string
		want      Config
	}{
		{false, []string{"enter", "clear", "0.0.0.0:9900", "enter", "enter", "enter", "enter"}, Config{URL: "http://localhost:9900", Listen: "0.0.0.0:9900"}},
		{false, []string{"enter", "enter", "enter", "enter", "enter"}, Config{URL: "http://localhost:8787", Listen: loopback}},
		{false, []string{"j", "enter", "https://hub.local/", "enter", "enter", "enter", "enter", "enter"}, Config{URL: "https://hub.local", Listen: loopback}},
		{true, []string{"enter", "https://hub.local", "enter", "enter", "enter", "enter"}, Config{URL: "https://hub.local", Listen: ":8787"}},
		{false, []string{"j", "j", "enter", "https://hub.example.com", "enter", "enter", "enter", "enter", "enter"}, Config{URL: "https://hub.example.com", Listen: loopback, Cloudflare: true}},
		{false, []string{"k", "enter", "hub.example.com", "enter", "a@example.com", "enter", "/backups", "enter", "enter", "enter"}, Config{URL: "https://hub.example.com", Listen: ":443", AutoTLS: true, Email: "a@example.com", BackupDir: "/backups"}},
		{false, []string{"enter", "enter", "enter", "down", "enter", "enter"}, Config{URL: "http://localhost:8787", Listen: loopback, Strict: true}},
	} {
		w := newWizard(tc.container)
		press(w, tc.keys...)
		if !w.finished || w.config != tc.want {
			t.Fatalf("%+v: got %+v\n%s", tc, w.config, w.View().Content)
		}
	}
	w := newWizard(false)
	press(w, "k", "enter", "host.example:443", "enter")
	if w.problem == "" {
		t.Fatal("accepted port")
	}
}

type fake struct {
	data  Dashboard
	calls []Command
}

func (a *fake) Snapshot() (Dashboard, error) { return a.data, nil }
func (a *fake) Do(c Command) (string, error) {
	a.calls = append(a.calls, c)
	if c.Action == "pair" || c.Action == "pair-admin" {
		a.data.InviteExpires = time.Now().Add(5 * time.Minute).UnixMilli()
		return "01234567", nil
	}
	return "", nil
}
func fixture(status string) (*manager, *fake) {
	a := &fake{data: Dashboard{URL: "https://hub.example.com", Devices: []Device{{Name: "phone", ID: "id", Kind: "browser", Status: status, Fingerprint: "1234"}}}}
	m := newManager(a)
	m.Update(m.run(Command{})())
	return m, a
}

func TestApprovalAndGrants(t *testing.T) {
	m, a := fixture("pending")
	press(m, "enter", "g", "a")
	if !strings.Contains(m.View().Content, "1234") || len(a.calls) != 0 {
		t.Fatal(m.View().Content)
	}
	cmd := press(m, "y")
	a.data.Devices = []Device{{ID: "id", Name: "phone", Status: "active", Fingerprint: "1234"}}
	m.Update(cmd())
	if len(a.calls) != 1 || a.calls[0] != (Command{Action: "approve", ID: "id"}) {
		t.Fatal(a.calls)
	}
	press(m, "g")
	for key, value := range map[string]string{"f": "full", "r": "read", "o": "off"} {
		press(m, "n", "bad slug", "enter")
		if m.problem == "" {
			t.Fatal("accepted slug")
		}
		cmd = press(m, "clear", "project-1", "enter", key, "y")
		m.Update(cmd())
		if a.calls[len(a.calls)-1] != (Command{Action: "grant", ID: "id", Value: value, Project: "project-1"}) {
			t.Fatal(a.calls)
		}
	}
}

func TestConfirmations(t *testing.T) {
	for key, action := range map[string]string{"x": "revoke", "p": "pause", "t": "push-test", "l": "lock", "b": "backup"} {
		m, a := fixture("active")
		if key != "l" && key != "b" {
			press(m, "enter")
		}
		press(m, key, "esc")
		if len(a.calls) > 0 || m.loading {
			t.Fatal("cancel failed")
		}
		cmd := press(m, key, "y")
		m.Update(cmd())
		if len(a.calls) != 1 || a.calls[0].Action != action {
			t.Fatal(a.calls)
		}
	}
}

func TestRefreshCancelsStaleApproval(t *testing.T) {
	m, a := fixture("pending")
	press(m, "enter", "a")
	cmd := m.run(Command{})
	press(m, "y")
	a.data.Devices = []Device{{ID: "other", Status: "pending", Fingerprint: "5678"}}
	if _, next := m.Update(cmd()); next != nil || len(a.calls) != 0 || m.queued.Action != "" || m.page != devices {
		t.Fatal("stale approval")
	}
}

func TestPairView(t *testing.T) {
	m, _ := fixture("active")
	m.Update(press(m, "p")())
	qr, err := qrcode.New("https://hub.example.com/#pair=01234567", qrcode.Medium)
	if err != nil {
		t.Fatal(err)
	}
	view := m.View().Content
	if !strings.Contains(view, "01234567") || !strings.Contains(view, strings.Split(qr.ToSmallString(false), "\n")[5]) {
		t.Fatal(view)
	}
	press(m, "esc")
	if m.code != "" || m.qr != "" {
		t.Fatal("code retained")
	}
}

func TestAdminPairView(t *testing.T) {
	m, a := fixture("active")
	m.Update(press(m, "m")())
	if a.calls[0].Action != "pair-admin" || !strings.Contains(m.View().Content, "01234567") || m.qr != "" {
		t.Fatal("expected a Paseo-only admin code")
	}
	a.data.InviteExpires = 0
	m.Update(m.run(Command{})())
	if m.code != "" || m.page != devices {
		t.Fatal("consumed code retained")
	}
}

func TestSafeRendering(t *testing.T) {
	m, _ := fixture("active")
	payload := "\x1b]52;c;secret\a\u009b\n\u202e"
	m.data.Devices[0].Name = payload
	m.data.Audit = []string{payload}
	m.data.URL = payload
	m.receive(result{snapshotErr: errors.New(payload)})
	for _, size := range []screen{{44, 16}, {100, 30}} {
		m.screen = size
		w := newWizard(false)
		w.screen = size
		if view := w.View().Content; !strings.Contains(view, "http://localhost:8787") {
			t.Fatal(view)
		}
		for _, p := range []page{devices, detail, audit, diagnostics, projects} {
			m.page = p
			view := m.View().Content
			if strings.Contains(view, "\x1b]52") || strings.ContainsAny(view, "\a\u009b\u202e") || lipgloss.Height(view) > size.height || lipgloss.Width(view) > size.width {
				t.Fatalf("%dx%d\n%s", lipgloss.Width(view), lipgloss.Height(view), view)
			}
		}
	}
}
