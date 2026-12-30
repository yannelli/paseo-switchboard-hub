package hub

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func TestTokenManagerScope(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	var session string
	err := h.transaction(func(tx *sql.Tx) error {
		d := device{Peer: Peer{ID: "phone", Kind: "browser", Name: "phone"}, Status: "active", Master: true}
		session = d.newSession()
		if _, err := tx.Exec("INSERT INTO devices VALUES(?,?,?,?)", d.ID, d.Name, hash("browser-token"), "{}"); err != nil {
			return err
		}
		return d.save(tx)
	})
	if err != nil {
		t.Fatal(err)
	}
	call := func(token, unlock, action, id, value string, revision int64, want int) string {
		t.Helper()
		body, _ := json.Marshal(management{Command: console.Command{Action: action, ID: id, Value: value}, Revision: revision})
		r := httptest.NewRequest("POST", testHubURL+"/api/manage", strings.NewReader(string(body)))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Unlock", unlock)
		w := httptest.NewRecorder()
		h.Handler(nil).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d", action, w.Code, want)
		}
		return w.Body.String()
	}
	browser := func(action, id, value string, rev int64, want int) string {
		return call("browser-token", session, action, id, value, rev, want)
	}
	admin := func(action, id, value string, rev int64, want int) string {
		return call("test-token", "", action, id, value, rev, want)
	}
	admin("agent-token", "", "denied", 1, 403)
	browser("token-view", "", "", 0, 403)
	if _, err = h.Do(console.Command{Action: "admin", ID: "desk", Value: "on"}); err != nil {
		t.Fatal(err)
	}
	admin("token-manager", "desk", "on", 2, 400)
	admin("token-manager", "phone", "on", 2, 200)
	call("browser-token", "", "token-view", "", "", 0, 423)
	for _, action := range []string{"view", "admin", "token-manager", "pair", "update-stop", "backup", "revoke", "pause", "grant", "rename", "unlock", "strict", "message-disclaimer"} {
		browser(action, "desk", "on", 3, 403)
	}
	browser("agent-token", "", "invalid name", 3, 400)
	browser("agent-token", "", "test-bot", 2, 409)
	var issued struct{ Token string }
	if err = json.Unmarshal([]byte(browser("agent-token", "", "test-bot", 3, 200)), &issued); err != nil || !strings.HasPrefix(issued.Token, "sb1_") {
		t.Fatal("missing bearer")
	}
	browser("agent-token", "", "Test-Bot", 4, 422)
	call(issued.Token, "", "token-view", "", "", 0, 403)
	var view tokenDashboard
	raw := browser("token-view", "", "", 0, 200)
	if err = json.Unmarshal([]byte(raw), &view); err != nil || view.Revision != 4 || len(view.Tokens) != 1 || view.Tokens[0].Name != "test-bot" {
		t.Fatal("incorrect token view")
	}
	if strings.Contains(raw, "desk") || strings.Contains(raw, issued.Token) || strings.Contains(admin("view", "", "", 0, 200), issued.Token) {
		t.Fatal("unexpected management data")
	}
	id := view.Tokens[0].ID
	browser("rename", id, "renamed", 4, 200)
	browser("pause", id, "", 5, 200)
	browser("resume", id, "", 6, 200)
	admin("token-manager", "phone", "off", 7, 200)
	browser("token-view", "", "", 0, 403)
	browser("revoke", id, "", 8, 403)
	admin("revoke", id, "", 8, 200)
	admin("lock", "", "", 9, 200)
	admin("agent-token", "", "blocked", 10, 503)
	admin("unlock", "", "", 10, 200)
}
