package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

// These controls exercise the actual slot translation and admission ledger,
// not provider selection, account registry resolution or provider execution.
// ProcLstart may invoke the existing ps diagnostic; no provider child starts.
func swarmIdentityEnvironment(t *testing.T) {
	t.Helper()
	home := swarmAdmissionEnvironment(t)
	t.Cleanup(func() {
		if got := swarmAdmissionHolders(t); len(got) != 0 {
			t.Errorf("identity fixture did not drain its ledger: %+v", got)
		}
		swarmAdmissionNoProvider(t, home)
	})
}

func swarmIdentityAcquire(t *testing.T, provider, dir, account string, unattended bool) (func(), error, []ChatEvent) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var events []ChatEvent
	release, err := acquireAgentTurnSlot(ctx, provider, ChatOpts{
		Project: "swarm-admission-identity-fixture", WorkingDir: dir,
		Account: account, Unattended: unattended,
	}, func(event ChatEvent) {
		events = append(events, event)
	})
	if release != nil {
		t.Cleanup(release)
	}
	return release, err, events
}

func swarmIdentityRequireAdmitted(t *testing.T, provider, dir, account string, unattended bool) {
	t.Helper()
	release, err, events := swarmIdentityAcquire(t, provider, dir, account, unattended)
	if err != nil || release == nil || len(events) != 0 {
		t.Fatalf("expected immediate admission: release_present=%t err=%v events=%+v", release != nil, err, events)
	}
	if info, err := os.Stat(LockPath() + ".lck"); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("fixture admission lock sentinel missing or nonregular: %v", err)
	}
}

func swarmIdentityRequireHolders(t *testing.T, dir string, wantTasks ...string) {
	t.Helper()
	holders := swarmAdmissionHolders(t)
	var tasks []string
	for _, entry := range holders {
		tasks = append(tasks, entry.Task)
		if entry.Key != dir || entry.Project != "swarm-admission-identity-fixture" ||
			entry.PID != os.Getpid() || entry.ProcStarted == "" || entry.StartedAt.IsZero() {
			t.Errorf("unexpected actual holder identity: %+v", entry)
		}
	}
	if !slices.Equal(tasks, wantTasks) {
		t.Fatalf("actual held task identities=%q want=%q", tasks, wantTasks)
	}
}

func swarmIdentityRequireBusy(t *testing.T, provider, account string, release func(), err error, events []ChatEvent, global bool, limit int, wantTasks ...string) {
	t.Helper()
	var busy *ErrBusy
	if release != nil || !errors.As(err, &busy) {
		t.Fatalf("expected typed admission refusal: release_present=%t err=%v", release != nil, err)
	}
	if busy.Global != global || busy.Limit != limit || busy.Project != "swarm-admission-identity-fixture" ||
		busy.Task != wantTasks[0] || busy.PID != os.Getpid() || busy.Since.IsZero() {
		t.Errorf("actual refusal identity=%+v want global=%t limit=%d oldest_task=%q", busy, global, limit, wantTasks[0])
	}
	var tasks []string
	for _, entry := range busy.Active {
		tasks = append(tasks, entry.Task)
		if entry.PID != os.Getpid() || entry.Since.IsZero() {
			t.Errorf("unexpected active busy identity: %+v", entry)
		}
	}
	if !slices.Equal(tasks, wantTasks) {
		t.Errorf("actual busy holder identities=%q want=%q", tasks, wantTasks)
	}
	if global {
		if len(events) != 0 {
			t.Errorf("global refusal must not retry a project handoff: %+v", events)
		}
	} else if len(events) != 1 || events[0].Event != "notice" ||
		events[0].Text != "Waiting for the previous project chat turn to release its slot…" {
		t.Errorf("ordinary project refusal lost its existing bounded retry notice: %+v", events)
	}
	if got := ClassifyQuotaError(provider, account, err); got != err {
		t.Errorf("actual admission refusal became a provider quota: %T %v", got, got)
	}
	// A quota-like outer message must not override the underlying typed local
	// refusal. The untyped positive proves this classifier control discriminates.
	wrapped := fmt.Errorf("quota exhausted: %w", err)
	if got := ClassifyQuotaError(provider, account, wrapped); got != wrapped {
		t.Errorf("wrapped admission refusal became a provider quota: %T %v", got, got)
	}
	var quota *QuotaExhaustedError
	if got := ClassifyQuotaError(provider, account, errors.New("quota exhausted")); !errors.As(got, &quota) || quota.Provider != provider || quota.Account != account {
		t.Errorf("healthy synthetic provider quota did not classify: %T %v", got, got)
	}
}

