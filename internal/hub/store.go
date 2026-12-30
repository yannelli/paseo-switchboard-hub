package hub

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	push "github.com/SherClockHolmes/webpush-go"
	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/yannelli/paseo-switchboard-hub/internal/console"
	_ "time/tzdata"
)

const Version = "0.8.0"
const schema = `
CREATE TABLE IF NOT EXISTS devices (id TEXT PRIMARY KEY, name TEXT UNIQUE, token TEXT UNIQUE, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS policy (id INTEGER PRIMARY KEY, strict INTEGER NOT NULL, revision INTEGER NOT NULL, recovery INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS messaging (id INTEGER PRIMARY KEY CHECK(id=1), disclaimer INTEGER NOT NULL);
INSERT OR IGNORE INTO messaging VALUES(1,0);
CREATE TABLE IF NOT EXISTS allowlists (project TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS projects (name TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS invites (hash TEXT PRIMARY KEY, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS events (
 seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT UNIQUE, sender TEXT, recipient TEXT, project TEXT,
 expires INTEGER, created INTEGER, delivered INTEGER DEFAULT 0, packet TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS incoming ON events(recipient,seq);
CREATE INDEX IF NOT EXISTS outgoing ON events(sender,seq);
CREATE TABLE IF NOT EXISTS audit (seq INTEGER PRIMARY KEY, line TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY, locked INTEGER NOT NULL, private TEXT, public TEXT);
CREATE TABLE IF NOT EXISTS notices (id TEXT PRIMARY KEY, due INTEGER NOT NULL, device TEXT, digest INTEGER);
`

type Hub struct {
	db              *sql.DB
	config          console.Config
	origin          *url.URL
	auth            *wa.WebAuthn
	private, public string
	mu              sync.Mutex
	dispatch        map[string]*dispatchLease
	watchers        map[string]map[chan bool]bool
	attempts        []time.Time
	logs            hubLogs
}

