package hub

import "database/sql"

func (d *device) canManageTokens() bool {
	return d.Kind == "browser" && !d.Dispatch && (d.Master || d.Credential != nil)
}

// A browser grant only applies to external agents. Check the target in the
// same transaction as the command, even if a stale UI still shows access.
func (m *management) authorizeTokens(tx *sql.Tx, d *device) error {
	if !d.TokenManager || !d.canManageTokens() {
		return denied
	}
	if err := checkEnabled(tx); err != nil {
		return err
	}
	switch m.Action {
	case "token-view", "agent-token":
		return nil
	case "approve", "pause", "resume", "rename", "revoke", "grant":
		target, err := get(tx, m.ID)
		if err != nil || !target.MCP || target.Status == "revoked" {
			return denied
		}
		if m.Action == "grant" {
			var exists bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM projects WHERE name=?)", m.Project).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return denied
			}
		}
		return nil
	default:
		return denied
	}
}

type tokenRow struct {
	ID, Name, Status    string
	LastSeen            int64
	Online              bool
	Projects, Overrides map[string]string
}

type tokenDashboard struct {
	Revision int64
	Strict   bool
	Projects []string
	Tokens   []tokenRow
}

func (h *Hub) tokenView(m *management) (tokenDashboard, error) {
	view := tokenDashboard{Tokens: []tokenRow{}}
	err := h.transaction(func(tx *sql.Tx) error {
		if _, err := m.authorize(h, tx); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT revision, strict FROM policy").Scan(&view.Revision, &view.Strict); err != nil {
			return err
		}
		names, err := projectNames(tx)
		if err != nil {
			return err
		}
		view.Projects = names
		devices, err := list(tx)
		if err != nil {
			return err
		}
		for _, d := range devices {
			if !d.MCP || d.Status == "revoked" || d.Status == "pending" && now()-d.Created > 600000 {
				continue
			}
			view.Tokens = append(view.Tokens, tokenRow{ID: d.ID, Name: d.Name, Status: d.Status, LastSeen: d.Seen, Online: d.Online, Projects: d.access(names), Overrides: d.Overrides})
		}
		return nil
	})
	return view, err
}
