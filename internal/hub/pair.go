package hub

import (
	"crypto/ecdh"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

type pairing struct {
	dispatch bool
	Code     string `json:"code"`
	Proof    string `json:"proof"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Key      string `json:"key"`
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
	if r.dispatch && r.Proof == "" {
		return nil, denied
	}
	if r.Proof == "" && !h.rate() {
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
	if !namePattern.MatchString(r.Name) || (r.Kind != "browser" && r.Kind != "host") {
		return nil, invalid
	}
	var code string
	admin := hash("admin:" + r.Code)
	if r.Proof != "" {
		if r.Code != "" || r.Kind != "browser" {
			return nil, denied
		}
		if err = consumeMaster(tx, r.Proof); err != nil {
			return nil, err
		}
	} else {
		if len(r.Code) != 8 {
			return nil, invalid
		}
		err = tx.QueryRow("DELETE FROM invites WHERE hash IN (?,?) AND expires>? RETURNING hash", hash(r.Code), admin, now()).Scan(&code)
		if errors.Is(err, sql.ErrNoRows) || code == admin && r.Kind != "host" {
			return nil, &problem{400, "Code expired or invalid."}
		}
		if err != nil {
			return nil, err
		}
	}
	var strict bool
	if err = tx.QueryRow("UPDATE policy SET revision=revision+1 RETURNING strict").Scan(&strict); err != nil {
		return nil, err
	}
	id, token := hash(r.Key), fresh()+fresh()
	d := device{Peer: Peer{ID: id, Name: strings.ToLower(r.Name), Kind: r.Kind, Key: r.Key, Projects: map[string]string{}, Profile: Profile{Tags: []string{}, Endpoints: []Endpoint{}}}, Status: "active", Admin: code == admin, Created: now()}
	result := map[string]string{"id": id, "token": token}
	label := "Paired: "
	if r.Proof != "" {
		label = "Master sign-in: "
		d.Master = true
		d.Dispatch = r.dispatch
		result["session"] = d.newSession()
	}
	if strict && !d.Admin {
		d.Status = "pending"
		label = "Approval requested: "
	} else if d.Admin {
		label = "Admin paired: "
	}
	if _, err = tx.Exec("INSERT INTO devices VALUES(?,?,?,?)", id, d.Name, hash(token), "{}"); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, &problem{409, "Device name already used."}
		}
		return nil, err
	}
	if err = d.save(tx); err != nil {
		return nil, err
	}
	if err = audit(tx, label+d.Name+" "+digest(d.Key)); err != nil {
		return nil, err
	}
	return result, nil
}

func visible(d, self *device) Peer {
	p := d.Peer
	p.External = d.MCP
	p.Projects = map[string]string{}
	p.Endpoints = []Endpoint{}
	p.Workspaces = nil
	p.Chats = nil
	if d.allowAll && self.allowAll {
		for _, c := range d.Chats {
			if d.Projects[c.Project] != "" && self.Projects[c.Project] != "" {
				p.Chats = append(p.Chats, c)
			}
		}
		for _, w := range d.Workspaces {
			if d.Projects[w.Project] != "" && self.Projects[w.Project] != "" {
				p.Workspaces = append(p.Workspaces, w)
			}
		}
	}
	for id, perm := range d.Projects {
		if self.Projects[id] == "" {
			continue
		}
		p.Projects[id] = perm
		if d.MCP {
			p.Endpoints = append(p.Endpoints, Endpoint{Project: id, Address: "agent", Title: d.Name, Capabilities: []string{"message", "ask", "delegate", "reply"}})
		}
		if d.Kind == "browser" {
			p.Endpoints = append(p.Endpoints, Endpoint{Project: id, Address: "owner", Title: "Owner", Capabilities: []string{"message", "ask", "reply"}})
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

func (h *Hub) state(tx *sql.Tx, self *device, candidates []string) (any, error) {
	devices, err := list(tx)
	if err != nil {
		return nil, err
	}
	names, err := projectNames(tx)
	if err != nil {
		return nil, err
	}
	current := *self
	current.Projects = current.access(names)
	peers := []Peer{}
	for _, d := range devices {
		if d.ID == self.ID || d.Status != "active" || d.Blocked[self.ID] || self.Blocked[d.ID] {
			continue
		}
		d.Projects = d.access(names)
		if p := visible(d, &current); len(p.Projects) > 0 {
			peers = append(peers, p)
		}
	}
	var excluded []string
	if self.allowAll && self.Kind == "host" {
		// Only echo names this host supplied. Do not enumerate hidden projects.
		for _, e := range self.Endpoints {
			candidates = append(candidates, e.Project)
		}
		seen := map[string]bool{}
		for _, name := range candidates {
			if !seen[name] && self.grant(name) == "" {
				seen[name] = true
				excluded = append(excluded, name)
			}
		}
	}
	var masterAvailable bool
	if self.Kind == "browser" {
		masterAvailable, err = hasMaster(tx)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"messageDisclaimer": self.disclaimer, "tokenManager": self.TokenManager && self.canManageTokens(), "updates": self.Kind == "host", "chatDirectory": true, "directory": true, "endpointStatus": true, "endpointReadOnly": true, "masterAvailable": masterAvailable, "excluded": excluded, "self": visible(&current, &current), "allowAll": self.allowAll, "admin": self.Admin && self.Kind == "host", "peers": peers, "vapid": h.public, "passkey": self.Master || self.Credential != nil}, nil
}
func publish(d *device, p Profile) error {
	if d.Kind != "host" {
		return denied
	}
	if len(p.Description) > 1024 || len(p.Platform) > 128 || len(p.Tags) > 32 || len(p.Endpoints) > 4096 {
		return invalid
	}
	for _, t := range p.Tags {
		if len(t) > 80 {
			return invalid
		}
	}
	if len(p.Chats) > 20000 {
		return invalid
	}
	for _, c := range p.Chats {
		if !d.allowAll || d.grant(c.Project) == "" || !slug.MatchString(c.Address) || c.Address == "owner" || len(c.Title) > 180 || len(c.Status) > 32 || len(c.Workspace) > 128 || len(c.Provider) > 80 {
			return invalid
		}
	}
	if len(p.Workspaces) > 4096 {
		return invalid
	}
	for _, w := range p.Workspaces {
		if !d.allowAll || d.grant(w.Project) == "" || !opaque.MatchString(w.ID) || len(w.Name) > 320 {
			return invalid
		}
	}
	found := map[string]bool{}
	for _, e := range p.Endpoints {
		k := e.Project + ":" + e.Address
		if d.grant(e.Project) == "" {
			return denied
		}
		if len(e.Workspace) > 128 || len(e.Provider) > 80 || (!d.allowAll && (e.Workspace != "" || e.Provider != "")) || found[k] || !slug.MatchString(e.Address) || len(e.Title) > 180 || len(e.Capabilities) > 32 {
			return invalid
		}
		if e.Status != "" && (!d.allowAll || e.Address == "owner" || e.Status != "running" && e.Status != "idle") {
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
