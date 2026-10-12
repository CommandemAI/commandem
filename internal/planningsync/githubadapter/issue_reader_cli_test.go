package githubadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type missionReadExecutor struct {
	t                  *testing.T
	request            IssueReadRequest
	title, login, mode string
	seen               []CLICommand
}

func (e *missionReadExecutor) Run(_ context.Context, command CLICommand) (CLICommandResult, error) {
	e.t.Helper()
	e.seen = append(e.seen, command)
	if len(command.Args) != 8 || !reflect.DeepEqual(command.Args[:5], []string{"api", "--hostname", "github.com", "--method", "GET"}) || command.Args[6] != "--jq" || len(command.Stdin) != 0 {
		e.t.Fatalf("read transport received a mutation or unsupported shape: %#v", command)
	}
	if e.mode == "transport" {
		return CLICommandResult{}, errors.New("private-error-canary")
	}
	path, query := command.Args[5], command.Args[7]
	var value any
	switch path {
	case "user":
		if query != ".login" {
			e.t.Fatal("unexpected account query")
		}
		return CLICommandResult{Stdout: []byte(e.login)}, nil
	case "repos/" + e.request.Repository:
		if query != missionRepositoryReadQuery {
			e.t.Fatal("unexpected repository query")
		}
		repository := e.request.Repository
		if e.mode == "repository" {
			repository = "other/private"
		}
		value = map[string]any{"full_name": repository, "private": e.mode != "public", "fork": e.mode == "fork", "has_issues": e.mode != "disabled"}
	case "repos/" + e.request.Repository + "/issues/" + e.request.Object.RemoteID:
		if query != missionIssueReadQuery {
			e.t.Fatal("unexpected Issue query")
		}
		number := 42
		if e.mode == "number" {
			number++
		}
		state := "open"
		if e.mode == "state" {
			state = "future"
		}
		value = map[string]any{"number": number, "node_id": "I_fixture", "url": "https://api.github.com/repos/" + e.request.Repository + "/issues/42", "title": e.title, "state": state,
			"updated_at": "issue-rev-2", "is_pull_request": e.mode == "pr"}
	default:
		e.t.Fatalf("unsupported GET path: %s", path)
	}
	raw, _ := json.Marshal(value)
	return CLICommandResult{Stdout: raw}, nil
}

func TestCLIIssueReaderOnlyGETAndIdentityRefusals(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	for _, mode := range []string{"good", "login", "public", "fork", "disabled", "repository", "number", "state", "pr", "transport"} {
		t.Run(mode, func(t *testing.T) {
			login := target.Binding.Account
			if mode == "login" {
				login = "other-login"
			}
			executor := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: login, mode: mode}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			observation, err := reader.ReadIssue(context.Background(), remote.IssueReadRequest)
			switch mode {
			case "good", "public":
				// A read carries no privacy/visibility-downgrade risk (unlike the
				// mutation path), so a public repository is eligible like a
				// private one.
				if err != nil || observation.NodeID != remote.NodeID || observation.Title != remote.Title || len(executor.seen) != 3 {
					t.Fatalf("observation=%+v commands=%d err=%v", observation, len(executor.seen), err)
				}
			case "fork":
				var fork *missionRepositoryForkError
				if !errors.As(err, &fork) || fork == nil || fork.request != remote.IssueReadRequest || strings.Contains(err.Error(), "canary") {
					t.Fatalf("fork repository not distinctly, request-boundedly refused: %v", err)
				}
			default:
				if err == nil || strings.Contains(err.Error(), "canary") {
					t.Fatalf("unsafe read accepted or leaked: %v", err)
				}
			}
		})
	}
	executor := &missionReadExecutor{t: t, request: remote.IssueReadRequest}
	reader, _ := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
	request := remote.IssueReadRequest
	request.Connection.Profile = "other"
	if _, err := reader.ReadIssue(context.Background(), request); err == nil || len(executor.seen) != 0 {
		t.Fatal("foreign Profile reached transport")
	}
	if _, err := NewCLIIssueReader(executor, CLIIdentity{Account: "alias", Profile: "work", Login: "login"}); err == nil {
		t.Fatal("account alias inferred as a login")
	}
}

func TestCLIIssueReadPreviewDiscriminatesConflictWithoutAdvancingStamp(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	target.Source.Fields["title"] = "Local changed title"
	executor := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: "Remote changed title", login: target.Binding.Account}
	reader, _ := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
	before := append([]byte(nil), target.Binding.Contract...)
	preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
	if err != nil || len(preview.Entries) != 1 || !preview.Entries[0].HasConflicts || preview.Entries[0].Fields[0].Disposition != FieldConflict {
		t.Fatalf("divergent edits not detected: %+v err=%v", preview, err)
	}
	if !bytes.Equal(before, target.Binding.Contract) {
		t.Fatal("read preview advanced field stamp")
	}
}

func TestAcceptedMissionStampRefusesMismatchAndPreservesUnknownExtensionBytes(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	raw := strings.TrimSuffix(string(target.Binding.Contract), "}") + `,"future_extension":{ "retained": [ 1, 2 ] }}`
	target.Binding.Contract = json.RawMessage(raw)
	updated, err := PrepareAcceptedMissionStamp(target, remote)
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]json.RawMessage
	_ = json.Unmarshal(target.Binding.Contract, &before)
	_ = json.Unmarshal(updated, &after)
	if !bytes.Equal(before["future_extension"], after["future_extension"]) {
		t.Fatal("unknown extension value bytes changed")
	}
	remote.Title = "Unaccepted remote title"
	if _, err := PrepareAcceptedMissionStamp(target, remote); err == nil {
		t.Fatal("mismatched accepted fields created a stamp")
	}
	remote.Title, remote.NodeID = "Baseline title", "I_other"
	if _, err := PrepareAcceptedMissionStamp(target, remote); err == nil {
		t.Fatal("node retarget created a stamp")
	}
}
