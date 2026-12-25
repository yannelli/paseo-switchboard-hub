package hub

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (h *Hub) dispatchIdentity(tx *sql.Tx, r *http.Request, unlock bool) (*device, error) {
	token, err := r.Cookie("dispatch-device")
	if err != nil {
		return nil, unauthorized
	}
	var session string
	if cookie, err := r.Cookie("dispatch-session"); err == nil {
		session = cookie.Value
	}
	d, err := h.identity(tx, token.Value, session, unlock)
	if err != nil {
		return nil, err
	}
	if !d.Dispatch || !d.Master || d.Kind != "browser" {
		return nil, denied
	}
	return d, nil
}

// Dispatch browsers have no Switchboard project permissions, even in Allow all.
// Keep credentials out of JS and require a same-origin POST for every cookie use.
func (h *Hub) dispatchAPI(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("op")
	var result any
	var notify string
	var cookies []*http.Cookie
	cookie := func(name, value string, age int) {
		cookies = append(cookies, &http.Cookie{Name: "dispatch-" + name, Value: value, Path: "/dispatch/api/", MaxAge: age,
			HttpOnly: true, Secure: h.origin.Scheme == "https", SameSite: http.SameSiteStrictMode})
	}
	limit := int64(65536)
	if op == "" {
		limit = 8 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	err := h.transaction(func(tx *sql.Tx) error {
		if err := checkEnabled(tx); err != nil {
			return err
		}
		if op == "" {
			raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok {
				return unauthorized
			}
			d, err := h.authenticate(tx, raw, "", false)
			if err != nil {
				return err
			}
			if d.Kind != "host" {
				return denied
			}
			var v dispatchUpload
			if decode(r, &v) != nil {
				return invalid
			}
			result, notify, err = h.dispatchHost(tx, d, v)
			return err
		}
		if r.Header.Get("Origin") != h.config.URL || r.Header.Get("Content-Type") != "application/json" {
			return denied
		}
		if op == "pair" {
			var v struct{ Key, Proof string }
			if decode(r, &v) != nil || v.Proof == "" {
				return invalid
			}
			paired, err := h.pair(tx, pairing{dispatch: true, Kind: "browser", Key: v.Key, Name: "dispatch-" + strings.ToLower(fresh()[:10]), Proof: v.Proof})
			if err != nil {
				return err
			}
			keys := paired.(map[string]string)
			cookie("device", keys["token"], 365*86400)
			cookie("session", keys["session"], 0)
			result = map[string]string{"id": keys["id"]}
			return nil
		}
		d, err := h.dispatchIdentity(tx, r, op == "unlock")
		if err != nil {
			return err
		}
		switch op {
		case "unlock":
			var v struct{ Proof, Key string }
			if decode(r, &v) != nil || v.Key != d.Key {
				return denied
			}
			if err := consumeMaster(tx, v.Proof); err != nil {
				return err
			}
			cookie("session", d.newSession(), 0)
			result = map[string]string{"id": d.ID}
		case "lock":
			d.UnlockHash = ""
			cookie("session", "", -1)
		case "approve":
			var v struct{ Host string }
			if decode(r, &v) != nil {
				return invalid
			}
			route := h.dispatch[v.Host]
			if route == nil || route.phone != d.ID || route.until <= now() {
				return denied
			}
			host, err := get(tx, v.Host)
			if err != nil {
				return err
			}
			if !dispatchAllowed(host, d) {
				return denied
			}
			d.DispatchHost = v.Host
			if err := audit(tx, "Dispatch phone approved: "+d.Name+" ↔ "+host.Name); err != nil {
				return err
			}
		case "notifications":
			if err := subscribe(d, r); err != nil {
				return err
			}
		case "sync":
			var v dispatchRead
			if decode(r, &v) != nil {
				return invalid
			}
			result, err = h.dispatchBrowser(tx, d, v)
			if err != nil || !d.seenDue {
				return err
			}
		default:
			return invalid
		}
		h.signal(d.ID)
		return d.save(tx)
	})
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		var p *problem
		if !errors.As(err, &p) {
			h.logFailure("Dispatch", err)
			p = &problem{500, "Dispatch unavailable."}
		}
		w.WriteHeader(p.code)
		result = map[string]string{"error": p.msg}
	} else {
		for _, c := range cookies {
			http.SetCookie(w, c)
		}
		if notify != "" {
			go func() {
				if err := h.notify(notify, "", false); err != nil && err != denied {
					h.logFailure("Dispatch notification", err)
				}
			}()
		}
	}
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logFailure("Dispatch response", err)
	}
}
