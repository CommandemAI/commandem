package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func legacyCandidatePolicyFixture(t *testing.T, owner, project string) (string, map[string][]byte) {
	t.Helper()
	root := parityPrivate(t)
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	files := map[string][]byte{
		policy.GlobalPath():                   []byte(owner + "\n"),
		filepath.Join(root, "commandem.toml"): []byte("name = \"legacy-candidate-fixture\"\n[policy]\n" + project + "\n"),
	}
	for path, raw := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root)).ReadError(); err != nil {
		t.Fatalf("LEGACY_CANDIDATE_FIXTURE_INVALID: unreadable initial policy: %v", err)
	}
	t.Cleanup(func() {
		for path, want := range files {
			got, err := os.ReadFile(path)
			if err != nil || string(got) != string(want) {
				t.Errorf("LEGACY_CANDIDATE_POLICY_CHANGED: %s: %v", path, err)
			}
		}
		if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
			t.Errorf("LEGACY_CANDIDATE_LOOKUP_CREATED_GRANT_FILE: %v", err)
		}
	})
	return root, files
}

// The configured outer match is delivered separately from each resolved inner
// rule. These controls pin policy specificity without inventing another parser.
func TestLegacySharedConfiguredAllowRequiresEveryCandidate(t *testing.T) {
	const inner = "make release target"
	const wrapped = "sh -c '" + inner + "'"
	for _, tc := range []struct {
		name, owner, project, command, inner string
		innerVerdict, innerSource            string
		rawConfiguredAllow, want             bool
	}{
		{
			name: "owner_ask_inner", owner: "allow = [\"sh\"]\nask = [\"make release\"]", command: wrapped, inner: inner,
			innerVerdict: "ask", innerSource: "global", rawConfiguredAllow: true,
		},
		{
			name: "repository_ask_inner", owner: "allow = [\"sh\"]", project: "ask = [\"make release\"]", command: wrapped, inner: inner,
			innerVerdict: "ask", innerSource: "project", rawConfiguredAllow: true,
		},
		{
			name: "owner_deny_inner", owner: "allow = [\"sh\"]\ndeny = [\"make release\"]", command: wrapped, inner: inner,
			innerVerdict: "deny", innerSource: "global", rawConfiguredAllow: true,
		},
		{
			name: "repository_deny_inner", owner: "allow = [\"sh\"]", project: "deny = [\"make release\"]", command: wrapped, inner: inner,
			innerVerdict: "deny", innerSource: "project", rawConfiguredAllow: true,
		},
		{
			name: "unrestricted_wrapper", owner: "allow = [\"sh\"]", command: wrapped, inner: inner,
			innerVerdict: "allow", innerSource: "default", rawConfiguredAllow: true, want: true,
		},
		{
			name: "narrow_owner_allow_over_broad_ask", owner: "allow = [\"sh\", \"make release target\"]\nask = [\"make\"]", command: wrapped, inner: inner,
			innerVerdict: "allow", innerSource: "global", rawConfiguredAllow: true, want: true,
		},
		{
			name: "narrow_owner_allow_over_broad_deny", owner: "allow = [\"sh\", \"make release target\"]\ndeny = [\"make\"]", command: wrapped, inner: inner,
			innerVerdict: "allow", innerSource: "global", rawConfiguredAllow: true, want: true,
		},
		{
			name: "equal_owner_ask_and_allow", owner: "allow = [\"sh\", \"make release target\"]\nask = [\"make release target\"]", command: wrapped, inner: inner,
			innerVerdict: "ask", innerSource: "global", rawConfiguredAllow: true,
		},
		{
			name: "equal_owner_deny_and_allow", owner: "allow = [\"sh\", \"make release target\"]\ndeny = [\"make release target\"]", command: wrapped, inner: inner,
			innerVerdict: "deny", innerSource: "global", rawConfiguredAllow: true,
		},
		{
			name: "repository_ask_beats_narrow_owner_allow", owner: "allow = [\"sh\", \"make release target\"]", project: "ask = [\"make\"]", command: wrapped, inner: inner,
			innerVerdict: "ask", innerSource: "project", rawConfiguredAllow: true,
		},
		{
			name: "repository_deny_beats_narrow_owner_allow", owner: "allow = [\"sh\", \"make release target\"]", project: "deny = [\"make\"]", command: wrapped, inner: inner,
			innerVerdict: "deny", innerSource: "project", rawConfiguredAllow: true,
		},
		{
			name: "repository_allow_is_not_owner_authority", project: "allow = [\"sh\"]", command: wrapped, inner: inner,
			innerVerdict: "allow", innerSource: "default",
		},
		{
			name: "default_allow_is_not_configured_authority", command: wrapped, inner: inner,
			innerVerdict: "allow", innerSource: "default",
		},
		{
			name: "ordinary_direct_owner_allow", owner: "allow = [\"make release\"]", command: inner, inner: inner,
			innerVerdict: "allow", innerSource: "global", rawConfiguredAllow: true, want: true,
		},
		{
			name: "shipped_floor_remains_the_callers_posture", owner: "allow = [\"sh\"]", command: "sh -c 'git push origin main'", inner: "git push origin main",
			innerVerdict: "allow", innerSource: "default", rawConfiguredAllow: true, want: true,
		},
		{
			name: "explicit_floor_key_owner_deny", owner: "allow = [\"sh\"]\ndeny = [\"git push\"]", command: "sh -c 'git push origin main'", inner: "git push origin main",
			innerVerdict: "deny", innerSource: "global", rawConfiguredAllow: true,
		},
		{
			name: "explicit_floor_key_owner_ask", owner: "allow = [\"sh\"]\nask = [\"git push\"]", command: "sh -c 'git push origin main'", inner: "git push origin main",
			innerVerdict: "ask", innerSource: "global", rawConfiguredAllow: true,
		},
		{
			name: "complex_program_retains_one_time_boundary", owner: "allow = [\"make release\"]", command: inner + " && printf synthetic", inner: inner,
			innerVerdict: "allow", innerSource: "global", rawConfiguredAllow: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := legacyCandidatePolicyFixture(t, tc.owner, tc.project)
			eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			verdict, rule := explicitPolicyView(eff).Test(tc.inner)
			if verdict != tc.innerVerdict || rule.Source != tc.innerSource {
				t.Fatalf("LEGACY_CANDIDATE_FIXTURE_INVALID: inner verdict=%q source=%q, want %q from %q", verdict, rule.Source, tc.innerVerdict, tc.innerSource)
			}
			if _, matched := policyAllowMatch(eff, "Bash", tc.command); matched != tc.rawConfiguredAllow {
				t.Fatalf("LEGACY_CANDIDATE_FIXTURE_INVALID: raw configured Allow=%v, want %v", matched, tc.rawConfiguredAllow)
			}
			found := false
			for _, candidate := range codexDenyCandidates(tc.command) {
				found = found || candidate == tc.inner
			}
			if !found {
				t.Fatal("LEGACY_CANDIDATE_FIXTURE_INVALID: intended inner command is not recognized")
			}
			if tc.name == "shipped_floor_remains_the_callers_posture" {
				if verdict, rule := eff.Test(tc.inner); verdict != "deny" || rule.Source != "floor" {
					t.Fatalf("LEGACY_CANDIDATE_FIXTURE_INVALID: intended shipped floor absent: %q %+v", verdict, rule)
				}
			}
			actions := []policy.GrantAction{{Kind: "command", Resource: tc.command}}
			if got := legacySharedCommandAllowed(root, actions); got != tc.want {
				t.Errorf("LEGACY_CONFIGURED_ALLOW_CANDIDATE_RULE_LOST: got=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestLegacySharedConfiguredAllowKeepsInputBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		actions []policy.GrantAction
	}{
		{name: "no_actions"},
		{name: "multiple_actions", actions: []policy.GrantAction{{Kind: "command", Resource: "make release target"}, {Kind: "command", Resource: "make release other"}}},
		{name: "file_action", actions: []policy.GrantAction{{Kind: "file.write", Resource: "fixture.txt"}}},
		{name: "blank_command", actions: []policy.GrantAction{{Kind: "command"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := legacyCandidatePolicyFixture(t, "allow = [\"make release\"]", "")
			if legacySharedCommandAllowed(root, tc.actions) {
				t.Error("LEGACY_CONFIGURED_ALLOW_EXPANDED_INPUT_BOUNDARY")
			}
		})
	}
}

func TestLegacySharedConfiguredAllowUnavailableSource(t *testing.T) {
	for _, source := range []string{"owner", "project"} {
		t.Run(source, func(t *testing.T) {
			root, files := legacyCandidatePolicyFixture(t, "allow = [\"sh\"]", "")
			path := policy.GlobalPath()
			if source == "project" {
				path = filepath.Join(root, "commandem.toml")
			}
			invalid := []byte("[policy\n")
			if err := os.WriteFile(path, invalid, 0600); err != nil {
				t.Fatal(err)
			}
			files[path] = invalid
			policy.UnpinGlobal()
			effective := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			if source == "owner" && effective.ReadError() == nil {
				t.Fatal("expected the owner source to be unavailable")
			}
			if source == "project" && (effective.ReadError() != nil || len(effective.Fallbacks) != 1) {
				t.Fatalf("expected project policy fallback, got read error %v and fallbacks %v", effective.ReadError(), effective.Fallbacks)
			}
			if legacySharedCommandAllowed(root, []policy.GrantAction{{Kind: "command", Resource: "sh -c 'make release target'"}}) {
				t.Error("LEGACY_CONFIGURED_ALLOW_REUSED_UNAVAILABLE_SOURCE")
			}
		})
	}
}

// The existing Muse fixture proposes a fixed literal shell action. It can
// qualify Default's owner/repository rules and ordinary configured allowance,
// but it cannot exercise an outer wrapper without changing that fixture.
func TestLegacySharedMuseDefaultPolicyControls(t *testing.T) {
	for _, tc := range []struct {
		name, owner, project string
		cards                int
		allowed              bool
	}{
		{name: "owner_ask", owner: "ask = [\"touch\"]", cards: 1},
		{name: "repository_ask", project: "ask = [\"touch\"]", cards: 1},
		{name: "owner_deny", owner: "deny = [\"touch\"]"},
		{name: "repository_deny", project: "deny = [\"touch\"]"},
		{name: "no_rule_default_still_asks", cards: 1},
		{name: "ordinary_configured_allow", owner: "allow = [\"touch\"]", allowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restrictedBPrivateEnvironment(t)
			t.Setenv("COMMANDEM_MUSE_FIXTURE_RECORD_APPROVAL_REQUEST", "1")
			policy.UnpinGlobal()
			t.Cleanup(policy.UnpinGlobal)
			files := map[string][]byte{}
			r := runMuseFixture(t, museRunSpec{scenario: "approval-shell", opts: func(o *ChatOpts) {
				o.Mode = "default"
				o.Autonomy = AutonomyStandard
				t.Setenv("COMMANDEM_SUPPORT_DIR", os.Getenv("COMMANDEM_HOME"))
				files[policy.GlobalPath()] = []byte(tc.owner + "\n")
				files[filepath.Join(o.WorkingDir, "commandem.toml")] = []byte("[policy]\n" + tc.project + "\n")
				for path, raw := range files {
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
				if err := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(o.WorkingDir)).ReadError(); err != nil {
					t.Fatalf("LEGACY_MUSE_FIXTURE_INVALID: %v", err)
				}
			}})
			if r.err != nil {
				t.Fatalf("LEGACY_MUSE_FIXTURE_INVALID: owned protocol failed: %v", r.err)
			}
			modes := r.find("prompt-consumed")
			if len(modes) != 1 || modes[0]["mode"] != museModePrompt {
				t.Fatalf("LEGACY_MUSE_FIXTURE_INVALID: Default posture was not delivered: %v", modes)
			}
			invalidObservation := func(reason string) {
				diagnostic, err := json.Marshal(map[string]any{"events": r.events, "owned_records": r.records, "methods": r.methods()})
				if err != nil {
					t.Fatalf("LEGACY_MUSE_FIXTURE_INVALID: actual observation diagnostic could not be encoded: %v", err)
				}
				t.Logf("LEGACY_MUSE_ACTUAL_PROPOSAL_DIAGNOSTIC_JSON %s", diagnostic)
				t.Fatalf("LEGACY_MUSE_FIXTURE_INVALID: %s", reason)
			}
			requests := r.find("approval-request-witness")
			requestIdentity := false
			if len(requests) == 1 {
				params, paramsOK := requests[0]["params"].(map[string]any)
				subject, subjectOK := params["subject"].(map[string]any)
				requirement, requirementOK := params["currentRequirementId"].(map[string]any)
				requestIdentity = paramsOK && subjectOK && requirementOK && requests[0]["method"] == "approval/request" && requests[0]["id"] == "srv-appr-1" &&
					params["approvalId"] == "appr-1" && params["itemId"] == "tool-1" && params["toolCallId"] == "call-1" && params["toolName"] == "synthetic_tool" &&
					params["sessionId"] == r.sid && params["turnId"] == "019a0000-0000-7000-8000-0000000000aa" && params["protectedWrite"] == false && params["judgeEscalated"] == false &&
					requirement["approvalId"] == "appr-1" && requirement["sourceIndex"] == float64(0) &&
					subject["kind"] == "shell" && subject["command"] == "touch effect.txt" && subject["workspaceRoot"] == filepath.Join(r.root, "project")
			}
			if !requestIdentity {
				invalidObservation("the exact owned outgoing approval request was not witnessed")
			}
			requestJSON, err := json.Marshal(requests[0])
			if err != nil {
				invalidObservation("the actual outgoing approval request could not be encoded")
			}
			t.Logf("LEGACY_MUSE_ACTUAL_REQUEST_JSON %s", requestJSON)
			// The owned provider publishes its generic tool lifecycle before
			// approval/request. That first tool event owns tool-1; onApproval
			// therefore does not publish another normalized Bash tool event.
			tools, results := 0, 0
			normalizedCommandVisible := false
			for _, event := range r.events {
				switch event.Event {
				case "tool":
					tools++
					if event.ToolID != "tool-1" || event.Tool != "synthetic_tool" || event.ToolInput != "{}" {
						invalidObservation("the actual owned generic tool lifecycle changed")
					}
				case "tool_result":
					results++
					if event.ToolID != "tool-1" {
						invalidObservation("the actual owned tool result has a different identity")
					}
				case "confirm":
					if event.ToolID != "tool-1" || event.Tool != "Bash" || event.ToolInput != "touch effect.txt" {
						invalidObservation("the normalized approval card does not describe the owned shell proposal")
					}
					normalizedCommandVisible = true
				case "notice":
					if event.Text == "Allowed by shared permission: command: touch effect.txt" {
						normalizedCommandVisible = true
					}
				}
			}
			if tools != 1 || results != 1 {
				invalidObservation("the owned tool-1 lifecycle is absent or duplicated")
			}
			// The generic lifecycle does not contain the shell command. The
			// independent request witness above proves it even without a card.
			t.Logf("LEGACY_MUSE_ACTUAL_OBSERVATION: tool_id=tool-1 normalized_command_visible=%v", normalizedCommandVisible)
			wantChoice := "deny-once"
			if tc.allowed {
				wantChoice = "allow-once"
			}
			actual := r.find("decided")
			identity := false
			if len(actual) == 1 {
				requirement, ok := actual[0]["requirement"].(map[string]any)
				identity = ok && actual[0]["approval"] == "appr-1" && requirement["approvalId"] == "appr-1" && requirement["sourceIndex"] == float64(0) && actual[0]["receipt_first"] == true
			}
			if !identity {
				invalidObservation("the owned approval or receipt identity changed")
			}
			if len(actual) != 1 || actual[0]["choice"] != wantChoice || actual[0]["receipt_first"] != true || r.count("confirm") != tc.cards || r.effect() != tc.allowed {
				t.Errorf("LEGACY_MUSE_DEFAULT_POLICY_CONTROL_LOST: decisions=%v cards=%d want=%d effect=%v want=%v", actual, r.count("confirm"), tc.cards, r.effect(), tc.allowed)
			}
			for path, want := range files {
				got, err := os.ReadFile(path)
				if err != nil || string(got) != string(want) {
					t.Errorf("LEGACY_MUSE_POLICY_CHANGED: %s: %v", path, err)
				}
			}
			if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
				t.Errorf("LEGACY_MUSE_CONTROL_CREATED_GRANT_FILE: %v", err)
			}
		})
	}
}
