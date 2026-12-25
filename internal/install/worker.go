package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/update"
)

type worker struct {
	tools, home string
	owner       enrollment
	cli         func(context.Context, ...string) ([]byte, error)
	transport   http.RoundTripper
}

var jobID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

func (w *worker) send(ctx context.Context, p pairing, r update.Report) (update.Reply, error) {
	var out update.Reply
	r.Enrollment = w.owner.Generation
	raw, err := json.Marshal(r)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.URL+"/api/update-poll", bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Token)
	client := http.Client{Transport: w.transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return out, fmt.Errorf("hub update poll HTTP %d; check pairing and hub version", res.StatusCode)
	}
	d := json.NewDecoder(io.LimitReader(res.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(&struct{}{}) != io.EOF {
		return out, errors.New("invalid hub reply")
	}
	return out, nil
}

func (w *worker) report(ctx context.Context, r update.Report) (update.Reply, error) {
	p, err := w.authorize()
	if err != nil {
		return update.Reply{}, err
	}
	return w.send(ctx, p, r)
}

func (w *worker) tick() error {
	ctx := context.Background()
	j, err := w.report(ctx, update.Report{})
	if err != nil || j.Job == "" {
		return err
	}
	left := time.Until(time.UnixMilli(j.Expires))
	if !jobID.MatchString(j.Job) || j.Operation != "check" && j.Operation != "install" || left <= 0 || left > 11*time.Minute {
		return errors.New("invalid or expired update claim")
	}
	ctx, cancel := context.WithDeadline(ctx, time.UnixMilli(j.Expires))
	defer cancel()
	phase, err := w.apply(ctx, j)
	if phase == "" {
		return err
	}
	_, ack := w.report(ctx, update.Report{Job: j.Job, Phase: phase})
	return errors.Join(err, ack)
}

func (w *worker) hubReady(ctx context.Context, version string) error {
	release, err := latestAsset(ctx, w.transport, hubURL, hubRoot, "switchboard-setup.zip", 512<<20)
	if err != nil {
		return err
	}
	if !update.Stable.MatchString(version) || newer(release.version, version) {
		return errors.New("upgrade the hub first")
	}
	client := http.Client{Transport: w.transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.owner.URL+"/health", nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return errors.New("hub health check failed")
	}
	return nil
}

func (w *worker) apply(ctx context.Context, j update.Reply) (string, error) {
	current, err := w.managed()
	if err != nil || current != j.Version || j.Boot == "" {
		return "unmanaged", errors.Join(err, unmanaged)
	}
	if err = w.registered(true); err != nil {
		return "unmanaged", err
	}
	if j.Operation == "install" {
		if err = w.hubReady(ctx, j.Hub); err != nil {
			return "hub-first", err
		}
	}
	r, err := latestPlugin(ctx, w.transport)
	if err != nil {
		return "metadata", err
	}
	phase := "verifying"
	if j.Operation == "check" {
		phase = "checked"
	} else if r.version == current {
		phase = "current"
	} else if !newer(r.version, current) {
		return "metadata", errors.New("refusing downgrade")
	}
	if _, err = w.report(ctx, update.Report{Job: j.Job, Phase: phase, Latest: r.version, Digest: r.digest}); err != nil {
		return "failed", err
	}
	if phase != "verifying" {
		return "", nil
	}
	if err = os.Mkdir(w.active(), 0700); err != nil {
		return "repair", err
	}
	if err = r.stage(ctx, w.transport, w.active()); err != nil {
		return "integrity", errors.Join(err, os.RemoveAll(w.active()))
	}
	if err = checkTree(filepath.Join(w.active(), pluginID)); err != nil {
		return "integrity", errors.Join(err, os.RemoveAll(w.active()))
	}
	if err = w.registered(true); err != nil {
		return "unmanaged", errors.Join(err, os.RemoveAll(w.active()))
	}
	v, err := w.managed()
	if err != nil || v != current {
		return "unmanaged", errors.Join(err, unmanaged, os.RemoveAll(w.active()))
	}
	if _, err = w.report(ctx, update.Report{Job: j.Job, Phase: "backup"}); err != nil {
		return "failed", errors.Join(err, os.RemoveAll(w.active()))
	}
	if _, err = w.authorize(); err != nil || time.Until(time.UnixMilli(j.Expires)) < 2*time.Minute {
		return "failed", errors.Join(err, errors.New("update not authorized or too near expiry"), os.RemoveAll(w.active()))
	}
	return w.activate(ctx, j, r.version)
}
