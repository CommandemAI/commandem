package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	NamedSchemaVersion        = 1
	nameRegistrySchemaVersion = 2
	MaxNames                  = 128
	MaxPreferenceKeyBytes     = 4096
	maxNamesBytes             = 1 << 20
)

var laneNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

var errNamedLockBusy = errors.New("announce: named store is busy")

// namedLockRetryBudget/namedLockRetryInterval bound how long a caller waits
// for a brief, cooperating holder of a named-store .lck file (the app's
// periodic drain cycle in NamedAnnounceStore.swift, or a concurrent
// `commandem announce`/`name set`) to release it before giving up. Both
// locks are documented as held only for the duration of one tiny
// read-modify-write (mailbox.go's StageNamed: "it is never held while
// sending a turn"); a single non-blocking flock attempt with no retry turned
// that nominally brief hold into a hard, user-facing "busy" failure on ANY
// overlap, including the ordinary ~3s drain tick. Under real machine load
// the window is worse than it sounds: the holder's critical section can be
// scheduled off-CPU while still holding the lock, stretching a sub-10ms hold
// toward (or past) the whole tick period, so a single try without retry can
// make a one-shot CLI call fail on every single attempt for as long as the
// machine stays saturated (2026-10-27 field report: `announce --to
// @name ... --yes` failed on every retry over several minutes with no
// process actually wedged - lsof plus a direct flock probe against a copy
// of the real store confirmed the lock itself was healthy and released
// within milliseconds; render_storms.log showed the app's host loop
// throttled to 61.98 load/16 cores at the same time, "swallowed:67047
// passed:4143" - exactly the kind of scheduling delay that stretches a
// nominally brief hold). These are vars, not consts, so a test can shrink
// them; production keeps a bound so a genuinely wedged holder still fails
// instead of hanging the CLI forever.
//
// A SECOND, independently convicted mechanism (Mission m-9ed06925,
// 2026-10-29): the first fix's bounded wait still wasn't enough -- the
// coordinator needed 2 and 5 manual retries of the whole CLI command in one
// session even after b1eaf4b2 shipped. TestNamedLockFixedIntervalPolling
// StarvesAgainstAResonantHolder (named_lock_test.go) reproduces why: a
// FIXED poll interval against a holder whose own hold/release cadence is a
// multiple of that same interval starves a waiter completely, even though
// the holder is free more often than it is busy -- every poll lands on the
// same phase of the holder's cycle, every time, by construction, not by bad
// luck. namedLockRetryIntervalJitter desynchronizes the poll cadence from
// any such cycle, converting a deterministic miss into a quickly-resolved
// one. namedLockRetryBudgetEnv lets an operator raise the ceiling for an
// especially saturated machine without a rebuild.
var (
	namedLockRetryBudget   = namedLockRetryBudgetDefault()
	namedLockRetryInterval = 40 * time.Millisecond
)

// namedLockRetryBudgetDefault reads COMMANDEM_ANNOUNCE_LOCK_BUDGET (a Go
// duration string, e.g. "10s") when set and valid, else the built-in
// default. Raised from the original 2s (b1eaf4b2) to 5s given the
// 2026-10-29 field evidence that 2s is not always enough under extreme
// scheduling pressure; kept bounded (never unbounded) so a genuinely
// wedged holder still fails the CLI call rather than hanging it.
func namedLockRetryBudgetDefault() time.Duration {
	const builtin = 5 * time.Second
	raw := strings.TrimSpace(os.Getenv("COMMANDEM_ANNOUNCE_LOCK_BUDGET"))
	if raw == "" {
		return builtin
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return builtin
	}
	return d
}

// namedLockStats is content-free retry telemetry (counts and a duration; no
// mailbox path, content, or holder identity we did not independently
// verify) folded into the busy error so a failure names what was actually
// observed instead of a bare "busy".
type namedLockStats struct {
	Attempts int
	Elapsed  time.Duration
}

// namedLockRetryIntervalJitter returns the next poll's sleep duration,
// randomized around namedLockRetryInterval (uniformly in
// [interval/2, interval*1.5)) so that this waiter's own poll cadence cannot
// stay locked in phase with a holder's periodic hold/release cycle the way
// a perfectly fixed interval can. A var so a test can substitute a
// deterministic sequence instead of math/rand.
var namedLockRetryIntervalJitter = func() time.Duration {
	base := namedLockRetryInterval
	if base <= 0 {
		return 0
	}
	return base/2 + time.Duration(rand.Int63n(int64(base)))
}

