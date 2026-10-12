package githubadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// healthClassificationExecutor drives the real CLIIssueReader through each
// of the three bounded GETs (user/repository/issue), optionally injecting a
// rate-limit-shaped process failure at exactly one named stage, a wrong
// reported login, or a fork repository -- the fixtures Mission 617 task 5's
// follow-up (wiring Mission poll's own failures into account/Profile-scoped
// health) needs that the existing lifecycle/unavailable executors do not
// produce.
type healthClassificationExecutor struct {
	t              *testing.T
	request        IssueReadRequest
	title          string
	login          string // reported "user" login; "" means it matches the identity (no mismatch)
	rateLimitStage string // "user" | "repository" | "issue"; "" disables
	fork           bool
	seen           []CLICommand
}

func (e *healthClassificationExecutor) Run(_ context.Context, command CLICommand) (CLICommandResult, error) {
	e.t.Helper()
	e.seen = append(e.seen, command)
	if len(command.Args) != 8 || command.Args[6] != "--jq" {
		e.t.Fatalf("unexpected transport shape: %#v", command)
	}
	path := command.Args[5]
	stage := "issue"
	switch path {
	case "user":
		stage = "user"
	case "repos/" + e.request.Repository:
		stage = "repository"
	}
	if e.rateLimitStage == stage {
		return CLICommandResult{ExitCode: 1, Stderr: []byte("API rate limit exceeded for installation (HTTP 429) private-canary")}, nil
	}
	switch stage {
	case "user":
		login := e.login
		if login == "" {
			login = e.request.Connection.Account
		}
		return CLICommandResult{Stdout: []byte(login)}, nil
	case "repository":
		value := map[string]any{"full_name": e.request.Repository, "private": true, "fork": e.fork, "has_issues": true}
		raw, _ := json.Marshal(value)
		return CLICommandResult{Stdout: raw}, nil
	default:
		number, _ := strconv.Atoi(e.request.Object.RemoteID)
		value := map[string]any{"number": number, "node_id": "I_health_fixture",
			"url":   "https://api.github.com/repos/" + e.request.Repository + "/issues/" + e.request.Object.RemoteID,
			"title": e.title, "state": "open", "updated_at": "issue-rev-health", "is_pull_request": false}
		raw, _ := json.Marshal(value)
		return CLICommandResult{Stdout: raw}, nil
	}
}

func TestMissionPollFailureCodeClassification(t *testing.T) {
	for _, test := range []struct {
		name     string
		err      error
		wantCode string
		wantOK   bool
	}{
		{"nil", nil, "", false},
		{"unrelated", errors.New("some other refusal"), "", false},
		{"unavailable", ErrMissionIssueReadUnavailable, "read_unavailable", true},
		{"fork", ErrMissionRepositoryIsFork, "repository_is_fork", true},
		{"login-mismatch", ErrMissionLoginMismatch, "login_mismatch", true},
		{"rate-limited", ErrMissionRateLimited, "rate_limited", true},
		// MissionPollFailureCode classifies the LAUNDERED public sentinel
		// PreviewMissionPoll itself returns (via errors.Is), unlike
		// PreviewMissionPoll's OWN admission of the private evidence types
		// (which deliberately rejects a wrapped/foreign claim). A caller
		// wrapping the already-trusted public sentinel for context must
		// still classify.
		{"wrapped-unavailable", fmt.Errorf("sync planning: %w", ErrMissionIssueReadUnavailable), "read_unavailable", true},
		{"wrapped-fork", fmt.Errorf("sync planning: %w", ErrMissionRepositoryIsFork), "repository_is_fork", true},
		{"wrapped-login-mismatch", fmt.Errorf("sync planning: %w", ErrMissionLoginMismatch), "login_mismatch", true},
		{"wrapped-rate-limited", fmt.Errorf("sync planning: %w", ErrMissionRateLimited), "rate_limited", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			code, ok := MissionPollFailureCode(test.err)
			if code != test.wantCode || ok != test.wantOK {
				t.Fatalf("MissionPollFailureCode(%v) = %q,%t want %q,%t", test.err, code, ok, test.wantCode, test.wantOK)
			}
		})
	}
}

// TestMissionPollLoginMismatchRequiresExactTargetEvidence mirrors
// TestMissionPollForkRequiresExactTargetEvidence for the third request-bound
// disclosed reason: only the reader's own successful "user" GET for THIS
// exact request may advance to ErrMissionLoginMismatch.
func TestMissionPollLoginMismatchRequiresExactTargetEvidence(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	evidence := &loginMismatchError{request: remote.IssueReadRequest}
	for _, name := range []string{"exact", "public-sentinel", "matching-string", "wrapped-sentinel", "wrapped-private", "nil-private", "foreign-account", "foreign-profile", "foreign-repository", "foreign-project", "foreign-source", "foreign-kind", "foreign-number"} {
		t.Run(name, func(t *testing.T) {
			readError := error(evidence)
			foreign := remote.IssueReadRequest
			switch name {
			case "public-sentinel":
				readError = ErrMissionLoginMismatch
			case "matching-string":
				readError = errors.New(evidence.Error())
			case "wrapped-sentinel":
				readError = fmt.Errorf("private-provider-canary: %w", ErrMissionLoginMismatch)
			case "wrapped-private":
				readError = fmt.Errorf("private-provider-canary: %w", evidence)
			case "nil-private":
				readError = (*loginMismatchError)(nil)
			case "foreign-account":
				foreign.Connection.Account += "-other"
			case "foreign-profile":
				foreign.Connection.Profile += "-other"
			case "foreign-repository":
				foreign.Repository = "other/private"
			case "foreign-project":
				foreign.Object.Source.Project += "-other"
			case "foreign-source":
				foreign.Object.Source.ID = "m-5678abcd"
			case "foreign-kind":
				foreign.Object.RemoteKind = "pull_request"
			case "foreign-number":
				foreign.Object.RemoteID = "43"
			}
			if strings.HasPrefix(name, "foreign-") {
				readError = &loginMismatchError{request: foreign}
			}
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
				return IssueObservation{}, readError
			}}
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err == nil || len(preview.Entries) != 0 || errors.Is(err, ErrMissionLoginMismatch) != (name == "exact") || strings.Contains(err.Error(), "canary") {
				t.Fatalf("untrusted login-mismatch reason escaped: %+v %v", preview, err)
			}
			if len(reader.requests) != 1 {
				t.Fatal("read missing")
			}
		})
	}
}

