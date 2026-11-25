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
//   - The pairing code is SHORT-LIVED (5 min, see cmd/commandem/pair.go's
//     pairingCodeTTL), SINGLE-USE, and stored hashed (pairing.json), written
//     by the CLI and consumed by the running server -- the same cross-process
//     file handshake as the kill sentinel. Re-arming overwrites pairing.json
//     wholesale, so a fresh code always supersedes an unused prior one.
//   - devices.json stores token HASHES only (sha256); a stolen state file
//     yields no tokens. The static --token-file token keeps working unchanged
//     (the menubar + existing setups), so this is additive.
//   - /api/pair is UNAUTHENTICATED (the code is the auth) but hard-rate-limited
//     and inert unless a pairing is armed. A wrong code burns the attempt;
//     three failures void the pairing (anti-bruteforce, and 10^9 code space).
//   - Device auth is constant-time over the hash. last_seen does NOT live in
//     devices.json: an earlier version wrote it there on every authenticated
//     request, which raced `commandem pair --revoke`'s read-modify-write (a
//     concurrent revoke could lose the write, or a write could resurrect a
//     device revoke had just removed) and was corrected 2026-10-13. last_seen
//     now lives in its own file (device_lastseen.json, below), written OFF
//     the auth hot path and throttled in-memory to at most once per device
//     per 5 min; devices.json's RMW never touches it.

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
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// --- devices.json ----------------------------------------------------------

type Device struct {
	Name      string    `json:"name"`
	TokenHash string    `json:"token_hash"` // sha256 hex of the bearer token
	Created   time.Time `json:"created"`
	LastSeen  time.Time `json:"last_seen,omitempty"`
	// Scope is this device's effective dispatch power: deviceScopeRead
	// (status/data only) or deviceScopeDispatch (also dispatch/chat/steer/
	// approve/..., still capped by the server's own --allow-dispatch
	// ceiling -- scope can never exceed it). Empty is the pre-Mission-803
	// legacy value: a device paired before per-device scoping shipped.
	// Least-surprise (owner decision, recorded in the 803 commit): an
	// in-place server upgrade must never silently DOWNGRADE a device that
	// was already paired, so every reader normalizes an empty Scope to
	// deviceScopeDispatch via deviceEffectiveScope rather than treating it
	// as read-only. Only a NEWLY minted device defaults to read.
	Scope string `json:"scope,omitempty"`
}

// Per-device dispatch scope. See Device.Scope's doc comment for the
// back-compat rule around the empty (legacy) value.
const (
	deviceScopeRead     = "read"
	deviceScopeDispatch = "dispatch"
)

// deviceEffectiveScope normalizes a device's possibly-legacy Scope to its
// EFFECTIVE power. Every call site that gates behavior on scope goes through
// this function rather than comparing Device.Scope directly, so the
// back-compat rule lives in exactly one place.
func deviceEffectiveScope(scope string) string {
	if scope == "" {
		return deviceScopeDispatch
	}
	return scope
}

// validDeviceScope reports whether scope is a value mintDeviceTokenWithScope
// / armPairingWithPreflight will accept (the CLI's --scope flag and any
// future caller validate against this before arming a pairing or minting a
// device, so an invalid value is rejected at the source rather than stored).
func validDeviceScope(scope string) bool {
	return scope == deviceScopeRead || scope == deviceScopeDispatch
}

