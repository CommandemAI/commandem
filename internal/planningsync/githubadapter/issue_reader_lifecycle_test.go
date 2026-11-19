package githubadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
)

// This executor projects exactly the fields requested by the production reader.
// Archive belongs to the synthetic repository, not to the current projection.
type lifecycleIssueExecutor struct {
	t                        *testing.T
	request                  IssueReadRequest
	title, node, state, mode string
	cancel                   context.CancelFunc
	seen                     []CLICommand
	delivered                []string
}

func (e *lifecycleIssueExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	e.t.Helper()
	if ctx.Err() != nil || len(command.Args) != 8 || !reflect.DeepEqual(command.Args[:5], []string{"api", "--hostname", "github.com", "--method", "GET"}) || command.Args[6] != "--jq" || len(command.Stdin) != 0 {
		e.t.Fatalf("unexpected transport/context: %#v", command)
	}
	e.seen = append(e.seen, command)
	path := command.Args[5]
	stage := "issue"
	if path == "user" {
		stage = "user"
	} else if path == "repos/"+e.request.Repository {
		stage = "repository"
	}
	e.delivered = append(e.delivered, e.mode+":"+stage)
	if e.mode == "cancel-"+stage {
		e.cancel()
	}
	if e.mode == "not-found-"+stage || e.mode == "gone-"+stage || e.mode == "failed-"+stage {
		status := "HTTP 404"
		if e.mode == "gone-"+stage {
			status = "HTTP 410"
		}
		return CLICommandResult{ExitCode: 1, Stdout: []byte("private-provider-body-canary"), Stderr: []byte(status + " private-provider-error-canary")}, nil
	}
	if stage == "user" {
		return CLICommandResult{Stdout: []byte(e.request.Connection.Account)}, nil
	}
	if stage == "repository" {
		e.delivered = append(e.delivered, "repository-archived:"+strconv.FormatBool(e.mode == "archived"))
		return CLICommandResult{Stdout: []byte(`{"full_name":"` + e.request.Repository + `","private":true,"fork":false,"has_issues":true}`)}, nil
	}
	if path != "repos/"+e.request.Repository+"/issues/"+e.request.Object.RemoteID {
		e.t.Fatal("unexpected Issue path")
	}
	if e.mode == "malformed-issue" {
		return CLICommandResult{Stdout: []byte(`{"title":`)}, nil
	}
	number, _ := strconv.Atoi(e.request.Object.RemoteID)
	resource := "https://api.github.com/repos/" + e.request.Repository + "/issues/" + e.request.Object.RemoteID
	switch e.mode {
	case "retarget-repository":
		resource = "https://api.github.com/repos/other/private/issues/" + e.request.Object.RemoteID
	case "retarget-host":
		resource = "https://provider.invalid/repos/" + e.request.Repository + "/issues/" + e.request.Object.RemoteID
	case "retarget-number":
		resource += "0"
	case "url-query":
		resource += "?private-canary=1"
	case "url-fragment":
		resource += "#private-canary"
	case "url-userinfo":
		resource = strings.Replace(resource, "https://", "https://private-canary@", 1)
	case "url-http":
		resource = strings.Replace(resource, "https://", "http://", 1)
	case "url-escaped":
		resource = strings.Replace(resource, "/repos/", "/%72epos/", 1)
	case "url-case":
		resource = strings.Replace(resource, e.request.Repository, strings.ToUpper(e.request.Repository), 1)
	}
	state := e.state
	if state == "" {
		state = "open"
	}
	if e.mode == "closed" {
		state = "closed"
	}
	value := map[string]any{"number": number, "node_id": e.node, "title": e.title, "state": state, "updated_at": "issue-rev-2", "is_pull_request": false}
	// jq emits url only once the production projection actually requests it.
	if strings.Contains(command.Args[7], "url:.url") {
		value["url"] = resource
		if e.mode == "url-missing" {
			delete(value, "url")
		}
		e.delivered = append(e.delivered, "resource-url:"+resource)
	}
	if e.mode == "node-retarget" {
		value["node_id"] = "I_other"
	}
	if e.mode == "incomplete-issue" {
		delete(value, "node_id")
	}
	raw, _ := json.Marshal(value)
	return CLICommandResult{Stdout: raw}, nil
}

