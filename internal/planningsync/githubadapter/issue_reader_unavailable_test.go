package githubadapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const unavailableReason = "GitHub Mission Issue read_unavailable; deletion_or_access_unknown"

// Deliver each condition through the real reader, after recording the exact
// GET. Error wording deliberately disagrees across indistinguishable causes.
type unavailableIssueExecutor struct {
	base             *lifecycleIssueExecutor
	stage, condition string
}

func (e *unavailableIssueExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	result, err := e.base.Run(ctx, command)
	stage := "issue"
	if command.Args[5] == "user" {
		stage = "user"
	} else if command.Args[5] == "repos/"+e.base.request.Repository {
		stage = "repository"
	}
	if stage != e.stage {
		return result, err
	}
	e.base.delivered = append(e.base.delivered, e.condition+":"+stage)
	switch e.condition {
	case "404", "410", "auth", "network":
		return CLICommandResult{ExitCode: 7, Stdout: []byte("private-body-canary"), Stderr: []byte(e.condition + " private-error-canary")}, nil
	case "executor-error":
		return CLICommandResult{}, errors.New("private-transport-canary")
	case "cancel-error":
		return CLICommandResult{ExitCode: 7}, fmt.Errorf("private-cancel-canary: %w", context.Canceled)
	case "deadline-error":
		return CLICommandResult{ExitCode: 7}, fmt.Errorf("private-deadline-canary: %w", context.DeadlineExceeded)
	case "cancel-context":
		e.base.cancel()
		return CLICommandResult{ExitCode: 7}, errors.New("private-error-canary")
	case "oversize-stdout":
		return CLICommandResult{ExitCode: 7, Stdout: bytes.Repeat([]byte("x"), (1<<20)+1)}, errors.New("private-size-canary")
	case "oversize-stderr", "oversize-success-stderr":
		result.Stderr = bytes.Repeat([]byte("x"), (1<<20)+1)
		if e.condition == "oversize-stderr" {
			result.ExitCode = 7
		}
		return result, nil
	case "login-mismatch":
		return CLICommandResult{Stdout: []byte("other-login")}, nil
	case "repository-mismatch":
		return CLICommandResult{Stdout: []byte(`{"full_name":"other/private","private":true,"fork":false,"has_issues":true}`)}, nil
	}
	return result, err
}

func TestMissionPollUnavailableFinalStageAndExclusions(t *testing.T) {
	cases := []struct {
		stage, condition, mode string
		wantUnavailable        bool
		calls                  int
	}{
		{"issue", "404", "", true, 3}, {"issue", "410", "", true, 3},
		{"issue", "auth", "", true, 3}, {"issue", "network", "", true, 3},
		{"issue", "executor-error", "", true, 3},
		{"user", "404", "", false, 1}, {"repository", "404", "", false, 2},
		{"user", "executor-error", "", false, 1}, {"repository", "executor-error", "", false, 2},
		{"issue", "cancel-error", "", false, 3}, {"issue", "deadline-error", "", false, 3},
		{"issue", "cancel-context", "", false, 3},
		{"issue", "oversize-stdout", "", false, 3}, {"issue", "oversize-stderr", "", false, 3},
		{"issue", "oversize-success-stderr", "", false, 3},
		{"user", "login-mismatch", "", false, 1}, {"repository", "repository-mismatch", "", false, 2},
		{"issue", "valid-response", "malformed-issue", false, 3},
		{"issue", "valid-response", "incomplete-issue", false, 3},
		{"issue", "valid-response", "retarget-repository", false, 3},
		{"issue", "valid-response", "node-retarget", false, 3},
	}
	for _, test := range cases {
		t.Run(test.stage+"/"+test.condition+"/"+test.mode, func(t *testing.T) {
			target, remote, _ := pollingFixture(t)
			before := mustJSON(t, target)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			base := &lifecycleIssueExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, node: remote.NodeID, mode: test.mode, cancel: cancel}
			executor := &unavailableIssueExecutor{base: base, stage: test.stage, condition: test.condition}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			preview, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{target}, 1)
			if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) {
				t.Fatalf("invalid read admitted: %+v %v", preview, err)
			}
			if got := err.Error() == unavailableReason; got != test.wantUnavailable {
				t.Fatalf("unavailable diagnostic: got %q want labeled=%t", err, test.wantUnavailable)
			}
			if strings.Contains(err.Error(), "canary") || len(base.seen) != test.calls || !strings.Contains(strings.Join(base.delivered, "\n"), test.condition+":"+test.stage) {
				t.Fatalf("private error escaped or treatment missing: %v %v", err, base.delivered)
			}
			if !bytes.Equal(before, mustJSON(t, target)) {
				t.Fatal("source/baseline mutated")
			}
			t.Logf("delivered=%v GETs=%d unavailable=%t", base.delivered, len(base.seen), test.wantUnavailable)
		})
	}
}

