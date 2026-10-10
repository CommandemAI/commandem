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

func TestMissionReadUnicodeScalarsThroughActualReader(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	before := append([]byte(nil), target.Binding.Contract...)
	cases := []struct {
		name, encodedTitle, want string
		invalid                  bool
	}{
		{"high_alone", "\\ud800", "", true},
		{"low_alone", "\\udfff", "", true},
		{"reversed", "\\udc00\\ud800", "", true},
		{"high_high", "\\ud800\\udbff", "", true},
		{"high_ordinary_escape", "\\ud800\\u0061", "", true},
		{"high_literal", "\\ud800x", "", true},
		{"high_escaped_backslash", "\\ud800\\\\udc00", "", true},
		{"pair_then_low", "\\ud83d\\ude80\\udfff", "", true},
		{"uppercase_high", "\\uDBFF", "", true},
		{"paired", "\\uD83D\\uDE80", "🚀", false},
		{"maximum_pair", "\\udbff\\udfff", "\U0010ffff", false},
		{"literal_replacement", "�", "�", false},
		{"escaped_replacement", "\\ufffd", "�", false},
		{"escaped_backslash", "\\\\ud800", "\\ud800", false},
		{"escaped_quote", "quote\\\"end", "quote\"end", false},
		{"ordinary_escape", "\\u0061", "a", false},
		{"newline_escape", "line\\nend", "line\nend", false},
		{"slash_escape", "slash\\/end", "slash/end", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: target.Binding.Account}
			executor := &projectedEvidenceExecutor{base: base, path: "repos/" + remote.Repository + "/issues/" + remote.Object.RemoteID,
				transform: func(raw []byte) []byte {
					return bytes.Replace(raw, []byte(remote.Title), []byte(tc.encodedTitle), 1)
				}}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			observation, err := reader.ReadIssue(context.Background(), remote.IssueReadRequest)
			if executor.deliveryCount != 1 || len(base.seen) != 3 || !bytes.Contains(executor.delivered, []byte(tc.encodedTitle)) {
				t.Fatal("Unicode treatment did not reach the exact Issue GET")
			}
			t.Logf("GET=%s calls=%d payload_sha256=%x", executor.path, len(base.seen), sha256.Sum256(executor.delivered))
			if tc.invalid {
				if err == nil || observation != (IssueObservation{}) {
					t.Fatalf("lossy surrogate evidence admitted: title=%q err=%v", observation.Title, err)
				}
				var unavailable *issueReadUnavailableError
				if errors.As(err, &unavailable) || errors.Is(err, ErrMissionIssueReadUnavailable) ||
					strings.Contains(err.Error(), tc.encodedTitle) {
					t.Fatal("invalid Unicode invented lifecycle evidence or disclosed input")
				}
			} else if err != nil || observation.Title != tc.want {
				t.Fatalf("valid scalar changed/refused: title=%q want=%q err=%v", observation.Title, tc.want, err)
			}
			if !bytes.Equal(before, target.Binding.Contract) {
				t.Fatal("reader mutated the saved stamp/contract")
			}
		})
	}
}

func TestMissionReadUnicodeInvalidDiscardsCorePreview(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	before := append([]byte(nil), target.Binding.Contract...)
	base := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: target.Binding.Account}
	executor := &projectedEvidenceExecutor{base: base, path: "repos/" + remote.Repository + "/issues/" + remote.Object.RemoteID,
		transform: func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(remote.Title), []byte("UNICODE_PRIVATE_CANARY\\ud800"), 1)
		}}
	reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
	if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) {
		t.Fatalf("lossy Unicode published core preview: %+v err=%v", preview, err)
	}
	if errors.Is(err, ErrMissionIssueReadUnavailable) || strings.Contains(err.Error(), "CANARY") ||
		!bytes.Equal(before, target.Binding.Contract) || executor.deliveryCount != 1 {
		t.Fatal("invalid Unicode changed state or disclosed evidence")
	}
}
