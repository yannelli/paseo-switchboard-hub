package console

import "net"

type Config struct {
	URL, Listen, Email, BackupDir string
	AutoTLS, Strict               bool
	Cloudflare                    bool `json:"-"`
}

func (c Config) Upstream() string {
	host, port, _ := net.SplitHostPort(c.Listen)
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

type Device struct {
	Blocked                                                           map[string]bool
	ID, Name, Kind, Status, Fingerprint, Notes, Description, Platform string
	Projects, Overrides                                               map[string]string
	MCP, TokenManager, CanManageTokens                                bool
	Online, Push, Passkey, Admin                                      bool
	LastSeen                                                          int64
}
type Dashboard struct {
	URL, Listen, BackupDir, Version  string
	Locked, Strict, Recovery, Master bool
	MessageDisclaimer                bool
	Revision, InviteExpires          int64
	Devices                          []Device
	Audit, Projects                  []string
	Allowlists                       map[string]bool
	Pending, Delivered, Expiring     int
}
type Command struct {
	Action, ID, Value, Project string
}
type Admin interface {
	Snapshot() (Dashboard, error)
	Do(Command) (string, error)
}
