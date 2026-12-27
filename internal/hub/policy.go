package hub

import (
	"database/sql"
	"errors"
	"slices"
)

// The policy row doubles as the migration marker. Opening a second console or
// updating again must never reset an administrator's subsequent choice.
func (h *Hub) initPolicy() error {
	return h.transaction(func(tx *sql.Tx) error {
		r, err := tx.Exec("INSERT OR IGNORE INTO policy VALUES(1,?,1,0)", h.config.Strict)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		if _, err = tx.Exec("INSERT INTO projects VALUES('general')"); err != nil {
			return err
		}
		devices, err := list(tx)
		if err != nil || len(devices) == 0 {
			return err
		}
		var admin *device
		for _, d := range devices {
			if d.Status == "revoked" {
				continue
			}
			if d.Kind == "host" && d.Status == "active" && (admin == nil || d.Created < admin.Created) {
				admin = d
			}
			if !h.config.Strict && d.Status == "pending" && now()-d.Created <= 600000 {
				d.Status = "active"
				if err = d.save(tx); err != nil {
					return err
				}
			}
			for name := range d.Projects {
				if err = remember(tx, name); err != nil {
					return err
				}
			}
		}
		if admin != nil {
			admin.Admin = true
			if err = admin.save(tx); err != nil {
				return err
			}
			if err = audit(tx, "Admin host: "+admin.Name); err != nil {
				return err
			}
		}
		if !h.config.Strict {
			return audit(tx, "Upgraded to Allow all")
		}
		return nil
	})
}

func remember(tx *sql.Tx, name string) error {
	if !slug.MatchString(name) {
		return invalid
	}
	_, err := tx.Exec("INSERT OR IGNORE INTO projects VALUES(?)", name)
	return err
}

func projectNames(tx *sql.Tx) ([]string, error) {
	rows, err := tx.Query("SELECT name FROM projects")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// Keep strict grants separate from exceptions made in Allow all.
func (d *device) grant(name string) string {
	if d.Dispatch || !slug.MatchString(name) {
		return ""
	}
	if !d.allowAll {
		return d.Projects[name]
	}
	switch d.Overrides[name] {
	case "off":
		return ""
	case "read", "full":
		return d.Overrides[name]
	default:
		if d.allowlists[name] {
			return ""
		}
		return "full"
	}
}

func (d *device) access(names []string) map[string]string {
	if d.Dispatch {
		return map[string]string{}
	}
	if !d.allowAll || d.Status == "revoked" || d.Status == "pending" {
		return d.Projects
	}
	grants := make(map[string]string, len(names))
	for _, name := range names {
		if mode := d.grant(name); mode != "" {
			grants[name] = mode
		}
	}
	return grants
}

func setStrict(tx *sql.Tx, value string) error {
	if value != "on" && value != "off" {
		return invalid
	}
	// The other mode may have different aliases, titles and restrictions. Wait for a fresh profile.
	if _, err := tx.Exec(`UPDATE devices SET data=json_remove(json_set(data,'$.endpoints',json('[]')),'$.workspaces','$.chats')
		WHERE (SELECT strict FROM policy)<>?`, value == "on"); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE policy SET strict=?", value == "on"); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM invites"); err != nil {
		return err
	}
	if value == "on" {
		return nil
	}
	devices, err := list(tx)
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.Status == "pending" && now()-d.Created <= 600000 {
			d.Status = "active"
			if err = d.save(tx); err != nil {
				return err
			}
			if err = audit(tx, "Paired: "+d.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *device) withdraw(project string) {
	d.Chats = slices.DeleteFunc(d.Chats, func(c Chat) bool { return c.Project == project })
	d.Workspaces = slices.DeleteFunc(d.Workspaces, func(w Workspace) bool { return w.Project == project })
	d.Endpoints = slices.DeleteFunc(d.Endpoints, func(e Endpoint) bool { return e.Project == project })
}

func setGrant(tx *sql.Tx, d *device, project, value string) error {
	if d.Status != "active" && d.Status != "paused" {
		return errors.New("approve the device first")
	}
	if err := remember(tx, project); err != nil {
		return err
	}
	if value != "read" && value != "off" && value != "full" && value != "inherit" {
		return errors.New("choose full, read or off")
	}
	if d.allowAll {
		if d.Overrides == nil {
			d.Overrides = map[string]string{}
		}
		if value == "inherit" {
			delete(d.Overrides, project)
		} else {
			d.Overrides[project] = value
		}
	} else if value == "off" || value == "inherit" {
		delete(d.Projects, project)
	} else {
		d.Projects[project] = value
	}
	if value == "inherit" {
		value = d.grant(project)
		if value == "" {
			value = "off"
		}
	}
	if value == "full" {
		return nil
	}
	if value == "off" {
		d.withdraw(project)
	}
	_, err := tx.Exec("DELETE FROM events WHERE project=? AND (sender=? OR (recipient=? AND ?='off'))", project, d.ID, d.ID, value)
	return err
}
