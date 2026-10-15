package support

import (
	"fmt"
	"sync"
	"testing"
)

// missingRolesKeys reports which of workers expected `agentN -> valueN`
// Roles entries are absent or wrong in final, for the two tests below.
func missingRolesKeys(final Preferences, workers int) []string {
	var missing []string
	for i := 0; i < workers; i++ {
		key := fmt.Sprintf("agent%d", i)
		want := fmt.Sprintf("value%d", i)
		if got := final.Roles[key]; got != want {
			missing = append(missing, fmt.Sprintf("%s=%q (want %q)", key, got, want))
		}
	}
	return missing
}

// TestSavePreferencesAloneDoesNotSurviveConcurrentStaleCallers is the
// NEGATIVE CONTROL for the 2026-10-12 incident, kept RED on purpose (the
// "a gate never seen red is not known to work" doctrine): it proves the
// harness below can actually discriminate a real lost-update, and it
// documents a residual limitation callers must route around rather than
// pretending it doesn't exist.
//
// The incident: the owner set `roles.super_floor = off` and
// `roles.demotion_mode = never`, then found super_floor reverted to the
// built-in default under heavy concurrent multi-agent load. The initial
// diagnosis was that SavePreferences's own os.ReadFile -> diff -> tomledit
// edit -> write tmp -> rename cycle had no lock around it, so one process's
// rename could land between another's read and rename. That IS real (see
// withPrefsLock) and is now fixed -- SavePreferences's internal cycle is
// serialized.
//
// But locking SavePreferences's own internal span does not fully close the
// incident, and this test demonstrates why: every prefs-writing CLI command
// (prefs/roles/limits/model/persona, before this fix) called
// `support.LoadPreferences()` OUTSIDE any lock, mutated ONE field on that
// snapshot, then called `support.SavePreferences(wholeSnapshot)`. The
// snapshot already carries every OTHER field's value as of that earlier,
// unlocked read. SavePreferences cannot distinguish "the caller wants to
// change this field" from "this field only differs from fresh disk because
// the caller's copy is stale" -- by contract it treats any such mismatch as
// an intended change and overwrites it. So if another worker's commit lands
// between this worker's LoadPreferences() and its SavePreferences() call,
// that commit gets silently reverted, REGARDLESS of how SavePreferences's
// own internal RMW is locked.
//
// Each worker here reproduces exactly that external pattern: LoadPreferences
// (unlocked) -> set one distinct Roles key -> SavePreferences. It is
// EXPECTED to keep losing most updates even with withPrefsLock in place --
// see TestMutatePreferencesConcurrentWritesSurvive for the pattern that
// actually fixes this (and that every real call site now uses instead of
// calling SavePreferences directly from a Load-mutate-Save sequence).
// Finish every outer read before releasing the saves: this guarantees stale
// snapshots and avoids testing Windows open-destination rename denial instead
// of lost updates. The separate Windows held-reader test covers that denial.
func TestSavePreferencesAloneDoesNotSurviveConcurrentStaleCallers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	const workers = 20
	var wg sync.WaitGroup
	var loaded sync.WaitGroup
	loaded.Add(workers)
	saveReady := make(chan struct{})
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			cur, err := LoadPreferences() // the vulnerable OUTER, unlocked read
			loaded.Done()                 // signal errors too, so the release cannot deadlock
			<-saveReady
			if err != nil {
				errs[n] = fmt.Errorf("load: %w", err)
				return
			}
			if cur.Roles == nil {
				cur.Roles = map[string]string{}
			}
			cur.Roles[fmt.Sprintf("agent%d", n)] = fmt.Sprintf("value%d", n)
			errs[n] = SavePreferences(cur)
		}(i)
	}
	loaded.Wait()
	close(saveReady)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}

	final, err := LoadPreferences()
	if err != nil {
		t.Fatalf("final load: %v", err)
	}
	missing := missingRolesKeys(final, workers)
	// This is the documented, expected-red control: calling SavePreferences
	// directly from independently-stale snapshots is NOT concurrency-safe,
	// lock or no lock. If this ever reports 0 missing, the control no longer
	// discriminates (or the calling pattern changed) -- investigate, don't
	// just delete the assertion.
	if len(missing) == 0 {
		t.Fatalf("expected the naive Load-then-Save pattern to lose updates under concurrency " +
			"(control no longer discriminates -- did SavePreferences's contract change?)")
	}
	t.Logf("control: lost %d/%d concurrent updates via the naive pattern, as expected: %v",
		len(missing), workers, missing)
}

// TestMutatePreferencesConcurrentWritesSurvive is the FIX verification,
// mirroring internal/store's TestWithLockSerializesRMW pattern (counter
// incremented by N concurrent lock-held read-modify-writes must read back
// N, never less). Every worker here routes its single-key change through
// MutatePreferences -- the pattern the real prefs/roles/limits/model/persona
// call sites now use instead of Load-then-Save -- so the load, the mutation,
// and the save all happen inside ONE critical section with no unlocked gap
// for a sibling to commit into. Unlike
// TestSavePreferencesAloneDoesNotSurviveConcurrentStaleCallers, EVERY
// worker's change must survive.
func TestMutatePreferencesConcurrentWritesSurvive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	const workers = 20
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			errs[n] = MutatePreferences(func(p *Preferences) error {
				if p.Roles == nil {
					p.Roles = map[string]string{}
				}
				p.Roles[fmt.Sprintf("agent%d", n)] = fmt.Sprintf("value%d", n)
				return nil
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}

	final, err := LoadPreferences()
	if err != nil {
		t.Fatalf("final load: %v", err)
	}
	if missing := missingRolesKeys(final, workers); len(missing) > 0 {
		t.Fatalf("lost %d/%d concurrent updates through MutatePreferences (the fix should prevent this): %v",
			len(missing), workers, missing)
	}
	if got := len(final.Roles); got != workers {
		t.Fatalf("final Roles has %d entries, want %d: %+v", got, workers, final.Roles)
	}
}

// TestMutatePreferencesScalarFieldSurvives is the scalar-field twin of the
// map-key test above, matching the OWNER'S actual incident shape
// (roles.super_floor / roles.demotion_mode are plain string fields, not map
// entries). Two concurrent MutatePreferences calls each set a DIFFERENT
// scalar field; both must survive.
func TestMutatePreferencesScalarFieldSurvives(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var wg sync.WaitGroup
	var errA, errB error
	wg.Add(2)
	go func() {
		defer wg.Done()
		errA = MutatePreferences(func(p *Preferences) error {
			p.RolesSuperFloor = "off"
			return nil
		})
	}()
	go func() {
		defer wg.Done()
		errB = MutatePreferences(func(p *Preferences) error {
			p.RolesDemotionMode = "never"
			return nil
		})
	}()
	wg.Wait()
	if errA != nil {
		t.Fatalf("super_floor writer: %v", errA)
	}
	if errB != nil {
		t.Fatalf("demotion_mode writer: %v", errB)
	}

	final, err := LoadPreferences()
	if err != nil {
		t.Fatalf("final load: %v", err)
	}
	if final.RolesSuperFloor != "off" {
		t.Errorf("roles.super_floor = %q, want %q (the owner's exact reverted field)", final.RolesSuperFloor, "off")
	}
	if final.RolesDemotionMode != "never" {
		t.Errorf("roles.demotion_mode = %q, want %q", final.RolesDemotionMode, "never")
	}
}
