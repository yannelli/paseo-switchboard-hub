package hub

import (
	"database/sql"
	"github.com/yannelli/paseo-switchboard-hub/internal/console"
	"testing"
	"time"
)

func TestConfiguration(t *testing.T) {
	for _, v := range []string{"http://hub.invalid", "https://user@hub.invalid", "https://example.org/path", "https://evil.org#abc"} {
		if Validate(console.Config{URL: v, Listen: ":8787"}) == nil {
			t.Errorf("accepted %s", v)
		}
	}
	for _, v := range []string{":8787", "0.0.0.0:8787", "[::]:8787", "127.0.0.1:8787"} {
		if err := Validate(console.Config{URL: "http://localhost:8787", Listen: v}); err != nil {
			t.Errorf("local HTTP bind %s: %v", v, err)
		}
	}
	if Validate(console.Config{URL: "http://localhost:8787", Listen: "192.168.1.2:8787"}) == nil {
		t.Error("non-local HTTP bind")
	}
}

func TestPush(t *testing.T) {
	for _, bad := range []string{"http://fcm.googleapis.com", "https://web.push.apple.com.invalid/", "https://localhost", "https://hi@fcm.googleapis.com/"} {
		if validService(bad) {
			t.Error(bad)
		}
	}
	if !validService("https://web.push.apple.com/test") {
		t.Error("Apple push")
	}
	p := Preferences{QuietStart: 22, QuietEnd: 6, Timezone: "America/New_York"}
	for _, hour := range []int{1, 9, 22} {
		zone, err := time.LoadLocation(p.Timezone)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 3, 7, hour, 20, 0, 0, zone)
		next, err := p.next(at, false)
		if err != nil || next.Before(at) || hour == 9 && !next.Equal(at) || hour != 9 && next.Hour() != 6 {
			t.Errorf("quiet hours %v -> %v %v", at, next, err)
		}
		morning, err := p.next(at, true)
		if err != nil || morning.Hour() != 8 || morning.Before(at) {
			t.Error(morning, err)
		}
	}
}

func TestEndpointStatusExpires(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	const profile = `{"endpoints":[{"address":"build","project":"general","status":"running"}]}`
	check := func(online bool, status string) {
		t.Helper()
		if err := h.transaction(func(tx *sql.Tx) error {
			d, err := get(tx, "desk")
			if err != nil {
				return err
			}
			if d.Online != online || len(d.Endpoints) != 1 || d.Endpoints[0].Address != "build" || d.Endpoints[0].Status != status {
				t.Fatalf("online %v endpoints %+v", d.Online, d.Endpoints)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	postLogRequest(t, h, "publish", profile, 200)
	check(true, "running")
	baseline := changes(t, h)
	postLogRequest(t, h, "publish", profile, 200)
	if changes(t, h) != baseline {
		t.Fatal("unchanged activity caused a write")
	}
	if _, err := h.db.Exec(`UPDATE devices SET data=json_set(data,'$.seen',?)`, now()-66000); err != nil {
		t.Fatal(err)
	}
	check(false, "")
	postLogRequest(t, h, "state", "", 200)
	check(true, "")
	postLogRequest(t, h, "publish", profile, 200)
	check(true, "running")
}

func TestEndpointPermissions(t *testing.T) {
	a := &device{Status: "active", Peer: Peer{ID: "a", Kind: "host", Projects: map[string]string{"work": "full"}}}
	b := &device{Status: "active", Peer: Peer{ID: "b", Kind: "host", Projects: map[string]string{"work": "read"}}}
	p := packet{From: "a", To: "b", Project: "work", Source: "owner", Target: "owner", Kind: "ask"}
	if !p.allowed(a, b) {
		t.Fatal("legitimate request denied")
	}
	p.Kind = "action"
	if p.allowed(a, b) {
		t.Fatal("host acting as browser")
	}
	p.Kind = "delegate"
	p.Source = "unknown"
	if p.allowed(a, b) {
		t.Fatal("unregistered endpoint")
	}
	p.Source = "owner"
	b.Status = "paused"
	if p.allowed(a, b) {
		t.Fatal("paused receiver")
	}
}
