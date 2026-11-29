package agents

// Regression controls through the native translator and local socket gate.
// No provider or tool command is executed; replies must consume an actual card.
import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

func targetDraftGate(t *testing.T, mode string) (*antigravityApprovalGate, chan decisionLine, chan ChatEvent) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	gate, decisions, events := newTestAntigravityGate(t, mode, 250*time.Millisecond)
	return gate, decisions, events
}

func targetDraftForward(t *testing.T, gate *antigravityApprovalGate, name string, args any) ([]byte, hookPayload) {
	t.Helper()
	native, err := json.Marshal(map[string]any{
		"toolCall":       map[string]any{"name": name, "args": args},
		"conversationId": "target-fixture", "stepIdx": 1,
		"workspacePaths": []string{gate.workingDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	forward, ok := BuildAntigravityHookForward(native)
	if !ok {
		t.Fatal("TARGET_FIXTURE_INVALID: native request did not reach mapper")
	}
	var request hookPayload
	if err := json.Unmarshal(forward, &request); err != nil {
		t.Fatal(err)
	}
	t.Logf("target fixture delivered native=%s mapped=%s input=%s", name, request.ToolName, request.ToolInput)
	return forward, request
}

func targetDraftReply(t *testing.T, gate *antigravityApprovalGate, forward []byte, events <-chan ChatEvent, oneTime bool) (permDecision, int, int) {
	t.Helper()
	connection, err := net.DialTimeout("unix", gate.sock, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	wire := append(append([]byte(nil), forward...), '\n')
	if _, err := connection.Write(wire); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(connection)
	line, err := br.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	// Same cause as fcCall: the gate replies first, then appends its audit
	// row, and closes the connection only when the handler returns. Wait for
	// EOF so no write lands under COMMANDEM_HOME/HOME after the test returns
	// (t.TempDir RemoveAll: "directory not empty").
	if _, err := io.Copy(io.Discard, br); err != nil {
		t.Fatalf("gate did not finish after its reply: %v", err)
	}
	var reply permDecision
	if err := json.Unmarshal(line, &reply); err != nil {
		t.Fatal(err)
	}
	confirms, resolved := 0, 0
	for {
		select {
		case event := <-events:
			if event.Event == "confirm" {
				confirms++
				if oneTime && event.Pattern != "" {
					t.Errorf("UNMAPPED_TARGET_ONE_TIME_PATTERN_REQUIRED: pattern=%q", event.Pattern)
				}
			}
			if event.Event == "confirm_resolved" {
				resolved++
			}
		default:
			return reply, confirms, resolved
		}
	}
}

func targetDraftRequireAnswer(t *testing.T, name string, args any, answer string, grant bool) {
	t.Helper()
	gate, decisions, events := targetDraftGate(t, "acceptEdits")
	forward, request := targetDraftForward(t, gate, name, args)
	if grant {
		seed := request
		if strings.HasPrefix(request.ToolName, antigravityOtherToolPrefix) {
			// The mapper no longer produces the old Write-shaped placeholder for
			// an unknown tool, but a grant for that placeholder may still exist
			// in a user's store from before. Seed exactly that stale grant.
			seed = hookPayload{Cwd: request.Cwd, ToolName: "Write",
				ToolInput: json.RawMessage(`{"file_path":"(` + antigravityOtherToolPrefix + name + `)"}`)}
		}
		actions := sharedActions(gate.workingDir, seed)
		if len(actions) == 0 {
			t.Fatal("TARGET_FIXTURE_INVALID: no old placeholder grant action")
		}
		if err := policy.AddGrant(gate.project, gate.conversation, "claude", "session", actions); err != nil {
			t.Fatal(err)
		}
		allowed, err := policy.GrantsAllow(gate.project, gate.conversation, actions, false)
		if err != nil || !allowed {
			t.Fatalf("TARGET_FIXTURE_INVALID: grant not delivered: %v %v", allowed, err)
		}
	}
	// Prequeue only the exact correlation ID. The gate must still emit the
	// real confirm and consume this decision. Timeout deny or silent allow
	// cannot satisfy the reason/count/channel witnesses below.
	reason := "target-fixture-explicit-deny"
	decisions <- decisionLine{ConfirmID: request.ToolUseID, Decision: answer, Reason: reason, Scope: "project"}
	reply, confirms, resolved := targetDraftReply(t, gate, forward, events, true)
	if confirms != 1 || resolved != 1 || len(decisions) != 0 || reply.Decision != answer ||
		(answer == "deny" && reply.Reason != reason) {
		t.Errorf("UNMAPPED_TARGET_REQUIRES_HUMAN_DECISION: confirm=%d resolved=%d queued=%d reply=%q reason=%q want=%q", confirms, resolved, len(decisions), reply.Decision, reply.Reason, answer)
	}
	if answer == "allow" {
		doc, err := policy.ReadGrants()
		if err != nil {
			t.Fatal(err)
		}
		// Unknown targets have no reusable exact operation; an explicit
		// scoped answer must not manufacture a saved placeholder grant.
		expected := 0
		if grant {
			expected = 1
		}
		if len(doc.Grants) != expected {
			t.Errorf("unknown target saved a reusable grant: got=%d want=%d", len(doc.Grants), expected)
		}
	}
}

func targetDraftRequireAutomatic(t *testing.T, name string, args any) {
	t.Helper()
	gate, decisions, events := targetDraftGate(t, "acceptEdits")
	forward, _ := targetDraftForward(t, gate, name, args)
	reply, confirms, resolved := targetDraftReply(t, gate, forward, events, false)
	if reply.Decision != "allow" || confirms != 0 || resolved != 0 || len(decisions) != 0 {
		t.Errorf("CONCRETE_TARGET_AUTOALLOW_REQUIRED: decision=%q confirm=%d resolved=%d queued=%d", reply.Decision, confirms, resolved, len(decisions))
	}
}

// The ONLY prospective baseline selection. The original five-empty-target
// packet remains immutable; this newly bounded fixture proves its own delivery.
func TestAntigravityAcceptEditsTargetSample(t *testing.T) {
	t.Run("missing_write_human_deny", func(t *testing.T) {
		targetDraftRequireAnswer(t, "write_to_file", map[string]any{}, "deny", false)
	})
	t.Run("synthetic_fallback_matching_grant_human_deny", func(t *testing.T) {
		targetDraftRequireAnswer(t, "some_future_tool", map[string]any{}, "deny", true)
	})
	t.Run("concrete_write_automatic_allow", func(t *testing.T) {
		targetDraftRequireAutomatic(t, "write_to_file", map[string]any{"Path": "target.txt", "FileContents": "fixture"})
	})
}

func TestAntigravityAcceptEditsMissingNativeTargetConsumesHumanDeny(t *testing.T) {
	for _, name := range []string{"write_to_file", "replace_file_content", "multi_replace_file_content", "sed_file", "notebook_edit"} {
		t.Run(name, func(t *testing.T) { targetDraftRequireAnswer(t, name, map[string]any{}, "deny", false) })
	}
}

func TestAntigravityAcceptEditsUnmappedNativeTargetConsumesHumanAllow(t *testing.T) {
	inputs := []struct {
		name string
		args any
	}{
		{"empty", map[string]any{"Path": ""}},
		{"whitespace", map[string]any{"Path": " \t "}},
		{"nul", map[string]any{"Path": "target\x00.txt"}},
		{"wrong_number", map[string]any{"Path": 17}},
		{"wrong_boolean", map[string]any{"Path": true}},
		{"wrong_object", map[string]any{"Path": map[string]any{"value": "target.txt"}}},
		{"wrong_array", map[string]any{"Path": []string{"target.txt"}}},
		{"wrong_null", map[string]any{"Path": nil}},
		{"unknown_key", map[string]any{"TargetFilename": "target.txt"}},
		{"args_scalar", "target.txt"},
		{"args_array", []string{"target.txt"}},
		{"args_null", nil},
	}
	for _, name := range []string{"write_to_file", "replace_file_content", "multi_replace_file_content", "sed_file", "notebook_edit"} {
		t.Run(name, func(t *testing.T) {
			for _, input := range inputs {
				t.Run(input.name, func(t *testing.T) { targetDraftRequireAnswer(t, name, input.args, "allow", false) })
			}
		})
	}
	t.Run("unrecognized_native_tool", func(t *testing.T) {
		targetDraftRequireAnswer(t, "some_future_tool", map[string]any{"Path": "target.txt"}, "allow", false)
	})
}

func TestAntigravityAcceptEditsUnknownTargetCannotReusePlaceholderGrant(t *testing.T) {
	t.Run("whitespace", func(t *testing.T) {
		targetDraftRequireAnswer(t, "write_to_file", map[string]any{"Path": " "}, "deny", true)
	})
	t.Run("synthetic_unknown_tool", func(t *testing.T) {
		targetDraftRequireAnswer(t, "some_future_tool", map[string]any{}, "deny", true)
	})
}

func TestAntigravityAcceptEditsConcreteNativeTargetsRemainAutomatic(t *testing.T) {
	for _, name := range []string{"write_to_file", "replace_file_content", "multi_replace_file_content", "sed_file", "notebook_edit"} {
		t.Run(name, func(t *testing.T) {
			targetDraftRequireAutomatic(t, name, map[string]any{"Path": "target.txt", "FileContents": "fixture"})
		})
	}
}

func TestAntigravityFullAccessMissingTargetPostureUnchanged(t *testing.T) {
	gate, _, events := targetDraftGate(t, "bypassPermissions")
	forward, _ := targetDraftForward(t, gate, "write_to_file", map[string]any{})
	reply, confirms, _ := targetDraftReply(t, gate, forward, events, false)
	if reply.Decision != "allow" || confirms != 0 {
		t.Fatalf("Full access changed: %q/%d", reply.Decision, confirms)
	}
}