func TestCLIIssueReaderLifecycleAdmission(t *testing.T) {
	base, remote, _ := pollingFixture(t)
	for _, mode := range []string{"good", "closed", "archived", "url-case", "not-found-issue", "gone-issue", "not-found-repository", "failed-issue", "malformed-issue", "incomplete-issue", "retarget-repository", "retarget-host", "retarget-number", "url-missing", "url-query", "url-fragment", "url-userinfo", "url-http", "url-escaped", "node-retarget"} {
		t.Run(mode, func(t *testing.T) {
			executor := &lifecycleIssueExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, node: remote.NodeID, mode: mode}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: base.Binding.Account, Profile: base.Binding.Profile, Login: base.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			before := append([]byte(nil), base.Binding.Contract...)
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{base}, 1)
			positive := mode == "good" || mode == "closed" || mode == "archived" || mode == "url-case"
			if positive {
				if err != nil || preview.Polled != 1 || len(preview.Entries) != 1 {
					t.Fatalf("readable Issue refused: %+v %v", preview, err)
				}
				want := FieldUnchanged
				if mode == "closed" {
					want = FieldRemoteChanged
				}
				if preview.Entries[0].Fields[1].Field != planningsync.FieldStatus || preview.Entries[0].Fields[1].Disposition != want {
					t.Fatalf("lifecycle status: %+v", preview)
				}
			} else if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) {
				t.Fatalf("unsafe lifecycle read admitted or retained partial preview: %+v %v", preview, err)
			}
			if err != nil && strings.Contains(err.Error(), "canary") {
				t.Fatal("provider detail escaped")
			}
			if !bytes.Equal(before, base.Binding.Contract) {
				t.Fatal("preview changed stamp")
			}
			wantCalls := 3
			lastStage := "issue"
			if mode == "not-found-repository" {
				wantCalls = 2
				lastStage = "repository"
			}
			if len(executor.seen) != wantCalls || !strings.Contains(strings.Join(executor.delivered, "\n"), mode+":"+lastStage) {
				t.Fatalf("condition delivery: %v", executor.delivered)
			}
			t.Logf("delivered=%v GETs=%d accepted=%t", executor.delivered, len(executor.seen), err == nil)
		})
	}
}

func TestCLIIssueReaderLifecycleLaterFailureDiscardsEarlierPreview(t *testing.T) {
	first, remote, _ := pollingFixture(t)
	var contract MissionReconciliationContract
	if err := json.Unmarshal(first.Binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	contract.ID += "-second"
	contract.RemoteObject.Source.ID = "m-5678abcd"
	contract.RemoteObject.RemoteID = "43"
	contract.Stamp.BindingID = contract.ID
	contract.Stamp.Target.Object = *contract.RemoteObject
	second := first
	second.Source.Ref = contract.RemoteObject.Source
	second.Binding.ID = contract.ID
	second.Binding.Contract = mustJSON(t, contract)
	for _, mode := range []string{"not-found-issue", "cancel-issue"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var executors []*lifecycleIssueExecutor
			reader := &pollingFixtureReader{read: func(ctx context.Context, request IssueReadRequest) (IssueObservation, error) {
				selectedMode := "good"
				if request.Object.RemoteID == "43" {
					selectedMode = mode
				}
				executor := &lifecycleIssueExecutor{t: t, request: request, title: remote.Title, node: remote.NodeID, mode: selectedMode, cancel: cancel}
				executors = append(executors, executor)
				transport, err := NewCLIIssueReader(executor, CLIIdentity{Account: request.Connection.Account, Profile: request.Connection.Profile, Login: request.Connection.Account})
				if err != nil {
					t.Fatal(err)
				}
				return transport.ReadIssue(ctx, request)
			}}
			preview, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{first, second}, 2)
			if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) || len(executors) != 2 || len(executors[0].seen) != 3 || len(executors[1].seen) != 3 {
				t.Fatalf("earlier success survived later failure: %+v %v", preview, err)
			}
			t.Logf("first=%v later=%v; entire pass refused", executors[0].delivered, executors[1].delivered)
		})
	}
}

func TestCLIIssueReaderLifecycleCancellationStages(t *testing.T) {
	base, remote, _ := pollingFixture(t)
	for i, mode := range []string{"pre-cancelled", "cancel-user", "cancel-repository", "cancel-issue"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if i == 0 {
				cancel()
			}
			executor := &lifecycleIssueExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, node: remote.NodeID, mode: mode, cancel: cancel}
			reader, _ := NewCLIIssueReader(executor, CLIIdentity{Account: base.Binding.Account, Profile: base.Binding.Profile, Login: base.Binding.Account})
			preview, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{base}, 1)
			if err == nil || len(executor.seen) != i || !reflect.DeepEqual(preview, MissionPollPreview{}) {
				t.Fatalf("cancelled result/calls: %+v %v %v", preview, err, executor.delivered)
			}
			t.Logf("delivered=%v GETs=%d", executor.delivered, len(executor.seen))
		})
	}
}
