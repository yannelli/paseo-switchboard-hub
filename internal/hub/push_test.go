package hub

import (
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

type capturePush struct {
	sent int
	t    *testing.T
}

func (c *capturePush) RoundTrip(request *http.Request) (*http.Response, error) {
	c.sent++
	if request.URL.Host != "web.push.apple.com" || request.Header.Get("Content-Encoding") != "aes128gcm" ||
		!strings.HasPrefix(request.Header.Get("Authorization"), "vapid ") {
		c.t.Error("missing Web Push headers")
	}
	payload, err := io.ReadAll(request.Body)
	if err != nil || len(payload) < 100 || strings.Contains(string(payload), "Switchboard") {
		c.t.Fatal("missing encrypted notification", err)
	}
	return &http.Response{StatusCode: 201, Body: http.NoBody}, nil
}

func TestWebPush(t *testing.T) {
	// Exercise subscription parsing, scheduling and the real Web Push library without reaching a push service.
	transport := &capturePush{t: t}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })
	h, err := Open(t.TempDir(), console.Config{URL: "https://switchboard.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	raw := `{"subscription":{"endpoint":"https://web.push.apple.com/test","keys":{"auth":"AAAAAAAAAAAAAAAAAAAAAA","p256dh":"` + pub + `"}},"prefs":{"timezone":"America/New_York","mutedProjects":["quiet"],"digest":true}}`
	browser := &device{Peer: Peer{ID: "phone", Name: "phone", Kind: "browser", Projects: map[string]string{"one": "full", "quiet": "full"}}, Status: "active"}
	host := &device{Peer: Peer{ID: "office", Name: "office", Kind: "host", Projects: browser.Projects}, Status: "active"}
	if err = subscribe(browser, httptest.NewRequest("POST", "/api/notifications", strings.NewReader(raw))); err != nil {
		t.Fatal(err)
	}
	err = h.transaction(func(tx *sql.Tx) error {
		for _, device := range []*device{browser, host} {
			if _, err := tx.Exec("INSERT INTO devices(id,data) VALUES(?, '{}')", device.ID); err != nil {
				return err
			}
			if err := device.save(tx); err != nil {
				return err
			}
		}
		for _, item := range []struct{ project, kind string }{{"one", "ask"}, {"quiet", "decision"}, {"one", "result"}} {
			id := fresh()
			_, err := h.send(tx, host, packet{From: host.ID, To: browser.ID, ID: id, Thread: id, Kind: item.kind, Project: item.project, Source: "owner", Target: "owner", Expires: now() + 3600000, IV: "AAAAAAAAAAAAAAAA", Cipher: "AAAAAAAAAAAAAAAAAAAAAA=="})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = h.flush(); err != nil {
		t.Fatal(err)
	}
	if transport.sent != 1 {
		t.Fatalf("expected immediate ask only, got %d", transport.sent)
	}
	var count int
	if err = h.db.QueryRow("SELECT count(*) FROM notices WHERE digest=1").Scan(&count); err != nil || count != 1 {
		t.Fatal("expected one delayed digest", count, err)
	}
	if _, err = h.Do(console.Command{Action: "block", ID: host.ID, Value: browser.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.db.Exec("UPDATE notices SET due=0"); err != nil {
		t.Fatal(err)
	}
	if err = h.flush(); err != nil || transport.sent != 1 {
		t.Fatal("unexpected delivery after block", err)
	}
}