// namedPollForLock is the pure retry loop behind namedTryLockRetrying, with
// time and the lock check both injected so a test can drive it against a
// SIMULATED clock and a simulated holder (never real wall-clock sleep),
// making a reproduction of a polling/resonance pathology deterministic and
// immune to real scheduling noise on a loaded machine.
func namedPollForLock(budget time.Duration, interval func() time.Duration, now func() time.Time,
	sleep func(time.Duration), tryLock func() (bool, error)) (bool, namedLockStats, error) {
	start := now()
	deadline := start.Add(budget)
	stats := namedLockStats{}
	for {
		stats.Attempts++
		locked, err := tryLock()
		if err != nil || locked {
			stats.Elapsed = now().Sub(start)
			return locked, stats, err
		}
		if !now().Before(deadline) {
			stats.Elapsed = now().Sub(start)
			return false, stats, nil
		}
		sleep(interval())
	}
}

// namedTryLockRetrying polls rather than blocking indefinitely: both
// cooperating holders of a named-store lock are supposed to hold it only
// briefly, so a bounded wait absorbs ordinary contention (including a
// holder's hold stretching under load) without risking an indefinite CLI
// hang if a holder is genuinely stuck rather than merely slow.
func namedTryLockRetrying(f *os.File) (bool, namedLockStats, error) {
	return namedPollForLock(namedLockRetryBudget, namedLockRetryIntervalJitter, time.Now, time.Sleep,
		func() (bool, error) { return filelock.TryLock(f) })
}

