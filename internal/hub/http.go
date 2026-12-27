package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/coder/websocket"
)

func (h *Hub) Handler(assets fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", h.mcp)
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) })
	mux.HandleFunc("POST /api/{op}", h.api)
	mux.HandleFunc("POST /api/dispatch", h.dispatchAPI)
	mux.HandleFunc("POST /dispatch/api/{op}", h.dispatchAPI)
	mux.HandleFunc("GET /dispatch/api/watch", h.watchDispatch)
	mux.HandleFunc("GET /api/watch", h.watch)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := h.db.PingContext(r.Context()); err != nil {
			h.logFailure("health check", err)
			http.Error(w, "unavailable", 503)
			return
		}
		w.WriteHeader(204)
	})
	mux.Handle("GET /", http.FileServerFS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self' wss://"+h.origin.Host+" ws://"+h.origin.Host+"; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
		if r.Host != h.origin.Host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != h.config.URL) {
			http.Error(w, "Wrong origin.", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return invalid
	}
	return nil
}

func (h *Hub) api(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("op")
	limit := int64(65536)
	if op == "publish" {
		limit = 12 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	var out any
	var changed []string
	var actor string
	var err error
	if op == "manage" {
		out, err = h.manage(r)
	} else {
		err = h.transaction(func(tx *sql.Tx) error {
			if strings.HasPrefix(op, "master-") {
				var err error
				out, err = h.master(tx, op, r)
				if err == nil && op == "master-enroll" {
					if _, err = tx.Exec("UPDATE policy SET revision=revision+1"); err != nil {
						return err
					}
					return audit(tx, "Master passkey registered")
				}
				return err
			}
			if op == "pair" {
				var v pairing
				if err := decode(r, &v); err != nil {
					return err
				}
				var err error
				out, err = h.pair(tx, v)
				changed = []string{""}
				return err
			}
			raw := r.Header.Get("Authorization")
			token, ok := strings.CutPrefix(raw, "Bearer ")
			if !ok {
				return unauthorized
			}
			d, err := h.authenticate(tx, token, r.Header.Get("X-Unlock"), op == "login" || op == "unlock" || op == "owner-unlock")
			if err != nil {
				return err
			}
			actor = d.Name
			save := d.seenDue
			switch op {
			case "update-version", "update-poll":
				out, err = nodeUpdate(tx, d, op, r)
			case "state":
				var q struct{ Projects []string }
				if r.ContentLength != 0 && decode(r, &q) != nil {
					return invalid
				}
				out, err = h.state(tx, d, q.Projects)
			case "publish":
				var p Profile
				if err = decode(r, &p); err == nil {
					profileChanged := !reflect.DeepEqual(d.Profile, p)
					err = publish(d, p)
					if err == nil && profileChanged {
						save = true
						changed = []string{""}
						if d.allowAll {
							for _, e := range p.Endpoints {
								if err = remember(tx, e.Project); err != nil {
									return err
								}
							}
						}
					}
				}
			case "send":
				var p packet
				if err = decode(r, &p); err == nil {
					out, err = h.send(tx, d, p)
					changed = []string{p.To, p.From}
				}
			case "inbox":
				var q struct{ After int64 }
				if err = decode(r, &q); err == nil {
					out, err = inbox(tx, d, q.After)
				}
			case "ack":
				var q struct{ IDs []string }
				if err = decode(r, &q); err == nil {
					changed, err = ack(tx, d, q.IDs)
				}
			case "notifications":
				err = subscribe(d, r)
				save = true
			case "owner-unlock":
				var req struct{ Proof string }
				if d.Kind != "browser" || decode(r, &req) != nil {
					return invalid
				}
				if err = consumeMaster(tx, req.Proof); err != nil {
					return err
				}
				out = map[string]string{"session": d.newSession()}
				if !d.Master && d.Credential == nil {
					d.Master = true
					if _, err = tx.Exec("UPDATE policy SET revision=revision+1"); err != nil {
						return err
					}
					if err = audit(tx, "Master passkey enabled: "+d.Name); err != nil {
						return err
					}
				}
				d.MasterSession = true
				save = true
			case "register", "enroll", "login", "unlock":
				out, err = h.passkey(d, op, r)
				save = true
			default:
				return invalid
			}
			if err != nil || !save {
				return err
			}
			return d.save(tx)
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		var p *problem
		if !errors.As(err, &p) {
			h.logFailure("API request", err)
			p = &problem{500, "Hub unavailable."}
		}
		if actor != "" && p.code == 403 {
			if e := h.logDenial(op, actor); e != nil {
				h.logFailure("denial audit", e)
			}
		}
		w.WriteHeader(p.code)
		out = map[string]string{"error": p.msg}
	} else {
		for _, id := range changed {
			h.signal(id)
		}
	}
	if err = json.NewEncoder(w).Encode(out); err != nil {
		h.logFailure("API response", err)
	}
}

func (h *Hub) signal(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, subs := range h.watchers {
		if id == "" || k == id {
			for ch := range subs {
				select {
				case ch <- true:
				default:
				}
			}
		}
	}
}

func (h *Hub) verifyWatch(token, session string) (string, error) {
	var id string
	err := h.transaction(func(tx *sql.Tx) error {
		d, err := h.authenticate(tx, token, session, false)
		if err != nil {
			return err
		}
		id = d.ID
		if d.seenDue {
			return d.save(tx)
		}
		return nil
	})
	var p *problem
	if err != nil && !errors.As(err, &p) {
		h.logFailure("socket verification", err)
	}
	return id, err
}

func (h *Hub) listen(id string) (<-chan bool, func()) {
	h.mu.Lock()
	ch := make(chan bool, 1)
	if h.watchers[id] == nil {
		h.watchers[id] = map[chan bool]bool{}
	}
	h.watchers[id][ch] = true
	h.mu.Unlock()
	return ch, func() { h.mu.Lock(); delete(h.watchers[id], ch); h.mu.Unlock() }
}

// Sockets carry a refresh hint only. The normal inbox authorization runs on every fetch.
func (h *Hub) watch(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(2048)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	_, raw, err := c.Read(ctx)
	cancel()
	var auth struct{ Token, Session string }
	if err != nil || json.Unmarshal(raw, &auth) != nil {
		return
	}
	id, err := h.verifyWatch(auth.Token, auth.Session)
	if err != nil {
		return
	}
	ch, stop := h.listen(id)
	defer stop()
	closed := c.CloseRead(r.Context())
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		var refresh bool
		select {
		case <-closed.Done():
			return
		case <-tick.C:
		case <-ch:
			refresh = true
		}
		if _, err := h.verifyWatch(auth.Token, auth.Session); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		if refresh {
			err = c.Write(ctx, websocket.MessageText, []byte("refresh"))
		} else {
			// Keep the authenticated socket alive without triggering an inbox fetch.
			err = c.Ping(ctx)
		}
		cancel()
		if err != nil {
			return
		}
	}
}
