package hub

import (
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
