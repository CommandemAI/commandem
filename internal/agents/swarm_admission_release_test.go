package agents

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// These controls retire one actual pipe-held turn while a sibling is still
// running in the same owner process. They reuse the accepted provider-free
// admission fixture without changing its transport or watched classification.
func swarmLeaseRequireMarkerPending(t *testing.T, turn *swarmAdmissionTurn, label string) {
	t.Helper()
	turn.requireStarted(t)
	if turn.unattended {
		// UnattendedTurn collects assistant text instead of emitting to the
		// watched fixture's message channel. Witness its actual successful
		// cmd.Start and held pipe now; FinishHealthy verifies the returned
		// marker=1 and unattended mode after the owned child drains.
		swarmLeaseRequirePending(t, turn, label)
		return
	}
	want := "marker=unset"
	select {
	case marker := <-turn.message:
		if marker != want {
			t.Fatalf("instrument_invalid: %s actual child marker=%q want=%q", label, marker, want)
		}
	case result := <-turn.done:
		turn.result = &result
		t.Fatalf("instrument_invalid: %s finished without its held-child marker: %v", label, result.err)
	case <-time.After(3 * time.Second):
		t.Fatalf("instrument_invalid: %s actual child marker was not delivered", label)
	}
	swarmLeaseRequirePending(t, turn, label)
}

func swarmLeaseRequirePending(t *testing.T, turn *swarmAdmissionTurn, label string) {
	t.Helper()
	if turn.result != nil {
		t.Fatalf("instrument_invalid: %s no longer has an untouched held pipe", label)
	}
	select {
	case result := <-turn.done:
		turn.result = &result
		t.Fatalf("instrument_invalid: %s finished before its own pipe release: %v", label, result.err)
	default:
	}
}

func swarmLeaseFinishHealthy(t *testing.T, turn *swarmAdmissionTurn, label string) {
	t.Helper()
	turn.finish(t, true)
	want := "marker=unset"
	if turn.unattended {
		want = "marker=1"
	}
	if turn.result == nil || turn.result.err != nil || turn.result.sid != "fixture-session" ||
		turn.result.text != want || turn.startCount.Load() != 1 {
		t.Fatalf("instrument_invalid: %s did not finish its witnessed healthy turn", label)
	}
	if turn.unattended && turn.agent.gotMode != UnattendedAgentMode {
		t.Fatalf("instrument_invalid: %s unattended mode was not delivered", label)
	}
}

func swarmLeaseSnapshot(t *testing.T, label string) []holder {
	t.Helper()
	info, err := os.Stat(LockPath() + ".lck")
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("instrument_invalid: actual admission lock sentinel missing: %v", err)
	}
	entries := swarmAdmissionHolders(t)
	for _, entry := range entries {
		if entry.PID != os.Getpid() || entry.ProcStarted == "" || entry.StartedAt.IsZero() ||
			!filepath.IsAbs(entry.Key) {
			t.Fatalf("instrument_invalid: incomplete original live holder tuple: %+v", entry)
		}
		t.Logf("%s_full_holder=%+v", label, entry)
	}
	return entries
}

func swarmLeaseRequireOnly(t *testing.T, label string, entries []holder, want holder) {
	t.Helper()
	if len(entries) != 1 || !reflect.DeepEqual(entries[0], want) {
		t.Errorf("live_sibling_retirement_violation: %s ledger=%+v want_only=%+v", label, entries, want)
	}
}

