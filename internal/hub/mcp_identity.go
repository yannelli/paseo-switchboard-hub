package hub

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func (h *Hub) NewAgentToken(name string) (string, error) {
	return h.Do(console.Command{Action: "agent-token", Value: name})
}

func availableName(tx *sql.Tx, name, except string) error {
	var taken bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices WHERE name=? AND id<>?)", strings.ToLower(name), except).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return &problem{422, "Device name already in use."}
	}
	return nil
}

// Only the bearer holds the private key. Store its digest and public key.
func issueAgentToken(tx *sql.Tx, name, actor string) (string, error) {
	if err := checkEnabled(tx); err != nil {
		return "", err
	}
	if !namePattern.MatchString(name) {
		return "", invalid
	}
	if err := availableName(tx, name, ""); err != nil {
		return "", err
	}
	var strict bool
	if err := tx.QueryRow("SELECT strict FROM policy").Scan(&strict); err != nil {
		return "", err
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	public := base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	token := "sb1_" + base64.RawURLEncoding.EncodeToString(key.Bytes())
	d := device{Peer: Peer{ID: hash(public), Name: strings.ToLower(name), Key: public, Kind: "host", Projects: map[string]string{},
		Profile: Profile{Platform: "MCP", Tags: []string{}, Endpoints: []Endpoint{}}}, Status: "active", Created: now(), MCP: true}
	if strict {
		d.Status = "pending"
	}
	if _, err := tx.Exec("INSERT INTO devices VALUES(?,?,?,?)", d.ID, d.Name, hash(token), "{}"); err != nil {
		return "", err
	}
	if err := d.save(tx); err != nil {
		return "", err
	}
	if err := audit(tx, actor+"MCP token created: "+d.Name+" "+digest(public)); err != nil {
		return "", err
	}
	return token, nil
}

// Match the authenticated envelope used in web/device.js.
func agentChannel(token string, peer *device, p packet) (cipher.AEAD, []byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, "sb1_"))
	if err != nil {
		return nil, nil, invalid
	}
	private, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return nil, nil, invalid
	}
	raw, err = base64.StdEncoding.DecodeString(peer.Key)
	if err != nil || hash(peer.Key) != peer.ID {
		return nil, nil, invalid
	}
	public, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, invalid
	}
	secret, err := private.ECDH(public)
	if err != nil {
		return nil, nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, []byte("switchboard-v1"), p.From+":"+p.To, 32)
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	box, err := cipher.NewGCM(block)
	header, _ := json.Marshal([]any{p.ID, p.From, p.To, p.Project, p.Source, p.Target, p.Kind, p.Thread, p.Expires})
	return box, header, err
}

type agentBody struct {
	Title    string `json:"title"`
	Text     string `json:"text"`
	Priority string `json:"priority,omitempty"`
}

func sealAgent(token string, peer *device, p *packet, body agentBody) error {
	box, header, err := agentChannel(token, peer, *p)
	if err != nil {
		return err
	}
	nonce := make([]byte, box.NonceSize())
	rand.Read(nonce)
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	p.IV = base64.StdEncoding.EncodeToString(nonce)
	p.Cipher = base64.StdEncoding.EncodeToString(box.Seal(nil, nonce, raw, header))
	return nil
}

func openAgent(token string, peer *device, p packet) (agentBody, error) {
	var body agentBody
	box, header, err := agentChannel(token, peer, p)
	if err != nil {
		return body, err
	}
	nonce, err := base64.StdEncoding.DecodeString(p.IV)
	if err != nil || len(nonce) != box.NonceSize() {
		return body, invalid
	}
	data, err := base64.StdEncoding.DecodeString(p.Cipher)
	if err != nil {
		return body, invalid
	}
	raw, err := box.Open(nil, nonce, data, header)
	if err != nil {
		return body, invalid
	}
	err = json.Unmarshal(raw, &body)
	return body, err
}
