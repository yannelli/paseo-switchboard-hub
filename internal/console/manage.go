package console

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

type page int

const (
	devices page = iota
	detail
	projects
	diagnostics
	audit
	pairing
)

type manager struct {
	screen
	admin           Admin
	data            Dashboard
	page            page
	id              string
	project         int
	offset          int
	dialog          Command
	field           field
	code, qr        string
	adminCode       bool
	expires         time.Time
	notice, problem string
	stale           bool
	loading         bool
	queued          Command
	working         bool
}

type refresh struct{}
type result struct {
	data        Dashboard
	snapshotErr error
	command     Command
	message     string
	err         error
}

func Manage(admin Admin) error {
	_, err := tea.NewProgram(newManager(admin)).Run()
	return err
}

func newManager(admin Admin) *manager {
	return &manager{screen: screen{80, 24}, admin: admin, stale: true}
}

func poll() tea.Cmd { return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return refresh{} }) }

func (m *manager) Init() tea.Cmd { return tea.Batch(m.run(Command{}), poll()) }

// Keep Admin calls serial without blocking input during a refresh or backup.
func (m *manager) run(c Command) tea.Cmd {
	if m.loading {
		m.queued = c
		return nil
	}
	m.loading = true
	m.working = c.Action != ""
	a := m.admin
	return func() tea.Msg {
		r := result{command: c}
		if c.Action != "" {
			r.message, r.err = a.Do(c)
		}
		r.data, r.snapshotErr = a.Snapshot()
		return r
	}
}

func (m *manager) selected() (Device, int) {
	for i, d := range m.data.Devices {
		if d.ID == m.id {
			return d, i
		}
	}
	return Device{}, -1
}

func (m *manager) receive(r result) tea.Cmd {
	m.loading, m.working = false, false
	queued := m.queued
	m.queued = Command{}
	if m.stale {
		m.problem = ""
	}
	m.stale = r.snapshotErr != nil
	if m.stale {
		m.problem = "Refresh failed: " + clean(r.snapshotErr.Error())
		queued = Command{}
		m.dialog = Command{}
	} else {
		before, _ := m.selected()
		lockChanged := m.data.Locked != r.data.Locked
		m.data = r.data
		d, i := m.selected()
		if i < 0 {
			m.id = ""
			if len(m.data.Devices) > 0 {
				m.id = m.data.Devices[0].ID
			}
			if m.page == detail || m.page == projects {
				m.page = devices
			}
		}
		if lockChanged || before.ID != d.ID || before.Fingerprint != d.Fingerprint || before.Status != d.Status {
			if m.dialog.Action != "" || queued.Action != "" {
				m.problem = "State changed. Review before retrying."
				m.dialog, queued = Command{}, Command{}
			}
		}
		m.project = min(m.project, len(d.Projects))
		if m.page == audit {
			m.offset = min(m.offset, max(0, len(m.data.Audit)-1))
		}
		if m.page == pairing && (m.data.Locked || m.data.InviteExpires == 0 || m.data.InviteExpires != m.expires.UnixMilli()) {
			m.closePairing()
		}
	}
	if r.err != nil {
		m.problem = clean(r.err.Error())
	} else if r.command.Action == "pair" || r.command.Action == "pair-admin" {
		if !m.stale && !m.data.Locked && m.data.InviteExpires > time.Now().UnixMilli() {
			m.showPairing(r.message, r.command.Action == "pair-admin")
		}
	} else if r.command.Action != "" {
		m.notice = clean(r.message)
		if m.notice == "" {
			m.notice = "✓ " + actionNames[r.command.Action] + " complete"
		}
	}
	if queued.Action != "" {
		return m.run(queued)
	}
	return nil
}

func (m *manager) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.screen = screen{k.Width, k.Height}
	case refresh:
		if m.page == pairing && time.Now().After(m.expires) {
			m.closePairing()
			m.problem = "Pairing code expired."
		}
		if !m.loading {
			return m, tea.Batch(m.run(Command{}), poll())
		}
		return m, poll()
	case result:
		return m, m.receive(k)
	case tea.KeyPressMsg:
		if k.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.small() || m.working || m.queued.Action != "" {
			return m, nil
		}
		m.notice = ""
		if !m.stale {
			m.problem = ""
		}
		if m.dialog.Action != "" {
			return m, m.dialogKey(k)
		}
		return m, m.navigate(k.String())
	case tea.PasteMsg:
		if m.editing() {
			m.field.edit(k)
		}
	}
	return m, nil
}

func delta(key string) int {
	switch key {
	case "down", "j", "tab":
		return 1
	case "up", "k", "shift+tab":
		return -1
	}
	return 0
}

func (m *manager) navigate(key string) tea.Cmd {
	if key == "q" {
		return tea.Quit
	}
	if key == "esc" || key == "left" {
		switch m.page {
		case pairing:
			m.closePairing()
		case projects:
			m.page = detail
		default:
			m.page = devices
		}
		return nil
	}
	d, i := m.selected()
	switch m.page {
	case devices:
		if i >= 0 {
			i = max(0, min(i+delta(key), len(m.data.Devices)-1))
			m.id = m.data.Devices[i].ID
		}
		switch key {
		case "enter", "right":
			if i >= 0 {
				m.page = detail
			}
		case "a":
			m.page, m.offset = audit, 0
		case "d":
			m.page = diagnostics
		case "p", "m":
			if m.data.Locked {
				m.problem = "Unlock before pairing."
			} else if !m.stale {
				if key == "m" {
					return m.run(Command{Action: "pair-admin"})
				}
				return m.run(Command{Action: "pair"})
			}
		case "b":
			m.ask(Command{Action: "backup"})
		case "l":
			action := "lock"
			if m.data.Locked {
				action = "unlock"
			}
			m.ask(Command{Action: action})
		}
	case detail:
		m.deviceKey(key, d)
	case projects:
		slugs := projectNames(d)
		m.project = max(0, min(m.project+delta(key), len(slugs)))
		if key == "n" || key == "enter" && m.project == len(slugs) {
			m.ask(Command{Action: "grant", ID: d.ID})
		} else if key == "enter" {
			m.ask(Command{Action: "grant", ID: d.ID, Project: slugs[m.project]})
		}
	case audit:
		m.offset = max(0, min(m.offset+delta(key), len(m.data.Audit)-1))
	}
	return nil
}
