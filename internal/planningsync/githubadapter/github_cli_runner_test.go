package githubadapter

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
)

type cliFixtureStep struct {
	command CLICommand
	result  CLICommandResult
	err     error
}

type cliFixtureExecutor struct {
	t     *testing.T
	steps []cliFixtureStep
	seen  []CLICommand
}

func (f *cliFixtureExecutor) Run(_ context.Context, command CLICommand) (CLICommandResult, error) {
	f.t.Helper()
	f.seen = append(f.seen, command)
	if len(f.steps) == 0 {
		f.t.Fatalf("unexpected gh invocation: %#v", command)
	}
	step := f.steps[0]
	f.steps = f.steps[1:]
	if !reflect.DeepEqual(command, step.command) {
		f.t.Fatalf("gh invocation\n got: %#v\nwant: %#v", command, step.command)
	}
	return step.result, step.err
}

func (f *cliFixtureExecutor) assertDrained() {
	f.t.Helper()
	if len(f.steps) != 0 {
		f.t.Fatalf("%d expected gh invocation(s) were not made", len(f.steps))
	}
}

func TestCLIMutationRunnerUpdatesExactPrivateIssueWithReviewedJSON(t *testing.T) {
	request := cliMissionRequest()
	marker := operationMarker(request)
	updatedBody := "Private issue prose\n\n" + marker
	patchJSON := mustRunnerJSON(t, issuePatch{Title: stringPointer("Exact reviewed title"), State: stringPointer("open"), Body: &updatedBody})
	executor := &cliFixtureExecutor{t: t, steps: []cliFixtureStep{
		cliStep([]string{"api", "user", "--jq", ".login"}, nil, []byte("fixture-bot\n")),
		cliStep([]string{"api", "repos/owner/private", "--jq", `{full_name:.full_name,private:.private,has_issues:.has_issues}`}, nil, mustRunnerJSON(t, repositoryDocument{FullName: "owner/private", Private: true, HasIssues: true})),
		cliStep([]string{"api", "repos/owner/private/issues/42", "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}, nil, issueJSON(t, 42, "I_kwPrivate42", "Private issue prose", "2026-09-29T15:00:00Z")),
		cliStep([]string{"api", "--method", "PATCH", "repos/owner/private/issues/42", "--input", "-", "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}, patchJSON, issueJSON(t, 42, "I_kwPrivate42", updatedBody, "2026-09-29T15:01:00Z")),
	}}
	runner := newFixtureCLIRunner(t, executor)

	result, err := runner.RunMutation(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	executor.assertDrained()
	if result.RemoteID != "42" || result.RemoteRevision != "github-issue:I_kwPrivate42@2026-09-29T15:01:00Z" {
		t.Fatalf("result=%+v", result)
	}
	resultJSON := string(mustRunnerJSON(t, result))
	for _, forbidden := range []string{"Exact reviewed title", "Private issue prose", "fixture-bot", "owner/private", "idempotency"} {
		if strings.Contains(resultJSON, forbidden) {
			t.Fatalf("content leaked into result: %s", resultJSON)
		}
	}
}

func TestCLIMutationRunnerReplacesExactTaskManagedBlockAndReplaysWithoutPatch(t *testing.T) {
	request := cliTaskRequest()
	token := sourceToken(request.Source)
	start := "<!-- >>> commandem planning task " + token + " >>> -->"
	end := "<!-- <<< commandem planning task " + token + " <<< -->"
	body := "Hand-written intro.\n\n" + start + "\n- [ ] stale label\n<!-- commandem planning order 9 -->\n<!-- old -->\n" + end + "\n\nHand-written outro."
	marker := operationMarker(request)
	newBlock := start + "\n- [x] Keep exact task\n<!-- commandem planning order 1 -->\n" + marker + "\n" + end
	updatedBody := "Hand-written intro.\n\n" + newBlock + "\n\nHand-written outro."
	patchJSON := mustRunnerJSON(t, issuePatch{Body: &updatedBody})
	executor := &cliFixtureExecutor{t: t, steps: []cliFixtureStep{
		cliStep([]string{"api", "user", "--jq", ".login"}, nil, []byte("fixture-bot\n")),
		cliStep([]string{"api", "repos/owner/private", "--jq", `{full_name:.full_name,private:.private,has_issues:.has_issues}`}, nil, mustRunnerJSON(t, repositoryDocument{FullName: "owner/private", Private: true, HasIssues: true})),
		cliStep([]string{"api", "repos/owner/private/issues/42", "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}, nil, issueJSON(t, 42, "I_kwPrivate42", body, "2026-09-29T15:00:00Z")),
		cliStep([]string{"api", "--method", "PATCH", "repos/owner/private/issues/42", "--input", "-", "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}, patchJSON, issueJSON(t, 42, "I_kwPrivate42", updatedBody, "2026-09-29T15:01:00Z")),
	}}
	runner := newFixtureCLIRunner(t, executor)
	if _, err := runner.RunMutation(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	executor.assertDrained()
	if !strings.Contains(updatedBody, "Hand-written intro.") || !strings.Contains(updatedBody, "Hand-written outro.") || strings.Contains(updatedBody, "stale label") {
		t.Fatalf("managed-block surgery lost surrounding prose: %q", updatedBody)
	}

	replay := &cliFixtureExecutor{t: t, steps: []cliFixtureStep{
		cliStep([]string{"api", "user", "--jq", ".login"}, nil, []byte("fixture-bot\n")),
		cliStep([]string{"api", "repos/owner/private", "--jq", `{full_name:.full_name,private:.private,has_issues:.has_issues}`}, nil, mustRunnerJSON(t, repositoryDocument{FullName: "owner/private", Private: true, HasIssues: true})),
		cliStep([]string{"api", "repos/owner/private/issues/42", "--jq", `{number:.number,node_id:.node_id,body:(.body // ""),updated_at:.updated_at,is_pull_request:has("pull_request")}`}, nil, issueJSON(t, 42, "I_kwPrivate42", updatedBody, "2026-09-29T15:01:00Z")),
	}}
	replayRunner := newFixtureCLIRunner(t, replay)
	result, err := replayRunner.RunMutation(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	replay.assertDrained()
	if len(replay.seen) != 3 || result.RemoteRevision != "github-issue:I_kwPrivate42@2026-09-29T15:01:00Z" {
		t.Fatalf("replay calls=%d result=%+v", len(replay.seen), result)
	}
}

func TestCLIMutationRunnerVerifiesConnectionLoginAndPrivateTargetBeforeMutation(t *testing.T) {
	t.Run("connection identity", func(t *testing.T) {
		executor := &cliFixtureExecutor{t: t}
		runner := newFixtureCLIRunner(t, executor)
		request := cliMissionRequest()
		request.Profile = "other"
		_, err := runner.RunMutation(context.Background(), request)
		assertMutationError(t, err, MutationFailurePermanent, "invalid_request")
		if len(executor.seen) != 0 {
			t.Fatal("Connection mismatch reached gh")
		}
	})

	t.Run("active login", func(t *testing.T) {
		executor := &cliFixtureExecutor{t: t, steps: []cliFixtureStep{cliStep([]string{"api", "user", "--jq", ".login"}, nil, []byte("wrong-login\n"))}}
		runner := newFixtureCLIRunner(t, executor)
		_, err := runner.RunMutation(context.Background(), cliMissionRequest())
		assertMutationError(t, err, MutationFailurePermanent, "login_mismatch")
		executor.assertDrained()
	})

	t.Run("private repository", func(t *testing.T) {
		executor := &cliFixtureExecutor{t: t, steps: []cliFixtureStep{
			cliStep([]string{"api", "user", "--jq", ".login"}, nil, []byte("fixture-bot\n")),
			cliStep([]string{"api", "repos/owner/private", "--jq", `{full_name:.full_name,private:.private,has_issues:.has_issues}`}, nil, mustRunnerJSON(t, repositoryDocument{FullName: "owner/private", Private: false, HasIssues: true})),
		}}
		runner := newFixtureCLIRunner(t, executor)
		_, err := runner.RunMutation(context.Background(), cliMissionRequest())
		assertMutationError(t, err, MutationFailurePermanent, "repository_not_eligible")
		executor.assertDrained()
	})
}

func TestCLIMutationRunnerRefusesCreateDeleteAndRetargetBeforeCLI(t *testing.T) {
	for _, operation := range []planningsync.Operation{planningsync.OperationCreate, planningsync.OperationDelete} {
		t.Run(string(operation), func(t *testing.T) {
			executor := &cliFixtureExecutor{t: t}
			runner := newFixtureCLIRunner(t, executor)
			request := cliMissionRequest()
			request.Operation = operation
			_, err := runner.RunMutation(context.Background(), request)
			assertMutationError(t, err, MutationFailurePermanent, "invalid_request")
			if len(executor.seen) != 0 {
				t.Fatal("unsupported lifecycle operation reached gh")
			}
		})
	}

	executor := &cliFixtureExecutor{t: t}
	runner := newFixtureCLIRunner(t, executor)
	request := cliTaskRequest()
	request.Container = &planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-retargeted"}
	_, err := runner.RunMutation(context.Background(), request)
	assertMutationError(t, err, MutationFailurePermanent, "invalid_request")
	if len(executor.seen) != 0 {
		t.Fatal("retarget reached gh")
	}
}

func TestCLIMutationRunnerClassifiesCLIWithoutLeakingProviderOutput(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		kind   MutationFailureKind
		code   string
	}{
		{name: "rate", stderr: "HTTP 429: secondary rate limit SECRET", kind: MutationFailureRateLimit, code: "rate_limited"},
		{name: "auth", stderr: "HTTP 401: authentication required SECRET", kind: MutationFailurePermanent, code: "authentication_failed"},
		{name: "forbidden", stderr: "HTTP 403: forbidden SECRET", kind: MutationFailurePermanent, code: "permission_denied"},
		{name: "missing", stderr: "HTTP 404: not found SECRET", kind: MutationFailurePermanent, code: "target_not_found"},
		{name: "validation", stderr: "HTTP 422: validation failed SECRET", kind: MutationFailurePermanent, code: "validation_failed"},
		{name: "server", stderr: "HTTP 503: unavailable SECRET", kind: MutationFailureTransient, code: "server_error"},
		{name: "unknown", stderr: "opaque SECRET", kind: MutationFailureTransient, code: "cli_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := classifyCLIResult(CLICommandResult{ExitCode: 1, Stderr: []byte(tc.stderr)})
			assertMutationError(t, err, tc.kind, tc.code)
			if strings.Contains(err.Error(), "SECRET") {
				t.Fatalf("provider output leaked: %v", err)
			}
		})
	}

	executor := &cliFixtureExecutor{t: t, steps: []cliFixtureStep{{command: CLICommand{Args: []string{"api", "user", "--jq", ".login"}}, err: errors.New("spawn SECRET")}}}
	runner := newFixtureCLIRunner(t, executor)
	_, err := runner.RunMutation(context.Background(), cliMissionRequest())
	assertMutationError(t, err, MutationFailureTransient, "cli_unavailable")
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("executor error leaked: %v", err)
	}
}

func newFixtureCLIRunner(t *testing.T, executor CLICommandExecutor) *CLIMutationRunner {
	t.Helper()
	runner, err := NewCLIMutationRunner(executor, CLIIdentity{Account: "github-work", Profile: "release", Login: "fixture-bot"})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func cliMissionRequest() MutationRequest {
	source := planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-1234abcd"}
	return MutationRequest{
		SchemaVersion: 1, Repository: "owner/private", Account: "github-work", Profile: "release",
		Source: source, SourceRevision: "mission-rev-2", Operation: planningsync.OperationUpdate, RemoteKind: "issue",
		RemoteObject: &planningsync.RemoteObjectRef{Source: source, RemoteKind: "issue", RemoteID: "42"}, ProjectionMode: planningsync.ProjectionObject,
		Writes:        []planningsync.FieldWrite{{LocalField: planningsync.FieldTitle, RemoteField: "title", Value: "Exact reviewed title"}, {LocalField: planningsync.FieldStatus, RemoteField: "state", Value: "open"}},
		PreviewDigest: "sha256:preview", ReviewDigest: "sha256:review", IdempotencyKey: "planning:mission:exact-v1",
	}
}

func cliTaskRequest() MutationRequest {
	mission := planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-1234abcd"}
	task := planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindTask, ID: "t-1234abcd"}
	return MutationRequest{
		SchemaVersion: 1, Repository: "owner/private", Account: "github-work", Profile: "release",
		Source: task, SourceRevision: "task-rev-1", Operation: planningsync.OperationUpdate, RemoteKind: "issue",
		RemoteObject: &planningsync.RemoteObjectRef{Source: mission, RemoteKind: "issue", RemoteID: "42"}, ProjectionMode: planningsync.ProjectionManagedBlock,
		Container: &mission, ContainerField: "body",
		Writes:        []planningsync.FieldWrite{{LocalField: planningsync.FieldTitle, RemoteField: "checklist_label", Value: "Keep exact task"}, {LocalField: planningsync.FieldStatus, RemoteField: "checked", Value: "done"}, {LocalField: planningsync.FieldOrder, RemoteField: "checklist_order", Value: "1"}},
		PreviewDigest: "sha256:preview-task", ReviewDigest: "sha256:review-task", IdempotencyKey: "planning:task:exact-v1",
	}
}

func cliStep(args []string, stdin, stdout []byte) cliFixtureStep {
	return cliFixtureStep{command: CLICommand{Args: args, Stdin: stdin}, result: CLICommandResult{Stdout: stdout}}
}

func issueJSON(t *testing.T, number int, nodeID, body, updatedAt string) []byte {
	t.Helper()
	return mustRunnerJSON(t, issueDocument{Number: number, NodeID: nodeID, Body: body, UpdatedAt: updatedAt})
}

func mustRunnerJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func stringPointer(value string) *string { return &value }

func assertMutationError(t *testing.T, err error, kind MutationFailureKind, code string) {
	t.Helper()
	var mutation *MutationError
	if !errors.As(err, &mutation) || mutation.Kind != kind || mutation.Code != code {
		t.Fatalf("error=%#v want kind=%s code=%s", err, kind, code)
	}
}
