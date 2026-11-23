package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// These controls reuse the sibling held-child fixture, but invoke the actual
// planning/account-bound public entry points. Account and AgentHome arguments
// are already-resolved synthetic metadata, not a registry-resolution fixture.
func swarmAdmissionPlanningLaunch(t *testing.T, entryPoint, provider, dir, account, agentHome string) *swarmAdmissionTurn {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	turn := &swarmAdmissionTurn{
		reader: reader, writer: writer, cancel: cancel,
		started: make(chan struct{}), message: make(chan string, 1),
		done: make(chan swarmAdmissionResult, 1), unattended: true,
	}
	providerHomeKey := "CODEX_HOME"
	if provider == "gemini" {
		providerHomeKey = "GEMINI_CLI_HOME"
	}
	turn.agent = &swarmAdmissionPipeAgent{
		fakeTurnAgent: fakeTurnAgent{name: provider, script: fmt.Sprintf(`
printf '{"T":"msg","Text":"marker=%%s"}\n' "${COMMANDEM_AGENT_RUN:-unset}"
printf '{"T":"msg","Text":"provider_home=%%s"}\n' "${%s:-unset}"
IFS= read -r fixture_release
printf '%%s\n' '{"T":"result","Sid":"fixture-session"}'
`, providerHomeKey)},
		input: reader,
	}
	ctx = WithProviderRequestWriteHook(ctx, func() error {
		if turn.startCount.Add(1) == 1 {
			close(turn.started)
		}
		return nil
	})
	t.Cleanup(func() {
		turn.release()
		turn.cancel()
		_ = turn.reader.Close()
		_ = turn.writer.Close()
		if turn.result == nil {
			select {
			case result := <-turn.done:
				turn.result = &result
			case <-time.After(7 * time.Second):
				t.Error("instrument_invalid: owned planning/account turn did not drain after cancellation")
			}
		}
	})
	go func() {
		var result swarmAdmissionResult
		switch entryPoint {
		case "plan":
			result.text, result.sid, _, result.err = PlanAgentTurn(ctx, turn.agent,
				"swarm-planning-fixture", dir, "fixture-model", "medium", "local fixture plan")
		case "plan_account":
			result.text, result.sid, _, result.err = PlanAgentTurnWithAccount(ctx, turn.agent,
				"swarm-planning-fixture", dir, "fixture-model", "medium", "local fixture plan", account, agentHome)
		case "unattended_account":
			result.text, result.sid, _, result.err = UnattendedTurnWithAccount(ctx, turn.agent,
				"swarm-planning-fixture", dir, "fixture-model", "medium", "local fixture task", "", account, agentHome)
		default:
			result.err = fmt.Errorf("instrument_invalid: unsupported planning fixture entry point %q", entryPoint)
		}
		turn.done <- result
	}()
	return turn
}

func swarmAdmissionPlanningFinish(t *testing.T, turn *swarmAdmissionTurn, expectedMode, expectedHome string) {
	t.Helper()
	turn.release()
	if turn.result == nil {
		select {
		case result := <-turn.done:
			turn.result = &result
		case <-time.After(3 * time.Second):
			turn.cancel()
			t.Fatal("instrument_invalid: released planning/account fixture failed to finish")
		}
	}
	if turn.result.err != nil || turn.result.sid != "fixture-session" || turn.startCount.Load() != 1 {
		t.Errorf("instrument_invalid: healthy planning/account turn sid=%q starts=%d err=%v",
			turn.result.sid, turn.startCount.Load(), turn.result.err)
	}
	if turn.agent.gotMode != expectedMode {
		t.Errorf("instrument_invalid: adapter received mode=%q want=%q", turn.agent.gotMode, expectedMode)
	}
	wantText := "marker=1\nprovider_home=" + expectedHome
	if turn.result.text != wantText {
		t.Errorf("instrument_invalid: delivered headless treatment=%q want=%q", turn.result.text, wantText)
	}
}

