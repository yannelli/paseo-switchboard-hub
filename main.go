package main

import (
	"context"
	"crypto/tls"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/yannelli/paseo-switchboard-hub/internal/console"
	"github.com/yannelli/paseo-switchboard-hub/internal/edge"
	"github.com/yannelli/paseo-switchboard-hub/internal/hub"
	"github.com/yannelli/paseo-switchboard-hub/internal/install"
	"golang.org/x/crypto/acme/autocert"
	_ "golang.org/x/crypto/x509roots/fallback"
)

//go:embed web/*
var web embed.FS

func main() {
	for ext, m := range map[string]string{".js": "text/javascript; charset=utf-8", ".webmanifest": "application/manifest+json", ".svg": "image/svg+xml"} {
		if err := mime.AddExtensionType(ext, m); err != nil {
			panic(err)
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Switchboard:", err)
		os.Exit(1)
	}
}

func run() (resultErr error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := os.Getenv("SWITCHBOARD_DATA")
	if dir == "" {
		dir = filepath.Join(base, "switchboard")
	}
	action := ""
	args := os.Args[1:]
	if len(args) > 0 {
		action = args[0]
		args = args[1:]
	}
	switch action {
	case "help", "--help", "-h":
		fmt.Println(`Switchboard • private inbox
  switchboard                  Start setup or open the console
  switchboard install [KIT]    Guided installation and management
  switchboard upgrade [KIT]    Update installed components
  switchboard repair [KIT]     Repair installed components
  switchboard updates enroll|start|run|disable|recover
                               Local plugin maintenance
  switchboard start|stop       Manage the background hub
  switchboard edge [URL HTTP]  Prepare Cloudflare, Caddy or nginx
  switchboard tunnel FILE      Run cloudflared with a private token file
  switchboard terminal [HOST]  Open your SSH terminal
  switchboard cli HOST ACTION  SSH to a remote hub (status, manage, backup, pair, version)
  switchboard setup            Configure without serving
  switchboard serve            Serve from SWITCHBOARD_DATA
  switchboard manage           Open the management console
  switchboard status           Print local device IDs and access
  switchboard agent-token NAME Create a Pi or MCP token
  switchboard token-manager ID on|off  Manage tokens from a passkey browser
  switchboard pair             Create a five-minute pairing code
  switchboard pair-admin       Pair a trusted Paseo administrator
  switchboard master-code      Set up a synced browser passkey
  switchboard master-remove    Revoke the master passkey and its browsers
  switchboard admin ID on|off  Change a paired host's admin role
  switchboard strict on|off    Require approvals and explicit grants
  switchboard message-disclaimer on|off  Show warnings on agent messages
  switchboard approve ID       Verify the fingerprint first
  switchboard grant ID PROJECT full|read|off
  switchboard block|unblock ID OTHER_ID
  switchboard pause|resume|revoke|push-test ID
  switchboard rename|notes ID VALUE
  switchboard backup           Save a database and configuration snapshot
  switchboard restore PATH     Restore into a new SWITCHBOARD_DATA folder
  switchboard lock|unlock      Stop or resume network access
  switchboard version
For unattended setup: switchboard setup --url https://hub.example.com --listen 127.0.0.1:8787
Access defaults to Allow all. Add --strict for approvals and explicit grants.`)
		return nil
	case "version", "--version":
		fmt.Println(hub.Version)
		return nil
	case "install", "upgrade", "repair":
		root := "."
		if len(args) > 1 {
			return errors.New("enter the extracted kit directory")
		}
		if len(args) == 1 {
			root = args[0]
		}
		root, err = filepath.Abs(root)
		if err != nil {
			return err
		}
		return install.Launch(root, action)
	case "updates":
		return install.Updates(args)
	case "start", "stop":
		return background(action, dir)
	case "terminal", "cli":
		return terminal(action, args)
	case "tunnel":
		return edge.Tunnel(args)
	case "edge":
		if len(args) == 2 {
			return edge.Run(args[0], args[1], false)
		}
		if len(args) != 0 {
			return errors.New("use edge [HTTPS_ORIGIN HTTP_UPSTREAM]")
		}
		cfg, err := hub.ReadConfig(dir)
		if err != nil {
			return err
		}
		return edge.Run(cfg.URL, cfg.Upstream(), false)
	case "restore":
		if len(args) != 1 {
			return errors.New("pass a backup directory")
		}
		return hub.Restore(args[0], dir)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	cfg, err := hub.ReadConfig(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if action == "setup" && err == nil {
		return errors.New("already configured; use manage")
	}
	if os.IsNotExist(err) {
		switch action {
		case "", "setup":
			if len(args) == 0 {
				cfg, err = console.Setup()
				if err != nil {
					return err
				}
			} else {
				flags := flag.NewFlagSet("setup", flag.ContinueOnError)
				flags.StringVar(&cfg.URL, "url", "http://localhost:8787", "public origin")
				flags.StringVar(&cfg.Listen, "listen", "127.0.0.1:8787", "HTTP bind behind proxy")
				flags.BoolVar(&cfg.Strict, "strict", false, "require approval and explicit grants")
				flags.StringVar(&cfg.Email, "email", "", "contact")
				flags.StringVar(&cfg.BackupDir, "backups", "", "backup directory")
				if err = flags.Parse(args); err != nil {
					return err
				}
			}
			if err = hub.Validate(cfg); err != nil {
				return err
			}
			if len(args) == 0 && !cfg.AutoTLS && strings.HasPrefix(cfg.URL, "https://") && os.Getenv("SWITCHBOARD_CONTAINER") != "1" {
				if cfg.Cloudflare || (!strings.Contains(strings.TrimPrefix(cfg.URL, "https://"), ":") && net.ParseIP(strings.TrimPrefix(cfg.URL, "https://")) == nil) {
					if err = edge.Run(cfg.URL, cfg.Upstream(), cfg.Cloudflare); err != nil {
						return err
					}
				}
			}
			if err = hub.SaveConfig(dir, cfg); err != nil {
				return err
			}
			cfg, err = hub.ReadConfig(dir)
			if err != nil {
				return err
			}
		case "serve":
			if os.Getenv("SWITCHBOARD_CONTAINER") != "1" {
				return errors.New("run switchboard setup first")
			}
			fmt.Println("Waiting for setup. With Compose, run: docker compose exec switchboard switchboard setup")
			for os.IsNotExist(err) {
				time.Sleep(time.Second)
				cfg, err = hub.ReadConfig(dir)
			}
			if err != nil {
				return err
			}
		default:
			return errors.New("run switchboard setup first")
		}
	}
	h, err := hub.Open(dir, cfg)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, h.Close()) }()
	switch action {
	case "setup":
		fmt.Println("Configured", cfg.URL)
		code, err := h.Do(console.Command{Action: "pair-admin"})
		if err == nil {
			fmt.Println("Paseo admin code (5 minutes):", code)
		}
		return err
	case "agent-token":
		if len(args) != 1 {
			return errors.New("agent-token NAME")
		}
		token, err := h.NewAgentToken(args[0])
		if err == nil {
			fmt.Println(token)
		}
		return err
	case "migrate":
		s, err := h.Snapshot()
		if err == nil {
			fmt.Println("Upgraded to", s.Version, "· Strict mode:", s.Strict)
		}
		return err
	case "manage":
		return console.Manage(h)
	case "", "serve", "managed":
		return serve(h, cfg, dir, action == "")
	case "status":
		s, err := h.Snapshot()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(s)
	}
	c := console.Command{Action: action}
	if len(args) > 0 {
		c.ID = args[0]
	}
	if action == "strict" || action == "message-disclaimer" {
		c.Value = c.ID
	} else if action == "grant" {
		if len(args) != 3 {
			return errors.New("grant ID PROJECT full|read|off")
		}
		c.Project = args[1]
		c.Value = args[2]
	} else if len(args) > 1 {
		c.Value = strings.Join(args[1:], " ")
	}
	result, err := h.Do(c)
	if err == nil && result != "" {
		fmt.Println(result)
	}
	return err
}

func serve(h *hub.Hub, c console.Config, dir string, interactive bool) error {
	assets, err := fs.Sub(web, "web")
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		if interactive && term.IsTerminal(os.Stdin.Fd()) {
			fmt.Println("Listen address unavailable. Opening local management.")
			return console.Manage(h)
		}
		return err
	}
	defer ln.Close()
	var stop <-chan struct{}
	if len(os.Args) == 2 && os.Args[1] == "managed" {
		var cleanup func()
		stop, cleanup, err = manageLifetime(dir)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	server := &http.Server{ErrorLog: h.HTTPErrorLog(), Handler: h.Handler(assets), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 16384}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan error, 3)
	if c.AutoTLS {
		u, _ := url.Parse(c.URL)
		mgr := &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(filepath.Join(dir, "certs")), HostPolicy: autocert.HostWhitelist(u.Hostname()), Email: c.Email}
		server.TLSConfig = mgr.TLSConfig()
		server.TLSConfig.MinVersion = tls.VersionTLS12
		challenge := &http.Server{ErrorLog: h.HTTPErrorLog(), Addr: ":80", Handler: mgr.HTTPHandler(http.NotFoundHandler()), ReadHeaderTimeout: 5 * time.Second}
		defer challenge.Close()
		go func() { done <- challenge.ListenAndServe() }()
		go func() { done <- server.ServeTLS(ln, "", "") }()
	} else {
		go func() { done <- server.Serve(ln) }()
	}
	fmt.Println("Switchboard", hub.Version, c.URL)
	go h.Maintain(ctx)
	if interactive && term.IsTerminal(os.Stdin.Fd()) {
		go func() { done <- console.Manage(h) }()
	}
	select {
	case err = <-done:
	case <-ctx.Done():
	case <-stop:
	}
	shutdown, finish := context.WithTimeout(context.Background(), 5*time.Second)
	defer finish()
	if e := server.Shutdown(shutdown); e != nil {
		return e
	}
	return err
}
