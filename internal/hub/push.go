package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	push "github.com/SherClockHolmes/webpush-go"
)

type Preferences struct {
	QuietStart    int      `json:"quietStart"`
	QuietEnd      int      `json:"quietEnd"`
	Timezone      string   `json:"timezone"`
	MutedProjects []string `json:"mutedProjects"`
	Digest        bool     `json:"digest"`
}

func validService(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || len(endpoint) > 4096 {
		return false
	}
	host := u.Hostname()
	return host == "fcm.googleapis.com" || host == "web.push.apple.com" || strings.HasSuffix(host, ".push.apple.com") || host == "updates.push.services.mozilla.com" || strings.HasSuffix(host, ".notify.windows.com")
}
func subscribe(d *device, r *http.Request) error {
	if d.Kind != "browser" {
		return denied
	}
	var input struct {
		Subscription *push.Subscription
		Prefs        Preferences
	}
	if err := decode(r, &input); err != nil {
		return err
	}
	if input.Subscription != nil {
		if !validService(input.Subscription.Endpoint) {
			return &problem{400, "Unsupported notification service."}
		}
		p := input.Prefs
		if _, err := time.LoadLocation(p.Timezone); err != nil || p.QuietStart < 0 || p.QuietStart > 23 || p.QuietEnd < 0 || p.QuietEnd > 23 {
			return invalid
		}
	}
	d.Subscription = input.Subscription
	d.Prefs = input.Prefs
	return nil
}

func (p Preferences) next(t time.Time, digest bool) (time.Time, error) {
	zone, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return t, err
	}
	t = t.In(zone)
	if digest {
		morning := time.Date(t.Year(), t.Month(), t.Day(), 8, 0, 0, 0, zone)
		if !morning.After(t) {
			morning = morning.AddDate(0, 0, 1)
		}
		t = morning
	}
	a, b := p.QuietStart, p.QuietEnd
	hour := t.Hour()
	if a < b && hour >= a && hour < b || a > b && (hour >= a || hour < b) {
		day := t.Day()
		if hour >= b {
			day++
		}
		t = time.Date(t.Year(), t.Month(), day, b, 0, 0, 0, zone)
	}
	return t, nil
}

func queueNotice(tx *sql.Tx, d *device, e event) error {
	if d.Subscription == nil || slices.Contains(d.Prefs.MutedProjects, e.Project) {
		return nil
	}
	digest := false
	switch e.Kind {
	case "decision", "ask", "message", "delegate", "reply", "error":
	case "result", "dispatch":
		if !d.Prefs.Digest {
			return nil
		}
		digest = true
	default:
		return nil
	}
	due, err := d.Prefs.next(time.Now(), digest)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO notices(id,due,device,digest) VALUES(?,?,?,?)", e.ID, due.UnixMilli(), d.ID, digest)
	return err
}

var errPushSend = errors.New("could not send notification")

type pushStatus int

func (s pushStatus) Error() string { return fmt.Sprintf("push service returned %d", s) }

func (h *Hub) notify(id, msgID string, digest bool) error {
	var sub *push.Subscription
	var dispatch bool
	err := h.transaction(func(tx *sql.Tx) error {
		if err := checkEnabled(tx); err != nil {
			return err
		}
		d, err := get(tx, id)
		if err != nil {
			return err
		}
		if d.Status != "active" || d.Subscription == nil {
			return denied
		}
		if msgID != "" {
			var p packet
			var raw string
			if err := tx.QueryRow("SELECT packet FROM events WHERE id=? AND expires>?", msgID, now()).Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal([]byte(raw), &p); err != nil {
				return err
			}
			src, err := get(tx, p.From)
			if err != nil {
				return err
			}
			if !p.allowed(src, d) || slices.Contains(d.Prefs.MutedProjects, p.Project) || digest && !d.Prefs.Digest {
				return denied
			}
		}
		dispatch = d.Dispatch
		sub = d.Subscription
		return nil
	})
	if err != nil {
		return err
	}
	if !validService(sub.Endpoint) {
		return invalid
	}
	body := "New inbox activity."
	if msgID == "" {
		body = "Notifications are on."
	} else if digest {
		body = "Your daily summary is ready."
	}
	payload := map[string]string{"title": "Switchboard", "body": body, "url": "/", "tag": "switchboard"}
	if dispatch {
		payload = map[string]string{"title": "Dispatch", "body": "New inbox activity.", "url": "/dispatch/", "tag": "dispatch"}
	}
	message, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	contact := h.config.Email
	if contact == "" {
		contact = h.config.URL
	}
	res, err := push.SendNotificationWithContext(context.Background(), message, sub, &push.Options{TTL: 3600, Subscriber: contact, VAPIDPublicKey: h.public, VAPIDPrivateKey: h.private, HTTPClient: client})
	if err != nil {
		return errPushSend
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return pushStatus(res.StatusCode)
	}
	return nil
}

func (h *Hub) flush() error {
	for range 20 {
		var id, key string
		var digest bool
		err := h.transaction(func(tx *sql.Tx) error {
			if err := checkEnabled(tx); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM notices WHERE NOT EXISTS(SELECT 1 FROM events WHERE events.id=notices.id)"); err != nil {
				return err
			}
			if err := tx.QueryRow("SELECT device,id,digest FROM notices WHERE due<=? ORDER BY due LIMIT 1", now()).Scan(&id, &key, &digest); err != nil {
				return err
			}
			_, err := tx.Exec("DELETE FROM notices WHERE id=? OR (device=? AND digest=1 AND ? AND due<=?)", key, id, digest, now())
			return err
		})
		if errors.Is(err, sql.ErrNoRows) || err == lockdown {
			return nil
		}
		if err != nil {
			return err
		}
		if err = h.notify(id, key, digest); err != nil && err != denied {
			h.logFailure("push", err)
		}
	}
	return nil
}
func (h *Hub) Maintain(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	last := time.Time{}
	lastLog := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-tick.C:
			if t.Sub(lastLog) >= time.Minute {
				if err := h.flushLogs(); err != nil {
					h.logFailure("denial summary", err)
				}
				lastLog = t
			}
			if t.Sub(last) >= time.Minute {
				if err := h.clean(); err != nil {
					h.logFailure("cleanup", err)
				}
				last = t
			}
			if err := h.flush(); err != nil {
				h.logFailure("push queue", err)
			}
		}
	}
}
