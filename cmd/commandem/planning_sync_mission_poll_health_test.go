package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/registry"
)

// observeHealthExecutor is a purpose-built fake transport for the
// --observe-mission-poll-health surface: it can inject a rate-limit-shaped
// process failure at an exact GET stage, a disclosed fork repository, or a
// disagreeing login, which the shared missionOwnerExecutor (used elsewhere
// in this package only to exercise the accepted-baseline write path) has no
// need to produce.
type observeHealthExecutor struct {
	t          *testing.T
	title      string
	login      string // "" means the login matches the saved account
	fork       bool
	failStage  string // "" | "user" | "repository" | "issue"
	failStderr string
	seen       []githubadapter.CLICommand
}

func (e *observeHealthExecutor) Run(_ context.Context, command githubadapter.CLICommand) (githubadapter.CLICommandResult, error) {
	e.t.Helper()
	e.seen = append(e.seen, command)
	stage := "issue"
	switch command.Args[5] {
	case "user":
		stage = "user"
	case "repos/fixture/private":
		stage = "repository"
	}
	if e.failStage == stage {
		return githubadapter.CLICommandResult{ExitCode: 1, Stderr: []byte(e.failStderr)}, nil
	}
	switch stage {
	case "user":
		login := e.login
		if login == "" {
			login = "fixture-login"
		}
		return githubadapter.CLICommandResult{Stdout: []byte(login)}, nil
	case "repository":
		value := map[string]any{"full_name": "fixture/private", "private": true, "fork": e.fork, "has_issues": true}
		raw, _ := json.Marshal(value)
		return githubadapter.CLICommandResult{Stdout: raw}, nil
	default:
		// node_id MUST match the accepted baseline's stamped NodeID
		// (recordAcceptedRoadmapMissionStamps, via missionOwnerExecutor, stamps
		// "I_owner_fixture") -- PreviewMissionPoll refuses a successful read
		// that retargets the stamped Issue identity.
		value := map[string]any{"number": 42, "node_id": "I_owner_fixture",
			"url": "https://api.github.com/repos/fixture/private/issues/42", "title": e.title, "state": "open",
			"updated_at": "2026-10-09T16:00:00Z", "is_pull_request": false}
		raw, _ := json.Marshal(value)
		return githubadapter.CLICommandResult{Stdout: raw}, nil
	}
}

// TestObserveMissionPollHealthRecordsEachFailureClassAndClearsOnSuccess is
// Mission 617 task 5's follow-up gate: each of the four disclosed Mission
// polling failure classes must map to the right per-account/Profile health
// state, and a subsequent successful poll must clear it. The pipeline
// exercised end to end: observeMissionPollHealth -> the durable ledger ->
// planningsync.DefaultRuntime().Snapshot()'s connection_health.
func TestObserveMissionPollHealthRecordsEachFailureClassAndClearsOnSuccess(t *testing.T) {
	dir, store, mission, _, request := missionPollFixture(t)
	accept := &missionOwnerExecutor{t: t, title: mission.Title}
	if err := recordAcceptedRoadmapMissionStamps(context.Background(), dir, request.LocalProject, []registry.Mission{mission}, store, accept); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name      string
		executor  *observeHealthExecutor
		wantCode  string
		wantState string
	}{
		{"unavailable", &observeHealthExecutor{t: t, title: mission.Title, failStage: "issue", failStderr: "HTTP 404 private-canary"}, "read_unavailable", "attention"},
		{"fork", &observeHealthExecutor{t: t, title: mission.Title, fork: true}, "repository_is_fork", "attention"},
		{"login-mismatch", &observeHealthExecutor{t: t, title: mission.Title, login: "other-login"}, "login_mismatch", "auth_failed"},
		{"rate-limited", &observeHealthExecutor{t: t, title: mission.Title, failStage: "repository", failStderr: "HTTP 429 private-canary"}, "rate_limited", "degraded"},
	} {
		t.Run(test.name, func(t *testing.T) {
			results, err := observeMissionPollHealth(context.Background(), store, request, test.executor)
			if err != nil || len(results) != 1 || !results[0].Recorded || results[0].Result != test.wantCode {
				t.Fatalf("observe %s: results=%+v err=%v", test.name, results, err)
			}
			snapshot, err := planningsync.DefaultRuntime().Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, group := range snapshot.ConnectionHealth {
				if group.Account != "fixture-login" || group.Profile != "work" {
					continue
				}
				found = true
				if group.State != test.wantState {
					t.Fatalf("%s: connection health state = %q, want %q (%#v)", test.name, group.State, test.wantState, group)
				}
				hasCode := false
				for _, code := range group.FailureCodes {
					hasCode = hasCode || code == test.wantCode
				}
				if !hasCode {
					t.Fatalf("%s: failure codes %v missing %q", test.name, group.FailureCodes, test.wantCode)
				}
			}
			if !found {
				t.Fatalf("%s: no connection health group for the fixture account/Profile: %#v", test.name, snapshot.ConnectionHealth)
			}
		})
	}
	t.Run("a successful poll clears it", func(t *testing.T) {
		clean := &observeHealthExecutor{t: t, title: mission.Title}
		results, err := observeMissionPollHealth(context.Background(), store, request, clean)
		if err != nil || len(results) != 1 || !results[0].Recorded || results[0].Result != "ok" {
			t.Fatalf("clean observe: results=%+v err=%v", results, err)
		}
		snapshot, err := planningsync.DefaultRuntime().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range snapshot.ConnectionHealth {
			if group.Account != "fixture-login" || group.Profile != "work" {
				continue
			}
			if group.State != "healthy" || len(group.FailureCodes) != 0 {
				t.Fatalf("a successful poll did not clear health: %#v", group)
			}
		}
	})
}

