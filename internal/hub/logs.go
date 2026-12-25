package hub

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ncruces/go-sqlite3"
)

const (
	auditLimit = 5000
	lineLimit  = 256
	groupLimit = 32
	trimAudit  = "DELETE FROM audit WHERE seq <= (SELECT max(seq) FROM audit) - ?"
)

func logLine(s string) string {
	if len(s) > lineLimit {
		s = s[:lineLimit]
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}

func audit(tx *sql.Tx, line string) error {
	line = logLine(time.Now().UTC().Format(time.RFC3339) + " " + line)
	if _, err := tx.Exec("INSERT INTO audit(line) VALUES(?)", line); err != nil {
		return err
	}
	_, err := tx.Exec(trimAudit, auditLimit)
	return err
}

// Only noise is grouped. Access changes always call audit in the original transaction.
type hubLogs struct {
	mu       sync.Mutex
	denials  map[string]uint64
	failures map[string]uint64
}

func group(counts map[string]uint64, line, overflow string) string {
	if _, ok := counts[line]; !ok && len(counts) >= groupLimit {
		return overflow
	}
	return line
}

func (h *Hub) logDenial(op, actor string) error {
	l := &h.logs
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.denials == nil {
		l.denials = make(map[string]uint64)
	}
	line := group(l.denials, logLine("Denied "+op+" by "+actor), "Denied other operations")
	if _, ok := l.denials[line]; ok {
		l.denials[line]++
		return nil
	}
	l.denials[line] = 0
	err := h.transaction(func(tx *sql.Tx) error { return audit(tx, line) })
	if err != nil {
		l.denials[line]++
	}
	return err
}

// Error text can contain URLs, payloads and credentials. Only expose safe codes and types.
func failureReason(err error) string {
	var code sqlite3.ExtendedErrorCode
	var status pushStatus
	switch {
	case errors.As(err, &code):
		return fmt.Sprintf("SQLite %d (%s)", code, code.Error())
	case errors.As(err, &status):
		return status.Error()
	case errors.Is(err, errPushSend):
		return errPushSend.Error()
	case errors.Is(err, sql.ErrNoRows):
		return "row not found"
	default:
		return fmt.Sprintf("%T", err)
	}
}

type serverLog struct{ hub *Hub }

// HTTPErrorLog groups server errors without forwarding request data or panic values.
func (h *Hub) HTTPErrorLog() *log.Logger { return log.New(serverLog{h}, "", 0) }

func (w serverLog) Write(p []byte) (int, error) {
	line := "HTTP server error"
	switch {
	case bytes.HasPrefix(p, []byte("http: TLS handshake error")):
		line = "TLS handshake failed"
	case bytes.HasPrefix(p, []byte("http: panic serving")):
		line = "HTTP handler panic"
	}
	w.hub.logMessage(line)
	return len(p), nil
}

func (h *Hub) logFailure(source string, err error) {
	h.logMessage(logLine(source + " failed: " + failureReason(err)))
}

func (h *Hub) logMessage(line string) {
	l := &h.logs
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failures == nil {
		l.failures = make(map[string]uint64)
	}
	line = group(l.failures, line, "Other hub errors")
	if _, ok := l.failures[line]; ok {
		l.failures[line]++
		return
	}
	l.failures[line] = 0
	log.Print(line)
}

func (h *Hub) flushLogs() error {
	l := &h.logs
	l.mu.Lock()
	defer l.mu.Unlock()
	for line, count := range l.failures {
		if count > 0 {
			log.Print(logLine(fmt.Sprintf("%d more: %s", count, line)))
		}
	}
	clear(l.failures)
	if len(l.denials) == 0 {
		return nil
	}
	err := h.transaction(func(tx *sql.Tx) error {
		for line, count := range l.denials {
			if count > 0 {
				if err := audit(tx, fmt.Sprintf("%d more: %s", count, line)); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil {
		clear(l.denials)
	}
	return err
}
