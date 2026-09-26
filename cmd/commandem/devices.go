package main

// Per-device tokens for the web/mobile surface, with QR pairing.
//
// The old model was ONE static bearer token shared by every client -- fine for
// a first PWA, but it can't be revoked per device, leaks badly (paste it once
// into the wrong place and the only fix is rotating every client), and pairing
// a phone meant thumb-typing a 64-char hex string plus a ts.net URL.
//
// The new model (the "scan to pair" flow):
//
//	commandem pair                  # prints a QR (ANSI) + a one-time code
//	  -> phone scans; the app POSTs /api/pair {code, name}
//	  -> server mints a per-device token, stores ONLY its sha256 in
//	     devices.json, returns the token once
//	commandem pair --list           # devices with created/last-seen
//	commandem pair --revoke iPhone  # kill one device's access
//
// Design points:
//   - The pairing code is SHORT-LIVED (2 min), SINGLE-USE, and stored hashed
//     (pairing.json), written by the CLI and consumed by the running server --
//     the same cross-process file handshake as the kill sentinel.
//   - devices.json stores token HASHES only (sha256); a stolen state file
//     yields no tokens. The static --token-file token keeps working unchanged
//     (the menubar + existing setups), so this is additive.
//   - /api/pair is UNAUTHENTICATED (the code is the auth) but hard-rate-limited
//     and inert unless a pairing is armed. A wrong code burns the attempt;
//     three failures void the pairing (anti-bruteforce, and 10^9 code space).
//   - Device auth is constant-time over the hash; last_seen updates are
//     throttled (>=5 min apart) so auth doesn't write on every request.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// --- devices.json ----------------------------------------------------------

