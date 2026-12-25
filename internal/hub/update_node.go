package hub

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

func nodeUpdate(tx *sql.Tx, d *device, op string, r *http.Request) (any, error) {
	if d.Kind != "host" {
		return nil, denied
	}
	if op == "update-version" {
		var v update.Version
		if decode(r, &v) != nil || !update.Stable.MatchString(v.Version) || !opaque.MatchString(v.Boot) ||
			v.Platform != "linux" && v.Platform != "darwin" && v.Platform != "win32" && v.Platform != "manual" {
			return nil, invalid
		}
		_, err := tx.Exec(`INSERT INTO update_nodes(id,version,boot,platform) VALUES(?,?,?,?)
   ON CONFLICT(id) DO UPDATE SET version=excluded.version,boot=excluded.boot,platform=excluded.platform,
   enrollment=CASE WHEN excluded.platform=update_nodes.platform AND excluded.platform!='manual' THEN enrollment ELSE '' END`, d.ID, v.Version, v.Boot, v.Platform)
		return nil, err
	}
	var p update.Report
	if decode(r, &p) != nil || !opaque.MatchString(p.Enrollment) {
		return nil, invalid
	}
	out := update.Reply{Hub: Version}
	var epoch string
	err := tx.QueryRow("SELECT version,boot,enrollment FROM update_nodes WHERE id=? AND platform IN ('linux','darwin','win32')", d.ID).Scan(&out.Version, &out.Boot, &epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, denied
	}
	if err != nil {
		return nil, err
	}
	b, err := loadRollout(tx)
	if err != nil {
		return nil, err
	}
	j := b.active()
	if p.Job == "" {
		if p.Latest != "" || p.Digest != "" || p.Phase != "" && p.Phase != "disabled" {
			return nil, invalid
		}
		next := p.Enrollment
		if p.Phase == "disabled" {
			if epoch != next {
				return nil, denied
			}
			next = ""
		}
		if _, err = tx.Exec("UPDATE update_nodes SET enrollment=?,seen=? WHERE id=?", next, now(), d.ID); err != nil {
			return nil, err
		}
		if j == nil {
			return out, nil
		}
		// Promote the first ready host only while no lease is outstanding.
		// A disconnected host must not block the rest of the queue.
		for i := range b.Jobs {
			candidate := &b.Jobs[i]
			if candidate.ID != d.ID || (candidate.Phase != "queued" && candidate != j) {
				continue
			}
			if candidate.Enrollment != next {
				b.interrupt(candidate)
				return out, b.save(tx)
			}
			if j.Phase != "queued" {
				return out, nil
			}
			*j, *candidate = *candidate, *j
			break
		}
		if j.ID != d.ID {
			return out, nil
		}
	} else if j == nil || j.ID != d.ID || j.Token != p.Job || j.Enrollment != p.Enrollment || epoch != p.Enrollment {
		return nil, updateConflict
	}
	actor, err := get(tx, b.Actor)
	if err != nil {
		return nil, err
	}
	if actor.Kind != "host" || actor.Status != "active" || !actor.Admin {
		return nil, denied
	}
	if p.Phase == "probe" && p.Job != "" && p.Latest == "" && p.Digest == "" && j.Phase == "health" {
		return out, nil
	}
	if p.Job == "" {
		j.Phase = "checking"
		j.Boot = out.Boot
		j.Deadline = min(b.Expires, now()+10*time.Minute.Milliseconds())
		out.Job, out.Operation, out.Expires = j.Token, b.Operation, j.Deadline
	} else if err = b.progress(j, p, out); err != nil {
		return nil, err
	}
	if err = audit(tx, d.Name+": "+b.Operation+" "+j.Phase); err != nil {
		return nil, err
	}
	return out, b.save(tx)
}

func (b *rollout) progress(j *updateJob, p update.Report, v update.Reply) error {
	if j.Phase == "queued" || j.Phase == "stopping" {
		return invalid
	}
	switch p.Phase {
	case "hub-first", "metadata", "integrity", "unmanaged", "failed", "rollback", "repair":
		if p.Latest != "" || p.Digest != "" {
			return invalid
		}
		b.stop("stopped")
	case "checked", "current", "verifying":
		if j.Phase != "checking" || !update.Stable.MatchString(p.Latest) || !update.Digest.MatchString(p.Digest) {
			return invalid
		}
		if (p.Phase == "checked") != (b.Operation == "check") || p.Phase == "current" && p.Latest != v.Version {
			return invalid
		}
		if b.Operation == "install" {
			// A different latest build needs a new canary. No artifact selector goes to the node.
			if b.Digest != "" && b.Digest != p.Digest {
				return updateConflict
			}
			b.Digest = p.Digest
		}
		j.Latest = p.Latest
	case "backup", "health", "updated":
		if p.Latest != "" || p.Digest != "" || map[string]string{"backup": "verifying", "health": "backup", "updated": "health"}[p.Phase] != j.Phase {
			return invalid
		}
		if p.Phase == "updated" && (v.Version != j.Latest || j.Boot == v.Boot) {
			return updateConflict
		}
	default:
		return invalid
	}
	j.Phase = p.Phase
	return nil
}
