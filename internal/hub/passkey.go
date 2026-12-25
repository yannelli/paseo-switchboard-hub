package hub

import (
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
)

func (d *device) WebAuthnID() []byte          { return []byte(d.ID) }
func (d *device) WebAuthnName() string        { return d.Name }
func (d *device) WebAuthnDisplayName() string { return d.Name }
func (d *device) WebAuthnCredentials() []wa.Credential {
	if d.Credential == nil {
		return nil
	}
	return []wa.Credential{*d.Credential}
}

func (h *Hub) passkey(d *device, op string, r *http.Request) (any, error) {
	if h.auth == nil {
		return nil, &problem{400, "Passkeys require a hostname. Use localhost or an HTTPS domain."}
	}
	if d.Kind != "browser" || d.Master || (d.Credential == nil) != (op == "register" || op == "enroll") {
		return nil, denied
	}
	var out any
	var err error
	if op == "register" || op == "login" {
		if op == "register" {
			out, d.Ceremony, err = h.auth.BeginRegistration(d)
		} else {
			out, d.Ceremony, err = h.auth.BeginLogin(d, wa.WithUserVerification(protocol.VerificationRequired))
		}
		if err != nil {
			return nil, err
		}
		d.Ceremony.Expires = time.Now().Add(2 * time.Minute)
		return out, nil
	}
	if d.Ceremony == nil || d.Ceremony.Expires.Before(time.Now()) {
		return nil, denied
	}
	var cred *wa.Credential
	if op == "enroll" {
		cred, err = h.auth.FinishRegistration(d, *d.Ceremony, r)
	} else {
		cred, err = h.auth.FinishLogin(d, *d.Ceremony, r)
	}
	if err != nil || cred == nil || !cred.Flags.UserVerified || cred.Authenticator.CloneWarning {
		return nil, denied
	}
	d.Credential = cred
	d.MasterSession = false
	d.Ceremony = nil
	return map[string]string{"session": d.newSession()}, nil
}

func (d *device) newSession() string {
	session := fresh() + fresh()
	d.UnlockHash = hash(session)
	d.UnlockUntil = now() + 12*3600000
	return session
}
