package hub

import (
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

func TestAgentTokenIsolation(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	token, err := h.NewAgentToken("helper")
	if err != nil {
		t.Fatal(err)
	}
	request := func(path string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", testHubURL+path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.Handler(nil).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d", path, w.Code)
		}
	}
	request("/mcp", 200)
	request("/api/state", 403)
	s, err := h.Snapshot()
	if err != nil || len(s.Devices) != 1 {
		t.Fatal(err)
	}
	id := s.Devices[0].ID
	if _, err = h.Do(console.Command{Action: "admin", ID: id, Value: "on"}); err == nil {
		t.Fatal("agent promoted")
	}
	for _, change := range []struct {
		action string
		status int
	}{{"pause", 403}, {"resume", 200}, {"lock", 503}, {"unlock", 200}, {"revoke", 401}} {
		if _, err = h.Do(console.Command{Action: change.action, ID: id}); err != nil {
			t.Fatal(err)
		}
		request("/mcp", change.status)
	}
}

func TestWorkspaceVisibility(t *testing.T) {
	h := openLogHub(t, t.TempDir())
	addLogDevice(t, h)
	if err := h.transaction(func(tx *sql.Tx) error {
		d, err := get(tx, "desk")
		if err != nil {
			return err
		}
		d.Projects = map[string]string{"general": "full", "private": "full"}
		d.Workspaces = []Workspace{{Project: "general", ID: "workspace1", Name: "Main"}, {Project: "private", ID: "workspace2", Name: "Private"}}
		reader := &device{Peer: Peer{Projects: map[string]string{"general": "full"}}, allowAll: true}
		if got := visible(d, reader).Workspaces; len(got) != 1 || got[0].Name != "Main" {
			t.Fatalf("visible: %v", got)
		}
		reader.allowAll = false
		if len(visible(d, reader).Workspaces) != 0 {
			t.Fatal("workspace leaked in strict mode")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
