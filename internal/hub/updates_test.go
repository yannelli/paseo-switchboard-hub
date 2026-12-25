package hub

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

type fleet struct {
	t *testing.T
	h *Hub
}

func newFleet(t *testing.T) fleet {
	return fleetAt(t, t.TempDir())
}
func fleetAt(t *testing.T, dir string) fleet {
	f := fleet{t, openLogHub(t, dir)}
	for _, id := range []string{"admin", "mobile", "one", "two", "legacy"} {
		d := device{Peer: Peer{ID: id, Name: id, Kind: "host"}, Status: "active", Admin: id == "admin" || id == "mobile"}
		if id == "mobile" {
			d.Kind = "browser"
		}
		if err := f.h.transaction(func(tx *sql.Tx) error {
			if _, e := tx.Exec("INSERT INTO devices(id,token,data) VALUES(?,?,'{}')", id, hash(id)); e != nil {
				return e
			}
			return d.save(tx)
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"one", "two"} {
		f.post(id, "update-version", update.Version{Version: "1.0.0", Boot: "previous", Platform: "linux"}, 200)
		f.poll(id)
	}
	return f
}
func (f fleet) post(id, op string, v any, status int) update.Reply {
	f.t.Helper()
	raw, e := json.Marshal(v)
	if e != nil {
		f.t.Fatal(e)
	}
	r := httptest.NewRequest("POST", testHubURL+"/api/"+op, strings.NewReader(string(raw)))
	r.Header.Set("Authorization", "Bearer "+id)
	w := httptest.NewRecorder()
	f.h.Handler(nil).ServeHTTP(w, r)
	if w.Code != status {
		f.t.Fatalf("%s %s %s: %d %s", id, op, raw, w.Code, w.Body.String())
	}
	var out update.Reply
	if e = json.Unmarshal(w.Body.Bytes(), &out); e != nil {
		f.t.Fatal(e)
	}
	return out
}
func (f fleet) poll(id string) update.Reply {
	return f.post(id, "update-poll", update.Report{Enrollment: "generation"}, 200)
}
func (f fleet) start(action string, nodes ...string) {
	s, e := f.h.Snapshot()
	if e != nil {
		f.t.Fatal(e)
	}
	f.post("admin", "manage", map[string]any{"action": "update-" + action, "revision": s.Revision, "nodes": nodes}, 200)
}
func (f fleet) phase(id, phase string, j update.Reply, want int) {
	f.t.Helper()
	r := update.Report{Job: j.Job, Enrollment: "generation", Phase: phase}
	if phase == "verifying" || phase == "checked" {
		r.Latest = "1.1.0"
		r.Digest = strings.Repeat("a", 64)
	}
	f.post(id, "update-poll", r, want)
}
func TestUpdatePolicy(t *testing.T) {
	f := newFleet(t)
	m := map[string]any{"action": "update-install", "nodes": []string{"one"}, "revision": 1}
	f.post("one", "manage", m, 403)
	f.post("mobile", "manage", m, 403)
	f.post("missing", "manage", m, 401)
	f.post("mobile", "update-poll", update.Report{Enrollment: "generation"}, 403)
	for _, k := range []string{"url", "path", "version", "script", "token", "command", "value", "project", "id"} {
		m[k] = "test"
		f.post("admin", "manage", m, 400)
		delete(m, k)
	}
	m["nodes"] = []string{"legacy"}
	f.post("admin", "manage", m, 409)
	m["nodes"] = []string{"one", "one"}
	f.post("admin", "manage", m, 400)
	f.start("install", "one", "two")
	f.post("admin", "manage", m, 409)
	j := f.poll("one")
	if j.Job == "" || f.poll("one").Job != "" || f.poll("two").Job != "" {
		t.Fatal("duplicate or overlapping claim")
	}
	f.phase("two", "verifying", j, 409)
	f.phase("one", "updated", j, 400)
	f.phase("one", "verifying", j, 200)
	if _, e := f.h.Do(console.Command{Action: "admin", ID: "admin", Value: "off"}); e != nil {
		t.Fatal(e)
	}
	f.phase("one", "backup", j, 409)
	if f.poll("two").Job != "" {
		t.Fatal("demoted admin")
	}
}
func TestUpdaterPlatforms(t *testing.T) {
	for _, platform := range []string{"linux", "win32", "darwin", "manual", "unknown"} {
		t.Run(platform, func(t *testing.T) {
			f := newFleet(t)
			want := 200
			if platform == "unknown" {
				want = 400
			}
			f.post("one", "update-version", update.Version{Version: "1.2.3", Boot: "test-start", Platform: platform}, want)
			if want != 200 {
				return
			}
			if platform == "manual" {
				f.post("one", "update-poll", update.Report{Enrollment: "generation"}, 403)
				return
			}
			f.poll("one")
			f.start("install", "two", "one")
			if j := f.poll("one"); j.Operation != "install" {
				t.Fatal(j)
			}
			if j := f.poll("two"); j.Job != "" {
				t.Fatal("concurrent canary")
			}
		})
	}
}

func TestUpdateRestart(t *testing.T) {
	dir := t.TempDir()
	t.Run("queue", func(t *testing.T) { fleetAt(t, dir).start("check", "two") })
	f := fleet{t, openLogHub(t, dir)}
	if f.poll("two").Operation != "check" {
		t.Fatal("lost queued check")
	}
}
func TestRollingUpdates(t *testing.T) {
	f := newFleet(t)
	f.start("install", "two", "one")
	// The first host drops offline between scheduling and dispatch.
	// The next host becomes the canary without losing the offline job.
	j := f.poll("one")
	if j.Operation != "install" || j.Expires <= now() {
		t.Fatal(j)
	}
	for _, phase := range []string{"verifying", "backup", "health"} {
		f.phase("one", phase, j, 200)
		if f.poll("two").Job != "" {
			t.Fatal("early release")
		}
	}
	f.phase("one", "updated", j, 409)
	f.post("one", "update-version", update.Version{Version: "1.1.0", Boot: "new-reload", Platform: "linux"}, 200)
	f.phase("one", "updated", j, 200)
	next := f.poll("two")
	if next.Job == "" {
		t.Fatal("offline retry")
	}
	f.post("two", "update-poll", update.Report{Job: next.Job, Enrollment: "generation", Phase: "verifying", Latest: "1.2.0", Digest: strings.Repeat("b", 64)}, 409)
	f.phase("two", "failed", next, 200)
	f.phase("two", "failed", next, 409)
	f.start("check", "two")
	f.phase("two", "checked", f.poll("two"), 200)
	f.post("admin", "manage", map[string]string{"action": "view"}, 200)
}
func TestUpdateInterruptLease(t *testing.T) {
	f := newFleet(t)
	f.start("install", "one", "two")
	j := f.poll("one")
	f.phase("one", "verifying", j, 200)
	f.phase("one", "backup", j, 200)
	if _, e := f.h.Do(console.Command{Action: "pause", ID: "one"}); e != nil {
		t.Fatal(e)
	}
	s, e := f.h.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	f.post("admin", "manage", map[string]any{"action": "update-install", "nodes": []string{"two"}, "revision": s.Revision}, 409)
	if f.poll("two").Job != "" {
		t.Fatal("overlap during recovery")
	}
}

func TestUpdateExpiryAndFailure(t *testing.T) {
	for _, reason := range []string{"expired", "rollback", "integrity", "timeout", "disabled", "lock"} {
		t.Run(reason, func(t *testing.T) {
			f := newFleet(t)
			f.start("install", "one", "two")
			j := f.poll("one")
			switch reason {
			case "expired", "timeout":
				field := "Expires"
				if reason == "timeout" {
					field = "Jobs[0].Deadline"
				}
				if _, e := f.h.db.Exec(fmt.Sprintf("UPDATE rollout SET data=json_set(data,'$.%s',0+1)", field)); e != nil {
					t.Fatal(e)
				}
			case "disabled":
				f.post("one", "update-poll", update.Report{Phase: reason, Enrollment: "generation"}, 200)
			case "lock":
				for _, action := range []string{"lock", "unlock"} {
					if _, e := f.h.Do(console.Command{Action: action}); e != nil {
						t.Fatal(e)
					}
				}
			default:
				f.phase("one", reason, j, 200)
			}
			if f.poll("two").Job != "" {
				t.Fatal("failed canary released queue")
			}
			f.start("install", "two")
			if f.poll("two").Job == "" {
				t.Fatal("retry not claimed")
			}
		})
	}
}
