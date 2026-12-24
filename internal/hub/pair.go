package hub

import (
	"crypto/ecdh"
	"database/sql"
	"encoding/base64"
	"strings"
	"time"
)

type pairing struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

func (h *Hub) rate() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.attempts) > 0 && time.Since(h.attempts[0]) > time.Minute {
		h.attempts = h.attempts[1:]
	}
	if len(h.attempts) >= 15 {
		return false
	}
	h.attempts = append(h.attempts, time.Now())
	return true
}
func (h *Hub) pair(tx *sql.Tx, r pairing) (any, error) {
	if !h.rate() {
		return nil, &problem{429, "Wait a minute before pairing again."}
	}
	if err := checkEnabled(tx); err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(r.Key)
	if err != nil {
		return nil, invalid
	}
	if _, err = ecdh.P256().NewPublicKey(key); err != nil {
		return nil, invalid
	}
	if !namePattern.MatchString(r.Name) || (r.Kind != "browser" && r.Kind != "host") || len(r.Code) != 8 {
		return nil, invalid
	}
	result, err := tx.Exec("DELETE FROM invites WHERE hash=? AND expires>?", hash(r.Code), now())
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return nil, &problem{400, "Code expired or invalid."}
	}
	id, token := hash(r.Key), fresh()+fresh()
	d := device{Peer: Peer{ID: id, Name: strings.ToLower(r.Name), Kind: r.Kind, Key: r.Key, Projects: map[string]string{}, Profile: Profile{Tags: []string{}, Endpoints: []Endpoint{}}}, Status: "pending", Created: now()}
	if _, err = tx.Exec("INSERT INTO devices VALUES(?,?,?,?)", id, d.Name, hash(token), "{}"); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, &problem{409, "Device name already used."}
		}
		return nil, err
	}
	if err = d.save(tx); err != nil {
		return nil, err
	}
	if err = audit(tx, "Approval requested: "+d.Name+" "+digest(d.Key)); err != nil {
		return nil, err
	}
	return map[string]string{"id": id, "token": token}, nil
}

func visible(d, self *device) Peer {
	p := d.Peer
	p.Projects = map[string]string{}
	p.Endpoints = []Endpoint{}
	for id, perm := range d.Projects {
		if self.Projects[id] == "" {
			continue
		}
		p.Projects[id] = perm
		if d.Kind == "browser" {
			p.Endpoints = append(p.Endpoints, Endpoint{id, "owner", "Owner", []string{"message", "ask", "reply"}})
		}
	}
	if d.Kind == "host" {
		for _, e := range d.Endpoints {
			if p.Projects[e.Project] != "" {
				p.Endpoints = append(p.Endpoints, e)
			}
		}
	}
	return p
}

func (h *Hub) state(tx *sql.Tx, self *device) (any, error) {
	devices, err := list(tx)
	if err != nil {
		return nil, err
	}
	peers := []Peer{}
	for _, d := range devices {
		if d.ID == self.ID || d.Status != "active" || d.Blocked[self.ID] || self.Blocked[d.ID] {
			continue
		}
		if p := visible(d, self); len(p.Projects) > 0 {
			peers = append(peers, p)
		}
	}
	return map[string]any{"self": visible(self, self), "peers": peers, "vapid": h.public, "passkey": self.Credential != nil}, nil
}
func publish(d *device, p Profile) error {
	if d.Kind != "host" {
		return denied
	}
	if len(p.Description) > 1024 || len(p.Platform) > 128 || len(p.Tags) > 32 || len(p.Endpoints) > 256 {
		return invalid
	}
	for _, t := range p.Tags {
		if len(t) > 80 {
			return invalid
		}
	}
	found := map[string]bool{}
	for _, e := range p.Endpoints {
		k := e.Project + ":" + e.Address
		if d.Projects[e.Project] == "" {
			return denied
		}
		if found[k] || !slug.MatchString(e.Address) || len(e.Title) > 180 || len(e.Capabilities) > 32 {
			return invalid
		}
		for _, cap := range e.Capabilities {
			if len(cap) > 80 {
				return invalid
			}
		}
		found[k] = true
	}
	d.Profile = p
	return nil
}