type Workspace struct {
	Project string `json:"project"`
	ID      string `json:"id"`
	Name    string `json:"name"`
}
type Endpoint struct {
	Workspace    string   `json:"workspace,omitempty"`
	Provider     string   `json:"provider,omitempty"`
	ReadOnly     bool     `json:"readOnly,omitempty"`
	Project      string   `json:"project"`
	Address      string   `json:"address"`
	Title        string   `json:"title"`
	Capabilities []string `json:"capabilities"`
	Status       string   `json:"status,omitempty"`
}
type Chat struct {
	Project   string `json:"project"`
	Address   string `json:"address"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Workspace string `json:"workspace,omitempty"`
	Provider  string `json:"provider,omitempty"`
}
type Profile struct {
	Chats       []Chat      `json:"chats,omitempty"`
	Workspaces  []Workspace `json:"workspaces,omitempty"`
	Description string      `json:"description"`
	Tags        []string    `json:"tags"`
	Platform    string      `json:"platform"`
	Endpoints   []Endpoint  `json:"endpoints"`
}
type Peer struct {
	External bool              `json:"external,omitempty"`
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Kind     string            `json:"kind"`
	Key      string            `json:"key"`
	Online   bool              `json:"online"`
	Seen     int64             `json:"seen"`
	Projects map[string]string `json:"projects"`
	Profile
}
type device struct {
	MCP          bool `json:",omitempty"`
	TokenManager bool `json:",omitempty"`
	Peer
	Status, Notes string
	Admin         bool
	Master        bool
	MasterSession bool
	DispatchHost  string            `json:",omitempty"`
	Dispatch      bool              `json:",omitempty"`
	Overrides     map[string]string `json:",omitempty"`
	allowAll      bool
	disclaimer    bool
	allowlists    map[string]bool
	Blocked       map[string]bool
	Created       int64
	Credential    *wa.Credential
	Ceremony      *wa.SessionData
	UnlockHash    string
	UnlockUntil   int64
	Subscription  *push.Subscription
	Prefs         Preferences
	seenDue       bool
}

var slug = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,62}$")
var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9-]{0,39}$")
var opaque = regexp.MustCompile("^[a-zA-Z0-9_-]{8,128}$")

func now() int64           { return time.Now().UnixMilli() }
func hash(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
func digest(key string) string {
	b, _ := base64.StdEncoding.DecodeString(key)
	sum := sha256.Sum256(b)
	return strings.ToUpper(hex.EncodeToString(sum[:10]))
}

// Snapshot the existing database before Open applies any schema or policy changes.
func BackupBeforeUpgrade(dir string, c console.Config) (string, error) {
	path := filepath.Join(dir, "hub.db")
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("expected an existing hub database")
	}
	db, err := driver.Open(path)
	if err != nil {
		return "", err
	}
	defer db.Close()
	h := Hub{db: db, config: c}
	return h.backup()
}

func Open(dir string, c console.Config) (*Hub, error) {
	origin, err := url.Parse(c.URL)
	if err != nil || origin.Hostname() == "" {
		return nil, errors.New("invalid hub origin")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "hub.db")
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	if err = os.Chmod(file, 0600); err != nil {
		return nil, err
	}
	db, err := driver.Open(file, func(conn *sqlite3.Conn) error {
		return conn.Exec(`PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL;
			PRAGMA wal_autocheckpoint=1000; PRAGMA journal_size_limit=4194304;`)
	})
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	h := &Hub{db: db, config: c, origin: origin, watchers: make(map[string]map[chan bool]bool)}
	if err = h.init(); err != nil {
		db.Close()
		return nil, err
	}
	return h, nil
}
func (h *Hub) init() error {
	if _, err := h.db.Exec(schema + masterSchema + updateSchema); err != nil {
		return err
	}
	if _, err := h.db.Exec(trimAudit, auditLimit); err != nil {
		return err
	}
	var err error
	if net.ParseIP(h.origin.Hostname()) == nil {
		h.auth, err = wa.New(&wa.Config{RPID: h.origin.Hostname(), RPDisplayName: "Switchboard", RPOrigins: []string{h.config.URL}, AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired}})
		if err != nil {
			return err
		}
	}
	private, public, err := push.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	if _, err = h.db.Exec("INSERT OR IGNORE INTO settings VALUES(1,0,?,?)", private, public); err != nil {
		return err
	}
	if err = h.db.QueryRow("SELECT private,public FROM settings WHERE id=1").Scan(&h.private, &h.public); err != nil {
		return err
	}
	return h.initPolicy()
}
func (h *Hub) Close() error { return errors.Join(h.flushLogs(), h.db.Close()) }

type problem struct {
	code int
	msg  string
}

func (p *problem) Error() string { return p.msg }

var invalid = &problem{400, "Check the request."}
var denied = &problem{403, "Access denied."}
var unauthorized = &problem{401, "Pair this device again."}
var lockdown = &problem{503, "Hub locked."}

func (h *Hub) transaction(fn func(*sql.Tx) error) error {
	tx, err := h.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func checkEnabled(tx *sql.Tx) error {
	var locked bool
	if err := tx.QueryRow("SELECT locked FROM settings WHERE id=1").Scan(&locked); err != nil {
		return err
	}
	if locked {
		return lockdown
	}
	return nil
}
func get(tx *sql.Tx, id string) (*device, error) {
	var s string
	var strict, disclaimer bool
	if err := tx.QueryRow("SELECT data,strict,disclaimer FROM devices,policy,messaging WHERE devices.id=? AND policy.id=1", id).Scan(&s, &strict, &disclaimer); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, denied
		}
		return nil, err
	}
	var d device
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		return nil, err
	}
	d.allowAll = !strict
	d.disclaimer = disclaimer
	if d.allowAll {
		var err error
		d.allowlists, err = allowlists(tx)
		if err != nil {
			return nil, err
		}
	}
	d.Online = d.Status == "active" && now()-d.Seen < 65000
	// Keep addresses for queued mail. Reconnecting must not revive old activity.
	if !d.Online {
		for i := range d.Endpoints {
			d.Endpoints[i].Status = ""
		}
	}
	return &d, nil
}
func (d *device) save(tx *sql.Tx) error {
	j, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE devices SET name=?,data=? WHERE id=?", d.Name, string(j), d.ID)
	return err
}
func list(tx *sql.Tx) ([]*device, error) {
	rows, err := tx.Query("SELECT id FROM devices ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*device
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		d, err := get(tx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (h *Hub) authenticate(tx *sql.Tx, token, session string, unlock bool) (*device, error) {
	if err := checkEnabled(tx); err != nil {
		return nil, err
	}
	d, err := h.identity(tx, token, session, unlock)
	if err == nil && (d.Dispatch || d.MCP) {
		return nil, denied
	}
	return d, err
}

func (h *Hub) identity(tx *sql.Tx, token, session string, unlock bool) (*device, error) {
	var id string
	if token == "" {
		return nil, unauthorized
	}
	err := tx.QueryRow("SELECT id FROM devices WHERE token=?", hash(token)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, unauthorized
	}
	if err != nil {
		return nil, err
	}
	d, err := get(tx, id)
	if err != nil {
		return nil, err
	}
	switch d.Status {
	case "pending":
		if now()-d.Created > 600000 {
			return nil, unauthorized
		}
		return nil, &problem{409, "Waiting for approval."}
	case "paused":
		return nil, denied
	case "active":
	default:
		return nil, unauthorized
	}
	if (d.Credential != nil || d.Master) && !unlock && (session == "" || hash(session) != d.UnlockHash || d.UnlockUntil <= now()) {
		return nil, &problem{423, "Unlock with your passkey."}
	}
	t := now()
	d.seenDue = t < d.Seen || t-d.Seen >= 30000
	d.Seen = t
	d.Online = true
	return d, nil
}

func fresh() string { return rand.Text() }
