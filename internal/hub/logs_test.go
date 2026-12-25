package hub

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

const testHubURL = "https://hub.example.org"

func openLogHub(t *testing.T, dir string) *Hub {
	t.Helper()
	h, err := Open(dir, console.Config{URL: testHubURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	return h
}

func addLogDevice(t *testing.T, h *Hub) {
	t.Helper()
	d := &device{Peer: Peer{ID: "desk", Name: "desk", Kind: "host", Projects: map[string]string{}}, Status: "active"}
	if err := h.transaction(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO devices(id,token,data) VALUES(?,?,'{}')", d.ID, hash("test-token")); err != nil {
			return err
		}
		return d.save(tx)
	}); err != nil {
		t.Fatal(err)
	}
}

func postLogRequest(t *testing.T, h *Hub, op, body string, want int) {
	t.Helper()
	r := httptest.NewRequest("POST", testHubURL+"/api/"+op, strings.NewReader(body))
	r.Header.Set("Origin", testHubURL)
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	h.Handler(nil).ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s: got %d, want %d: %s", op, w.Code, want, w.Body.String())
	}
}

func changes(t *testing.T, h *Hub) int64 {
	t.Helper()
	var n int64
	if err := h.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPublishHints(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	ch := make(chan bool, 1)
	h.watchers["viewer"] = map[chan bool]bool{ch: true}
	const profile = `{"description":"new"}`
	postLogRequest(t, h, "publish", profile, 200)
	if len(ch) != 1 {
		t.Fatal("missing profile hint")
	}
	<-ch
	if _, err := h.db.Exec(`UPDATE devices SET data=json_set(data,'$.seen',?)`, now()-31000); err != nil {
		t.Fatal(err)
	}
	postLogRequest(t, h, "publish", profile, 200)
	if len(ch) != 0 {
		t.Fatal("presence write signaled an unchanged profile")
	}
	if _, err := h.Do(console.Command{Action: "strict", Value: "on"}); err != nil {
		t.Fatal(err)
	}
	if len(ch) != 1 {
		t.Fatal("missing policy hint")
	}
	<-ch
	postLogRequest(t, h, "publish", `{"description":"changed"}`, 200)
	if len(ch) != 1 {
		t.Fatal("missing strict mode profile hint")
	}
}

func TestPollWrites(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	if _, err := h.db.Exec(`INSERT INTO devices(id, data) VALUES('phone','{"id":"phone","Status":"active","kind":"browser"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(`INSERT INTO events(id,sender,recipient,expires,packet) VALUES('evt','phone','desk',?,'{"id":"evt","from":"phone","to":"desk","source":"owner","target":"owner","kind":"message","project":"general"}')`, now()+60000); err != nil {
		t.Fatal(err)
	}
	start := changes(t, h)
	postLogRequest(t, h, "state", "", 200)
	postLogRequest(t, h, "ack", `{"ids":["evt"]}`, 200)
	postLogRequest(t, h, "publish", `{"description":"new"}`, 200)
	baseline := changes(t, h)
	if baseline-start != 3 {
		t.Fatalf("first seen, ack and publish changed %d rows", baseline-start)
	}
	for range 100 {
		postLogRequest(t, h, "state", "", 200)
		postLogRequest(t, h, "inbox", `{"after":1}`, 200)
		postLogRequest(t, h, "ack", `{"ids":["evt"]}`, 200)
		postLogRequest(t, h, "publish", `{"description":"new"}`, 200)
		if id, err := h.verifyWatch("test-token", ""); err != nil || id != "desk" {
			t.Fatal(id, err)
		}
	}
	if delta := changes(t, h) - baseline; delta != 0 {
		t.Fatalf("500 unchanged polls changed %d rows", delta)
	}
	if _, err := h.db.Exec("DELETE FROM devices WHERE id='phone'"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(`UPDATE devices SET data=json_set(data,'$.seen',?)`, now()-66000); err != nil {
		t.Fatal(err)
	}
	s, err := h.Snapshot()
	if err != nil || len(s.Devices) != 1 || s.Devices[0].Online || s.Devices[0].Description != "new" {
		t.Fatal("offline state", s.Devices, err)
	}
	if _, err = h.verifyWatch("test-token", ""); err != nil {
		t.Fatal(err)
	}
	s, err = h.Snapshot()
	if err != nil || !s.Devices[0].Online {
		t.Fatal("heartbeat did not restore presence", err)
	}
	if _, err = h.Do(console.Command{Action: "pause", ID: "desk"}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.verifyWatch("test-token", ""); err != denied {
		t.Fatalf("watch after pause: %v", err)
	}
	postLogRequest(t, h, "state", "", 403)
}

func TestAuditRetentionAndCommit(t *testing.T) {
	dir := t.TempDir()
	h := openLogHub(t, dir)
	addLogDevice(t, h)
	if _, err := h.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<?)
		INSERT INTO audit(line) SELECT 'old' FROM n`, auditLimit); err != nil {
		t.Fatal(err)
	}
	if err := h.transaction(func(tx *sql.Tx) error {
		return audit(tx, "before\n\x1b"+strings.Repeat("界", 200))
	}); err != nil {
		t.Fatal(err)
	}
	var count int
	var line string
	if err := h.db.QueryRow("SELECT count(*), (SELECT line FROM audit ORDER BY seq DESC LIMIT 1) FROM audit").Scan(&count, &line); err != nil {
		t.Fatal(err)
	}
	if count != auditLimit || len(line) > lineLimit || strings.ContainsAny(line, "\n\x1b") || !utf8.ValidString(line) {
		t.Fatalf("audit count %d, line %q", count, line)
	}
	if _, err := h.db.Exec(`CREATE TEMP TRIGGER fail BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT,'no audit'); END`); err != nil {
		t.Fatal(err)
	}
	grant := console.Command{Action: "grant", ID: "desk", Project: "work", Value: "full"}
	if _, err := h.Do(grant); err == nil {
		t.Fatal("grant succeeded without audit")
	}
	s, err := h.Snapshot()
	if err != nil || s.Devices[0].Projects["work"] != "" {
		t.Fatal("grant did not roll back", err)
	}
	if _, err := h.db.Exec("DROP TRIGGER fail"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Do(grant); err != nil {
		t.Fatal(err)
	}
	other := openLogHub(t, dir)
	s, err = other.Snapshot()
	if err != nil || s.Devices[0].Projects["work"] != "full" || !strings.Contains(s.Audit[0], "grant desk work full") {
		t.Fatal("grant and audit not visible on separate connection", err)
	}
}

func TestDenialSummaries(t *testing.T) {
	dir := t.TempDir()
	h := openLogHub(t, dir)
	addLogDevice(t, h)
	start := changes(t, h)
	for range 100 {
		postLogRequest(t, h, "notifications", "sensitive", 403)
	}
	if delta := changes(t, h) - start; delta != 1 {
		t.Fatalf("100 denials changed %d rows", delta)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h = openLogHub(t, dir)
	s, err := h.Snapshot()
	if err != nil || len(s.Audit) != 2 || !strings.Contains(s.Audit[0], "99 more: Denied notifications by desk") {
		t.Fatal(s.Audit, err)
	}
	start = changes(t, h)
	for i := range 1000 {
		if err := h.logDenial("send", fmt.Sprintf("host%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if delta := changes(t, h) - start; delta != groupLimit+1 {
		t.Fatalf("distinct denials changed %d rows", delta)
	}
}

func TestOperationalLogBounds(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	var b bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&b)
	defer log.SetOutput(previous)
	server := h.HTTPErrorLog()
	for range 100 {
		server.Print("http: TLS handshake error from sensitive\nsecond line")
		h.logFailure("push queue", errors.New("sensitive"))
	}
	if err := h.flushLogs(); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "sensitive") || strings.Count(out, "\n") != 4 || strings.Count(out, "99 more:") != 2 {
		t.Fatalf("unexpected logs: %q", out)
	}
}