func swarmAdmissionPlanningHome(t *testing.T, fixtureHome, provider, account string) string {
	t.Helper()
	if account == "" {
		key := "CODEX_HOME"
		if provider == "gemini" {
			key = "GEMINI_CLI_HOME"
		}
		return os.Getenv(key)
	}
	selected := filepath.Join(fixtureHome, "selected-profiles", provider+"-"+account)
	if err := os.MkdirAll(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	return selected
}

func TestSwarmAdmissionPlanningAndAccountModes(t *testing.T) {
	for _, provider := range []string{"codex", "gemini"} {
		entryPoints := []string{"unattended_account"}
		if provider == "codex" {
			entryPoints = append(entryPoints, "plan", "plan_account")
		}
		for _, entryPoint := range entryPoints {
			t.Run(provider+"_"+entryPoint, func(t *testing.T) {
				originalSystemHome := os.Getenv("HOME")
				home := swarmAdmissionEnvironment(t)
				dir := swarmAdmissionWorkingDir(t)
				account := ""
				if entryPoint != "plan" {
					account = "FixturePrimary"
				}
				selectedHome := swarmAdmissionPlanningHome(t, home, provider, account)
				argumentHome := selectedHome
				if entryPoint == "plan" {
					argumentHome = "" // unbound planning inherits only the fixture-owned environment
				}
				turn := swarmAdmissionPlanningLaunch(t, entryPoint, provider, dir, account, argumentHome)
				turn.requireStarted(t)
				select {
				case result := <-turn.done:
					turn.result = &result
					t.Fatal("instrument_invalid: planning/account child completed before pipe release")
				default:
				}
				entries := swarmAdmissionHolders(t)
				wantTask := "unattended:" + provider
				if account != "" {
					wantTask += ":" + account
				}
				if len(entries) != 1 || entries[0].Task != wantTask || entries[0].Key != dir || entries[0].Project != "swarm-planning-fixture" {
					t.Errorf("planning/account held identity=%+v want exact task=%q and fixture directory/project", entries, wantTask)
				}
				mode := "plan"
				if entryPoint == "unattended_account" {
					mode = UnattendedAgentMode
				}
				swarmAdmissionPlanningFinish(t, turn, mode, selectedHome)
				if got := len(swarmAdmissionHolders(t)); got != 0 {
					t.Errorf("instrument_invalid: final planning/account ledger=%d want0", got)
				}
				if os.Getenv("HOME") != originalSystemHome {
					t.Error("instrument_invalid: system HOME changed")
				}
				swarmAdmissionNoProvider(t, home)
			})
		}
	}
}

// Observe actual completed grace waits instead of charging their progress against
// a total three-second deadline. The original three-second no-progress threshold
// and the turn's eight-second context remain separate failure boundaries.
func swarmAdmissionPlanningObserveSecond(turn *swarmAdmissionTurn, progress <-chan struct{}) (started, stalled bool, observed int) {
	started, _, stalled, observed = swarmAdmissionObserveSecond(turn, progress)
	return started, stalled, observed
}

func TestSwarmAdmissionPlanningDefaultSameDirectory(t *testing.T) {
	cases := []struct {
		name, firstEntry, secondEntry string
		firstAccount, secondAccount   string
	}{
		{"plan_pair", "plan", "plan", "", ""},
		{"watched_then_plan", "watched", "plan", "", ""},
		{"plan_then_watched", "plan", "watched", "", ""},
		{"distinct_profiles_do_not_exempt_plans", "plan_account", "plan_account", "FixturePrimary", "FixtureSecondary"},
		{"plan_then_unattended_account", "plan_account", "unattended_account", "FixturePrimary", "FixtureSecondary"},
		{"unattended_account_then_plan", "unattended_account", "plan_account", "FixturePrimary", "FixtureSecondary"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			originalSystemHome := os.Getenv("HOME")
			home := swarmAdmissionEnvironment(t)
			dir := swarmAdmissionWorkingDir(t)
			firstHome := swarmAdmissionPlanningHome(t, home, "codex", c.firstAccount)
			secondProvider := "gemini"
			if c.secondEntry == "plan" || c.secondEntry == "plan_account" {
				secondProvider = "codex"
			}
			secondHome := swarmAdmissionPlanningHome(t, home, secondProvider, c.secondAccount)
			grace := swarmAdmissionObserveGrace(t)
			var first, second *swarmAdmissionTurn
			if c.firstEntry == "watched" {
				first = swarmAdmissionLaunch(t, "codex", dir, false)
			} else {
				first = swarmAdmissionPlanningLaunch(t, c.firstEntry, "codex", dir, c.firstAccount, firstHome)
			}
			first.requireStarted(t)
			before := swarmAdmissionHolders(t)
			if len(before) != 1 {
				t.Fatalf("instrument_invalid: first planning/mixed ledger=%d want1", len(before))
			}
			if c.secondEntry == "watched" {
				second = swarmAdmissionLaunch(t, "gemini", dir, false)
			} else {
				second = swarmAdmissionPlanningLaunch(t, c.secondEntry, secondProvider, dir, c.secondAccount, secondHome)
			}
			secondStarted, stalled, _ := swarmAdmissionPlanningObserveSecond(second, grace.progress)
			switch {
			case secondStarted:
				t.Error("planning_singleflight_violation: second child started while same-directory planning/unattended holder remained pending")
			case stalled:
				t.Fatal("instrument_invalid: second planning/mixed turn neither started nor refused within bound")
			default:
				result := *second.result
				var busy *ErrBusy
				if !errors.As(result.err, &busy) || busy.Global || busy.Limit != 1 || busy.Task != before[0].Task || second.startCount.Load() != 0 {
					t.Errorf("instrument_invalid: planning/mixed refusal lacked exact non-global held busy cause: %v", result.err)
				}
				var quota *QuotaExhaustedError
				if errors.As(result.err, &quota) || errors.As(ClassifyQuotaError(secondProvider, c.secondAccount, result.err), &quota) {
					t.Error("local admission refusal was misclassified as provider quota")
				}
			}
			if got := swarmAdmissionHolders(t); len(got) != 1 || got[0].Task != before[0].Task {
				t.Errorf("planning/mixed refusal changed held ledger: before=%+v after=%+v", before, got)
			}
			select {
			case result := <-first.done:
				first.result = &result
				t.Error("instrument_invalid: original held child completed before admission verdict")
			default:
			}
			// Same-PID/directory release is collective; all assertions above
			// precede either release and do not imply independent retirement.
			first.release()
			second.release()
			if c.firstEntry == "watched" {
				first.finish(t, true)
			} else {
				mode := "plan"
				if c.firstEntry == "unattended_account" {
					mode = UnattendedAgentMode
				}
				swarmAdmissionPlanningFinish(t, first, mode, firstHome)
			}
			if secondStarted && c.secondEntry != "watched" {
				mode := "plan"
				if c.secondEntry == "unattended_account" {
					mode = UnattendedAgentMode
				}
				swarmAdmissionPlanningFinish(t, second, mode, secondHome)
			} else {
				second.finish(t, secondStarted)
			}
			if got := len(swarmAdmissionHolders(t)); got != 0 {
				t.Errorf("instrument_invalid: final planning/mixed ledger=%d want0", got)
			}
			if os.Getenv("HOME") != originalSystemHome {
				t.Error("instrument_invalid: system HOME changed")
			}
			swarmAdmissionNoProvider(t, home)
		})
	}
}

