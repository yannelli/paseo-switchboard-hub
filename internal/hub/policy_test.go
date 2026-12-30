package hub

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func TestLegacyAccessMigration(t *testing.T) {
	dir := t.TempDir()
	h := openLogHub(t, dir)
	addLogDevice(t, h)
	if err := h.transaction(func(tx *sql.Tx) error {
		desk, err := get(tx, "desk")
		if err != nil {
			return err
		}
		desk.Projects["work"] = "read"
		desk.Notes = "Preserve me"
		if err = desk.save(tx); err != nil {
			return err
		}
		for _, status := range []string{"pending", "paused", "revoked"} {
			if _, err = tx.Exec("INSERT INTO devices(id,data) VALUES(?,'{}')", status); err != nil {
				return err
			}
			d := &device{Peer: Peer{ID: status, Name: status, Kind: "browser", Projects: map[string]string{}}, Status: status, Created: now()}
			if err = d.save(tx); err != nil {
				return err
			}
		}
		_, err = tx.Exec("DROP TABLE projects; DROP TABLE policy;")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h = openLogHub(t, dir)
	check := func(strict bool) {
		t.Helper()
		s, err := h.Snapshot()
		if err != nil || s.Strict != strict || len(s.Devices) != 4 {
			t.Fatal(s, err)
		}
		for _, d := range s.Devices {
			if d.Admin != (d.ID == "desk") {
				t.Fatal(d)
			}
			if d.ID == "desk" && d.Notes != "Preserve me" {
				t.Fatal("lost notes")
			}
			if d.ID == "pending" && d.Status != "active" || (d.ID == "paused" || d.ID == "revoked") && d.Status != d.ID {
				t.Fatal(d)
			}
			if !strict && d.Status != "revoked" && (d.Projects["work"] != "full" || d.Projects["general"] != "full") {
				t.Fatal(d)
			}
			if strict && d.ID == "desk" && d.Projects["work"] != "read" {
				t.Fatal(d)
			}
		}
		if strings.Count(strings.Join(s.Audit, " "), "Upgraded to Allow all") != 1 {
			t.Fatal(s.Audit)
		}
	}
	check(false)
	postLogRequest(t, h, "manage", `{"action":"view"}`, 200)
	if _, err := h.Do(console.Command{Action: "strict", Value: "on"}); err != nil {
		t.Fatal(err)
	}
	h = openLogHub(t, dir)
	check(true)
}

func TestMessageDisclaimer(t *testing.T) {
	dir := t.TempDir()
	h := openLogHub(t, dir)
	addLogDevice(t, h)
	// An upgrade starts with devices and policy but no messaging settings.
	if _, err := h.db.Exec("DROP TABLE messaging"); err != nil {
		t.Fatal(err)
	}
	h = openLogHub(t, dir)
	if s, err := h.Snapshot(); err != nil || s.MessageDisclaimer {
		t.Fatal("expected disclaimer off on upgrade", err)
	}
	postLogRequest(t, h, "manage", `{"action":"message-disclaimer","value":"on","revision":1}`, 403)
	if _, err := h.Do(console.Command{Action: "admin", ID: "desk", Value: "on"}); err != nil {
		t.Fatal(err)
	}
	postLogRequest(t, h, "manage", `{"action":"message-disclaimer","value":"yes","revision":2}`, 400)
	postLogRequest(t, h, "manage", `{"action":"message-disclaimer","value":"on","revision":2}`, 200)
	postLogRequest(t, h, "manage", `{"action":"message-disclaimer","value":"off","revision":2}`, 409)
	h = openLogHub(t, dir)
	s, err := h.Snapshot()
	if err != nil || !s.MessageDisclaimer || s.Strict || s.Revision != 3 || !strings.Contains(s.Audit[0], "desk: Message disclaimer on") {
		t.Fatal(s, err)
	}
	postLogRequest(t, h, "manage", `{"action":"message-disclaimer","value":"off","revision":3}`, 200)
	if s, err := h.Snapshot(); err != nil || s.MessageDisclaimer || s.Revision != 4 {
		t.Fatal(s, err)
	}
}

func TestManagementAuthorization(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	postLogRequest(t, h, "manage", `{"action":"view"}`, 403)
	postLogRequest(t, h, "manage", `{"action":"admin","id":"desk","value":"on","revision":1}`, 403)
	if _, err := h.Do(console.Command{Action: "admin", ID: "desk", Value: "on"}); err != nil {
		t.Fatal(err)
	}
	postLogRequest(t, h, "manage", `{"action":"lock","revision":1}`, 409)
	postLogRequest(t, h, "manage", `{"action":"revoke","id":"desk","revision":2}`, 403)
	postLogRequest(t, h, "manage", `{"action":"lock","revision":2}`, 200)
	postLogRequest(t, h, "state", "", 503)
	postLogRequest(t, h, "manage", `{"action":"unlock","revision":3}`, 200)
	postLogRequest(t, h, "state", "", 200)
	if _, err := h.Do(console.Command{Action: "pause", ID: "desk"}); err != nil {
		t.Fatal(err)
	}
	postLogRequest(t, h, "manage", `{"action":"view"}`, 403)
	if _, err := h.Do(console.Command{Action: "revoke", ID: "desk"}); err != nil {
		t.Fatal(err)
	}
	postLogRequest(t, h, "manage", `{"action":"view"}`, 401)
}
