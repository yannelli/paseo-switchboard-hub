package console

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var actionNames = map[string]string{
	"approve": "Approve device", "pause": "Pause device", "resume": "Resume device", "revoke": "Revoke device",
	"rename": "Rename device", "notes": "Private notes", "grant": "Project access", "push-test": "Send test push",
	"backup": "Create backup", "lock": "Emergency lockdown", "unlock": "End lockdown", "pair": "Pair device",
}

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
var deviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,39}$`)

func projectNames(d Device) []string { return slices.Sorted(maps.Keys(d.Projects)) }

func (m *manager) ask(c Command) {
	if m.stale {
		return
	}
	m.dialog = c
	d, _ := m.selected()
	switch c.Action {
	case "rename":
		m.field = input(d.Name)
	case "notes":
		m.field = input(d.Notes)
	default:
		m.field = field{}
	}
}

func (m *manager) deviceKey(key string, d Device) {
	if d.Status == "revoked" || m.stale {
		return
	}
	action := ""
	switch key {
	case "a":
		if d.Status == "pending" {
			if strings.TrimSpace(clean(d.Fingerprint)) == "" {
				m.problem = "No fingerprint available."
				return
			}
			action = "approve"
		}
	case "p":
		if d.Status == "active" {
			action = "pause"
		} else if d.Status == "paused" {
			action = "resume"
		}
	case "g":
		if d.Status == "active" || d.Status == "paused" {
			m.page, m.project = projects, 0
		}
	case "t":
		if d.Status == "active" {
			action = "push-test"
		}
	case "x":
		action = "revoke"
	case "r":
		action = "rename"
	case "n":
		action = "notes"
	}
	if action != "" {
		m.ask(Command{Action: action, ID: d.ID})
	}
}

func (m *manager) editing() bool {
	c := m.dialog
	return c.Action == "rename" || c.Action == "notes" || c.Action == "grant" && c.Project == ""
}

func (m *manager) dialogKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if key == "esc" {
		m.dialog = Command{}
		return nil
	}
	c := m.dialog
	if m.editing() {
		if key != "enter" {
			m.field.edit(k)
			return nil
		}
		v := strings.TrimSpace(string(m.field.text))
		switch c.Action {
		case "grant":
			if !slug.MatchString(v) {
				m.problem = "Use 1–63 lowercase letters, digits, _ or -."
				return nil
			}
			m.dialog.Project = v
			return nil
		case "rename":
			if !deviceName.MatchString(v) {
				m.problem = "Use 1–40 letters, digits or hyphens."
				return nil
			}
		}
		c.Value = v
	} else if c.Action == "grant" && c.Value == "" {
		switch key {
		case "r":
			m.dialog.Value = "read"
		case "f":
			m.dialog.Value = "full"
		case "o":
			m.dialog.Value = "off"
		}
		return nil
	} else if key != "y" || !m.canConfirm() {
		if key == "n" {
			m.dialog = Command{}
		}
		return nil
	}
	m.dialog = Command{}
	return m.run(c)
}

func (m *manager) confirmBody() string {
	d, _ := m.selected()
	c := m.dialog
	text := ""
	if c.ID != "" {
		text = bold.Render(clean(d.Name)) + "\n" + muted.Render("ID  "+clean(d.ID)) + "\n\n"
	}
	switch c.Action {
	case "approve":
		text += "Compare with the device fingerprint:\n" + accent.Render(clean(d.Fingerprint)) + "\n\nNo projects are granted here."
	case "grant":
		text += "Project  " + accent.Render(clean(c.Project)) + "\nAccess   " + bold.Render(c.Value)
		if c.Value != "full" {
			text += "\nQueued events may be deleted."
		}
	case "lock":
		text = warn.Render("Lock down the hub for all devices?")
	case "unlock":
		text = "End lockdown for the entire hub?"
	case "revoke":
		text += warn.Render("Revoke this device permanently?")
	case "pause":
		text += "Suspend access and delete queued events?"
	case "resume":
		text += "Restore access for this device?"
	case "push-test":
		text += "Send a test notification to this device?"
	case "backup":
		text = "Create a backup now?\n" + clean(m.data.BackupDir)
	}
	return lipgloss.Wrap(text, m.cols(), "")
}

// Never allow approval with a cropped fingerprint or hidden target.
func (m *manager) canConfirm() bool {
	return lipgloss.Height(m.confirmBody()) <= m.height-6
}

func (m *manager) dialogView() (string, string) {
	c := m.dialog
	if m.editing() {
		label := map[string]string{"grant": "Project slug", "notes": "Private notes · blank clears", "rename": "Device name"}[c.Action]
		return bold.Render(label) + "\n\n" + m.field.render(m.cols()), "Enter  continue   Ctrl+U  clear   Esc  cancel"
	}
	if c.Action == "grant" && c.Value == "" {
		d, _ := m.selected()
		mode := d.Projects[c.Project]
		if mode == "" {
			mode = "off"
		}
		return accent.Render(clean(c.Project)) + "\nCurrent  " + clean(mode) + "\n\n[r] Read only\n[f] Full access\n[o] Off", "Choose access   Esc  cancel"
	}
	if !m.canConfirm() {
		return "Enlarge the terminal to review.", "Esc  cancel"
	}
	keys := "y  confirm   n / Esc  cancel"
	if c.Action == "approve" {
		keys = "y  fingerprints match   Esc  cancel"
	}
	return m.confirmBody(), keys
}
