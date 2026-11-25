package account

import (
	"crypto/ed25519"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/devicelink"
)

const (
	maxDevices     = 10 // device keys per account, Macs and phones together
	mintsPerMinute = 12 // assertions per account per minute
)

// DeviceKey is a device public key registered for device linking. The key is
// bound to the session that registered it: only that session can ask for an
// assertion for it, and it is useless once that session ends.
type DeviceKey struct {
	ID         string `json:"id"`
	Role       string `json:"role"` // devicelink.RolePhone or RoleMac
	Name       string `json:"name"`
	PublicKey  string `json:"public_key"` // base64url raw Ed25519
	Thumbprint string `json:"thumbprint"`
	Session    string `json:"session"` // hash of the registering session
	Created    string `json:"created"`
}

type deviceView struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	Name       string `json:"name"`
	Thumbprint string `json:"thumbprint"`
	CreatedAt  string `json:"created_at"`
}

func viewOf(d DeviceKey) deviceView {
	return deviceView{ID: d.ID, Role: d.Role, Name: d.Name, Thumbprint: d.Thumbprint, CreatedAt: d.Created}
}

func (s *Server) deviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/devices", s.signedIn(s.registerDevice))
	mux.HandleFunc("GET /v1/devices", s.signedIn(s.listDevices))
	mux.HandleFunc("DELETE /v1/devices/{id}", s.signedIn(s.revokeDevice))
	mux.HandleFunc("POST /v1/devices/{id}/assertion", s.signedIn(s.mintAssertion))
	mux.HandleFunc("GET /v1/device-assertion/jwks", s.deviceKeys)
}

func (s *Server) registerDevice(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	var in struct {
		Role      string `json:"role"`
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
		Proof     string `json:"proof"`
	}
	if !readBody(w, r, &in) {
		return
	}
	name, nameErr := devicelink.CleanName(in.Name)
	pub, keyErr := devicelink.ParsePublicKey(in.PublicKey)
	sig, sigErr := decodeB64(in.Proof)
	if (in.Role != devicelink.RolePhone && in.Role != devicelink.RoleMac) || nameErr != nil || keyErr != nil {
		http.Error(w, "role must be phone or mac, name 1 to 40 printable characters, public_key a base64url Ed25519 key", http.StatusBadRequest)
		return
	}
	// Proof of possession: the registrant signs the account, role and name
	// with the key, so a key cannot be registered by someone who only saw it.
	if sigErr != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, devicelink.RegisterMessage(c.account.ID, in.Role, name), sig) {
		http.Error(w, "proof of possession of the device key failed", http.StatusBadRequest)
		return
	}
	thumb := devicelink.Thumbprint(pub)
	var out DeviceKey
	_, err := s.accounts.mutate(c.account.ID, func(next *Account) error {
		for i := range next.Devices {
			if next.Devices[i].Thumbprint == thumb {
				// The same key again (a new sign-in on the same phone): bind it
				// to this session. A key keeps the role it first registered as.
				if next.Devices[i].Role != in.Role {
					return errors.New("role")
				}
				next.Devices[i].Session, next.Devices[i].Name = c.session.Hash, name
				out = next.Devices[i]
				return nil
			}
		}
		if len(next.Devices) >= maxDevices {
			return errTooMany
		}
		out = DeviceKey{ID: newID(), Role: in.Role, Name: name, PublicKey: in.PublicKey, Thumbprint: thumb,
			Session: c.session.Hash, Created: stamp(s.c.Now())}
		next.Devices = append(next.Devices, out)
		return nil
	})
	switch {
	case errors.Is(err, errTooMany):
		http.Error(w, "this account has the most devices it can register ("+strconv.Itoa(maxDevices)+"); remove one first", http.StatusConflict)
		return
	case err != nil && err.Error() == "role":
		http.Error(w, "this key is already registered with a different role", http.StatusConflict)
		return
	case err != nil:
		s.logf("device register: %v", err)
		http.Error(w, "could not register the device", http.StatusInternalServerError)
		return
	}
	s.record(c.account.ID, "device.register", out.ID, "ok")
	writeJSON(w, http.StatusCreated, map[string]any{"schema_version": devicelink.Schema, "device": viewOf(out)})
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	out := []deviceView{}
	for _, d := range c.account.Devices {
		out = append(out, viewOf(d))
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": devicelink.Schema, "devices": out})
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	id := r.PathValue("id")
	found := false
	_, err := s.accounts.mutate(c.account.ID, func(next *Account) error {
		kept := next.Devices[:0]
		for _, d := range next.Devices {
			if d.ID == id {
				found = true
				continue
			}
			kept = append(kept, d)
		}
		next.Devices = kept
		if !found {
			return errNoDevice
		}
		return nil
	})
	if errors.Is(err, errNoDevice) {
		http.Error(w, "no such device", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "could not remove the device", http.StatusInternalServerError)
		return
	}
	s.record(c.account.ID, "device.revoke", id, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": devicelink.Schema, "revoked": id})
}

var errNoDevice = errors.New("no such device")

// mintAssertion signs a five-minute assertion that this phone's key belongs
// to this account, addressed to one of the account's own Macs.
func (s *Server) mintAssertion(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	var in struct {
		Audience string `json:"audience"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if ok, wait := s.perMint.Allow(c.account.ID, s.c.Now()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		http.Error(w, "too many device assertions requested", http.StatusTooManyRequests)
		return
	}
	var phone, mac *DeviceKey
	for i := range c.account.Devices {
		d := &c.account.Devices[i]
		switch {
		case d.ID == r.PathValue("id"):
			phone = d
		case d.ID == in.Audience:
			mac = d
		}
	}
	switch {
	case phone == nil || phone.Role != devicelink.RolePhone:
		http.Error(w, "no such phone device on this account", http.StatusNotFound)
		return
	case phone.Session != c.session.Hash:
		http.Error(w, "this device was registered by a different sign-in; register it again", http.StatusForbidden)
		return
	case mac == nil || mac.Role != devicelink.RoleMac:
		http.Error(w, "audience must be one of this account's Macs", http.StatusBadRequest)
		return
	}
	now := s.c.Now()
	key, err := s.ring.active(now)
	if err != nil {
		s.logf("device assertion: signing key: %v", err)
		http.Error(w, "could not sign", http.StatusInternalServerError)
		return
	}
	claims := devicelink.Claims{Schema: devicelink.Schema, Use: devicelink.Use, Issuer: s.origin, Account: c.account.ID,
		Audience: mac.ID, Device: phone.ID, Thumbprint: phone.Thumbprint, Name: phone.Name,
		IssuedAt: now.Unix(), Expires: now.Add(devicelink.AssertionTTL).Unix(), ID: newID()}
	token, err := signES256(key.private, key.Kid, claims)
	if err != nil {
		http.Error(w, "could not sign", http.StatusInternalServerError)
		return
	}
	s.record(c.account.ID, "device.assertion", phone.ID, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": devicelink.Schema, "assertion": token,
		"audience": mac.ID, "expires_at": stamp(time.Unix(claims.Expires, 0))})
}

// deviceKeys publishes the verification keys a Mac checks assertions with.
func (s *Server) deviceKeys(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ring.jwks(s.c.Now()))
}

func decodeB64(s string) ([]byte, error) { return b64.DecodeString(s) }