// TestMissionPollRateLimitedRequiresExactTargetEvidence mirrors the same
// pattern for the fourth reason.
func TestMissionPollRateLimitedRequiresExactTargetEvidence(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	evidence := &missionRateLimitedError{request: remote.IssueReadRequest}
	for _, name := range []string{"exact", "public-sentinel", "matching-string", "wrapped-sentinel", "wrapped-private", "nil-private", "foreign-account"} {
		t.Run(name, func(t *testing.T) {
			readError := error(evidence)
			foreign := remote.IssueReadRequest
			switch name {
			case "public-sentinel":
				readError = ErrMissionRateLimited
			case "matching-string":
				readError = errors.New(evidence.Error())
			case "wrapped-sentinel":
				readError = fmt.Errorf("private-provider-canary: %w", ErrMissionRateLimited)
			case "wrapped-private":
				readError = fmt.Errorf("private-provider-canary: %w", evidence)
			case "nil-private":
				readError = (*missionRateLimitedError)(nil)
			case "foreign-account":
				foreign.Connection.Account += "-other"
				readError = &missionRateLimitedError{request: foreign}
			}
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
				return IssueObservation{}, readError
			}}
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err == nil || len(preview.Entries) != 0 || errors.Is(err, ErrMissionRateLimited) != (name == "exact") || strings.Contains(err.Error(), "canary") {
				t.Fatalf("untrusted rate-limited reason escaped: %+v %v", preview, err)
			}
		})
	}
}

// TestCLIIssueReaderDistinguishesLoginMismatchFromProcessFailure confirms the
// real reader (not a fixture) only produces ErrMissionLoginMismatch when the
// "user" GET itself SUCCEEDED and reported a disagreeing login -- a failed
// GET at that stage stays the generic opaque refusal, exactly like a failed
// repository/issue GET does.
func TestCLIIssueReaderDistinguishesLoginMismatchFromProcessFailure(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	t.Run("mismatch", func(t *testing.T) {
		executor := &healthClassificationExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: "other-login"}
		reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
		if err != nil {
			t.Fatal(err)
		}
		preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
		if err == nil || len(preview.Entries) != 0 || !errors.Is(err, ErrMissionLoginMismatch) || len(executor.seen) != 1 {
			t.Fatalf("login mismatch not distinctly classified: %+v %v calls=%d", preview, err, len(executor.seen))
		}
		if code, ok := MissionPollFailureCode(err); !ok || code != "login_mismatch" {
			t.Fatalf("classification: %q %t", code, ok)
		}
	})
	t.Run("process-failure", func(t *testing.T) {
		executor := &healthClassificationExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, rateLimitStage: "none"}
		// Force a plain process failure at the "user" stage (not rate-limited,
		// not a reported mismatch): override Run to fail without any
		// rate-limit-shaped stderr.
		failing := &loginProcessFailureExecutor{base: executor}
		reader, err := NewCLIIssueReader(failing, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
		if err != nil {
			t.Fatal(err)
		}
		preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
		if err == nil || len(preview.Entries) != 0 || errors.Is(err, ErrMissionLoginMismatch) || errors.Is(err, ErrMissionRateLimited) || strings.Contains(err.Error(), "canary") {
			t.Fatalf("process failure at login stage misclassified: %+v %v", preview, err)
		}
		if _, ok := MissionPollFailureCode(err); ok {
			t.Fatal("opaque login process failure classified as a known reason")
		}
	})
}

type loginProcessFailureExecutor struct {
	base *healthClassificationExecutor
}

func (e *loginProcessFailureExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	if command.Args[5] == "user" {
		e.base.seen = append(e.base.seen, command)
		return CLICommandResult{ExitCode: 1, Stderr: []byte("HTTP 500 private-error-canary")}, nil
	}
	return e.base.Run(ctx, command)
}

// TestCLIIssueReaderClassifiesRateLimitAtEveryStage confirms rate-limit
// detection (mirroring classifyCLIResult's substrings for the mutation path)
// applies uniformly to all three bounded GETs, not only the final one, and
// takes priority over the generic/unavailable classification at the same
// stage.
func TestCLIIssueReaderClassifiesRateLimitAtEveryStage(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	for _, test := range []struct {
		stage string
		calls int
	}{
		{"user", 1}, {"repository", 2}, {"issue", 3},
	} {
		t.Run(test.stage, func(t *testing.T) {
			executor := &healthClassificationExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, rateLimitStage: test.stage}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err == nil || len(preview.Entries) != 0 || !errors.Is(err, ErrMissionRateLimited) || len(executor.seen) != test.calls || strings.Contains(err.Error(), "canary") {
				t.Fatalf("rate limit at %s stage not distinctly classified: %+v %v calls=%d", test.stage, preview, err, len(executor.seen))
			}
			if code, ok := MissionPollFailureCode(err); !ok || code != "rate_limited" {
				t.Fatalf("classification: %q %t", code, ok)
			}
		})
	}
}
