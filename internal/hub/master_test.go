package hub

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/yannelli/paseo-switchboard-hub/internal/console"
)

type masterBrowser struct {
	*Hub
	t            *testing.T
	key          ed25519.PrivateKey
	clientOrigin string
	flags        protocol.AuthenticatorFlags
	counter      uint32
	handle       string
}

type masterResult struct {
	Ceremony, Proof string
	PublicKey       struct {
		Challenge, UserVerification string
		User                        struct{ ID string }
		AuthenticatorSelection      struct{ ResidentKey, UserVerification string }
	}
}

func newMasterBrowser(t *testing.T) *masterBrowser {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &masterBrowser{Hub: openLogHub(t, t.TempDir()), t: t, key: key, clientOrigin: testHubURL,
		flags: protocol.FlagUserPresent | protocol.FlagUserVerified | protocol.FlagBackupEligible | protocol.FlagBackupState}
	return b
}

func (b *masterBrowser) exec(query string, args ...any) {
	b.t.Helper()
	if _, err := b.db.Exec(query, args...); err != nil {
		b.t.Fatal(err)
	}
}

func (b *masterBrowser) call(op string, body any, want int) masterResult {
	b.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	r := httptest.NewRequest("POST", testHubURL+"/api/master-"+op, bytes.NewReader(data))
	var result any
	err = b.transaction(func(tx *sql.Tx) error {
		var e error
		result, e = b.master(tx, "master-"+op, r)
		return e
	})
	if err != nil {
		var p *problem
		if !errors.As(err, &p) || p.code != want {
			b.t.Fatalf("master-%s: got %v, want %d", op, err, want)
		}
		return masterResult{}
	}
	if want != 200 {
		b.t.Fatalf("master-%s succeeded, want %d", op, want)
	}
	data, err = json.Marshal(result)
	if err != nil {
		b.t.Fatal(err)
	}
	var out masterResult
	if err := json.Unmarshal(data, &out); err != nil {
		b.t.Fatal(err)
	}
	if op == "login" || op == "register" {
		if out.Ceremony == "" || out.PublicKey.Challenge == "" || out.Proof != "" {
			b.t.Fatal("missing ceremony or premature proof")
		}
		if op == "login" && out.PublicKey.UserVerification != "required" {
			b.t.Fatal("optional login verification")
		}
		if op == "register" {
			selection := out.PublicKey.AuthenticatorSelection
			if selection.UserVerification != "required" || selection.ResidentKey != "required" {
				b.t.Fatal(selection)
			}
			b.handle = out.PublicKey.User.ID
		}
	} else if len(out.Proof) < 40 {
		b.t.Fatal("missing or short proof")
	}
	return out
}

func (b *masterBrowser) register(code string) masterResult {
	b.t.Helper()
	b.exec("INSERT INTO invites VALUES(?,?)", hash("master:"+code), now()+60000)
	return b.call("register", map[string]string{"code": code}, 200)
}

// Build the authenticator's wire response to exercise the actual WebAuthn verifier.
func (b *masterBrowser) response(start masterResult) map[string]any {
	b.t.Helper()
	id := []byte("owner-credential")
	encode := base64.RawURLEncoding.EncodeToString
	kind, flags := "webauthn.get", b.flags
	if start.PublicKey.User.ID != "" {
		kind, flags = "webauthn.create", flags|protocol.FlagAttestedCredentialData
	}
	client, err := json.Marshal(map[string]string{"type": kind, "origin": b.clientOrigin, "challenge": start.PublicKey.Challenge})
	if err != nil {
		b.t.Fatal(err)
	}
	response := map[string]string{"clientDataJSON": encode(client)}
	rp := sha256.Sum256([]byte(b.origin.Hostname()))
	auth := binary.BigEndian.AppendUint32(append(rp[:], byte(flags)), b.counter)
	if kind == "webauthn.create" {
		key, err := webauthncbor.Marshal(map[int]any{1: webauthncose.OctetKey, 3: webauthncose.AlgEdDSA,
			-1: webauthncose.Ed25519, -2: b.key.Public().(ed25519.PublicKey)})
		if err != nil {
			b.t.Fatal(err)
		}
		auth = append(auth, make([]byte, 16)...) // AAGUID
		auth = binary.BigEndian.AppendUint16(auth, uint16(len(id)))
		auth = append(append(auth, id...), key...)
		attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
		if err != nil {
			b.t.Fatal(err)
		}
		response["attestationObject"] = encode(attestation)
	} else {
		digest := sha256.Sum256(client)
		response["authenticatorData"] = encode(auth)
		response["signature"] = encode(ed25519.Sign(b.key, append(auth, digest[:]...)))
		response["userHandle"] = b.handle
	}
	credential := map[string]any{"id": encode(id), "rawId": encode(id), "type": "public-key", "response": response}
	return map[string]any{"ceremony": start.Ceremony, "credential": credential}
}

func (b *masterBrowser) consume(proof string, want error) {
	b.t.Helper()
	err := b.transaction(func(tx *sql.Tx) error { return consumeMaster(tx, proof) })
	if err != want {
		b.t.Fatalf("consume: got %v, want %v", err, want)
	}
}

func (b *masterBrowser) checkOwner(want bool) {
	b.t.Helper()
	var exists bool
	err := b.transaction(func(tx *sql.Tx) error {
		var e error
		exists, e = hasMaster(tx)
		return e
	})
	if err != nil || exists != want {
		b.t.Fatalf("hasMaster: got %t (%v), want %t", exists, err, want)
	}
}