func TestSwarmAdmissionIdentityTaskLabels(t *testing.T) {
	for _, provider := range []string{"codex", "gemini"} {
		for _, unattended := range []bool{false, true} {
			for _, account := range []string{"", "fixture-account", "fixture:account"} {
				t.Run(fmt.Sprintf("%s/unattended=%t/account=%s", provider, unattended, account), func(t *testing.T) {
					swarmIdentityEnvironment(t)
					dir := t.TempDir()
					swarmIdentityRequireAdmitted(t, provider, dir, account, unattended)
					prefix := "chat:"
					if unattended {
						prefix = "unattended:"
					}
					want := prefix + provider
					if account != "" {
						want += ":" + account
					}
					swarmIdentityRequireHolders(t, dir, want)
				})
			}
		}
	}
}

func TestSwarmAdmissionIdentityNamedUnattendedSingleFlight(t *testing.T) {
	for _, test := range []struct {
		name, secondProvider, secondAccount string
	}{
		{"same_account", "codex", "fixture-one"},
		{"different_account", "codex", "fixture-two"},
		{"different_provider_and_account", "gemini", "fixture-two"},
	} {
		t.Run(test.name, func(t *testing.T) {
			swarmIdentityEnvironment(t)
			dir := t.TempDir()
			swarmIdentityRequireAdmitted(t, "codex", dir, "fixture-one", true)
			release, err, events := swarmIdentityAcquire(t, test.secondProvider, dir, test.secondAccount, true)
			swarmIdentityRequireBusy(t, test.secondProvider, test.secondAccount, release, err, events, false, 1,
				"unattended:codex:fixture-one")
			swarmIdentityRequireHolders(t, dir, "unattended:codex:fixture-one")
		})
	}
}

func TestSwarmAdmissionIdentityNamedWatchedCoexist(t *testing.T) {
	swarmIdentityEnvironment(t)
	dir := t.TempDir()
	swarmIdentityRequireAdmitted(t, "codex", dir, "fixture-one", false)
	swarmIdentityRequireAdmitted(t, "codex", dir, "fixture-two", false)
	swarmIdentityRequireAdmitted(t, "gemini", dir, "fixture-three", false)
	swarmIdentityRequireHolders(t, dir,
		"chat:codex:fixture-one", "chat:codex:fixture-two", "chat:gemini:fixture-three")
}

func TestSwarmAdmissionIdentityExplicitProjectTwo(t *testing.T) {
	for _, unattended := range []bool{false, true} {
		t.Run(fmt.Sprintf("unattended=%t", unattended), func(t *testing.T) {
			swarmIdentityEnvironment(t)
			t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "2")
			dir := t.TempDir()
			swarmIdentityRequireAdmitted(t, "codex", dir, "fixture-one", unattended)
			swarmIdentityRequireAdmitted(t, "gemini", dir, "fixture-two", unattended)
			prefix := "chat:"
			if unattended {
				prefix = "unattended:"
			}
			want := []string{prefix + "codex:fixture-one", prefix + "gemini:fixture-two"}
			swarmIdentityRequireHolders(t, dir, want...)
			release, err, events := swarmIdentityAcquire(t, "codex", dir, "fixture-three", unattended)
			swarmIdentityRequireBusy(t, "codex", "fixture-three", release, err, events, false, 2, want...)
			swarmIdentityRequireHolders(t, dir, want...)
		})
	}
}

func TestSwarmAdmissionIdentityGlobalOne(t *testing.T) {
	for _, unattended := range []bool{false, true} {
		t.Run(fmt.Sprintf("unattended=%t", unattended), func(t *testing.T) {
			swarmIdentityEnvironment(t)
			t.Setenv("COMMANDEM_MAX_AGENTS", "1")
			dir := t.TempDir()
			swarmIdentityRequireAdmitted(t, "codex", dir, "fixture-one", unattended)
			release, err, events := swarmIdentityAcquire(t, "gemini", t.TempDir(), "fixture-two", unattended)
			want := "chat:codex:fixture-one"
			if unattended {
				want = "unattended:codex:fixture-one"
			}
			swarmIdentityRequireBusy(t, "gemini", "fixture-two", release, err, events, true, 1, want)
			swarmIdentityRequireHolders(t, dir, want)
		})
	}
}

// Every same-directory holder above belongs to this test process. All remain
// held through the verdict; existing release matches PID+directory together.
// The cleanup's empty ledger therefore proves collective fixture drain only,
// not independent same-process holder retirement or real provider behavior.
