package console

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m *manager) View() tea.View {
	status := accent.Render(m.notice)
	switch {
	case m.working || m.queued.Action != "":
		status = muted.Render("Working…")
	case m.problem != "":
		status = warn.Render(m.problem)
	case m.stale:
		status = muted.Render("Connecting…")
	case m.notice == "" && m.page == devices:
		status = muted.Render("Exiting an attached console keeps the service running.")
	}
	if m.dialog.Action != "" {
		body, keys := m.dialogView()
		return m.frame(actionNames[m.dialog.Action], body, status, keys)
	}
	if m.page == pairing && !m.small() {
		return m.pairView()
	}
	d, i := m.selected()
	title, keys := "Devices", "Esc  back   q  quit"
	var body string
	switch m.page {
	case devices:
		body, keys = m.deviceList(i)
	case detail:
		title = "Device"
		body, keys = m.detailView(d)
	case projects:
		title = "Project access"
		keys = "↑↓  choose   Enter  edit   n  new   Esc  back"
		body = bold.Render(clean(d.Name)) + "\n" + muted.Render("Choose access for this device.") + "\n\n"
		slugs := projectNames(d)
		start := max(0, m.project-max(1, m.height-12)+1)
		for j := start; j < len(slugs) && j < start+m.height; j++ {
			s := slugs[j]
			body += option(j == m.project, fmt.Sprintf("%-6s  %s", clean(d.Projects[s]), clean(s))) + "\n"
		}
		body += option(m.project == len(slugs), "+ Add project")
	case diagnostics:
		title = "Diagnostics"
		x := m.data
		body = fmt.Sprintf("Version   %s\nOrigin    %s\nListen    %s\nBackups   %s\nLockdown  %s\n\n%s\n%s", clean(x.Version), clean(x.URL), clean(x.Listen), clean(x.BackupDir), yes(x.Locked), bold.Render("Queue"), m.queue())
	case audit:
		title = fmt.Sprintf("Audit   %d entries", len(m.data.Audit))
		keys = "↑↓  scroll   Esc  back"
		if len(m.data.Audit) == 0 {
			body = muted.Render("No activity yet.")
		}
		for j, line := range m.data.Audit[m.offset:] {
			if j >= m.height {
				break
			}
			body += lipgloss.Wrap(clean(line), m.cols(), "") + "\n"
		}
	}
	return m.frame(title, body, status, keys)
}

func (m *manager) queue() string {
	return fmt.Sprintf("%d queued · %d delivered · %d expiring", m.data.Pending, m.data.Delivered, m.data.Expiring)
}

func (m *manager) deviceList(i int) (string, string) {
	lock, state := "lock", accent.Render("● Live")
	if m.data.Locked {
		lock, state = "unlock", warn.Render("● Locked")
	}
	if m.stale {
		state = warn.Render("○ Offline")
	}
	keys := "↑↓ select  Enter open  p pair  m admin code  d diagnostics  a audit  b backup  l " + lock + "  q quit"
	body := state + "   " + clean(m.data.URL) + "\n" + muted.Render(m.queue()) + "\n\n"
	ds := m.data.Devices
	if len(ds) == 0 {
		return body + bold.Render("No devices yet") + "\nPress m for your first Paseo admin code.", keys
	}
	rows := max(1, m.height-8-lipgloss.Height(lipgloss.Wrap(keys, m.cols(), "")))
	start := max(0, i-rows+1)
	for n := start; n < min(len(ds), start+rows); n++ {
		d := ds[n]
		dot := "○"
		if d.Online {
			dot = "●"
		}
		label := fmt.Sprintf("%s %-8s  %-10s  %s", dot, clean(d.Status), clean(d.Kind), clean(d.Name))
		body += option(i == n, label) + "\n"
	}
	return body, keys
}

func yes(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func (m *manager) detailView(d Device) (string, string) {
	keys := "Esc back"
	if d.Status != "revoked" {
		keys = "r rename  n notes  x revoke  Esc back"
		switch d.Status {
		case "pending":
			keys = "a approve  " + keys
		case "active":
			keys = "g projects  p pause  t push test  " + keys
		case "paused":
			keys = "g projects  p resume  " + keys
		}
	}
	seen := "never"
	if d.LastSeen > 0 {
		seen = time.UnixMilli(d.LastSeen).Local().Format("02 Jan 2006 · 15:04 MST")
	}
	lines := []string{
		accent.Render(clean(d.Name)) + "  ·  " + clean(d.Status),
		clean(d.Kind) + "  ·  " + clean(d.Platform),
		"Last seen  " + seen,
		fmt.Sprintf("Online %s   Push %s   Passkey %s", yes(d.Online), yes(d.Push), yes(d.Passkey)),
		fmt.Sprintf("Projects   %d", len(d.Projects)),
		"", muted.Render("Fingerprint"), clean(d.Fingerprint),
		"", muted.Render("Private notes"), clean(d.Notes), clean(d.Description),
	}
	return lipgloss.Wrap(strings.Join(lines, "\n"), m.cols(), ""), keys
}
