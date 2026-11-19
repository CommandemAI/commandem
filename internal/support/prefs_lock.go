package support

import (
	"errors"
	"fmt"
	"os"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// withPrefsLock runs fn while holding an exclusive cross-process advisory
// lock on path+".lck" (created if absent), covering a full
// read-modify-write cycle on settings.toml so two concurrent
// SavePreferences calls can never interleave into a lost update.
//
// internal/store.WithLock is the sibling primitive every other shared
// state file (state.json, agents.json, the agent run-lock in
// internal/agents) already uses for exactly this pattern, but
// internal/store imports internal/support (see SavePreferences's own
// "avoid an import cycle" note on its inline WriteAtomic), so support
// cannot import store back without creating one. This wraps the same
// internal/filelock primitive store.WithLock wraps, directly, to get
// identical semantics without the cycle:
//
//   - best-effort: if the lock file can't be opened or flocked, fn still
//     runs unlocked rather than wedging a single-user CLI action (the file
//     is a tiny sentinel; failure here is the exception, not the norm);
//   - the lock is held for fn's ENTIRE duration, not just the final write,
//     so a read-then-modify-then-write cycle is atomic against another
//     process doing the same.
//
// Reproduced incident (2026-10-12): two concurrent `commandem prefs --set` /
// `commandem roles set` invocations under heavy multi-agent load raced
// SavePreferences's unlocked read-modify-write (os.ReadFile -> diff against
// the desired struct -> tomledit line-edit -> write tmp -> rename). Process
// B read the file before process A's rename committed, but B's own rename
// committed after A's -- a classic lost update that silently reverted the
// owner's `roles.super_floor = off` back to the built-in default.
func withPrefsLock(path string, fn func() error) error {
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fn()
	}
	defer lf.Close()
	if err := filelock.Lock(lf); err != nil {
		return fn()
	}
	defer filelock.Unlock(lf)
	return fn()
}

// MutatePreferences performs a read-modify-write of settings.toml ENTIRELY
// under withPrefsLock: it loads the CURRENT on-disk Preferences fresh (not a
// snapshot the caller loaded earlier, outside any lock), lets fn mutate it in
// place, then saves -- all in one critical section with no unlocked gap.
//
// This is the safe replacement for the
// `support.LoadPreferences() -> mutate one field -> support.SavePreferences(wholeStruct)`
// pattern every prefs-writing command (prefs/roles/limits/model/persona) used.
// That pattern looked safe once SavePreferences's OWN internal read-modify-write
// got a lock (see withPrefsLock's doc comment above), but it is not: the
// Preferences VALUE passed to SavePreferences is a point-in-time copy from an
// earlier, unlocked LoadPreferences() call, carrying every OTHER field's value
// as of that earlier read -- including fields this call never intended to
// touch. SavePreferences has no way to tell "the user wants to change this
// field" apart from "this field merely looks different from fresh disk because
// my copy of it is stale"; by its own (correct) contract it treats any such
// mismatch as an intended change and overwrites it. So if another process
// commits a change to ANY field between this caller's LoadPreferences() and
// its eventual SavePreferences() call, that commit is silently reverted --
// even though this call never meant to touch that field. Locking only
// SavePreferences's internal span cannot fix this, because the caller's stale
// copy already exists before SavePreferences (and its lock) is ever entered.
//
// Reproduced (2026-10-12, same incident as withPrefsLock's): TestSavePreferencesConcurrentWritesSurvive
// in prefs_race_test.go demonstrates concurrent LoadPreferences-then-
// SavePreferences callers still lose updates with ONLY withPrefsLock applied;
// TestMutatePreferencesConcurrentWritesSurvive shows the same workers survive
// when routed through MutatePreferences instead. `commandem prefs`/`roles set`/
// `limits set`/`model`/`persona apply` all route their global-settings writes
// through this function (not Load+mutate+Save) as of the same fix.
//
// fn mutates the Preferences in place; a non-nil return aborts WITHOUT saving
// (e.g. a validation failure), so a rejected change never touches the file.
func MutatePreferences(fn func(*Preferences) error) error {
	path := SettingsPath()
	if path == "" {
		return errors.New("could not determine settings path")
	}
	return withPrefsLock(path, func() error {
		p, err := loadFreshLocked(path)
		if err != nil {
			return err
		}
		if err := fn(&p); err != nil {
			return err
		}
		// Audit finding (2026-10-13): this call used to go straight to
		// savePreferencesLocked, which -- unlike SavePreferences -- has never
		// validated a Preferences value. Every prefsSet/prefsClear write
		// routes through MutatePreferences, so a bad snooze_duration,
		// focus_window, roadmap_sync_poll_interval, or a newline-containing
		// agent_name persisted uncaught. See validatePreferences's doc
		// comment for the mechanism.
		if err := validatePreferences(p); err != nil {
			return err
		}
		return savePreferencesLocked(path, p)
	})
}

// loadFreshLocked reads settings.toml directly (no legacy-JSON migration,
// unlike the public LoadPreferences -- that migration calls back into
// SavePreferences, which would try to re-acquire withPrefsLock from inside
// a call that already holds it and deadlock). Callers must already be
// inside withPrefsLock(path, ...). A missing file yields a zero-value
// Preferences, matching LoadPreferences's own behavior in the no-legacy-file
// case; by the time settings.toml-writing commands run, LoadPreferences has
// almost always already migrated any legacy preferences.json elsewhere.
func loadFreshLocked(path string) (Preferences, error) {
	var p Preferences
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p, nil
		}
		return p, fmt.Errorf("read settings: %w", err)
	}
	if err := toml.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("parse settings: %w", err)
	}
	return p, nil
}