type Device struct {
	Name      string    `json:"name"`
	TokenHash string    `json:"token_hash"` // sha256 hex of the bearer token
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"last_seen,omitempty"`
}

type deviceStore struct {
	SchemaVersion int      `json:"schema_version"`
	Devices       []Device `json:"devices"`
}

// deviceSchemaVersion is this binary's device-store schema. A read tolerates a
// future version (unknown keys ignored); only WRITE-BACK is guarded, so an
// OLDER binary can't silently strip a newer version's fields on a downgrade --
// the same schema-ceiling discipline state.json/agents.json enforce.
const deviceSchemaVersion = 1

func devicesPath() string { return support.Path("devices.json") }

func loadDevices() (*deviceStore, error) {
	var ds deviceStore
	data, err := os.ReadFile(devicesPath())
	if err != nil {
		if os.IsNotExist(err) {
			return &deviceStore{SchemaVersion: 1}, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &ds); err != nil {
		// Quarantine-and-continue, never wipe recoverable bytes (state doctrine).
		_, _ = store.QuarantineCorrupt(devicesPath())
		return &deviceStore{SchemaVersion: 1}, nil
	}
	if ds.SchemaVersion == 0 {
		ds.SchemaVersion = 1
	}
	return &ds, nil
}

func saveDevices(ds *deviceStore) error {
	// Schema ceiling: never rewrite a file a NEWER binary wrote (which may carry
	// fields this binary would drop). Callers load-modify-save, so ds carries the
	// loaded version.
	if ds.SchemaVersion > deviceSchemaVersion {
		return fmt.Errorf("devices.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
			ds.SchemaVersion, deviceSchemaVersion)
	}
	ds.SchemaVersion = deviceSchemaVersion
	data, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(devicesPath(), append(data, '\n'), 0o600)
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(tok)))
	return hex.EncodeToString(sum[:])
}

// --- server-side device auth (mtime-cached) --------------------------------

type deviceAuther struct {
	mu     sync.Mutex
	mtime  time.Time
	size   int64
	hashes map[string]string // token_hash -> device name
}

func newDeviceAuther() *deviceAuther {
	return &deviceAuther{hashes: map[string]string{}}
}

// authenticate reports whether the presented bearer token matches a paired
// device, reloading devices.json when it changes (a revocation takes effect on
// the next request). Deliberately DOES NOT write on the hot path -- the earlier
// per-request last_seen write raced revoke (RMW lost-update) and stat-mtime
// alone missed a same-second revocation; last_seen is a future nicety not worth
// that. Auth is a pure read.
func (a *deviceAuther) authenticate(token string) bool {
	if token == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reloadLocked()
	_, ok := a.hashes[hashToken(token)]
	return ok
}

func (a *deviceAuther) reloadLocked() {
	st, err := os.Stat(devicesPath())
	if err != nil {
		a.hashes = map[string]string{}
		a.mtime, a.size = time.Time{}, 0
		return
	}
	// Invalidate on mtime OR size change: a revoke within the same wall-clock
	// second (coarse-mtime filesystems) still changes the file size, so a stale
	// token can't keep authenticating past its revocation.
	if st.ModTime().Equal(a.mtime) && st.Size() == a.size {
		return
	}
	ds, err := loadDevices()
	if err != nil {
		return
	}
	a.mtime, a.size = st.ModTime(), st.Size()
	a.hashes = map[string]string{}
	for _, d := range ds.Devices {
		a.hashes[d.TokenHash] = d.Name
	}
}

// --- pairing.json (the armed one-time code) ---------------------------------

type pairingState struct {
	CodeHash      string    `json:"code_hash"`
	PreflightHash string    `json:"preflight_hash,omitempty"`
	Name          string    `json:"name,omitempty"` // suggested device name
	Expires       time.Time `json:"expires"`
	Failures      int       `json:"failures"`
}

func pairingPath() string { return support.Path("pairing.json") }

// armPairing writes a fresh one-time pairing code (returned in plaintext for
// the QR; only the hash is stored) valid for ttl.
func armPairing(name string, ttl time.Duration) (code string, err error) {
	code, _, err = armPairingWithPreflight(name, ttl)
	return code, err
}

// armPairingWithPreflight also returns a high-entropy proof that the CLI uses
// to verify the advertised web server reads this exact pairing store before it
// discloses the short code. The proof is never printed or sent to the phone.
func armPairingWithPreflight(name string, ttl time.Duration) (code, proof string, err error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	// 9 digits: comfortable to type manually as the QR fallback, 10^9 space
	// against 3 attempts.
	n := (uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])) % 1_000_000_000
	code = fmt.Sprintf("%09d", n)
	var proofBytes [32]byte
	if _, err := rand.Read(proofBytes[:]); err != nil {
		return "", "", err
	}
	proof = hex.EncodeToString(proofBytes[:])
	ps := pairingState{
		CodeHash: hashToken(code), PreflightHash: hashToken(proof),
		Name: name, Expires: time.Now().Add(ttl),
	}
	data, _ := json.Marshal(ps)
	if err := store.WriteAtomic(pairingPath(), data, 0o600); err != nil {
		return "", "", err
	}
	return code, proof, nil
}

// pairingPreflightMatches is read-only: unlike consumePairing it neither burns
// a failure nor consumes the one-time code. The proof has 256 bits of entropy,
// so exposing this yes/no endpoint does not weaken the code's three-strike
// brute-force floor.
func pairingPreflightMatches(proof string) bool {
	data, err := os.ReadFile(pairingPath())
	if err != nil {
		return false
	}
	var ps pairingState
	if json.Unmarshal(data, &ps) != nil || time.Now().After(ps.Expires) || ps.PreflightHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(proof)), []byte(ps.PreflightHash)) == 1
}

// clearPairingPreflight removes only the pairing state created by this caller.
// A concurrent newer `commandem pair` must survive an older preflight failure.
func clearPairingPreflight(proof string) {
	_ = store.WithLock(pairingPath(), func() error {
		data, err := os.ReadFile(pairingPath())
		if err != nil {
			return nil
		}
		var ps pairingState
		if json.Unmarshal(data, &ps) == nil &&
			subtle.ConstantTimeCompare([]byte(hashToken(proof)), []byte(ps.PreflightHash)) == 1 {
			_ = os.Remove(pairingPath())
		}
		return nil
	})
}

// consumePairing validates a presented code against the armed pairing. On
// success the pairing file is deleted (single-use). A mismatch increments the
// failure count; three failures void the pairing entirely.
func consumePairing(code string) (suggestedName string, ok bool) {
	// The read-modify-write of the failure counter MUST be atomic. Without the
	// lock, two concurrent /api/pair requests can both read Failures=N and both
	// write N+1 (a lost update), so a brute-forcer sending parallel guesses
	// defeats the 3-strike void -- the same flock primitive the other state RMW
	// paths use closes that.
	_ = store.WithLock(pairingPath(), func() error {
		data, err := os.ReadFile(pairingPath())
		if err != nil {
			return nil
		}
		var ps pairingState
		if err := json.Unmarshal(data, &ps); err != nil {
			_ = os.Remove(pairingPath())
			return nil
		}
		if time.Now().After(ps.Expires) {
			_ = os.Remove(pairingPath())
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(hashToken(code)), []byte(ps.CodeHash)) != 1 {
			ps.Failures++
			if ps.Failures >= 3 {
				_ = os.Remove(pairingPath())
			} else {
				d, _ := json.Marshal(ps)
				_ = store.WriteAtomic(pairingPath(), d, 0o600)
			}
			return nil
		}
		_ = os.Remove(pairingPath())
		suggestedName, ok = ps.Name, true
		return nil
	})
	return
}

// mintDeviceToken creates + persists a new device, returning the plaintext
// token exactly once. Name collisions get a numeric suffix.
func mintDeviceToken(name string) (token string, finalName string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	token = hex.EncodeToString(b[:])
	err = store.WithLock(devicesPath(), func() error {
		ds, loadErr := loadDevices()
		if loadErr != nil {
			return loadErr
		}
		finalName = strings.TrimSpace(name)
		if finalName == "" {
			finalName = "device"
		}
		base := finalName
		for i := 2; ; i++ {
			clash := false
			for _, d := range ds.Devices {
				if d.Name == finalName {
					clash = true
					break
				}
			}
			if !clash {
				break
			}
			finalName = fmt.Sprintf("%s-%d", base, i)
		}
		ds.Devices = append(ds.Devices, Device{
			Name: finalName, TokenHash: hashToken(token), Created: time.Now(),
		})
		return saveDevices(ds)
	})
	if err != nil {
		return "", "", err
	}
	return token, finalName, nil
}

// revokeDeviceToken removes exactly the paired device represented by token.
// The plaintext token is never persisted or returned. The read-modify-write is
// locked so a concurrent pairing cannot be lost while a phone removes itself.
func revokeDeviceToken(token string) (name string, found bool, err error) {
	tokenHash := hashToken(token)
	err = store.WithLock(devicesPath(), func() error {
		ds, loadErr := loadDevices()
		if loadErr != nil {
			return loadErr
		}
		kept := ds.Devices[:0]
		for _, device := range ds.Devices {
			if subtle.ConstantTimeCompare([]byte(device.TokenHash), []byte(tokenHash)) == 1 {
				name, found = device.Name, true
				continue
			}
			kept = append(kept, device)
		}
		if !found {
			return nil
		}
		ds.Devices = kept
		return saveDevices(ds)
	})
	return
}