// A synthetic own-PID identity delay qualifies the old planning observer's
// boundary independently from admission policy. The first actual pipe-held
// child and its exact ledger identity are established before delay is armed.
func TestSwarmAdmissionPlanningDelayedObserverDefaultSameDirectory(t *testing.T) {
	for _, c := range []struct {
		name, firstEntry, secondEntry string
		disconnectProgress            bool
	}{
		{"plan_then_unattended_account", "plan_account", "unattended_account", false},
		{"unattended_account_then_plan", "unattended_account", "plan_account", false},
		{"plan_then_unattended_account_disconnected", "plan_account", "unattended_account", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			originalSystemHome := os.Getenv("HOME")
			home := swarmAdmissionEnvironment(t)
			dir := swarmAdmissionWorkingDir(t)
			const firstAccount, secondAccount = "FixturePrimary", "FixtureSecondary"
			firstHome := swarmAdmissionPlanningHome(t, home, "codex", firstAccount)
			secondProvider := "gemini"
			if c.secondEntry == "plan" || c.secondEntry == "plan_account" {
				secondProvider = "codex"
			}
			secondHome := swarmAdmissionPlanningHome(t, home, secondProvider, secondAccount)
			const delay = 120 * time.Millisecond
			ps := swarmFixtureInstallPSDelay(t, home, delay)
			ps.Calibrate(t)
			grace := swarmAdmissionObserveGrace(t)

			first := swarmAdmissionPlanningLaunch(t, c.firstEntry, "codex", dir, firstAccount, firstHome)
			first.requireStarted(t)
			before := swarmAdmissionHolders(t)
			if len(before) != 1 || before[0].Task != "unattended:codex:"+firstAccount || before[0].Key != dir || before[0].Project != "swarm-planning-fixture" || before[0].PID != os.Getpid() || before[0].ProcStarted == "" || before[0].StartedAt.IsZero() {
				t.Fatal("instrument_invalid: first planning holder lacks exact account/task/key/project/process identity")
			}
			select {
			case result := <-first.done:
				first.result = &result
				t.Fatal("instrument_invalid: first planning child completed before delay was armed")
			default:
			}

			ps.Arm(t)
			began := time.Now()
			second := swarmAdmissionPlanningLaunch(t, c.secondEntry, secondProvider, dir, secondAccount, secondHome)
			progress := (<-chan struct{})(grace.progress)
			if c.disconnectProgress {
				progress = nil // Keep every real wait/emission; disconnect only observation.
			}
			secondStarted, stalled, observed := swarmAdmissionPlanningObserveSecond(second, progress)
			if stalled {
				// This drains only the SAME attempt, for at most four more
				// seconds, while the first holder is still unreleased.
				swarmAdmissionDrainLateResult(t, second)
			}
			elapsed := time.Since(began)
			if secondStarted || second.startCount.Load() != 0 {
				ps.Disarm(t)
				select {
				case result := <-first.done:
					first.result = &result
					t.Fatal("instrument_invalid: first child completed or cancelled before forbidden-admission witness")
				default:
				}
				if first.startCount.Load() != 1 || second.startCount.Load() != 1 {
					t.Fatal("instrument_invalid: forbidden-admission request did not follow exactly one first and second actual child start")
				}
				snapshot := swarmAdmissionHolders(t)
				firstPresent, secondPresent := false, false
				for _, entry := range snapshot {
					firstPresent = firstPresent || entry == before[0]
					secondPresent = secondPresent || (entry.Task == "unattended:"+secondProvider+":"+secondAccount && entry.Key == dir && entry.Project == "swarm-planning-fixture" && entry.PID == os.Getpid() && entry.ProcStarted == before[0].ProcStarted && !entry.StartedAt.IsZero())
				}
				if !firstPresent || !secondPresent || len(snapshot) != 2 {
					t.Fatal("instrument_invalid: forbidden-admission snapshot did not retain exact first tuple and one actual second holder")
				}
				select {
				case result := <-second.done:
					second.result = &result
					t.Fatal("instrument_invalid: forbidden second child completed before its owned pipe release")
				default:
				}
				t.Log("planning_forbidden_admission_snapshot first_pipe_held=true first_tuple_present=true second_actual_start=true second_tuple_present=true holder_count=2")
				secondMode := "plan"
				if c.secondEntry == "unattended_account" {
					secondMode = UnattendedAgentMode
				}
				// The original public launcher and finish helper must deliver
				// real mode/home/marker/session output from the actual second
				// child while the first pipe remains held. This is stronger
				// than a synthetic start notification or permissive ledger.
				swarmAdmissionPlanningFinish(t, second, secondMode, secondHome)
				if t.Failed() {
					t.Fatal("instrument_invalid: forbidden actual second child failed mode/home/session/marker delivery")
				}
				select {
				case result := <-first.done:
					first.result = &result
					t.Fatal("instrument_invalid: first child completed or cancelled during forbidden second-child delivery")
				default:
				}
				t.Log("planning_forbidden_admission_delivery second_mode_home_session_marker_verified=true first_pipe_still_held=true")
				t.Error("planning_singleflight_violation: forbidden second actual child completed valid delivery while the original first child remained pipe-held")
				// Existing same-PID/directory release is collective: finishing
				// the second may remove both ledger records. Only the earlier
				// two-holder snapshot proves simultaneous ledger identity;
				// the subsequent first.done checks prove its physical hold.
				firstMode := "plan"
				if c.firstEntry == "unattended_account" {
					firstMode = UnattendedAgentMode
				}
				swarmAdmissionPlanningFinish(t, first, firstMode, firstHome)
				if got := len(swarmAdmissionHolders(t)); got != 0 {
					t.Fatalf("instrument_invalid: final forbidden-admission fixture ledger=%d want0", got)
				}
				if os.Getenv("HOME") != originalSystemHome {
					t.Fatal("instrument_invalid: forbidden-admission fixture changed system HOME")
				}
				swarmAdmissionNoProvider(t, home)
				return
			}
			if second.result == nil {
				t.Fatal("instrument_invalid: delayed forbidden second attempt has no final result")
			}
			begins, ends := ps.Counts(t)
			ps.Disarm(t)

			var busy *ErrBusy
			if errors.Is(second.result.err, context.Canceled) || errors.Is(second.result.err, context.DeadlineExceeded) || !errors.As(second.result.err, &busy) || busy.Global || busy.Limit != 1 || busy.Project != before[0].Project || busy.Task != before[0].Task || busy.PID != before[0].PID || !busy.Since.Equal(before[0].StartedAt) || len(busy.Active) != 1 || busy.Active[0].Task != before[0].Task || busy.Active[0].PID != before[0].PID || !busy.Active[0].Since.Equal(before[0].StartedAt) {
				t.Fatal("instrument_invalid: delayed attempt lacks exact noncancelled non-global busy/oldest/active-held identity")
			}
			var quota *QuotaExhaustedError
			if errors.As(second.result.err, &quota) || errors.As(ClassifyQuotaError(secondProvider, secondAccount, second.result.err), &quota) {
				t.Fatal("instrument_invalid: local delayed admission refusal became provider quota")
			}
			if begins != 13 || ends != 13 || grace.waits.Load() != 12 || grace.emitted.Load() != 12 {
				t.Fatalf("instrument_invalid: delayed planning delivery begins=%d ends=%d waits=%d emitted=%d", begins, ends, grace.waits.Load(), grace.emitted.Load())
			}
			minimum := 13*delay + 12*150*time.Millisecond
			if elapsed < minimum {
				t.Fatalf("instrument_invalid: aggregate attempt elapsed_us=%d below delivered-query-and-wait floor_us=%d", elapsed.Microseconds(), minimum.Microseconds())
			}
			// Only the disconnected control leaves progress unread. Drain any
			// remaining events AFTER the final result, separately from those
			// actually consumed by the observer.
			collected := 0
		drain:
			for {
				select {
				case <-grace.progress:
					collected++
				default:
					break drain
				}
			}
			swarmAdmissionRequireGrace(t, grace, observed+collected, 12)
			if got := swarmAdmissionHolders(t); len(got) != 1 || got[0] != before[0] {
				t.Fatal("instrument_invalid: delayed planning verdict changed exact held ledger")
			}
			select {
			case result := <-first.done:
				first.result = &result
				t.Fatal("instrument_invalid: original planning child completed or cancelled before delayed verdict")
			default:
			}
			t.Logf("planning_delay_verdict disconnected=%t stalled=%t begins=%d ends=%d waits=%d emitted=%d observed=%d collected_after_result=%d elapsed_us=%d final_busy=true global=false limit=1 oldest_and_active_match=true second_starts=%d first_held=true cancelled=false", c.disconnectProgress, stalled, begins, ends, grace.waits.Load(), grace.emitted.Load(), observed, collected, elapsed.Microseconds(), second.startCount.Load())
			if c.disconnectProgress {
				if !stalled || observed != 0 {
					t.Error("planning_discrimination_failure: disconnected progress must retain the old observer stall with zero observed events")
				}
			} else if stalled {
				t.Error("intended_planning_observation_failure: original three-second total observer expired before the same attempt's exact final busy refusal")
			} else if observed != 12 {
				t.Errorf("planning_discrimination_failure: connected non-stalled observer events=%d want12", observed)
			}

			// Both original eight-second launch contexts and the first held
			// child survive every observation, delivery and semantic verdict.
			// Release/retirement checks retain the original fixture contract.
			first.release()
			second.release()
			mode := "plan"
			if c.firstEntry == "unattended_account" {
				mode = UnattendedAgentMode
			}
			swarmAdmissionPlanningFinish(t, first, mode, firstHome)
			second.finish(t, false)
			if got := len(swarmAdmissionHolders(t)); got != 0 {
				t.Fatalf("instrument_invalid: final delayed planning ledger=%d want0", got)
			}
			if os.Getenv("HOME") != originalSystemHome {
				t.Fatal("instrument_invalid: delayed planning fixture changed system HOME")
			}
			swarmAdmissionNoProvider(t, home)
		})
	}
}