// MarshalJSON omits LastSeen when zero (a just-paired device hasn't made a
// request yet) -- the struct tag already said `,omitempty`, which never
// fires for a plain time.Time field.
func (d Device) MarshalJSON() ([]byte, error) {
	type wire Device
	return json.Marshal(struct {
		wire
		LastSeen *time.Time `json:"last_seen,omitempty"`
	}{
		wire:     wire(d),
		LastSeen: wiretime.Ptr(d.LastSeen),
	})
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

// Bind loopback token hashes to this feature so an older server that only
// knows hashToken cannot accept them, even with access to devices.json.
const loopbackTokenPrefix = "local_"

func deviceTokenHash(token string) string {
	if strings.HasPrefix(token, loopbackTokenPrefix) {
		return hashToken("loopback-device:" + token)
	}
	return hashToken(token)
}

func pairingCodeHash(code string, loopbackOnly bool) string {
	if loopbackOnly {
		return hashToken("loopback-pairing:" + code)
	}
	return hashToken(code)
}

type deviceAuther struct {
	mu        sync.Mutex
	mtime     time.Time
	size      int64
	devices   map[string]Device    // token_hash -> paired device (name + scope)
	lastFlush map[string]time.Time // device name -> last time THIS process flushed last_seen
}

func newDeviceAuther() *deviceAuther {
	return &deviceAuther{devices: map[string]Device{}, lastFlush: map[string]time.Time{}}
}

// lastSeenFlusher performs the actual device_lastseen.json write for a named
// device. It is a package-level seam (not a hardcoded `go flushLastSeen(name)`
// inside authenticate) so tests can swap it for a synchronous or
// counting stub and assert the in-memory throttle deterministically, without
// either slowing down the real server's hot path or waiting on a goroutine in
// a test.
var lastSeenFlusher = func(name string) {
	lastSeenInFlight.Add(1)
	go func() {
		defer lastSeenInFlight.Done()
		flushLastSeen(name)
	}()
}

// lastSeenInFlight tracks outstanding background flushes so a test can wait
// for one to land before asserting on-disk state (e.g. an exact-tree
// before/after comparison across an authenticated request). It costs nothing
// in production -- Add/Done just bracket the same goroutine lastSeenFlusher
// already spawns -- and nothing outside a test ever calls Wait on it, so it
// cannot add latency or contention to a real request.
var lastSeenInFlight sync.WaitGroup

// waitForLastSeenFlushes blocks until every last-seen flush triggered so far
// has finished writing. Test-only: it exists because the flush is
// deliberately fire-and-forget from authenticate()'s point of view (see its
// doc comment), so a test asserting an exact file tree right after an
// authenticated request needs a way to know the background write is done
// rather than racing it.
func waitForLastSeenFlushes() { lastSeenInFlight.Wait() }

// authenticate reports whether the presented bearer token matches a paired
// device, reloading devices.json when it changes (a revocation takes effect on
// the next request) -- still a pure read of devices.json itself. It DOES
// trigger a last_seen flush, but to a SEPARATE file (device_lastseen.json)
// and off this call: an earlier version wrote last_seen directly into
// devices.json on every authenticated request, which raced
// `commandem pair --revoke`'s read-modify-write of that same file (a lost
// update, or a write resurrecting a device revoke had just removed) and was
// corrected 2026-10-13. The decision of WHETHER to flush (the in-memory
// lastFlush throttle, >=5 min per device) is made HERE, synchronously, under
// a.mu -- so two near-simultaneous requests for the same device can't both
// decide "due" and both flush. The flush itself runs via lastSeenFlusher,
// off this path, and never blocks or fails auth.
func (a *deviceAuther) authenticate(token string) bool {
	if token == "" {
		return false
	}
	a.mu.Lock()
	a.reloadLocked()
	dev, ok := a.devices[deviceTokenHash(token)]
	due := false
	if ok {
		due = a.lastSeenDueLocked(dev.Name)
	}
	a.mu.Unlock()
	if due {
		lastSeenFlusher(dev.Name)
	}
	return ok
}

// scopeFor returns the RAW (possibly legacy-empty) Scope stored for token's
// paired device, and whether token matched a device at all. Callers that
// need the device's EFFECTIVE power must pass the result through
// deviceEffectiveScope -- see Device.Scope's doc comment for why an empty
// value is not treated as read-only. Reloads devices.json on change, same as
// authenticate.
func (a *deviceAuther) scopeFor(token string) (scope string, ok bool) {
	if token == "" {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reloadLocked()
	dev, ok := a.devices[deviceTokenHash(token)]
	if !ok {
		return "", false
	}
	return dev.Scope, true
}

// nameFor returns the paired device's name for token.
func (a *deviceAuther) nameFor(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reloadLocked()
	dev, ok := a.devices[deviceTokenHash(token)]
	return dev.Name, ok
}

// lastSeenDueLocked reports whether enough time has passed since this
// process's last flush for name to flush again, and if so immediately marks
// the attempt (so a concurrent caller sees it as not-due even though the
// actual file write hasn't happened yet). Must be called with a.mu held.
func (a *deviceAuther) lastSeenDueLocked(name string) bool {
	if last, ok := a.lastFlush[name]; ok && time.Since(last) < lastSeenThrottle {
		return false
	}
	a.lastFlush[name] = time.Now()
	return true
}

func (a *deviceAuther) reloadLocked() {
	st, err := os.Stat(devicesPath())
	if err != nil {
		a.devices = map[string]Device{}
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
	a.devices = map[string]Device{}
	for _, d := range ds.Devices {
		a.devices[d.TokenHash] = d
	}
}

// --- device_lastseen.json (last-seen, kept OUT of devices.json on purpose) -

// lastSeenThrottle bounds how often THIS process will flush a given device's
// last-seen time to disk. Approximate by design (an in-memory, per-process
// throttle, not a cross-process one): the cost of an occasional extra write
// from a second process is a harmless redundant timestamp, never a
// correctness problem, because every write to this file is a disjoint-key
// merge (see flushLastSeen), never a destructive overwrite of another
// device's entry.
const lastSeenThrottle = 5 * time.Minute

const lastSeenSchemaVersion = 1

type lastSeenStore struct {
	SchemaVersion int                  `json:"schema_version"`
	Seen          map[string]time.Time `json:"seen"` // device name -> last seen
}

func lastSeenPath() string { return support.Path("device_lastseen.json") }

func loadLastSeen() (*lastSeenStore, error) {
	var ls lastSeenStore
	data, err := os.ReadFile(lastSeenPath())
	if err != nil {
		if os.IsNotExist(err) {
			return &lastSeenStore{SchemaVersion: lastSeenSchemaVersion, Seen: map[string]time.Time{}}, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &ls); err != nil {
		// Quarantine-and-continue, never wipe recoverable bytes (state doctrine).
		_, _ = store.QuarantineCorrupt(lastSeenPath())
		return &lastSeenStore{SchemaVersion: lastSeenSchemaVersion, Seen: map[string]time.Time{}}, nil
	}
	if ls.Seen == nil {
		ls.Seen = map[string]time.Time{}
	}
	if ls.SchemaVersion == 0 {
		ls.SchemaVersion = lastSeenSchemaVersion
	}
	return &ls, nil
}

func saveLastSeen(ls *lastSeenStore) error {
	// Schema ceiling, same discipline as saveDevices: never rewrite a file a
	// newer binary wrote.
	if ls.SchemaVersion > lastSeenSchemaVersion {
		return fmt.Errorf("device_lastseen.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
			ls.SchemaVersion, lastSeenSchemaVersion)
	}
	ls.SchemaVersion = lastSeenSchemaVersion
	data, err := json.MarshalIndent(ls, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(lastSeenPath(), append(data, '\n'), 0o600)
}

// flushLastSeen records that name authenticated just now, pruning any entry
// for a device name that no longer appears in devices.json (so a revoked
// device's last-seen cannot linger forever, or be displayed for a different
// device that later reuses the freed name -- the "pruned on the next write"
// contract). Runs OFF the HTTP request path (called via lastSeenFlusher,
// normally in its own goroutine); best-effort throughout, matching the rest
// of this file's "a single-user CLI/server action must not fail because
// state bookkeeping failed" doctrine -- a lock or write error here is
// swallowed, never surfaced to the caller, because there is no caller left
// to surface it to by the time this runs.
//
// This NEVER touches devices.json, so it cannot race or interact with
// `commandem pair --revoke`'s read-modify-write of that file; the two files
// are independent and the only interaction between them is the read-only
// liveNames lookup below, which just decides what to keep on ITS OWN next
// write.
func flushLastSeen(name string) {
	ds, err := loadDevices()
	var live map[string]struct{} // nil means "unknown, don't prune this round"
	if err == nil {
		live = map[string]struct{}{}
		for _, d := range ds.Devices {
			live[d.Name] = struct{}{}
		}
	}
	_ = store.WithLock(lastSeenPath(), func() error {
		ls, err := loadLastSeen()
		if err != nil {
			return nil
		}
		next := map[string]time.Time{}
		for n, t := range ls.Seen {
			if live == nil {
				// devices.json was unreadable this round -- keep every existing
				// entry rather than guess at who else is live.
				next[n] = t
				continue
			}
			if _, ok := live[n]; ok {
				next[n] = t
			}
		}
		next[name] = time.Now()
		ls.Seen = next
		return saveLastSeen(ls)
	})
}

// --- pairing.json (the armed one-time code) ---------------------------------

type pairingState struct {
	CodeHash      string `json:"code_hash"`
	PreflightHash string `json:"preflight_hash,omitempty"`
	Name          string `json:"name,omitempty"` // suggested device name
	// Scope is the owner's --scope choice at `commandem pair` time (the Mac),
	// carried through the QR/code handshake so the PHONE never chooses its
	// own power. Empty here means a pairing armed by a pre-803 CLI (unlikely
	// to survive the 5-minute TTL across an upgrade, but consumePairing
	// still normalizes it via deviceEffectiveScope rather than leaving the
	// minted device's scope blank).
	Scope        string    `json:"scope,omitempty"`
	LoopbackOnly bool      `json:"loopback_only,omitempty"`
	Expires      time.Time `json:"expires"`
	Failures     int       `json:"failures"`
}

func pairingPath() string { return support.Path("pairing.json") }

// armPairing writes a fresh one-time pairing code (returned in plaintext for
// the QR; only the hash is stored) valid for ttl, at the default READ scope
// -- the convenience most existing callers (and tests predating Mission 803)
// want. Production arming goes through armPairingWithPreflight directly so
// `commandem pair --scope` controls it explicitly.
func armPairing(name string, ttl time.Duration) (code string, err error) {
	code, _, err = armPairingWithPreflight(name, ttl, deviceScopeRead)
	return code, err
}

// armPairingWithPreflight also returns a high-entropy proof that the CLI uses
// to verify the advertised web server reads this exact pairing store before it
// discloses the short code. The proof is never printed or sent to the phone.
// scope must be deviceScopeRead or deviceScopeDispatch (callers validate via
// validDeviceScope before arming).
func armPairingWithPreflight(name string, ttl time.Duration, scope string) (code, proof string, err error) {
	return armPairingForSource(name, ttl, scope, false)
}

func armPairingForSource(name string, ttl time.Duration, scope string, loopbackOnly bool) (code, proof string, err error) {
	if err := validateDeviceNameInput(name); err != nil {
		return "", "", err
	}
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
		CodeHash: pairingCodeHash(code, loopbackOnly), PreflightHash: hashToken(proof),
		Name: name, Scope: scope, LoopbackOnly: loopbackOnly, Expires: time.Now().Add(ttl),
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

const maxDeviceNameCharacters = 128

func validateDeviceNameInput(name string) error {
	if utf8.RuneCountInString(name) > maxDeviceNameCharacters {
		return fmt.Errorf("device name exceeds %d characters", maxDeviceNameCharacters)
	}
	return nil
}

// consumePairing validates a presented code against the armed pairing. On
// success the pairing file is deleted (single-use) and the SCOPE the owner
// armed it with (via `commandem pair --scope`) is returned, already
// normalized through deviceEffectiveScope -- the phone never chooses its own
// power, it only receives whatever the Mac decided at arm time. A mismatch
// increments the failure count; three failures void the pairing entirely.
func consumePairing(code string) (suggestedName, scope string, ok bool) {
	suggestedName, scope, _, ok, _ = consumePairingNamed(code, "", false)
	return
}

// Validate the effective name before consuming a valid code. An explicit new
// name lets an owner repair an oversized legacy suggestion without re-arming.
func consumePairingNamed(code, overrideName string, peerIsLoopback bool) (suggestedName, scope string, loopbackOnly, ok bool, nameErr error) {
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
		if ps.LoopbackOnly && !peerIsLoopback {
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(pairingCodeHash(code, ps.LoopbackOnly)), []byte(ps.CodeHash)) != 1 {
			ps.Failures++
			if ps.Failures >= 3 {
				_ = os.Remove(pairingPath())
			} else {
				d, _ := json.Marshal(ps)
				_ = store.WriteAtomic(pairingPath(), d, 0o600)
			}
			return nil
		}
		name := strings.TrimSpace(overrideName)
		if name == "" {
			name = ps.Name
		}
		if err := validateDeviceNameInput(name); err != nil {
			nameErr = err
			return nil
		}
		_ = os.Remove(pairingPath())
		suggestedName, ok = name, true
		scope = deviceEffectiveScope(ps.Scope)
		loopbackOnly = ps.LoopbackOnly
		return nil
	})
	return
}

// mintDeviceToken mints a device at full DISPATCH scope. Back-compat default
// for callers that predate Mission 803's per-device scoping -- the many
// existing tests that mint a device purely to exercise auth/read paths and
// don't care about scope at all. Equivalent to
// mintDeviceTokenWithScope(name, deviceScopeDispatch).
func mintDeviceToken(name string) (token string, finalName string, err error) {
	return mintDeviceTokenWithScope(name, deviceScopeDispatch)
}

// mintDeviceTokenWithScope creates + persists a new device with an explicit
// scope, returning the plaintext token exactly once. Name collisions get a
// numeric suffix. scope should be deviceScopeRead or deviceScopeDispatch
// (validated by callers that take it from user input, e.g. `commandem pair
// --scope`); an empty/unrecognized value is stored as-is and will read back
// as full dispatch power via deviceEffectiveScope, same as a legacy device.
func mintDeviceTokenWithScope(name, scope string) (token string, finalName string, err error) {
	return mintDeviceTokenForSource(name, scope, false)
}

func mintDeviceTokenForSource(name, scope string, loopbackOnly bool) (token string, finalName string, err error) {
	if err := validateDeviceNameInput(name); err != nil {
		return "", "", err
	}
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	token = hex.EncodeToString(b[:])
	if loopbackOnly {
		token = loopbackTokenPrefix + token
	}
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
			Name: finalName, TokenHash: deviceTokenHash(token), Created: time.Now(), Scope: scope,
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
	tokenHash := deviceTokenHash(token)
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