func TestMissionPollUnavailableRequiresPrivateExactTargetEvidence(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	executor := &unavailableIssueExecutor{base: &lifecycleIssueExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, node: remote.NodeID}, stage: "issue", condition: "executor-error"}
	transport, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
	if err != nil {
		t.Fatal(err)
	}
	_, evidence := transport.ReadIssue(context.Background(), remote.IssueReadRequest)
	if evidence == nil || evidence.Error() != unavailableReason || errors.Unwrap(evidence) != nil || len(executor.base.seen) != 3 {
		t.Fatalf("unavailable evidence retained cause or lacked final-stage delivery: %v %v", evidence, executor.base.delivered)
	}
	for _, name := range []string{"exact", "public-sentinel", "matching-string", "wrapped-sentinel", "wrapped-private", "nil-private", "foreign-account", "foreign-profile", "foreign-repository", "foreign-project", "foreign-source", "foreign-kind", "foreign-number", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			readError := evidence
			foreign := remote.IssueReadRequest
			switch name {
			case "public-sentinel":
				readError = ErrMissionIssueReadUnavailable
			case "matching-string":
				readError = errors.New(unavailableReason)
			case "wrapped-sentinel":
				readError = fmt.Errorf("private-provider-canary: %w", ErrMissionIssueReadUnavailable)
			case "wrapped-private":
				readError = fmt.Errorf("private-provider-canary: %w", evidence)
			case "nil-private":
				readError = (*issueReadUnavailableError)(nil)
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
				readError = &issueReadUnavailableError{request: foreign}
			}
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
				if name == "cancelled" {
					cancel()
				}
				return IssueObservation{}, readError
			}}
			before := mustJSON(t, target)
			preview, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{target}, 1)
			if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) || errors.Is(err, ErrMissionIssueReadUnavailable) != (name == "exact") || strings.Contains(err.Error(), "canary") || errors.Unwrap(err) != nil && name != "cancelled" {
				t.Fatalf("untrusted reason escaped: %+v %v", preview, err)
			}
			if len(reader.requests) != 1 || !bytes.Equal(before, mustJSON(t, target)) {
				t.Fatal("read missing or state changed")
			}
			t.Logf("delivered=%s; unavailable=%t", name, name == "exact")
		})
	}
}

// TestMissionPollForkRequiresExactTargetEvidence mirrors
// TestMissionPollUnavailableRequiresPrivateExactTargetEvidence for the other
// request-bound disclosed reason: only this reader's own fork determination
// for THIS exact request may advance to ErrMissionRepositoryIsFork. A public
// sentinel, matching text, wrapped error, nil-typed error or any
// differently-targeted claim must fall back to the generic opaque refusal.
func TestMissionPollForkRequiresExactTargetEvidence(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	evidence := &missionRepositoryForkError{request: remote.IssueReadRequest}
	for _, name := range []string{"exact", "public-sentinel", "matching-string", "wrapped-sentinel", "wrapped-private", "nil-private", "foreign-account", "foreign-profile", "foreign-repository", "foreign-project", "foreign-source", "foreign-kind", "foreign-number"} {
		t.Run(name, func(t *testing.T) {
			readError := error(evidence)
			foreign := remote.IssueReadRequest
			switch name {
			case "public-sentinel":
				readError = ErrMissionRepositoryIsFork
			case "matching-string":
				readError = errors.New(evidence.Error())
			case "wrapped-sentinel":
				readError = fmt.Errorf("private-provider-canary: %w", ErrMissionRepositoryIsFork)
			case "wrapped-private":
				readError = fmt.Errorf("private-provider-canary: %w", evidence)
			case "nil-private":
				readError = (*missionRepositoryForkError)(nil)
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
				readError = &missionRepositoryForkError{request: foreign}
			}
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
				return IssueObservation{}, readError
			}}
			before := mustJSON(t, target)
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) || errors.Is(err, ErrMissionRepositoryIsFork) != (name == "exact") || strings.Contains(err.Error(), "canary") {
				t.Fatalf("untrusted fork reason escaped: %+v %v", preview, err)
			}
			if len(reader.requests) != 1 || !bytes.Equal(before, mustJSON(t, target)) {
				t.Fatal("read missing or state changed")
			}
			t.Logf("delivered=%s; fork=%t", name, name == "exact")
		})
	}
}