// NameBinding identifies a durable tab, never a process or provider session.
// Existing names cannot be silently moved to another tab by a later caller.
type NameBinding struct {
	Name          string    `json:"name"`
	AliasFor      string    `json:"alias_for,omitempty"`
	Project       string    `json:"project"`
	PreferenceKey string    `json:"preference_key"`
	LaneKey       string    `json:"lane_key,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	// Origin is "auto" when `announce name ensure` allocated the name. Absent
	// (every older file, every hand-set or renamed name) is never read as
	// automatic by itself; see autoProvable in prune.go.
	Origin string `json:"origin,omitempty"`
}

type nameRegistry struct {
	SchemaVersion int           `json:"schema_version"`
	Bindings      []NameBinding `json:"bindings"`
}

func ValidName(name string) bool { return laneNamePattern.MatchString(name) }

func validPreferenceKey(project, key string) bool {
	if !validProject(project) || !utf8.ValidString(key) || len(key) > MaxPreferenceKeyBytes ||
		(key != project && !strings.HasPrefix(key, project+"\x01")) {
		return false
	}
	for _, r := range key {
		if (r < 0x20 && r != '\x01') || r == 0x7f {
			return false
		}
	}
	return true
}

func validBinding(b NameBinding) bool {
	return ValidName(b.Name) && validPreferenceKey(b.Project, b.PreferenceKey) &&
		(b.LaneKey == "" || b.LaneKey == b.PreferenceKey) && !b.CreatedAt.IsZero()
}

// SetName creates a name or returns its unchanged existing exact binding.
// A name is create-only; accidental reassignment after an app restart refuses.
func SetName(b NameBinding) (NameBinding, error) {
	trace := newMailboxLockTrace()
	defer trace.flush()
	return setNameWithTrace(b, trace, false)
}

// RebindName is SetName that moves an existing name to the new tab. It exists
// for the one name the app itself owns (@admiral): the Admiral chat moved from
// a strip tab to its own panel namespace, and a create-only name kept pointing
// at the old tab. Callers must gate who may call it; announce does not.
func RebindName(b NameBinding) (NameBinding, error) {
	trace := newMailboxLockTrace()
	defer trace.flush()
	return setNameWithTrace(b, trace, true)
}

func setNameWithTrace(b NameBinding, trace *mailboxLockTrace, rebind bool) (NameBinding, error) {
	if b.LaneKey == "" {
		b.LaneKey = b.PreferenceKey
	}
	// Writers emit the unique-lane form: a pane key is its tab 0.
	b.PreferenceKey, b.LaneKey = CanonicalLaneKey(b.PreferenceKey), CanonicalLaneKey(b.LaneKey)
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if !validBinding(b) {
		return NameBinding{}, errors.New("announce: invalid lane name or tab binding")
	}
	path := support.Path("announce_names.json")
	if path == "" {
		return NameBinding{}, errors.New("announce: support directory unavailable")
	}
	release, err := namedLockScoped(path+".lck", mailboxLockScope{mailboxLockStoreNames, mailboxLockSetName}, trace)
	if err != nil {
		return NameBinding{}, err
	}
	defer release()
	bindings, err := readNames(path)
	if err != nil {
		return NameBinding{}, err
	}
	for i, old := range bindings {
		if old.Name != b.Name {
			continue
		}
		if old.Project != b.Project || old.PreferenceKey != b.PreferenceKey {
			if !rebind || old.AliasFor != "" {
				return NameBinding{}, errors.New("announce: lane name is already bound to a different tab")
			}
			bindings = append(bindings[:i], bindings[i+1:]...)
			break
		}
		return old, nil
	}
	if len(bindings) >= MaxNames {
		return NameBinding{}, ErrNameLimit
	}
	bindings = append(bindings, b)
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].Name < bindings[j].Name })
	data, err := json.MarshalIndent(nameRegistry{nameRegistrySchemaVersion, bindings}, "", "  ")
	if err != nil {
		return NameBinding{}, err
	}
	if len(data) > maxNamesBytes {
		return NameBinding{}, errors.New("announce: lane name registry exceeds size limit")
	}
	if err := namedWriteAtomic(path, data); err != nil {
		return NameBinding{}, err
	}
	return b, nil
}

// ListNames is a read-only bounded inspection; missing state is an empty list.
func ListNames() ([]NameBinding, error) {
	return readNames(support.InspectionPath("announce_names.json"))
}

func LookupName(name string) (NameBinding, error) {
	return LookupNameAt(support.InspectionPath("announce_names.json"), name)
}

// LookupNameAt reads an authority-selected routing directory.
func LookupNameAt(path, name string) (NameBinding, error) {
	if !ValidName(name) {
		return NameBinding{}, errors.New("announce: invalid lane name")
	}
	bindings, err := readNames(path)
	if err != nil {
		return NameBinding{}, err
	}
	for _, b := range bindings {
		if b.Name == name {
			return b, nil
		}
	}
	return NameBinding{}, errors.New("announce: unknown lane name")
}

func readNames(path string) ([]NameBinding, error) {
	data, err := namedReadBounded(path, maxNamesBytes)
	if errors.Is(err, os.ErrNotExist) {
		return []NameBinding{}, nil
	}
	if err != nil {
		return nil, err
	}
	var registry nameRegistry
	if json.Unmarshal(data, &registry) != nil ||
		(registry.SchemaVersion != NamedSchemaVersion && registry.SchemaVersion != nameRegistrySchemaVersion) ||
		registry.Bindings == nil || len(registry.Bindings) > MaxNames {
		return nil, errors.New("announce: invalid lane name registry")
	}
	seen := make(map[string]bool)
	for i, b := range registry.Bindings {
		// The v1 registry already stored an authoritative tab key. No
		// session address or live process can change that binding.
		if b.LaneKey == "" {
			b.LaneKey = b.PreferenceKey
		}
		// Additive migration on read: an older file that stored the bare
		// pane key reads as that pane's tab 0, and the next write persists
		// the new form. No field is renamed or repurposed.
		b.PreferenceKey, b.LaneKey = CanonicalLaneKey(b.PreferenceKey), CanonicalLaneKey(b.LaneKey)
		registry.Bindings[i] = b
		if !validBinding(b) || seen[b.Name] {
			return nil, errors.New("announce: invalid or duplicate lane name binding")
		}
		seen[b.Name] = true
	}
	for _, b := range registry.Bindings {
		if b.AliasFor == "" {
			continue
		}
		found := false
		for _, target := range registry.Bindings {
			if target.Name == b.AliasFor && target.AliasFor == "" && target.Project == b.Project && target.PreferenceKey == b.PreferenceKey {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("announce: invalid lane alias target")
		}
	}
	sort.Slice(registry.Bindings, func(i, j int) bool { return registry.Bindings[i].Name < registry.Bindings[j].Name })
	return registry.Bindings, nil
}

// namedReadBounded refuses special files and leaf symlinks, checks the opened
// descriptor and its identity, and never quarantines or alters inspected bytes.
// Ancestor directory replacement by another local process is not prevented.
func namedReadBounded(path string, limit int64) ([]byte, error) {
	if path == "" {
		return nil, errors.New("announce: support path unavailable")
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !namedDataFileSafe(before) || before.Size() > limit {
		return nil, errors.New("announce: state is not a bounded regular file")
	}
	flags, supported := namedReadFlags()
	if !supported {
		return nil, errors.New("announce: nofollow state reads are unsupported on this platform")
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !namedDataFileSafe(opened) || !os.SameFile(before, opened) || opened.Size() > limit {
		return nil, errors.New("announce: state changed before inspection")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("announce: state exceeds size limit")
	}
	after, err := os.Lstat(path)
	if err != nil || !namedDataFileSafe(after) || !os.SameFile(opened, after) || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return nil, errors.New("announce: state changed during inspection")
	}
	return data, nil
}

// Unique temp files avoid the shared predictable .tmp writer of legacy stores.
// A rename replaces a directory entry rather than following a destination link.
func namedWriteAtomic(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil && !namedDataFileSafe(info) {
		return errors.New("announce: destination is not a private owned file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".announce-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("announce: atomic state replacement: %w", err)
	}
	flags, supported := namedReadFlags()
	if !supported {
		return errors.New("announce: nofollow directory sync is unsupported")
	}
	directory, err := os.OpenFile(filepath.Dir(path), flags, 0)
	if err != nil {
		return err
	}
	defer directory.Close()
	if info, err := directory.Stat(); err != nil || !info.IsDir() {
		return errors.New("announce: state parent is not a directory")
	}
	return directory.Sync()
}

// namedLock uses the existing flock implementation and exactly the same wire
// lock path as Swift, but never follows or chmods an existing path. This is
// intentionally local to named stores; legacy store.Lock stays unchanged.
func namedLock(path string) (func(), error) {
	trace := newMailboxLockTrace()
	release, err := namedLockScoped(path, mailboxLockScope{}, trace)
	if err != nil {
		trace.flush()
		return nil, err
	}
	return func() { release(); trace.flush() }, nil
}

func namedLockScoped(path string, scope mailboxLockScope, trace *mailboxLockTrace) (func(), error) {
	return namedLockWithRuntime(path, scope, trace.lockRuntime())
}

func namedLockWithRuntime(path string, scope mailboxLockScope, rt *mailboxLockRuntime) (func(), error) {
	attempt := newMailboxLockAttempt(scope, rt)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		attempt.emit("error")
		return nil, err
	}
	before, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		attempt.emit("error")
		return nil, err
	}
	if err == nil && !namedLockFileSafe(before) {
		attempt.emit("refused")
		return nil, errors.New("announce: unsafe named lock file")
	}
	flags, supported := namedReadFlags()
	if !supported {
		attempt.emit("refused")
		return nil, errors.New("announce: nofollow named locks unsupported on this platform")
	}
	f, err := os.OpenFile(path, flags|os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		attempt.emit("error")
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !namedLockFileSafe(opened) || (before != nil && !os.SameFile(before, opened)) {
		attempt.closeUnacquired(f, "refused")
		return nil, errors.New("announce: unsafe or changed named lock file")
	}
	var locked bool
	var stats namedLockStats
	if attempt == nil {
		locked, stats, err = namedTryLockRetrying(f)
	} else {
		locked, err = attempt.tryLockRetrying(f)
		stats = namedLockStats{Attempts: attempt.record.Attempts, Elapsed: time.Duration(attempt.record.WaitNS)}
	}
	if err != nil || !locked {
		if err != nil {
			attempt.closeUnacquired(f, "error")
			return nil, err
		}
		attempt.closeUnacquired(f, "timed_out")
		return nil, fmt.Errorf("%w: another process (the app's periodic drain, or another commandem announce/name set) held the lock across %d attempts over %s; retry. No state was changed",
			errNamedLockBusy, stats.Attempts, stats.Elapsed.Round(10*time.Millisecond))
	}
	release := func() { attempt.release(f, "acquired") }
	current, err := os.Lstat(path)
	if err != nil || !namedLockFileSafe(current) || !os.SameFile(opened, current) {
		attempt.release(f, "refused")
		return nil, errors.New("announce: named lock changed during acquisition")
	}
	return release, nil
}

// NameForPreferenceKey returns the permanent lane name bound to the exact
// tab preference key, or "" when the tab has none (or the registry cannot be
// read: a name is a display nicety, so a read failure degrades to the exact
// address rather than blocking a send). The lookup is a read-only inspection
// and never takes the names lock. Renamed (old) names are aliases (AliasFor
// set): they still resolve for delivery via LookupName but are never the
// sender label, which is the tab's CURRENT name. Several distinct current
// names on one tab resolve to the alphabetically first, so it is stable.
func NameForPreferenceKey(preferenceKey string) string {
	if preferenceKey == "" {
		return ""
	}
	bindings, err := ListNames()
	if err != nil {
		return ""
	}
	best := ""
	for _, b := range bindings {
		if b.AliasFor == "" && SameLaneKey(b.PreferenceKey, preferenceKey) && (best == "" || b.Name < best) {
			best = b.Name
		}
	}
	return best
}
