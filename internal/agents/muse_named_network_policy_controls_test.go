package agents

// Supported Muse Default network requests use the existing schema-checked
// owned MSP fixture. The effect marker is a fake response receipt, not HTTP.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

type museNamedNetworkPolicyCase struct {
	name, owner, project, verdict, source, ownerDecision string
	cards                                                int
	choice                                               string
	allow                                                bool
}

var museNamedNetworkPolicyCases = []museNamedNetworkPolicyCase{
	{name: "owner_deny", owner: "deny = [\"WebFetch\"]", verdict: "deny", source: "global", ownerDecision: "allow", cards: 0, choice: "deny-once"},
	{name: "repository_deny", project: "deny = [\"WebFetch\"]", verdict: "deny", source: "project", ownerDecision: "allow", cards: 0, choice: "deny-once"},
	{name: "owner_ask", owner: "ask = [\"WebFetch\"]", verdict: "ask", source: "global", ownerDecision: "deny", cards: 1, choice: "deny-once"},
	{name: "repository_ask", project: "ask = [\"WebFetch\"]", verdict: "ask", source: "project", ownerDecision: "deny", cards: 1, choice: "deny-once"},
	{name: "no_rule", verdict: "allow", source: "default", ownerDecision: "allow", cards: 1, choice: "allow-once", allow: true},
}

func observeMuseNamedNetworkPolicy(t *testing.T, tc museNamedNetworkPolicyCase) {
	t.Helper()
	restrictedBPrivateEnvironment(t)
	t.Setenv("COMMANDEM_MUSE_FIXTURE_RECORD_APPROVAL_REQUEST", "1")
	files := map[string][]byte{}
	policyVerdict, policySource := "", ""
	r := runMuseFixture(t, museRunSpec{scenario: "network", decide: func(ChatEvent) decisionLine {
		return decisionLine{Decision: tc.ownerDecision, Reason: "owned named-network policy response"}
	}, opts: func(o *ChatOpts) {
		o.Mode, o.Autonomy = "default", AutonomyStandard
		o.InteractiveApproval, o.Unattended = true, false
		t.Setenv("COMMANDEM_SUPPORT_DIR", os.Getenv("COMMANDEM_HOME"))
		files[policy.GlobalPath()] = []byte(tc.owner + "\n")
		files[filepath.Join(o.WorkingDir, "commandem.toml")] = []byte("name = \"named-network-fixture\"\n[policy]\n" + tc.project + "\n")
		for path, raw := range files {
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(o.WorkingDir))
		if err := eff.ReadError(); err != nil {
			t.Fatalf("MUSE_NAMED_INVALID: policy unreadable: %v", err)
		}
		verdict, rule := explicitPolicyView(eff).Test("WebFetch")
		policyVerdict, policySource = verdict, rule.Source
		if verdict != tc.verdict || rule.Source != tc.source {
			t.Fatalf("MUSE_NAMED_INVALID: explicit named policy not delivered: verdict=%q source=%q", verdict, rule.Source)
		}
	}})
	invalid := func(reason string) {
		actual, err := json.Marshal(map[string]any{"reason": reason, "events": r.events, "records": r.records})
		if err == nil {
			t.Logf("MUSE_NAMED_INVALID_DIAGNOSTIC_JSON %s", actual)
		}
		t.Fatalf("MUSE_NAMED_INVALID: %s", reason)
	}
	if r.err != nil {
		invalid("owned supported Default protocol failed: " + r.err.Error())
	}
	modes := r.find("prompt-consumed")
	if len(modes) != 1 || modes[0]["mode"] != museModePrompt {
		invalid("Default prompt mode was not consumed")
	}
	requests := r.find("approval-request-witness")
	if len(requests) != 1 {
		invalid("missing or duplicate actual SDK request witness")
	}
	params, paramsOK := requests[0]["params"].(map[string]any)
	subject, subjectOK := params["subject"].(map[string]any)
	requirement, requirementOK := params["currentRequirementId"].(map[string]any)
	if !paramsOK || !subjectOK || !requirementOK || requests[0]["method"] != "approval/request" || requests[0]["id"] != "srv-appr-1" || params["approvalId"] != "appr-1" || params["itemId"] != "tool-1" || params["toolCallId"] != "call-1" || params["toolName"] != "synthetic_tool" || params["sessionId"] != r.sid || params["turnId"] != "019a0000-0000-7000-8000-0000000000aa" || params["protectedWrite"] != false || params["judgeEscalated"] != false || requirement["approvalId"] != "appr-1" || requirement["sourceIndex"] != float64(0) || subject["kind"] != "network" || subject["host"] != "example.invalid" {
		invalid("actual supported network request identity or subject differs")
	}
	decided := r.find("decided")
	if len(decided) != 1 {
		invalid("missing or duplicate actual approval decision")
	}
	decidedRequirement, ok := decided[0]["requirement"].(map[string]any)
	if !ok || decided[0]["approval"] != "appr-1" || decidedRequirement["approvalId"] != "appr-1" || decidedRequirement["sourceIndex"] != float64(0) || decided[0]["receipt_first"] != true {
		invalid("actual decision or joined receipt identity differs")
	}
	for _, event := range r.events {
		if event.Event == "confirm" && (event.Tool != "WebFetch" || event.ToolID != "tool-1" || event.ToolInput != "example.invalid") {
			invalid("a real approval card does not describe the named network request")
		}
	}
	choice, choiceOK := decided[0]["choice"].(string)
	if !choiceOK || choice != "allow-once" && choice != "deny-once" {
		invalid("actual once-scoped choice absent or unsupported")
	}
	actual, err := json.Marshal(map[string]any{"case": tc.name, "policy_verdict": policyVerdict, "policy_source": policySource, "mode": "default", "cards": r.count("confirm"), "choice": choice, "fake_effect_marker": r.effect(), "actual_request": requests[0], "actual_decision": decided[0]})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("MUSE_NAMED_ACTUAL_RPC_JSON %s", actual)
	if r.count("confirm") != tc.cards || choice != tc.choice || r.effect() != tc.allow {
		t.Errorf("MUSE_NAMED_POLICY_NOT_ENFORCED: case=%s cards=%d want=%d choice=%s want=%s fake_effect=%v want=%v", tc.name, r.count("confirm"), tc.cards, choice, tc.choice, r.effect(), tc.allow)
	}
	for path, want := range files {
		if got, readErr := os.ReadFile(path); readErr != nil || string(got) != string(want) {
			t.Errorf("MUSE_NAMED_POLICY_CHANGED: %s err=%v", path, readErr)
		}
	}
	if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
		t.Errorf("MUSE_NAMED_GRANT_WRITTEN: %v", err)
	}
}

func TestMuseNamedNetworkPolicySample(t *testing.T) {
	for _, tc := range []museNamedNetworkPolicyCase{museNamedNetworkPolicyCases[0], museNamedNetworkPolicyCases[4]} {
		t.Run(tc.name, func(t *testing.T) { observeMuseNamedNetworkPolicy(t, tc) })
	}
}

func TestMuseNamedNetworkPolicyMatrix(t *testing.T) {
	for _, tc := range museNamedNetworkPolicyCases {
		t.Run(tc.name, func(t *testing.T) { observeMuseNamedNetworkPolicy(t, tc) })
	}
}
