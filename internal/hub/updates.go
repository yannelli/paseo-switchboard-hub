package hub

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const updateSchema = `
CREATE TABLE IF NOT EXISTS update_nodes (
 id TEXT PRIMARY KEY, version TEXT NOT NULL, boot TEXT NOT NULL, platform TEXT NOT NULL,
 enrollment TEXT DEFAULT '', seen INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS rollout (id INTEGER PRIMARY KEY, data TEXT NOT NULL);
`

type updateView struct {
	Version, Platform, Phase, Latest, Operation string
	Enrolled, Canary                            bool
	Seen, Expires                               int64
}
type updateJob struct {
	ID, Enrollment, Token, Phase, Latest, Boot string
	Deadline                                   int64
}
type rollout struct {
	Actor, Operation, Digest string
	Expires                  int64
	Jobs                     []updateJob
}

func (b *rollout) save(tx *sql.Tx) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO rollout VALUES(1,?)", string(data))
	return err
}

func (b *rollout) active() *updateJob {
	for i := range b.Jobs {
		switch b.Jobs[i].Phase {
		case "queued", "checking", "verifying", "backup", "health", "stopping":
			return &b.Jobs[i]
		}
	}
	return nil
}

func (b *rollout) stop(reason string) {
	for i := range b.Jobs {
		if b.Jobs[i].Phase == "queued" {
			b.Jobs[i].Phase = reason
		}
	}
}

func loadRollout(tx *sql.Tx) (rollout, error) {
	var b rollout
	var data string
	err := tx.QueryRow("SELECT data FROM rollout WHERE id=1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	if err = json.Unmarshal([]byte(data), &b); err != nil {
		return b, err
	}
	if j := b.active(); j != nil && (now() >= b.Expires || j.Deadline != 0 && now() >= j.Deadline) {
		if j.Phase != "queued" {
			j.Phase = "timeout"
		}
		b.stop("expired")
		return b, b.save(tx)
	}
	return b, nil
}

// Revocation can race a local swap. Reserve its lease until expiry even if
// the host is no longer allowed to report rollback.
func (b *rollout) interrupt(j *updateJob) {
	switch j.Phase {
	case "backup", "health", "stopping":
		j.Phase = "stopping"
	default:
		j.Phase = "stopped"
	}
	b.stop("stopped")
}

func interruptUpdates(tx *sql.Tx, id string, all bool) error {
	b, err := loadRollout(tx)
	if err != nil {
		return err
	}
	for _, j := range b.Jobs {
		if all || b.Actor == id || j.ID == id {
			if a := b.active(); a != nil {
				b.interrupt(a)
				return b.save(tx)
			}
			break
		}
	}
	return nil
}

func updateViews(tx *sql.Tx) (map[string]updateView, error) {
	out := map[string]updateView{}
	rows, err := tx.Query("SELECT id,version,platform,enrollment!='',seen FROM update_nodes")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v updateView
		if err = rows.Scan(&id, &v.Version, &v.Platform, &v.Enrolled, &v.Seen); err != nil {
			return nil, err
		}
		out[id] = v
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	b, err := loadRollout(tx)
	if err != nil {
		return nil, err
	}
	for i, j := range b.Jobs {
		v := out[j.ID]
		v.Operation, v.Phase, v.Latest = b.Operation, j.Phase, j.Latest
		v.Canary = i == 0 && b.Operation == "install" && j.Deadline != 0
		v.Expires = b.Expires
		if j.Deadline != 0 {
			v.Expires = j.Deadline
		}
		out[j.ID] = v
	}
	return out, nil
}

var updateConflict = &problem{409, "Refresh update status."}

func (h *Hub) scheduleUpdate(m *management) (any, error) {
	err := h.transaction(func(tx *sql.Tx) error {
		actor, err := m.authorize(h, tx)
		if err != nil {
			return err
		}
		if err = checkEnabled(tx); err != nil {
			return err
		}
		if m.ID != "" || m.Value != "" || m.Project != "" || len(m.Nodes) > 256 {
			return invalid
		}
		b, err := loadRollout(tx)
		if err != nil {
			return err
		}
		if m.Action == "update-stop" {
			if len(m.Nodes) != 0 || b.active() == nil {
				return invalid
			}
			b.stop("stopped") // Never interrupt an atomic local replacement.
		} else {
			if b.active() != nil {
				return updateConflict
			}
			if len(m.Nodes) == 0 {
				return invalid
			}
			b = rollout{Actor: actor.ID, Operation: "check", Expires: now() + time.Hour.Milliseconds()*24}
			if m.Action == "update-install" {
				b.Operation = "install"
			}
			seen := map[string]bool{}
			for _, id := range m.Nodes {
				if _, ok := seen[id]; ok {
					return invalid
				}
				d, e := get(tx, id)
				if e != nil {
					return e
				}
				if d.Kind != "host" || d.Status != "active" {
					return denied
				}
				var enrollment string
				e = tx.QueryRow("SELECT enrollment FROM update_nodes WHERE id=? AND platform IN ('linux','darwin','win32') AND enrollment!=''", id).Scan(&enrollment)
				if errors.Is(e, sql.ErrNoRows) {
					return updateConflict
				}
				if e != nil {
					return e
				}
				seen[id] = true
				b.Jobs = append(b.Jobs, updateJob{ID: id, Enrollment: enrollment, Token: fresh(), Phase: "queued"})
			}
		}
		if err = b.save(tx); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE policy SET revision=revision+1"); err != nil {
			return err
		}
		return audit(tx, fmt.Sprintf("%s: %s (%d nodes)", actor.Name, m.Action, len(b.Jobs)))
	})
	return map[string]string{"message": "Update queue changed."}, err
}
