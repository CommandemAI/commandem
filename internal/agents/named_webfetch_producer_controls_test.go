package agents

// Source-prepared supported custom-ACP probe. The declared profile launches
// only this owned test binary; no installed provider or network is involved.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestThirdReviewNamedFetchProviderChild(t *testing.T) {
	if os.Getenv("COMMANDEM_THIRD_FETCH_CHILD") != "1" {
		t.Skip("parent-only owned custom-ACP named-fetch fixture")
	}
	root, witness := os.Getenv("COMMANDEM_THIRD_FETCH_ROOT"), os.Getenv("COMMANDEM_THIRD_FETCH_WITNESS")
	if root == "" || witness == "" {
		os.Exit(41)
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	var promptID json.RawMessage
	send := func(v any) {
		if enc.Encode(v) != nil {
			os.Exit(42)
		}
	}
	for {
		var m acpRPC
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		response := func(v any) { send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": v}) }
		switch m.Method {
		case "initialize":
			var in struct{ ProtocolVersion int }
			if json.Unmarshal(m.Params, &in) != nil || in.ProtocolVersion != 1 {
				os.Exit(43)
			}
			response(map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "owned-fetch", "version": "1"}})
		case "session/new":
			var in struct{ Cwd string }
			if json.Unmarshal(m.Params, &in) != nil || in.Cwd != root {
				os.Exit(44)
			}
			response(map[string]string{"sessionId": "third-fetch-owned"})
		case "session/prompt":
			var in struct{ SessionID string }
			if json.Unmarshal(m.Params, &in) != nil || in.SessionID != "third-fetch-owned" || len(promptID) != 0 {
				os.Exit(45)
			}
			promptID = append(json.RawMessage(nil), m.ID...)
			request := map[string]any{"jsonrpc": "2.0", "id": 17, "method": "session/request_permission", "params": map[string]any{
				"sessionId": "third-fetch-owned", "toolCall": map[string]any{"toolCallId": "owned-fetch-call", "kind": "fetch", "title": "Read https://third-review.invalid/owned", "status": "pending"},
				"options": []any{map[string]string{"optionId": "allow-owned", "kind": "allow_once", "name": "Allow"}, map[string]string{"optionId": "deny-owned", "kind": "reject_once", "name": "Deny"}},
			}}
			raw, err := json.Marshal(map[string]any{"argv": os.Args[1:], "request": request})
			if err != nil || os.WriteFile(witness, raw, 0600) != nil {
				os.Exit(46)
			}
			send(request)
		case "":
			if string(m.ID) != "17" || len(promptID) == 0 {
				os.Exit(47)
			}
			var result struct {
				Outcome struct{ Outcome, OptionID string }
			}
			if json.Unmarshal(m.Result, &result) != nil || result.Outcome.Outcome != "selected" || (result.Outcome.OptionID != "allow-owned" && result.Outcome.OptionID != "deny-owned") {
				os.Exit(48)
			}
			send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "third-fetch-owned", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "THIRD_FETCH_DECISION=" + result.Outcome.OptionID + " KIND=fetch TITLE=Read https://third-review.invalid/owned"}}}})
			send(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]string{"stopReason": "end_turn"}})
			promptID = nil
		case "session/cancel":
		default:
			os.Exit(49)
		}
	}
}

