package hub

import "database/sql"

func allowlists(tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.Query("SELECT project FROM allowlists")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]bool{}
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return nil, err
		}
		names[name] = true
	}
	return names, rows.Err()
}

// Explicit Allow all overrides are the list members. Strict grants stay separate.
func setAllowlist(tx *sql.Tx, project, value string) error {
	var strict bool
	if err := tx.QueryRow("SELECT strict FROM policy").Scan(&strict); err != nil {
		return err
	}
	if strict || !slug.MatchString(project) || value != "on" && value != "off" {
		return invalid
	}
	if value == "off" {
		_, err := tx.Exec("DELETE FROM allowlists WHERE project=?", project)
		return err
	}
	if err := remember(tx, project); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT OR IGNORE INTO allowlists VALUES(?)", project); err != nil {
		return err
	}
	devices, err := list(tx)
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.grant(project) != "" {
			continue
		}
		count := len(d.Endpoints) + len(d.Workspaces) + len(d.Chats)
		d.withdraw(project)
		if len(d.Endpoints)+len(d.Workspaces)+len(d.Chats) != count {
			if err = d.save(tx); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("DELETE FROM events WHERE project=? AND (sender=? OR recipient=?)", project, d.ID, d.ID); err != nil {
			return err
		}
	}
	return nil
}
