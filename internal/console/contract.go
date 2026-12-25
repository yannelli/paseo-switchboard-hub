package console

type Config struct {
	URL, Listen, Email, BackupDir string
	AutoTLS                       bool
	Cloudflare                    bool `json:"-"`
}
type Device struct {
	Blocked                                                           map[string]bool
	ID, Name, Kind, Status, Fingerprint, Notes, Description, Platform string
	Projects                                                          map[string]string
	Online, Push, Passkey                                             bool
	LastSeen                                                          int64
}
type Dashboard struct {
	URL, Listen, BackupDir, Version string
	Locked                          bool
	Devices                         []Device
	Audit                           []string
	Pending, Delivered, Expiring    int
}
type Command struct {
	Action, ID, Value, Project string
}
type Admin interface {
	Snapshot() (Dashboard, error)
	Do(Command) (string, error)
}