func TestMasterSafeguards(t *testing.T) {
	b := newMasterBrowser(t)
	b.origin.Scheme = "http"
	b.call("register", map[string]string{"code": "00000000"}, 400)
	b.origin.Scheme = "https"
	for range 15 {
		b.call("register", map[string]string{"code": "00000000"}, 400)
	}
	b.call("register", map[string]string{"code": "00000000"}, 429)
}

func TestMasterSetup(t *testing.T) {
	b := newMasterBrowser(t)
	b.checkOwner(false)
	b.call("login", struct{}{}, 403)
	for _, prefix := range []string{"", "admin:"} {
		b.exec("INSERT INTO invites VALUES(?,?)", hash(prefix+"00000001"), now()+60000)
	}
	b.exec("INSERT INTO invites VALUES(?,?)", hash("master:00000001"), now()-1)
	b.exec("INSERT INTO invites VALUES(?,?)", hash("master:1234567a"), now()+60000)
	for _, code := range []string{"00000001", "1234567a", "1234567"} {
		b.call("register", map[string]string{"code": code}, 400)
	}
	old := b.response(b.register("01234567"))
	b.call("register", map[string]string{"code": "01234567"}, 400)
	start := b.register("12345678")
	b.call("enroll", old, 403)
	b.flags &^= protocol.FlagUserVerified
	b.call("enroll", b.response(start), 403)
	b.flags |= protocol.FlagUserVerified
	response := b.response(start)
	proof := b.call("enroll", response, 200).Proof
	b.checkOwner(true)
	b.call("enroll", response, 403)
	b.exec("INSERT INTO invites VALUES(?,?)", hash("master:11111111"), now()+60000)
	b.call("register", map[string]string{"code": "11111111"}, 403)
	var expires int64
	if err := b.db.QueryRow("SELECT expires FROM master_proofs WHERE hash=?", hash(proof)).Scan(&expires); err != nil || expires <= now() || expires > now()+60000 {
		t.Fatal("proof not stored with hash and short expiry", err)
	}
	rollback := errors.New("pairing failed")
	if err := b.transaction(func(tx *sql.Tx) error {
		if err := consumeMaster(tx, proof); err != nil {
			return err
		}
		return rollback
	}); err != rollback {
		t.Fatal(err)
	}
	b.consume("", denied)
	b.consume(proof, nil)
	b.consume(proof, denied)
}

func TestMasterConcurrentCeremonies(t *testing.T) {
	b := newMasterBrowser(t)
	b.call("enroll", b.response(b.register("12345678")), 200)
	first, second := b.call("login", struct{}{}, 200), b.call("login", struct{}{}, 200)
	swapped := b.response(first)
	swapped["ceremony"] = second.Ceremony
	b.call("finish", swapped, 403)
	b.clientOrigin = "https://other.example.org"
	b.call("finish", b.response(first), 403)
	b.clientOrigin = testHubURL
	b.flags &^= protocol.FlagUserVerified
	b.call("finish", b.response(first), 403)
	b.flags |= protocol.FlagUserVerified
	response := b.response(second)
	proof := b.call("finish", response, 200).Proof
	b.call("finish", response, 403)
	b.consume(b.call("finish", b.response(first), 200).Proof, nil)
	b.consume(proof, nil)
	b.counter = 1
	b.call("finish", b.response(b.call("login", struct{}{}, 200)), 200)
	b.call("finish", b.response(b.call("login", struct{}{}, 200)), 403)
}

func TestMasterLockdown(t *testing.T) {
	b := newMasterBrowser(t)
	proof := b.call("enroll", b.response(b.register("20000000")), 200).Proof
	addLogDevice(t, b.Hub)
	check := func(tx *sql.Tx) error {
		_, err := b.authenticate(tx, "test-token", "session", false)
		return err
	}
	b.exec("UPDATE devices SET data=json_set(data,'$.kind','browser','$.Master',json('true'),'$.UnlockHash',?,'$.UnlockUntil',?)", hash("session"), now()+60000)
	if err := b.transaction(check); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"lock", "unlock"} {
		if _, err := b.Do(console.Command{Action: action}); err != nil {
			t.Fatal(err)
		}
	}
	b.consume(proof, denied)
	b.checkOwner(true)
	if err, ok := b.transaction(check).(*problem); !ok || err.code != 423 {
		t.Fatal("expected a fresh unlock", err)
	}
}

func TestMasterExpiryAndRevocation(t *testing.T) {
	b := newMasterBrowser(t)
	expired := b.response(b.register("10000000"))
	b.exec("UPDATE master_ceremonies SET expires=0")
	b.call("enroll", expired, 403)
	proof := b.call("enroll", b.response(b.register("20000000")), 200).Proof
	b.exec("UPDATE master_proofs SET expires=0")
	b.consume(proof, denied)
	proof = b.call("finish", b.response(b.call("login", struct{}{}, 200)), 200).Proof
	pending := b.response(b.call("login", struct{}{}, 200))
	b.exec("UPDATE settings SET locked=1")
	b.call("login", struct{}{}, 503)
	b.call("finish", pending, 503)
	b.consume(proof, lockdown)
	if err := b.transaction(clearMasterSessions); err != nil {
		t.Fatal(err)
	}
	b.exec("UPDATE settings SET locked=0")
	b.call("finish", pending, 403)
	b.consume(proof, denied)
	proof = b.call("finish", b.response(b.call("login", struct{}{}, 200)), 200).Proof
	pending = b.response(b.call("login", struct{}{}, 200))
	if err := b.transaction(removeMaster); err != nil {
		t.Fatal(err)
	}
	b.checkOwner(false)
	b.consume(proof, denied)
	b.call("login", struct{}{}, 403)
	b.call("enroll", b.response(b.register("30000000")), 200)
	b.call("finish", pending, 403)
}
