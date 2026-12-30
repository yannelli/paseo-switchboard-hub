package hub

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func (h *Hub) Snapshot() (s console.Dashboard, err error) {
	err = h.transaction(func(tx *sql.Tx) error { return h.snapshot(tx, &s) })
	return
}
func (h *Hub) snapshot(tx *sql.Tx, s *console.Dashboard) error {
	s.URL = h.config.URL
	s.Listen = h.config.Listen
	s.BackupDir = h.config.BackupDir
	s.Version = Version
	if e := tx.QueryRow("SELECT locked,strict,revision,recovery,disclaimer,(SELECT coalesce(max(expires),0) FROM invites) FROM settings,policy,messaging").Scan(&s.Locked, &s.Strict, &s.Revision, &s.Recovery, &s.MessageDisclaimer, &s.InviteExpires); e != nil {
		return e
	}
	names, e := projectNames(tx)
	if e != nil {
		return e
	}
	s.Projects = names
	s.Allowlists, e = allowlists(tx)
	if e != nil {
		return e
	}
	s.Master, e = hasMaster(tx)
	if e != nil {
		return e
	}
	ds, e := list(tx)
	if e != nil {
		return e
	}
	for _, d := range ds {
		if d.Status == "pending" && now()-d.Created > 600000 {
			continue
		}
		s.Devices = append(s.Devices, console.Device{MCP: d.MCP, TokenManager: d.TokenManager, CanManageTokens: d.canManageTokens(), ID: d.ID, Name: d.Name, Kind: d.Kind, Status: d.Status, Fingerprint: digest(d.Key), Notes: d.Notes, Description: d.Description, Platform: d.Platform, Projects: d.access(names), Overrides: d.Overrides, Admin: d.Admin, Blocked: d.Blocked, Online: d.Online, Push: d.Subscription != nil, Passkey: d.Master || d.Credential != nil, LastSeen: d.Seen})
	}
	if e = tx.QueryRow("SELECT count(*) FILTER(WHERE delivered=0),count(*) FILTER(WHERE delivered=1),count(*) FILTER(WHERE delivered=0 AND expires<?) FROM events WHERE expires>?", now()+3600000, now()).Scan(&s.Pending, &s.Delivered, &s.Expiring); e != nil {
		return e
	}
	rows, e := tx.Query("SELECT line FROM audit ORDER BY seq DESC LIMIT 100")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if e = rows.Scan(&line); e != nil {
			return e
		}
		s.Audit = append(s.Audit, logLine(line))
	}
	return rows.Err()
}
func (h *Hub) Do(c console.Command) (string, error) {
	return h.command(c, nil)
}
func (h *Hub) command(c console.Command, auth *management) (string, error) {
	var out string
	err := h.transaction(func(tx *sql.Tx) error {
		actor := ""
		if auth != nil {
			d, err := auth.authorize(h, tx)
			if err != nil {
				return err
			}
			if c.Action == "pair-admin" || c.ID == d.ID && (c.Action == "revoke" || c.Action == "pause" || c.Action == "admin") {
				return denied
			}
			actor = d.Name + ": "
		}
		if _, err := tx.Exec("UPDATE policy SET revision=revision+1"); err != nil {
			return err
		}
		if c.Action == "lock" || c.Action == "pause" || c.Action == "revoke" || c.Action == "admin" && c.Value == "off" {
			if err := interruptUpdates(tx, c.ID, c.Action == "lock"); err != nil {
				return err
			}
		}
		switch c.Action {
		case "agent-token":
			var err error
			out, err = issueAgentToken(tx, c.Value, actor)
			return err
		case "backup":
			return audit(tx, actor+"Backup requested")
		case "push-test":
			if _, err := get(tx, c.ID); err != nil {
				return err
			}
			return audit(tx, actor+"Push test "+c.ID)
		case "allowlist":
			if err := setAllowlist(tx, c.Project, c.Value); err != nil {
				return err
			}
			return audit(tx, actor+"Allowlist "+c.Project+" "+c.Value)
		case "message-disclaimer":
			if c.Value != "on" && c.Value != "off" {
				return invalid
			}
			if _, err := tx.Exec("UPDATE messaging SET disclaimer=?", c.Value == "on"); err != nil {
				return err
			}
			return audit(tx, actor+"Message disclaimer "+c.Value)
		case "strict":
			if err := setStrict(tx, c.Value); err != nil {
				return err
			}
			return audit(tx, actor+"Strict mode "+c.Value)
		case "master-remove":
			if err := revokeMaster(tx); err != nil {
				return err
			}
			return audit(tx, actor+"Master passkey removed")
		case "pair", "pair-admin", "master-code":
			if err := checkEnabled(tx); err != nil {
				return err
			}
			n, err := rand.Int(rand.Reader, big.NewInt(100000000))
			if err != nil {
				return err
			}
			out = fmt.Sprintf("%08d", n.Int64())
			if _, err = tx.Exec("DELETE FROM invites"); err != nil {
				return err
			}
			code, label := out, "Pair code issued"
			if c.Action == "master-code" {
				if h.auth == nil {
					return invalid
				}
				registered, e := hasMaster(tx)
				if e != nil {
					return e
				}
				if registered {
					return invalid
				}
				if e = clearMasterSessions(tx); e != nil {
					return e
				}
				code, label = "master:"+out, "Master passkey code issued"
			}
			if c.Action == "pair-admin" {
				code, label = "admin:"+out, "Admin code issued"
			}
			if _, err = tx.Exec("INSERT INTO invites VALUES(?,?)", hash(code), now()+300000); err != nil {
				return err
			}
			return audit(tx, actor+label)
		case "lock", "unlock":
			h.dispatch = nil
			if err := clearMasterSessions(tx); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE settings SET locked=?", c.Action == "lock"); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM invites"); err != nil {
				return err
			}
			if c.Action == "lock" {
				if err := expireMasterBrowsers(tx, false); err != nil {
					return err
				}
			} else {
				if _, err := tx.Exec("UPDATE policy SET recovery=0"); err != nil {
					return err
				}
			}
			return audit(tx, actor+c.Action)
		}
		d, err := get(tx, c.ID)
		if err != nil {
			return err
		}
		if d.Status == "revoked" {
			return errors.New("device revoked")
		}
		detail := actor + c.Action + " " + d.Name
		switch c.Action {
		case "token-manager":
			if c.Value != "on" && c.Value != "off" || c.Value == "on" && (!d.canManageTokens() || d.Status != "active") {
				return invalid
			}
			d.TokenManager = c.Value == "on"
			detail += " " + c.Value
		case "admin":
			if d.MCP || d.Kind != "host" || d.Status != "active" || c.Value != "on" && c.Value != "off" {
				return invalid
			}
			d.Admin = c.Value == "on"
			detail += " " + c.Value
		case "approve":
			if d.Status != "pending" || now()-d.Created > 600000 {
				return errors.New("no current pairing request")
			}
			d.Status = "active"
		case "pause":
			if d.Status != "active" {
				return invalid
			}
			d.Status = "paused"
		case "resume":
			if d.Status != "paused" {
				return invalid
			}
			d.Status = "active"
		case "revoke":
			if err = d.revoke(tx); err != nil {
				return err
			}
		case "rename":
			if !namePattern.MatchString(c.Value) {
				return invalid
			}
			if err := availableName(tx, c.Value, d.ID); err != nil {
				return err
			}
			d.Name = strings.ToLower(c.Value)
			detail += " to " + d.Name
		case "block", "unblock":
			other, err := get(tx, c.Value)
			if err != nil || other.ID == d.ID || other.Status == "revoked" {
				return errors.New("choose another paired device ID")
			}
			if d.Blocked == nil {
				d.Blocked = map[string]bool{}
			}
			if c.Action == "block" {
				d.Blocked[other.ID] = true
				if _, err = tx.Exec("DELETE FROM events WHERE (sender=? AND recipient=?) OR (sender=? AND recipient=?)", d.ID, other.ID, other.ID, d.ID); err != nil {
					return err
				}
			} else {
				delete(d.Blocked, other.ID)
			}
			detail += " ↔ " + other.Name
		case "notes":
			if len(c.Value) > 4000 {
				return invalid
			}
			d.Notes = c.Value
		case "grant":
			if err = setGrant(tx, d, c.Project, c.Value); err != nil {
				return err
			}
			detail += " " + c.Project + " " + c.Value
		default:
			return errors.New("unknown command")
		}
		if c.Action == "pause" || c.Action == "revoke" || c.Action == "block" {
			for host, route := range h.dispatch {
				if host == d.ID || route.phone == d.ID {
					delete(h.dispatch, host)
				}
			}
		}
		if c.Action == "pause" || c.Action == "revoke" {
			d.UnlockHash = ""
			if _, err = tx.Exec("DELETE FROM events WHERE (sender=? OR recipient=?) AND (delivered=0 OR ?='revoke')", d.ID, d.ID, c.Action); err != nil {
				return err
			}
		}
		if err = d.save(tx); err != nil {
			return err
		}
		return audit(tx, detail)
	})
	if err != nil {
		return "", err
	}
	if c.Action == "backup" {
		return h.backup()
	}
	if c.Action == "push-test" {
		return "Test notification sent.", h.notify(c.ID, "", false)
	}
	h.signal("")
	return out, nil
}
func (h *Hub) backup() (string, error) {
	dir := h.config.BackupDir
	if dir == "" {
		return "", errors.New("missing backup folder")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(dir, "switchboard-"+time.Now().UTC().Format("20060102-150405")+"-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "hub.db")
	if _, err = h.db.Exec("VACUUM INTO ?", path); err != nil {
		return "", err
	}
	if err = os.Chmod(path, 0600); err != nil {
		return "", err
	}
	if err = SaveConfig(dir, h.config); err != nil {
		return "", err
	}
	return dir, nil
}

func (h *Hub) clean() error {
	return h.transaction(func(tx *sql.Tx) error {
		h.expireDispatch()
		for _, q := range []string{
			"DELETE FROM invites WHERE expires<=?",
			"DELETE FROM events WHERE expires<=?",
			"DELETE FROM devices WHERE json_extract(data,'$.Status')='pending' AND json_extract(data,'$.Created')<?-600000",
		} {
			if _, err := tx.Exec(q, now()); err != nil {
				return err
			}
		}
		return nil
	})
}
