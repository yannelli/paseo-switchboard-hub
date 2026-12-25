// Package edge prepares an HTTPS front end without changing DNS or starting a public listener.
package edge

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var domain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
var uuid = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func Endpoint(origin, upstream string) (string, error) {
	host := strings.TrimPrefix(origin, "https://")
	if host == origin || len(host) > 253 || !domain.MatchString(host) {
		return "", errors.New("use an HTTPS hostname like https://hub.example.com without a path or port")
	}
	u, err := url.Parse(upstream)
	if err != nil || u.Scheme != "http" || u.User != nil || upstream != "http://"+u.Host {
		return "", errors.New("use an HTTP upstream like http://127.0.0.1:8787")
	}
	ip := net.ParseIP(u.Hostname())
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != u.Port() ||
		(u.Hostname() != "localhost" && !ip.IsPrivate() && !ip.IsLoopback()) {
		return "", errors.New("use a loopback or private IP and numeric port for the upstream")
	}
	return host, nil
}

func Run(origin, upstream string, cloudflare bool) error {
	return prepare(os.Stdin, os.Stdout, origin, upstream, cloudflare)
}

func prepare(in io.Reader, out io.Writer, origin, upstream string, cloudflare bool) error {
	host, err := Endpoint(origin, upstream)
	if err != nil {
		return err
	}
	input := bufio.NewScanner(in)
	ask := func(prompt string) (string, error) {
		fmt.Fprint(out, prompt)
		if !input.Scan() {
			if err := input.Err(); err != nil {
				return "", err
			}
			return "", errors.New("edge setup canceled")
		}
		return strings.TrimSpace(input.Text()), nil
	}
	fmt.Fprintf(out, "\n%s → %s\nHTTP Host Header: %s\n", origin, upstream, host)
	fmt.Fprintln(out, "1  Cloudflare Tunnel · dashboard\n2  Cloudflare Tunnel · local configuration")
	if !cloudflare {
		fmt.Fprintln(out, "3  Caddy\n4  nginx\n5  Existing reverse proxy")
	}
	fmt.Fprintln(out, "Enter to finish without generating files.")
	choice, err := ask("Connection: ")
	if err != nil {
		return err
	}
	if choice == "" {
		return nil
	}
	if cloudflare && choice != "1" && choice != "2" {
		return errors.New("choose 1 or 2")
	}
	var filename, body, steps string
	switch choice {
	case "1":
		fmt.Fprintf(out, `In Cloudflare, create or select a tunnel. Add a published application:
  Hostname: %s     Service: %s
  HTTP Host Header: %s
Use the whole hostname. Require HTTPS and bypass caching for it.
Install cloudflared on the machine that can reach the service.
Save only the tunnel token in a private file outside this folder.
Start the connector separately: switchboard tunnel PATH_TO_TOKEN_FILE
`, host, upstream, host)
		return nil
	case "2":
		id, err := ask("Existing tunnel UUID (not a token): ")
		if err != nil {
			return err
		}
		if !uuid.MatchString(id) {
			return errors.New("expected a tunnel UUID")
		}
		credentials, err := ask("Absolute path to the tunnel credentials JSON: ")
		if err != nil {
			return err
		}
		if !filepath.IsAbs(credentials) || filepath.Ext(credentials) != ".json" || strings.ContainsAny(credentials, "\r\n\x00") {
			return errors.New("use an absolute path ending in .json")
		}
		filename = "cloudflared.yml"
		body = fmt.Sprintf(`tunnel: %s
credentials-file: %s
ingress:
  - hostname: %s
    service: %s
    originRequest:
      httpHostHeader: %s
  - service: http_status:404
`, id, strconv.Quote(credentials), host, upstream, host)
		steps = fmt.Sprintf(`Run from the folder containing the new file:
  cloudflared tunnel --config cloudflared.yml ingress validate
  cloudflared tunnel route dns %s %s
  cloudflared tunnel --config cloudflared.yml run
Require HTTPS and bypass caching on this hostname. Skip the DNS command if already routed.`, id, host)
	case "3":
		filename = "Caddyfile"
		body = fmt.Sprintf("%s {\n\treverse_proxy %s\n}\n", host, upstream)
		steps = "Point DNS here. Allow ports 80 and 443 for automatic TLS. Review before running: caddy run --config Caddyfile"
	case "4":
		filename = "switchboard.conf"
		body = fmt.Sprintf(`server {
    listen 443 ssl;
    server_name %s;
    ssl_certificate /etc/letsencrypt/live/%s/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/%s/privkey.pem;
    access_log off;
    location / {
        proxy_pass %s;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 90s;
        proxy_buffering off;
        proxy_cache off;
    }
}
`, host, host, host, upstream)
		steps = "Point DNS here. Set certificate paths, include the file under http, then run nginx -t before reloading."
	case "5":
		fmt.Fprintln(out, "Proxy the whole origin. Preserve Host, Origin, Authorization, X-Unlock and cookies. Enable WebSockets on /api/watch and /dispatch/api/watch. Disable caching.")
		return nil
	default:
		return errors.New("choose a listed connection")
	}
	dir, err := os.MkdirTemp(".", "switchboard-edge-")
	if err != nil {
		return err
	}
	path, err := filepath.Abs(filepath.Join(dir, filename))
	if err != nil {
		return err
	}
	if err = os.WriteFile(path, []byte(body), 0600); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved %s\n%s\n", path, steps)
	return nil
}
