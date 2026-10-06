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
		for _, entryPoint := range []string{"plan", "plan_account", "unattended_account"} {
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
			secondHome := swarmAdmissionPlanningHome(t, home, "gemini", c.secondAccount)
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
				second = swarmAdmissionPlanningLaunch(t, c.secondEntry, "gemini", dir, c.secondAccount, secondHome)
			}
			secondStarted := false
			select {
			case <-second.started:
				secondStarted = true
				t.Error("planning_singleflight_violation: second child started while same-directory planning/unattended holder remained pending")
			case result := <-second.done:
				second.result = &result
				var busy *ErrBusy
				if !errors.As(result.err, &busy) || busy.Global || busy.Limit != 1 || busy.Task != before[0].Task || second.startCount.Load() != 0 {
					t.Errorf("instrument_invalid: planning/mixed refusal lacked exact non-global held busy cause: %v", result.err)
				}
				var quota *QuotaExhaustedError
				if errors.As(result.err, &quota) || errors.As(ClassifyQuotaError("gemini", c.secondAccount, result.err), &quota) {
					t.Error("local admission refusal was misclassified as provider quota")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("instrument_invalid: second planning/mixed turn neither started nor refused within bound")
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
