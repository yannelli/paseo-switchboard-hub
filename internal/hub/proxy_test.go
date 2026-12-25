package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func TestHTTPSProxy(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	origin := httptest.NewServer(h.Handler(nil))
	defer origin.Close()
	u, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(u))
	defer proxy.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	for _, tc := range []struct {
		host, origin string
		code         int
	}{
		{h.origin.Host, testHubURL, 204}, {"untrusted.invalid", testHubURL, 403}, {h.origin.Host, "https://other.invalid", 403},
	} {
		req, err := http.NewRequestWithContext(ctx, "GET", proxy.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = tc.host
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Forwarded-Host", h.origin.Host)
		res, err := proxy.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.code {
			t.Fatal(tc, res.Status)
		}
	}
	conn, _, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(proxy.URL, "https")+"/api/watch",
		&websocket.DialOptions{Host: h.origin.Host, HTTPClient: proxy.Client(), HTTPHeader: http.Header{"Origin": {testHubURL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err = conn.Write(ctx, websocket.MessageText, []byte(`{"token":"test-token"}`)); err != nil {
		t.Fatal(err)
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	go func() {
		for {
			select {
			case <-tick.C:
				h.signal("desk")
			case <-ctx.Done():
				return
			}
		}
	}()
	_, msg, err := conn.Read(ctx)
	if err != nil || string(msg) != "refresh" {
		t.Fatal(string(msg), err)
	}
}

func TestListener(t *testing.T) {
	t.Setenv("SWITCHBOARD_CONTAINER", "")
	for _, v := range []string{":8787", "example.com:8787", "8.8.8.8:8787", "127.0.0.1:70000", "127.0.0.1:0"} {
		if Validate(console.Config{URL: testHubURL, Listen: v}) == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"127.0.0.1:8787", "192.168.1.2:8787", "[::1]:8787", "0.0.0.0:8787", "[::]:8787"} {
		if err := Validate(console.Config{URL: testHubURL, Listen: v}); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SWITCHBOARD_CONTAINER", "1")
	if err := Validate(console.Config{URL: testHubURL, Listen: ":8787"}); err != nil {
		t.Fatal(err)
	}
}