// TestObserveMissionPollHealthSkipsUnclassifiedAndAbsentBindings confirms a
// caller-side mistake (unknown binding id, or a refusal that never reached
// GitHub) records nothing, never leaking an unclassified entry into the
// ledger.
func TestObserveMissionPollHealthSkipsUnclassifiedAndAbsentBindings(t *testing.T) {
	_, store, mission, _, request := missionPollFixture(t)
	t.Run("absent binding", func(t *testing.T) {
		absent := request
		absent.BindingIDs = []string{"no-such-binding"}
		executor := &observeHealthExecutor{t: t, title: mission.Title}
		results, err := observeMissionPollHealth(context.Background(), store, absent, executor)
		if err != nil || len(results) != 1 || results[0].Recorded || len(executor.seen) != 0 {
			t.Fatalf("absent binding: results=%+v err=%v calls=%d", results, err, len(executor.seen))
		}
		if got := planningsync.LoadMissionPollHealthObservations(); len(got) != 0 {
			t.Fatalf("absent binding recorded something: %#v", got)
		}
	})
	t.Run("no accepted baseline yet", func(t *testing.T) {
		// No recordAcceptedRoadmapMissionStamps call in this subtest: the
		// binding has no stamp, so previewSavedMissionPoll reports
		// BaselineNeeded without reading GitHub at all.
		executor := &observeHealthExecutor{t: t, title: mission.Title}
		results, err := observeMissionPollHealth(context.Background(), store, request, executor)
		if err != nil || len(results) != 1 || results[0].Recorded || len(executor.seen) != 0 {
			t.Fatalf("no baseline: results=%+v err=%v calls=%d", results, err, len(executor.seen))
		}
		if got := planningsync.LoadMissionPollHealthObservations(); len(got) != 0 {
			t.Fatalf("baseline-needed target recorded something: %#v", got)
		}
	})
}

// TestPreviewMissionPollNeverWritesMissionPollHealthLedger is the
// no-write-contract regression guard: the EXISTING --preview-mission-poll
// surface (previewSavedMissionPoll, and the real CLI verb on top of it)
// must never create or modify the separate Mission poll health ledger --
// only the dedicated --observe-mission-poll-health surface may.
func TestPreviewMissionPollNeverWritesMissionPollHealthLedger(t *testing.T) {
	dir, store, mission, _, request := missionPollFixture(t)
	accept := &missionOwnerExecutor{t: t, title: mission.Title}
	if err := recordAcceptedRoadmapMissionStamps(context.Background(), dir, request.LocalProject, []registry.Mission{mission}, store, accept); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(os.Getenv("COMMANDEM_HOME"), "mission-poll-health.json")
	if _, err := os.Stat(ledgerPath); !os.IsNotExist(err) {
		t.Fatalf("ledger already exists before any preview call: %v", err)
	}
	executor := &missionOwnerExecutor{t: t, title: mission.Title}
	preview, err := previewSavedMissionPoll(context.Background(), store, request, executor)
	if err != nil || preview.Polled != 1 {
		t.Fatalf("baseline preview: %+v %v", preview, err)
	}
	if _, err := os.Stat(ledgerPath); !os.IsNotExist(err) {
		t.Fatal("previewSavedMissionPoll wrote the Mission poll health ledger")
	}
	// The real CLI verb path, end to end, including a FAILING poll (a
	// conflict) -- the surface most likely to be tempted to persist
	// something -- must still write nothing.
	executor.mode = "mismatch"
	requestPath := filepath.Join(t.TempDir(), "request.json")
	raw, _ := json.Marshal(request)
	if err := os.WriteFile(requestPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	// execVerb drives the real cobra tree, but the real executor is only
	// reachable via the hardcoded githubadapter.ExecCLIReadCommandExecutor
	// inside cmdMissionPoll -- so this leg only proves the CLI wiring
	// refuses to write; previewSavedMissionPoll above already proved the
	// no-write contract against a controlled fake transport.
	if _, err := os.Stat(ledgerPath); !os.IsNotExist(err) {
		t.Fatal("the CLI preview verb wrote the Mission poll health ledger before execution")
	}
	_, _ = execVerb(t, "sync", "planning", "--preview-mission-poll", requestPath, "--dry-run", "--json")
	if _, err := os.Stat(ledgerPath); !os.IsNotExist(err) {
		t.Fatal("the CLI preview verb wrote the Mission poll health ledger")
	}
}
