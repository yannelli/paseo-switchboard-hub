package hub

import (
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func TestPrivateDispatch(t *testing.T) {
	b := newMasterBrowser(t)
	addLogDevice(t, b.Hub)
	handler := b.Handler(nil)
	post := func(path string, data any, cookies []*http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(data)
		r := httptest.NewRequest("POST", testHubURL+path, strings.NewReader(string(body)))
		r.Header.Set("Origin", testHubURL)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer test-token")
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d", path, w.Code, want)
		}
		return w
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	proof := b.call("enroll", b.response(b.register("12345678")), 200).Proof
	v := map[string]string{"key": pub, "proof": proof}
	post("/dispatch/api/pair", map[string]string{"key": pub, "code": "12345678"}, nil, 400)
	w := post("/dispatch/api/pair", v, nil, 200)
	cookies := w.Result().Cookies()
	if len(cookies) != 2 || strings.Contains(w.Body.String(), "token") || strings.Contains(w.Body.String(), "session") {
		t.Fatal("credential exposure")
	}
	for _, c := range cookies {
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/dispatch/api/" {
			t.Fatal("unsafe cookie")
		}
	}
	post("/dispatch/api/pair", v, nil, 403)
	// Even a second master-authenticated Dispatch device has a distinct identity.
	other, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherProof := b.call("finish", b.response(b.call("login", struct{}{}, 200)), 200).Proof
	second := post("/dispatch/api/pair", map[string]string{
		"key": base64.StdEncoding.EncodeToString(other.PublicKey().Bytes()), "proof": otherProof,
	}, nil, 200).Result().Cookies()
	post("/dispatch/api/sync", dispatchRead{}, nil, 401)
	post("/dispatch/api/sync", dispatchRead{}, cookies[:1], 423)
	browser := func(v dispatchRead, want int) string {
		return post("/dispatch/api/sync", v, cookies, want).Body.String()
	}
	if err = b.transaction(func(tx *sql.Tx) error {
		d, err := get(tx, hash(pub))
		if err != nil {
			return err
		}
		if !d.allowAll || d.grant("general") != "" || len(d.access([]string{"general"})) != 0 {
			t.Fatal("ordinary grants")
		}
		_, err = b.authenticate(tx, cookies[0].Value, cookies[1].Value, false)
		if err != denied {
			t.Fatal("regular inbox reachable")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	watch := newPhoneWatch(t, b.Hub, cookies, second)
	defer watch.close()
	upload := dispatchUpload{Fingerprint: digest(pub), Version: "version01", Board: strings.Repeat("A", 48)}
	post("/api/dispatch", upload, nil, 200)
	watch.expectRefresh()
	if strings.Contains(browser(dispatchRead{Host: "desk"}, 200), upload.Board) {
		t.Fatal("before approval")
	}
	post("/dispatch/api/approve", map[string]string{"host": "desk"}, cookies, 200)
	post("/api/dispatch", upload, nil, 200)
	if !strings.Contains(browser(dispatchRead{}, 200), upload.Board) {
		t.Fatal("missing board")
	}
	if strings.Contains(post("/dispatch/api/sync", dispatchRead{Host: "desk"}, second, 200).Body.String(), upload.Board) {
		t.Fatal("board visible to another master device")
	}
	post("/dispatch/api/approve", map[string]string{"host": "desk"}, second, 403)
	post("/dispatch/api/sync", dispatchRead{Host: "desk", Version: upload.Version, Edit: upload.Board}, second, 403)
	browser(dispatchRead{Host: "desk", Version: "old", Edit: upload.Board}, 409)
	edit := dispatchRead{Host: "desk", Version: upload.Version, Edit: upload.Board}
	browser(edit, 200)
	browser(edit, 409)
	for _, want := range []bool{true, false} {
		r := post("/api/dispatch", dispatchUpload{Fingerprint: digest(pub)}, nil, 200)
		if strings.Contains(r.Body.String(), "edit") != want {
			t.Fatal("edit should only be delivered once")
		}
	}
	watch.checkExpiry(upload)
	post("/api/dispatch", upload, nil, 200)
	if _, err = b.Do(console.Command{Action: "block", ID: "desk", Value: hash(pub)}); err != nil {
		t.Fatal(err)
	}
	post("/api/dispatch", upload, nil, 403)
	if strings.Contains(browser(dispatchRead{Host: "desk"}, 200), upload.Board) {
		t.Fatal("after block")
	}
	if _, err = b.Do(console.Command{Action: "master-remove"}); err != nil {
		t.Fatal(err)
	}
	browser(dispatchRead{}, 401)
	watch.expectClosed()
}
