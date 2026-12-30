package hub

import (
	"database/sql"
	"encoding/base64"
	"net/http"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

type management struct {
	console.Command
	Revision int64
	Nodes    []string
	token    string
	session  string
}

// Lockdown stops traffic, not admin access. A restored copy, however, may
// contain obsolete admin credentials and needs one local unlock first.
func (m *management) authorize(h *Hub, tx *sql.Tx) (*device, error) {
	d, err := h.identity(tx, m.token, m.session, false)
	if err != nil {
		return nil, err
	}
	if !d.Admin || d.Kind != "host" {
		if err := m.authorizeTokens(tx, d); err != nil {
			return nil, err
		}
	}
	var revision int64
	var recovery bool
	if err = tx.QueryRow("SELECT revision,recovery FROM policy").Scan(&revision, &recovery); err != nil {
		return nil, err
	}
	if recovery {
		return nil, lockdown
	}
	if m.Action != "view" && m.Action != "token-view" && m.Revision != revision {
		return nil, &problem{409, "Hub settings changed."}
	}
	return d, nil
}

func (h *Hub) manage(r *http.Request) (any, error) {
	var m management
	if err := decode(r, &m); err != nil {
		return nil, err
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil, unauthorized
	}
	m.token = token
	m.session = r.Header.Get("X-Unlock")
	if m.Action == "update-check" || m.Action == "update-install" || m.Action == "update-stop" {
		return h.scheduleUpdate(&m)
	}
	if m.Nodes != nil {
		return nil, invalid
	}
	switch m.Action {
	case "token-view":
		return h.tokenView(&m)
	case "view":
		s := struct {
			console.Dashboard
			Updates     map[string]updateView
			AgentTokens bool
		}{AgentTokens: true, Dashboard: console.Dashboard{Devices: []console.Device{}, Audit: []string{}}}
		err := h.transaction(func(tx *sql.Tx) error {
			if _, err := m.authorize(h, tx); err != nil {
				return err
			}
			if err := h.snapshot(tx, &s.Dashboard); err != nil {
				return err
			}
			var err error
			s.Updates, err = updateViews(tx)
			return err
		})
		return s, err
	case "agent-token", "token-manager", "approve", "admin", "pair", "master-code", "master-remove", "strict", "message-disclaimer", "lock", "unlock", "pause", "resume", "revoke", "rename", "notes", "allowlist", "grant", "block", "unblock", "backup", "push-test":
		out, err := h.command(m.Command, &m)
		if err != nil {
			return nil, err
		}
		if m.Action == "agent-token" {
			return map[string]string{"message": "", "token": out}, nil
		}
		result := map[string]string{"message": out}
		if m.Action == "pair" {
			png, err := qrcode.Encode(h.config.URL+"/#pair="+out, qrcode.Medium, 256)
			if err != nil {
				return nil, err
			}
			result["qr"] = base64.StdEncoding.EncodeToString(png)
		}
		return result, nil
	default:
		return nil, invalid
	}
}
