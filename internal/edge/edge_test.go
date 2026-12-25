package edge

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrigin(t *testing.T) {
	for _, v := range []string{"http://hub.invalid", "https://a.b/x", "https://a.b;", "https://x%20y.z", "https://a.b\n", "https://a.b:99", "https://x.y#", "https://a.b@x.y", "https://1.2.3.4"} {
		if _, err := Endpoint(v, "http://127.0.0.1:8787"); err == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"http://:0", "http://0.0.0.0:123", "http://user@127.0.0.1:8787", "http://1.2.3.4:123", "http://127.0.0.1:8787/a", "http://127.0.0.1:8787;"} {
		if _, err := Endpoint("https://hub.example.com", v); err == nil {
			t.Fatal(v)
		}
	}
}

func TestGuides(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		var out bytes.Buffer
		in := strings.NewReader(n + "\n12345678-1234-1234-1234-123456789abc\n" + filepath.Join(t.TempDir(), "credentials.json") + "\n")
		if err := prepare(in, &out, "https://hub.example.com", "http://127.0.0.1:8787", false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "HTTP Host Header: hub.example.com") {
			t.Fatal(out.String())
		}
	}
	for _, name := range []string{"cloudflared.yml", "Caddyfile", "switchboard.conf"} {
		files, err := filepath.Glob("switchboard-edge-*/" + name)
		if err != nil || len(files) != 1 {
			t.Fatal(name, err)
		}
		b, err := os.ReadFile(files[0])
		if err != nil || !bytes.Contains(b, []byte("127.0.0.1:8787")) || !bytes.Contains(b, []byte("hub.example.com")) {
			t.Fatal(string(b), err)
		}
		if name == "cloudflared.yml" {
			if path, err := exec.LookPath("cloudflared"); err == nil {
				if b, err := exec.Command(path, "tunnel", "--config", files[0], "ingress", "validate").CombinedOutput(); err != nil {
					t.Fatal(string(b), err)
				}
			}
		}
	}
}

func TestTokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(path, []byte("not-a-token"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUNNEL_TOKEN", "never-echo")
	for _, v := range []string{path, "nonexistent"} {
		if err := Tunnel([]string{v}); err == nil || strings.Contains(err.Error(), "never-echo") {
			t.Fatal(err)
		}
	}
}
