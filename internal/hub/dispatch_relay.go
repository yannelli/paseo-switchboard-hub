package hub

import (
	"database/sql"
	"encoding/base64"
	"time"
)

// Latest board only. No durable inbox, queued offline writes or project fan-out.
// Access to leases is serialized by the Hub's single database connection.
type dispatchLease struct {
	phone, version, board, edit string
	until, editUntil            int64
}
type dispatchUpload struct {
	Fingerprint, Version, Board string
	Notify                      bool
}
type dispatchRead struct {
	Host, Version, Edit string
}

func (h *Hub) expireDispatch() {
	for id, route := range h.dispatch {
		if route.until <= now() {
			delete(h.dispatch, id)
			h.signal(route.phone)
		}
	}
}

func dispatchAllowed(host, phone *device) bool {
	return host.Kind == "host" && host.Status == "active" && phone.Kind == "browser" && phone.Dispatch && phone.Master && phone.Status == "active" && !host.Blocked[phone.ID] && !phone.Blocked[host.ID]
}

func sealed(data string) bool {
	raw, err := base64.StdEncoding.DecodeString(data)
	return err == nil && len(raw) > 28
}

func (h *Hub) dispatchHost(tx *sql.Tx, host *device, v dispatchUpload) (any, string, error) {
	h.expireDispatch()
	before := h.dispatch[host.ID]
	var version string
	if before != nil {
		version = before.version
	}
	defer func() {
		after := h.dispatch[host.ID]
		if before != nil && before != after {
			h.signal(before.phone)
		}
		if after != nil && (before != after || version != after.version) {
			h.signal(after.phone)
		}
	}()
	if v.Fingerprint == "" {
		delete(h.dispatch, host.ID)
		return nil, "", nil
	}
	devices, err := list(tx)
	if err != nil {
		return nil, "", err
	}
	var phone *device
	for _, d := range devices {
		if dispatchAllowed(host, d) && digest(d.Key) == v.Fingerprint {
			phone = d
			break
		}
	}
	if phone == nil {
		delete(h.dispatch, host.ID)
		return nil, "", denied
	}
	if h.dispatch == nil {
		h.dispatch = make(map[string]*dispatchLease)
	}
	route := h.dispatch[host.ID]
	if route == nil || route.phone != phone.ID {
		route = &dispatchLease{phone: phone.ID}
		h.dispatch[host.ID] = route
	}
	if phone.DispatchHost != host.ID {
		route.until = now() + (12 * time.Second).Milliseconds()
		return map[string]string{}, "", nil
	}
	var notify string
	if v.Board != "" {
		if !opaque.MatchString(v.Version) || !sealed(v.Board) {
			return nil, "", invalid
		}
		if v.Notify && v.Version != route.version && phone.Subscription != nil {
			notify = phone.ID
		}
		route.board, route.version = v.Board, v.Version
	}
	route.until = now() + (12 * time.Second).Milliseconds()
	out := map[string]string{"key": phone.Key, "version": route.version}
	if route.edit != "" {
		if route.editUntil > now() && phone.UnlockUntil > now() && phone.UnlockHash != "" {
			out["edit"] = route.edit
		}
		route.edit = ""
	}
	return out, notify, nil
}

func (h *Hub) dispatchBrowser(tx *sql.Tx, phone *device, v dispatchRead) (map[string]any, error) {
	h.expireDispatch()
	out := map[string]any{"vapid": h.public, "subscribed": phone.Subscription != nil, "fingerprint": digest(phone.Key)}
	for id, route := range h.dispatch {
		if route.phone != phone.ID || v.Host != "" && v.Host != id || phone.DispatchHost != "" && phone.DispatchHost != id {
			continue
		}
		host, err := get(tx, id)
		if err != nil {
			return nil, err
		}
		if !dispatchAllowed(host, phone) {
			continue
		}
		if phone.DispatchHost == "" {
			if v.Edit != "" {
				return nil, denied
			}
			out["candidate"], out["name"], out["verify"] = id, host.Name, digest(host.Key)
			return out, nil
		}
		if route.board == "" {
			continue
		}
		if v.Edit != "" {
			if v.Host != id || !sealed(v.Edit) {
				return nil, invalid
			}
			if v.Version != route.version || route.edit != "" && route.editUntil > now() {
				return nil, &problem{409, "Board changed. Review and retry."}
			}
			route.edit, route.editUntil = v.Edit, now()+8000
		}
		out["host"], out["name"], out["key"], out["version"] = id, host.Name, host.Key, route.version
		if v.Version != route.version {
			out["board"] = route.board
		}
		return out, nil
	}
	if v.Edit != "" {
		return nil, denied
	}
	return out, nil
}