func TestThirdReviewCustomACPFetchPolicySample(t *testing.T) {
	for _, tc := range []struct{ name, owner, verdict, source, decision string }{
		{"owner_deny", "deny = [\"WebFetch\"]", "deny", "global", "deny-owned"},
		{"no_rule", "", "allow", "default", "allow-owned"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, files := legacyCandidatePolicyFixture(t, tc.owner, "")
			eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			verdict, rule := explicitPolicyView(eff).Test("WebFetch")
			if verdict != tc.verdict || rule.Source != tc.source {
				t.Fatalf("THIRD_FETCH_INVALID: explicit named policy not delivered: verdict=%q rule=%+v", verdict, rule)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			witness := filepath.Join(os.Getenv("HOME"), "third-fetch-request.json")
			profile := acpagent.Profile{Name: "third-owned-fetch", Command: exe, Args: []string{"-test.run=^TestThirdReviewNamedFetchProviderChild$"}, Sandbox: acpagent.SandboxNone, EgressHosts: []string{},
				Env: map[string]string{"COMMANDEM_THIRD_FETCH_CHILD": "1", "COMMANDEM_THIRD_FETCH_ROOT": root, "COMMANDEM_THIRD_FETCH_WITNESS": witness}}
			if err := acpagent.Save(profile); err != nil {
				t.Fatal(err)
			}
			if loaded, err := acpagent.Get(profile.Name); err != nil || !reflect.DeepEqual(loaded, profile) {
				t.Fatalf("THIRD_FETCH_INVALID: owner profile did not persist exactly: %v", err)
			}
			registered, err := registry.Register(registry.ProjectConfig{Name: "third-fetch-policy", WorkingDir: root})
			if err != nil {
				t.Fatal(err)
			}
			if rel, err := filepath.Rel(os.Getenv("COMMANDEM_HOME"), registered); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				t.Fatal("THIRD_FETCH_INVALID: project registration escaped private support")
			}
			agent, ok := LookupTurnAgent(acpagent.RoutingName(profile.Name))
			if !ok || agent.Name() != acpagent.RoutingName(profile.Name) {
				t.Fatal("THIRD_FETCH_INVALID: shipped custom ACP lookup failed")
			}
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{Project: "third-fetch-policy", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalConversation: "third-fetch-conversation", approvalDecisions: decisions, approvalTimeout: time.Second}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cards, mappedFetch := 0, 0
			var transcript strings.Builder
			sid, runErr := runAgentTurnPreflighted(ctx, agent, opts, "", "owned fetch policy", func(e ChatEvent) {
				transcript.WriteString(e.Text)
				transcript.WriteByte('\n')
				if e.Event == "tool" && e.ToolID == "owned-fetch-call" && e.Tool == "WebFetch" {
					mappedFetch++
				}
				if e.Event == "confirm" {
					cards++
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned unexpected card decline"}
				}
			})
			if runErr != nil || sid != "third-fetch-owned" {
				t.Fatalf("THIRD_FETCH_INVALID: shipped producer protocol failed: sid=%q err=%v", sid, runErr)
			}
			var actual struct {
				Argv    []string `json:"argv"`
				Request struct {
					ID     int    `json:"id"`
					Method string `json:"method"`
					Params struct {
						SessionID string                                           `json:"sessionId"`
						ToolCall  struct{ ToolCallID, Kind, Title, Status string } `json:"toolCall"`
						Options   []map[string]string                              `json:"options"`
					} `json:"params"`
				} `json:"request"`
			}
			raw, readErr := os.ReadFile(witness)
			if readErr != nil || json.Unmarshal(raw, &actual) != nil || len(actual.Argv) != 1 || actual.Argv[0] != "-test.run=^TestThirdReviewNamedFetchProviderChild$" || actual.Request.ID != 17 || actual.Request.Method != "session/request_permission" || actual.Request.Params.SessionID != sid || actual.Request.Params.ToolCall.ToolCallID != "owned-fetch-call" || actual.Request.Params.ToolCall.Kind != "fetch" || actual.Request.Params.ToolCall.Title != "Read https://third-review.invalid/owned" || actual.Request.Params.ToolCall.Status != "pending" || len(actual.Request.Params.Options) != 2 || mappedFetch != 1 {
				t.Fatalf("THIRD_FETCH_INVALID: actual producer/request kind not witnessed: mapped=%d raw=%s err=%v", mappedFetch, raw, readErr)
			}
			text := transcript.String()
			receipt, err := json.Marshal(map[string]any{"policy_verdict": verdict, "policy_source": rule.Source, "profile": profile.Name, "mode": opts.Mode, "autonomy": opts.Autonomy.String(), "cards": cards, "mapped_fetch": mappedFetch, "actual_request": json.RawMessage(raw), "transcript": text})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("THIRD_FETCH_ACTUAL_RPC_JSON %s", receipt)
			if cards != 0 || !strings.Contains(text, "THIRD_FETCH_DECISION="+tc.decision+" KIND=fetch") {
				t.Errorf("THIRD_FETCH_EXPLICIT_POLICY_LOST: source=%s cards=%d want_decision=%s transcript=%s", tc.name, cards, tc.decision, text)
			}
			parityUntouched(t, files)
		})
	}
}