func TestSwarmAdmissionReleaseRetainsLiveSiblingTurn(t *testing.T) {
	t.Run("tripwire_discriminates", func(t *testing.T) {
		home := swarmAdmissionEnvironment(t)
		cmd := exec.Command(filepath.Join(home, "tools", "codex"))
		err := cmd.Run()
		var exit *exec.ExitError
		raw, readErr := os.ReadFile(filepath.Join(home, "provider-called"))
		if !errors.As(err, &exit) || exit.ExitCode() != 97 || readErr != nil || string(raw) != "invoked\n" {
			t.Fatalf("instrument_invalid: deliberate provider tripwire did not discriminate: run=%v read=%v", err, readErr)
		}
	})

	t.Run("same_directory_watched_sibling", func(t *testing.T) {
		home := swarmAdmissionEnvironment(t)
		dir := swarmAdmissionWorkingDir(t)
		a := swarmAdmissionLaunch(t, "codex", dir, false)
		swarmLeaseRequireMarkerPending(t, a, "A")
		initial := swarmLeaseSnapshot(t, "A_started")
		if len(initial) != 1 || initial[0].Key != dir || initial[0].Task != "chat:codex" {
			t.Fatalf("instrument_invalid: watched A did not own its expected exact holder: %+v", initial)
		}
		aHolder := initial[0]
		b := swarmAdmissionLaunch(t, "codex", dir, false)
		swarmLeaseRequireMarkerPending(t, b, "B")
		both := swarmLeaseSnapshot(t, "A_and_B_started")
		if len(both) != 2 {
			t.Fatalf("instrument_invalid: actual watched children did not have two original holders: %+v", both)
		}
		var bHolder holder
		matchedA := false
		for _, entry := range both {
			if entry.Key != dir || entry.Task != "chat:codex" {
				t.Fatalf("instrument_invalid: watched child holder identity changed: %+v", entry)
			}
			if reflect.DeepEqual(entry, aHolder) {
				matchedA = true
			} else {
				bHolder = entry
			}
		}
		if !matchedA || bHolder.ProcStarted == "" {
			t.Fatal("instrument_invalid: full original A and B holder tuples could not be distinguished")
		}

		// Waiting for A's completion channel also waits for runAgentTurn's
		// deferred release. B's distinct pipe is not released or canceled.
		swarmLeaseFinishHealthy(t, a, "A")
		swarmLeaseRequirePending(t, b, "B_after_A_finished")
		afterA := swarmLeaseSnapshot(t, "A_finished_B_held")
		t.Logf("lease_verdict after_A_holder_count=%d B_pending=true", len(afterA))
		swarmLeaseRequireOnly(t, "after A finishes while B is held", afterA, bHolder)

		c := swarmAdmissionLaunch(t, "codex", dir, true)
		cStarted := false
		cBusy := false
		select {
		case <-c.started:
			cStarted = true
			swarmLeaseRequireMarkerPending(t, c, "unexpected_C")
		case result := <-c.done:
			c.result = &result
			var busy *ErrBusy
			cBusy = errors.As(result.err, &busy)
			if !cBusy || busy.Global || busy.Limit != 1 || busy.Project != "swarm-admission-fixture" ||
				busy.Task != bHolder.Task || busy.PID != bHolder.PID || !busy.Since.Equal(bHolder.StartedAt) ||
				len(busy.Active) != 1 || busy.Active[0].Task != bHolder.Task || busy.Active[0].PID != bHolder.PID ||
				!busy.Active[0].Since.Equal(bHolder.StartedAt) || c.startCount.Load() != 0 || len(c.message) != 0 {
				t.Fatalf("instrument_invalid: C did not return the exact project Busy holder without a child: %v", result.err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("instrument_invalid: C neither started nor returned an admission verdict")
		}
		swarmLeaseRequirePending(t, b, "B_during_C_verdict")
		t.Logf("lease_verdict B_pending=true unattended_C_started=%t unattended_C_project_busy=%t", cStarted, cBusy)
		if cStarted || !cBusy {
			t.Error("premature_unattended_admission: C actually started while watched sibling B remained pipe-held")
		}
		// Do not abort on the original-source admission failure: the unexpected
		// C is healthy and owned, and must drain before B's pipe is released.
		if cStarted {
			swarmLeaseRequirePending(t, b, "B_while_C_is_draining")
			swarmLeaseFinishHealthy(t, c, "unexpected_C")
		} else {
			c.finish(t, false)
			swarmLeaseRequireOnly(t, "after C refusal while B is held", swarmLeaseSnapshot(t, "C_refused_B_held"), bHolder)
		}
		swarmLeaseRequirePending(t, b, "B_after_C_drained")
		swarmLeaseFinishHealthy(t, b, "B")
		if entries := swarmLeaseSnapshot(t, "A_B_C_drained"); len(entries) != 0 {
			t.Fatalf("instrument_invalid: owned A/B/C did not drain all holders: %+v", entries)
		}

		d := swarmAdmissionLaunch(t, "codex", dir, true)
		swarmLeaseRequireMarkerPending(t, d, "healthy_D_after_B_drains")
		if entries := swarmLeaseSnapshot(t, "D_started"); len(entries) != 1 || entries[0].Key != dir || entries[0].Task != "unattended:codex" {
			t.Fatalf("instrument_invalid: new unattended D lacked its actual isolated holder: %+v", entries)
		}
		swarmLeaseFinishHealthy(t, d, "D")
		if entries := swarmLeaseSnapshot(t, "D_drained"); len(entries) != 0 {
			t.Fatalf("instrument_invalid: healthy D did not drain its holder: %+v", entries)
		}
		swarmAdmissionNoProvider(t, home)
	})

	t.Run("distinct_directory_sibling", func(t *testing.T) {
		home := swarmAdmissionEnvironment(t)
		aDir, bDir := swarmAdmissionWorkingDir(t), swarmAdmissionWorkingDir(t)
		a := swarmAdmissionLaunch(t, "codex", aDir, false)
		swarmLeaseRequireMarkerPending(t, a, "distinct_A")
		b := swarmAdmissionLaunch(t, "codex", bDir, false)
		swarmLeaseRequireMarkerPending(t, b, "distinct_B")
		entries := swarmLeaseSnapshot(t, "distinct_A_and_B_started")
		var bHolder holder
		aCount, bCount := 0, 0
		for _, entry := range entries {
			if entry.Task != "chat:codex" {
				t.Fatalf("instrument_invalid: distinct watched identity changed: %+v", entry)
			}
			switch entry.Key {
			case aDir:
				aCount++
			case bDir:
				bCount++
				bHolder = entry
			default:
				t.Fatalf("instrument_invalid: distinct holder used an unexpected directory: %+v", entry)
			}
		}
		if len(entries) != 2 || aCount != 1 || bCount != 1 || bHolder.ProcStarted == "" {
			t.Fatalf("instrument_invalid: distinct-directory children lacked their actual holders: %+v", entries)
		}
		swarmLeaseFinishHealthy(t, a, "distinct_A")
		swarmLeaseRequirePending(t, b, "distinct_B_after_A_finished")
		swarmLeaseRequireOnly(t, "distinct B after A finishes", swarmLeaseSnapshot(t, "distinct_A_finished"), bHolder)

		// A's released directory genuinely admits unattended work while the
		// unrelated watched B remains held in its own directory.
		d := swarmAdmissionLaunch(t, "codex", aDir, true)
		swarmLeaseRequireMarkerPending(t, d, "distinct_healthy_D")
		swarmLeaseRequirePending(t, b, "distinct_B_during_D")
		entries = swarmLeaseSnapshot(t, "distinct_B_and_D_started")
		bCount, dCount := 0, 0
		for _, entry := range entries {
			if reflect.DeepEqual(entry, bHolder) {
				bCount++
			} else if entry.Key == aDir && entry.Task == "unattended:codex" {
				dCount++
			}
		}
		if len(entries) != 2 || bCount != 1 || dCount != 1 {
			t.Fatalf("instrument_invalid: distinct healthy opposite did not have two actual holders: %+v", entries)
		}
		swarmLeaseFinishHealthy(t, d, "distinct_D")
		swarmLeaseRequirePending(t, b, "distinct_B_after_D_finished")
		swarmLeaseRequireOnly(t, "distinct B after D finishes", swarmLeaseSnapshot(t, "distinct_D_drained"), bHolder)
		swarmLeaseFinishHealthy(t, b, "distinct_B")
		if entries := swarmLeaseSnapshot(t, "distinct_all_drained"); len(entries) != 0 {
			t.Fatalf("instrument_invalid: distinct healthy controls leaked holders: %+v", entries)
		}
		swarmAdmissionNoProvider(t, home)
	})
}
