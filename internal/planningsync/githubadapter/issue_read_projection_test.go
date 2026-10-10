package githubadapter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type projectedEvidenceExecutor struct {
	base          *missionReadExecutor
	path          string
	transform     func([]byte) []byte
	delivered     []byte
	deliveryCount int
}

func (e *projectedEvidenceExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	result, err := e.base.Run(ctx, command)
	if err == nil && command.Args[5] == e.path {
		result.Stdout = e.transform(result.Stdout)
		e.delivered = append([]byte(nil), result.Stdout...)
		e.deliveryCount++
	}
	return result, err
}

func projectionExtra(raw []byte, members string) []byte {
	return append(bytes.TrimSuffix(raw, []byte("}")), []byte(","+members+"}")...)
}

func TestMissionReadProjectionRejectsAmbiguousEvidence(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	repoPath := "repos/" + remote.Repository
	issuePath := repoPath + "/issues/" + remote.Object.RemoteID
	cases := []struct {
		name, path string
		transform  func([]byte) []byte
	}{
		{"private_duplicate", repoPath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"private":true`), []byte(`"private":false`), 1), `"private":true`)
		}},
		{"private_case_alias", repoPath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"private":true`), []byte(`"private":false`), 1), `"Private":true`)
		}},
		{"private_escaped_duplicate", repoPath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"private":true`), []byte(`"private":false`), 1), `"pr\u0069vate":true`)
		}},
		{"fork_duplicate", repoPath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"fork":false`), []byte(`"fork":true`), 1), `"fork":false`)
		}},
		{"repository_identity_alias", repoPath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"full_name":"`+remote.Repository+`"`), []byte(`"full_name":"other/private"`), 1), `"Full_Name":"`+remote.Repository+`"`)
		}},
		{"url_duplicate", issuePath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"url":"https://api.github.com/repos/`+remote.Repository+`/issues/`+remote.Object.RemoteID+`"`), []byte(`"url":"https://api.github.com/repos/other/private/issues/42"`), 1), `"url":"https://api.github.com/repos/`+remote.Repository+`/issues/`+remote.Object.RemoteID+`"`)
		}},
		{"node_alias", issuePath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"node_id":"I_fixture"`), []byte(`"node_id":"I_other"`), 1), `"Node_ID":"I_fixture"`)
		}},
		{"pull_request_duplicate", issuePath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"is_pull_request":false`), []byte(`"is_pull_request":true`), 1), `"is_pull_request":false`)
		}},
		{"state_duplicate", issuePath, func(raw []byte) []byte {
			return projectionExtra(bytes.Replace(raw, []byte(`"state":"open"`), []byte(`"state":"closed"`), 1), `"state":"open"`)
		}},
		{"identical_duplicate", issuePath, func(raw []byte) []byte { return projectionExtra(raw, `"number":42`) }},
		{"unknown_member", repoPath, func(raw []byte) []byte { return projectionExtra(raw, `"private_evidence_canary":"never disclose"`) }},
		{"missing_member", repoPath, func(raw []byte) []byte { return bytes.Replace(raw, []byte(`"fork":false,`), nil, 1) }},
		{"null_member", repoPath, func(raw []byte) []byte { return bytes.Replace(raw, []byte(`"fork":false`), []byte(`"fork":null`), 1) }},
		{"composite_member", issuePath, func(raw []byte) []byte { return bytes.Replace(raw, []byte(`"number":42`), []byte(`"number":[42]`), 1) }},
		{"wrong_scalar_type", repoPath, func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"private":true`), []byte(`"private":"true"`), 1)
		}},
		{"trailing_object", issuePath, func(raw []byte) []byte { return append(raw, []byte(` {"private_evidence_canary":true}`)...) }},
		{"invalid_utf8", issuePath, func(raw []byte) []byte { return bytes.Replace(raw, []byte(remote.Title), []byte{0xff}, 1) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: target.Binding.Account}
			executor := &projectedEvidenceExecutor{base: base, path: tc.path, transform: tc.transform}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			observation, readErr := reader.ReadIssue(context.Background(), remote.IssueReadRequest)
			wantCalls := 3
			if tc.path == repoPath && readErr != nil {
				wantCalls = 2
			}
			if executor.deliveryCount != 1 || len(base.seen) != wantCalls || len(executor.delivered) == 0 {
				t.Fatalf("projection not delivered at exact GET boundary: deliveries=%d calls=%d", executor.deliveryCount, len(base.seen))
			}
			t.Logf("GET=%s calls=%d payload_sha256=%x", tc.path, len(base.seen), sha256.Sum256(executor.delivered))
			if readErr == nil || observation != (IssueObservation{}) {
				t.Fatalf("ambiguous/invalid projected evidence admitted: observation=%+v err=%v", observation, readErr)
			}
			var unavailable *issueReadUnavailableError
			if errors.As(readErr, &unavailable) || errors.Is(readErr, ErrMissionIssueReadUnavailable) || strings.Contains(readErr.Error(), "canary") {
				t.Fatalf("invalid evidence became unavailable or disclosed payload: %v", readErr)
			}
		})
	}
}

func TestMissionReadProjectionHealthyOrderingAndCorePreservation(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	before := append([]byte(nil), target.Binding.Contract...)
	for _, kind := range []string{"repository", "issue"} {
		t.Run(kind, func(t *testing.T) {
			path := "repos/" + remote.Repository
			if kind == "issue" {
				path += "/issues/" + remote.Object.RemoteID
			}
			base := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: target.Binding.Account}
			executor := &projectedEvidenceExecutor{base: base, path: path, transform: func(raw []byte) []byte {
				if kind == "repository" {
					return []byte(" \n" + `{"has_issues":true,"fork":false,"private":true,"full_name":"` + remote.Repository + `"}` + "\t\n")
				}
				return append(append([]byte(" \n"), raw...), []byte("\t\n")...)
			}}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err != nil || preview.Polled != 1 || len(preview.Entries) != 1 || preview.Entries[0].HasConflicts || executor.deliveryCount != 1 || len(base.seen) != 3 {
				t.Fatalf("healthy projection refused: preview=%+v err=%v", preview, err)
			}
			if !bytes.Equal(before, target.Binding.Contract) {
				t.Fatal("poll changed the stamp")
			}
		})
	}
	base := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: target.Binding.Account}
	executor := &projectedEvidenceExecutor{base: base, path: "repos/" + remote.Repository + "/issues/" + remote.Object.RemoteID, transform: func(raw []byte) []byte { return projectionExtra(raw, `"number":42`) }}
	reader, _ := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
	preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
	if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) || errors.Is(err, ErrMissionIssueReadUnavailable) {
		t.Fatalf("invalid evidence did not discard core preview: %+v err=%v", preview, err)
	}
}
