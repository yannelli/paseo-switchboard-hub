package hub

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// The revision stays server-side. A global policy signal or another device's
// activity must not produce even a refresh hint on an unaffected phone.
type dispatchStamp struct {
	id, host, candidate, version string
	subscribed                   bool
}

func (h *Hub) dispatchStamp(r *http.Request) (dispatchStamp, time.Duration, error) {
	var stamp dispatchStamp
	delay := 5 * time.Second
	err := h.transaction(func(tx *sql.Tx) error {
		if err := checkEnabled(tx); err != nil {
			return err
		}
		d, err := h.dispatchIdentity(tx, r, false)
		if err != nil {
			return err
		}
		view, err := h.dispatchBrowser(tx, d, dispatchRead{})
		if err != nil {
			return err
		}
		stamp.id = d.ID
		stamp.host, _ = view["host"].(string)
		stamp.version, _ = view["version"].(string)
		stamp.candidate, _ = view["candidate"].(string)
		stamp.subscribed = d.Subscription != nil
		for _, id := range []string{stamp.host, stamp.candidate} {
			if lease := h.dispatch[id]; lease != nil {
				delay = min(delay, time.Until(time.UnixMilli(lease.until)))
			}
		}
		if d.seenDue {
			return d.save(tx)
		}
		return nil
	})
	return stamp, delay, err
}

func (h *Hub) watchDispatch(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != h.config.URL {
		http.Error(w, "Wrong origin.", 403)
		return
	}
	initial, _, err := h.dispatchStamp(r)
	if err != nil {
		var p *problem
		if errors.As(err, &p) {
			http.Error(w, p.msg, p.code)
		} else {
			h.logFailure("Dispatch watch", err)
			http.Error(w, "Unavailable.", 500)
		}
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(128)
	closed := c.CloseRead(r.Context())
	hints, stop := h.listen(initial.id)
	defer stop()
	var last dispatchStamp
	heartbeat := time.Now()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		// Re-read after subscribing to cover a change during the handshake.
		stamp, delay, err := h.dispatchStamp(r)
		if err != nil || stamp.id != initial.id {
			code := websocket.StatusPolicyViolation
			if errors.Is(err, unauthorized) {
				code = 4001
			}
			c.Close(code, "Session ended")
			return
		}
		if stamp != last || !time.Now().Before(heartbeat) {
			message := "alive"
			if stamp != last {
				message = "refresh"
			}
			ctx, cancel := context.WithTimeout(closed, 3*time.Second)
			err = c.Write(ctx, websocket.MessageText, []byte(message))
			cancel()
			if err != nil {
				return
			}
			last = stamp
			heartbeat = time.Now().Add(5 * time.Second)
		}
		timer.Reset(min(delay, time.Until(heartbeat)))
		select {
		case <-closed.Done():
			return
		case <-hints:
		case <-timer.C:
		}
	}
}
