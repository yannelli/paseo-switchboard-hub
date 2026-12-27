package hub

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
)

type packet struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	To      string `json:"to"`
	Project string `json:"project"`
	Source  string `json:"source"`
	Target  string `json:"target"`
	Thread  string `json:"thread"`
	Kind    string `json:"kind"`
	Expires int64  `json:"expires"`
	IV      string `json:"iv"`
	Cipher  string `json:"cipher"`
}
type event struct {
	packet
	Seq       int64 `json:"seq"`
	Created   int64 `json:"created"`
	Delivered bool  `json:"delivered"`
}

func (d *device) allows(project, alias string) bool {
	if d.Status != "active" || d.grant(project) == "" {
		return false
	}
	if d.MCP {
		return alias == "agent"
	}
	if alias == "owner" {
		return true
	}
	return slices.ContainsFunc(d.Endpoints, func(e Endpoint) bool { return e.Project == project && e.Address == alias })
}
func (d *device) writable(project, alias string) bool {
	return d.grant(project) == "full" && !slices.ContainsFunc(d.Endpoints, func(e Endpoint) bool {
		return e.Project == project && e.Address == alias && e.ReadOnly
	})
}

func (p packet) allowed(src, dst *device) bool {
	if src.Blocked[dst.ID] || dst.Blocked[src.ID] {
		return false
	}
	if src.ID != p.From || dst.ID != p.To || p.From == p.To || !src.writable(p.Project, p.Source) || !src.allows(p.Project, p.Source) || !dst.allows(p.Project, p.Target) {
		return false
	}
	switch p.Kind {
	case "observe":
		return src.Kind == "host" && dst.Kind == "browser" && p.Source != "owner" && p.Target == "owner"
	case "remote", "remote-result":
		return !src.MCP && !dst.MCP && src.Kind == "host" && dst.Kind == "host" && dst.writable(p.Project, p.Target) &&
			(p.Kind == "remote" && p.Target != "owner" && p.ID == p.Thread || p.Kind == "remote-result" && p.Source != "owner" && p.ID != p.Thread)
	case "dispatch", "decision":
		return src.Kind == "host" && dst.Kind == "browser" && p.Source == "owner" && p.Target == "owner"
	case "action":
		return src.Kind == "browser" && dst.Kind == "host" && dst.writable(p.Project, p.Target) && p.Source == "owner" && p.Target == "owner"
	case "read", "handled":
		return src.Kind == "browser" && dst.Kind == "browser"
	case "message", "delegate", "ask", "reply", "result", "error":
		return true
	}
	return false
}

func (h *Hub) send(tx *sql.Tx, d *device, p packet) (event, error) {
	e := event{packet: p, Created: now()}
	if !opaque.MatchString(p.ID) || !opaque.MatchString(p.Thread) || p.Expires <= e.Created || p.Expires > e.Created+604860000 {
		return e, invalid
	}
	iv, err := base64.StdEncoding.DecodeString(p.IV)
	if err != nil || len(iv) != 12 {
		return e, invalid
	}
	cipher, err := base64.StdEncoding.DecodeString(p.Cipher)
	if err != nil || len(cipher) < 16 || len(cipher) > 24592 {
		return e, invalid
	}
	dst, err := get(tx, p.To)
	if err != nil {
		return e, err
	}
	if !p.allowed(d, dst) {
		return e, denied
	}
	var stored string
	err = tx.QueryRow("SELECT seq,created,delivered,packet FROM events WHERE id=?", p.ID).Scan(&e.Seq, &e.Created, &e.Delivered, &stored)
	if err == nil {
		var existing packet
		if err = json.Unmarshal([]byte(stored), &existing); err != nil {
			return e, err
		}
		if existing != p {
			return e, &problem{409, "Message ID already used."}
		}
		return e, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return e, err
	}
	var count int
	if err = tx.QueryRow("SELECT count(*) FROM events WHERE sender=? AND expires>?", d.ID, e.Created).Scan(&count); err != nil {
		return e, err
	}
	if count >= 20000 {
		return e, &problem{429, "Delivery limit reached."}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return e, err
	}
	res, err := tx.Exec("INSERT INTO events(id,sender,recipient,project,expires,created,packet) VALUES(?,?,?,?,?,?,?)", p.ID, p.From, p.To, p.Project, p.Expires, e.Created, string(raw))
	if err != nil {
		return e, err
	}
	e.Seq, err = res.LastInsertId()
	if err == nil {
		err = queueNotice(tx, dst, e)
	}
	return e, err
}
func inbox(tx *sql.Tx, d *device, after int64) ([]event, error) {
	rows, err := tx.Query("SELECT seq,created,delivered,packet FROM events WHERE (recipient=? OR sender=?) AND seq>? AND expires>? ORDER BY seq", d.ID, d.ID, after, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []event{}
	peers := map[string]*device{d.ID: d}
	for len(events) < 100 && rows.Next() {
		var e event
		var raw string
		if err = rows.Scan(&e.Seq, &e.Created, &e.Delivered, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &e.packet); err != nil {
			return nil, err
		}
		other := e.To
		if e.To == d.ID {
			other = e.From
		}
		if peers[other] == nil {
			peers[other], err = get(tx, other)
			if err != nil {
				return nil, err
			}
		}
		if e.allowed(peers[e.From], peers[e.To]) {
			events = append(events, e)
		}
	}
	return events, rows.Err()
}
func ack(tx *sql.Tx, d *device, ids []string) ([]string, error) {
	if len(ids) > 100 {
		return nil, invalid
	}
	var changed []string
	for _, id := range ids {
		var raw string
		err := tx.QueryRow("SELECT packet FROM events WHERE id=? AND recipient=? AND delivered=0 AND expires>?", id, d.ID, now()).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var p packet
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return nil, err
		}
		src, err := get(tx, p.From)
		if err != nil {
			return nil, err
		}
		if !p.allowed(src, d) {
			continue
		}
		if _, err = tx.Exec("UPDATE events SET delivered=1 WHERE id=?", id); err != nil {
			return nil, err
		}
		changed = append(changed, src.ID)
	}
	return changed, nil
}
