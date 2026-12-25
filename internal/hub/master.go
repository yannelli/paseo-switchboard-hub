package hub

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
)

const masterSchema string = `
CREATE TABLE IF NOT EXISTS master_passkey (id INTEGER PRIMARY KEY CHECK(id=1), data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS master_ceremonies (id TEXT PRIMARY KEY, enroll INTEGER NOT NULL, expires INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS master_proofs (hash TEXT PRIMARY KEY, expires INTEGER NOT NULL);
`

const masterTimeout = 2 * time.Minute

var masterCode = regexp.MustCompile(`^[0-9]{8}$`)

type masterOwner struct {
	ID         []byte
	Credential *wa.Credential
}

func (m *masterOwner) WebAuthnID() []byte          { return m.ID }
func (m *masterOwner) WebAuthnName() string        { return "Switchboard owner" }
func (m *masterOwner) WebAuthnDisplayName() string { return m.WebAuthnName() }
func (m *masterOwner) WebAuthnCredentials() []wa.Credential {
	if m.Credential == nil {
		return nil
	}
	return []wa.Credential{*m.Credential}
}

func hasMaster(tx *sql.Tx) (bool, error) {
	var exists bool
	err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM master_passkey)").Scan(&exists)
	return exists, err
}

func clearMasterSessions(tx *sql.Tx) error {
	_, err := tx.Exec("DELETE FROM master_ceremonies; DELETE FROM master_proofs;")
	return err
}

func removeMaster(tx *sql.Tx) error {
	if err := clearMasterSessions(tx); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM master_passkey")
	return err
}

func consumeMaster(tx *sql.Tx, proof string) error {
	if err := checkEnabled(tx); err != nil {
		return err
	}
	var used string
	err := tx.QueryRow("DELETE FROM master_proofs WHERE hash=? AND expires>? RETURNING hash", hash(proof), now()).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return denied
	}
	return err
}

func (h *Hub) master(tx *sql.Tx, op string, r *http.Request) (any, error) {
	if err := checkEnabled(tx); err != nil {
		return nil, err
	}
	if h.auth == nil || h.origin.Scheme != "https" && !(h.origin.Scheme == "http" && h.origin.Hostname() == "localhost") {
		return nil, &problem{400, "Passkeys require a hostname. Use localhost or an HTTPS domain."}
	}
	begin := op == "master-register" || op == "master-login"
	if !begin && op != "master-enroll" && op != "master-finish" {
		return nil, invalid
	}
	if begin && !h.rate() {
		return nil, &problem{429, "Wait a minute before trying again."}
	}
	enroll := op == "master-register" || op == "master-enroll"
	var owner masterOwner
	var data []byte
	err := tx.QueryRow("SELECT data FROM master_passkey WHERE id=1").Scan(&data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if enroll != errors.Is(err, sql.ErrNoRows) {
		return nil, denied
	}
	if !enroll {
		if err := json.Unmarshal(data, &owner); err != nil {
			return nil, err
		}
	}
	if begin {
		return h.beginMaster(tx, &owner, enroll, r)
	}
	return h.finishMaster(tx, &owner, enroll, r)
}

func (h *Hub) beginMaster(tx *sql.Tx, owner *masterOwner, enroll bool, r *http.Request) (any, error) {
	var session *wa.SessionData
	var publicKey any
	if enroll {
		var v struct{ Code string }
		if err := decode(r, &v); err != nil || !masterCode.MatchString(v.Code) {
			return nil, invalid
		}
		var used string
		err := tx.QueryRow("DELETE FROM invites WHERE hash=? AND expires>? RETURNING hash", hash("master:"+v.Code), now()).Scan(&used)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, &problem{400, "Code expired or invalid."}
		}
		if err != nil {
			return nil, err
		}
		if err := clearMasterSessions(tx); err != nil {
			return nil, err
		}
		owner.ID = []byte(fresh())
		options, s, err := h.auth.BeginRegistration(owner, wa.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
		if err != nil {
			return nil, err
		}
		options.Response.Timeout = int(masterTimeout.Milliseconds())
		publicKey, session = options.Response, s
	} else {
		if r.ContentLength != 0 && decode(r, &struct{}{}) != nil {
			return nil, invalid
		}
		if _, err := tx.Exec("DELETE FROM master_ceremonies WHERE expires<=?", now()); err != nil {
			return nil, err
		}
		if _, err := tx.Exec("DELETE FROM master_proofs WHERE expires<=?", now()); err != nil {
			return nil, err
		}
		options, s, err := h.auth.BeginLogin(owner, wa.WithUserVerification(protocol.VerificationRequired))
		if err != nil {
			return nil, err
		}
		options.Response.Timeout = int(masterTimeout.Milliseconds())
		publicKey, session = options.Response, s
	}
	session.Expires = time.Now().Add(masterTimeout)
	data, err := json.Marshal(session)
	if err != nil {
		return nil, err
	}
	id := fresh()
	if _, err = tx.Exec("INSERT INTO master_ceremonies VALUES(?,?,?,?)", id, enroll, session.Expires.UnixMilli(), string(data)); err != nil {
		return nil, err
	}
	return map[string]any{"ceremony": id, "publicKey": publicKey}, nil
}

func (h *Hub) finishMaster(tx *sql.Tx, owner *masterOwner, enroll bool, r *http.Request) (any, error) {
	var v struct {
		Ceremony   string
		Credential json.RawMessage
	}
	if err := decode(r, &v); err != nil {
		return nil, err
	}
	var data []byte
	err := tx.QueryRow("DELETE FROM master_ceremonies WHERE id=? AND enroll=? AND expires>? RETURNING data", v.Ceremony, enroll, now()).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, denied
	}
	if err != nil {
		return nil, err
	}
	var session wa.SessionData
	if err = json.Unmarshal(data, &session); err != nil {
		return nil, err
	}
	if enroll {
		owner.ID = session.UserID
		response, err := protocol.ParseCredentialCreationResponseBytes(v.Credential)
		if err != nil {
			return nil, denied
		}
		owner.Credential, err = h.auth.CreateCredential(owner, session, response)
		if err != nil {
			return nil, denied
		}
	} else {
		response, err := protocol.ParseCredentialRequestResponseBytes(v.Credential)
		if err != nil {
			return nil, denied
		}
		owner.Credential, err = h.auth.ValidateLogin(owner, session, response)
		if err != nil {
			return nil, denied
		}
	}
	if owner.Credential == nil || !owner.Credential.Flags.UserVerified || owner.Credential.Authenticator.CloneWarning {
		return nil, denied
	}
	data, err = json.Marshal(owner)
	if err != nil {
		return nil, err
	}
	if enroll {
		_, err = tx.Exec("INSERT INTO master_passkey VALUES(1,?)", string(data))
	} else {
		_, err = tx.Exec("UPDATE master_passkey SET data=? WHERE id=1", string(data))
	}
	if err != nil {
		return nil, err
	}
	proof := fresh() + fresh()
	if _, err = tx.Exec("INSERT INTO master_proofs VALUES(?,?)", hash(proof), now()+time.Minute.Milliseconds()); err != nil {
		return nil, err
	}
	return map[string]string{"proof": proof}, nil
}
