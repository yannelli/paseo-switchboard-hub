package hub

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type phoneWatch struct {
	t            *testing.T
	h            *Hub
	server       *httptest.Server
	phone, other *websocket.Conn
}

func newPhoneWatch(t *testing.T, h *Hub, phone, other []*http.Cookie) *phoneWatch {
	s := httptest.NewTLSServer(h.Handler(nil))
	dial := func(cookies []*http.Cookie, origin string, want int) *websocket.Conn {
		t.Helper()
		request := httptest.NewRequest("GET", testHubURL, nil)
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		request.Header.Set("Origin", origin)
		ws, res, err := websocket.Dial(t.Context(), "wss"+strings.TrimPrefix(s.URL, "https")+"/dispatch/api/watch",
			&websocket.DialOptions{Host: h.origin.Host, HTTPClient: s.Client(), HTTPHeader: request.Header})
		if res == nil || res.StatusCode != want || (want == 101) != (err == nil) {
			t.Fatalf("watch status, want %d: %v", want, err)
		}
		return ws
	}
	dial(nil, testHubURL, 401)
	dial(phone, "", 403)
	dial(phone[:1], testHubURL, 423)
	dial([]*http.Cookie{{Name: "dispatch-device", Value: "test-token"}}, testHubURL, 403)
	w := &phoneWatch{t, h, s, dial(phone, testHubURL, 101), dial(other, testHubURL, 101)}
	w.expectRefresh()
	w.read(w.other)
	return w
}

func (w *phoneWatch) close() {
	w.phone.CloseNow()
	w.other.CloseNow()
	w.server.Close()
}

func (w *phoneWatch) read(c *websocket.Conn) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), time.Second)
	defer cancel()
	_, msg, err := c.Read(ctx)
	if err != nil || string(msg) != "refresh" {
		w.t.Fatalf("unexpected hint: %q %v", msg, err)
	}
}
func (w *phoneWatch) expectRefresh() { w.read(w.phone) }

func (w *phoneWatch) checkExpiry(upload dispatchUpload) {
	// Drain coalesced approval/upload hints and mark the lease with a short deadline.
	if err := w.h.transaction(func(tx *sql.Tx) error {
		lease := w.h.dispatch["desk"]
		if lease.version != upload.Version {
			w.t.Fatal("unexpected board version")
		}
		lease.until = now() + 150
		w.h.signal(lease.phone)
		return nil
	}); err != nil {
		w.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(w.t.Context(), 400*time.Millisecond)
	defer cancel()
	for {
		w.expectRefresh()
		expired := false
		if err := w.h.transaction(func(tx *sql.Tx) error { expired = w.h.dispatch["desk"] == nil; return nil }); err != nil {
			w.t.Fatal(err)
		}
		if expired {
			break
		}
	}
	// Neither board changes nor expiry should have leaked to a second master login.
	_, _, err := w.other.Read(ctx)
	if ctx.Err() == nil || err == nil {
		w.t.Fatal("unrelated phone received a hint")
	}
}
func (w *phoneWatch) expectClosed() {
	ctx, cancel := context.WithTimeout(w.t.Context(), time.Second)
	defer cancel()
	for {
		_, _, err := w.phone.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) != 4001 {
				w.t.Fatalf("watch survived revocation: %v", err)
			}
			return
		}
	}
}
