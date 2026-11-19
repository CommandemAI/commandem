package agents

// Source-only extension of the original validated fetch sample. Only the
// existing WebFetch atom is used; grammar, original sample and fake stay intact.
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

type acpWebFetchMatrixCase struct {
	name, owner, project, verdict, source, decision string
	cards                                           int
}

func observeACPWebFetchMatrixPolicy(t *testing.T, tc acpWebFetchMatrixCase) {
	t.Helper()
	root, files := legacyCandidatePolicyFixture(t, tc.owner, tc.project)
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	verdict, rule := explicitPolicyView(eff).Test("WebFetch")
	if verdict != tc.verdict || rule.Source != tc.source {
		t.Fatalf("ACP_WEBFETCH_MATRIX_INVALID: explicit named policy not delivered: verdict=%q rule=%+v", verdict, rule)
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
		t.Fatalf("ACP_WEBFETCH_MATRIX_INVALID: owner profile did not persist exactly: %v", err)
	}
	registered, err := registry.Register(registry.ProjectConfig{Name: "third-fetch-policy", WorkingDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(os.Getenv("COMMANDEM_HOME"), registered); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("ACP_WEBFETCH_MATRIX_INVALID: project registration escaped private support")
	}
	agent, ok := LookupTurnAgent(acpagent.RoutingName(profile.Name))
	if !ok || agent.Name() != acpagent.RoutingName(profile.Name) {
		t.Fatal("ACP_WEBFETCH_MATRIX_INVALID: shipped custom ACP lookup failed")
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
		t.Fatalf("ACP_WEBFETCH_MATRIX_INVALID: shipped producer protocol failed: sid=%q err=%v", sid, runErr)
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
		t.Fatalf("ACP_WEBFETCH_MATRIX_INVALID: actual producer/request kind not witnessed: mapped=%d raw=%s err=%v", mappedFetch, raw, readErr)
	}
	text := transcript.String()
	receipt, err := json.Marshal(map[string]any{"case": tc.name, "policy_verdict": verdict, "policy_source": rule.Source, "profile": profile.Name, "mode": opts.Mode, "autonomy": opts.Autonomy.String(), "cards": cards, "mapped_fetch": mappedFetch, "actual_request": json.RawMessage(raw), "transcript": text})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ACP_WEBFETCH_MATRIX_ACTUAL_RPC_JSON %s", receipt)
	if cards != tc.cards || !strings.Contains(text, "THIRD_FETCH_DECISION="+tc.decision+" KIND=fetch") {
		t.Errorf("ACP_WEBFETCH_MATRIX_POLICY_LOST: source=%s cards=%d want_decision=%s transcript=%s", tc.name, cards, tc.decision, text)
	}
	parityUntouched(t, files)
}

func TestACPWebFetchOwnerRepositoryPolicyMatrix(t *testing.T) {
	for _, tc := range []acpWebFetchMatrixCase{
		{name: "owner_deny", owner: "deny = [\"WebFetch\"]", verdict: "deny", source: "global", decision: "deny-owned"},
		{name: "repository_deny", project: "deny = [\"WebFetch\"]", verdict: "deny", source: "project", decision: "deny-owned"},
		{name: "owner_ask", owner: "ask = [\"WebFetch\"]", verdict: "ask", source: "global", decision: "deny-owned", cards: 1},
		{name: "repository_ask", project: "ask = [\"WebFetch\"]", verdict: "ask", source: "project", decision: "deny-owned", cards: 1},
		{name: "no_rule", verdict: "allow", source: "default", decision: "allow-owned"},
	} {
		t.Run(tc.name, func(t *testing.T) { observeACPWebFetchMatrixPolicy(t, tc) })
	}
}
