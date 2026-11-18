package transitionplan

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 9, 27, 20, 0, 0, 0, time.UTC)

func identity(project, provider, account, workspace, native string) Identity {
	kind := "fresh"
	if native != "" {
		kind = "native"
	}
	return Identity{ProjectID: project, Provider: provider, Account: account,
		Workspace: Workspace{Kind: "main", ID: workspace},
		Session:   SessionIdentity{Kind: kind, NativeSessionID: native}}
}

func baseRequest() Request {
	source := identity("Commandem", "claude", "personal", "Commandem", "claude-1")
	return Request{SchemaVersion: 1, TransitionID: "transition:test", Reason: ReasonAgentChange, Intent: IntentBrowse,
		RequestedPolicy: PolicyAuto, Source: &source,
		Destination: identity("Commandem", "codex", "work", "Commandem", ""),
		Privacy:     Privacy{Mode: PrivacyStandard}}
}

func baseSnapshot() Snapshot {
	return Snapshot{Now: fixedNow, MatrixRevision: "idx-1", MatrixState: "fresh",
		Capabilities: []Capability{
			{Provider: "claude", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true, EphemeralRetention: true},
			{Provider: "codex", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true},
			{Provider: "gemini", SelectModel: true, NativeResume: true, ResumeModelChange: true, AcceptsBridge: true},
		},
		Profiles: []ProviderProfile{
			{Provider: "claude", Account: "personal"},
			{Provider: "codex", Account: "work"},
			{Provider: "codex", Account: "other"},
			{Provider: "gemini", Account: "default"},
		},
		Projects: []ProjectRoute{
			{ProjectID: "Commandem", Workspace: Workspace{Kind: "main", ID: "Commandem"}},
			{ProjectID: "Exampleapp", Workspace: Workspace{Kind: "main", ID: "Exampleapp"}},
			{ProjectID: "Exampleapp", Workspace: Workspace{Kind: "workbench", ID: "Exampleapp-codex", WorkbenchAgent: "codex"}},
		},
		Sessions: []SessionRecord{
			{MatrixNodeID: "matrix-c1", NativeSessionID: "claude-1", ProjectID: "Commandem", Provider: "claude", Account: "personal", Workspace: Workspace{Kind: "main", ID: "Commandem"}, Revision: "claude-rev"},
			{MatrixNodeID: "matrix-x1", NativeSessionID: "codex-9", ProjectID: "Commandem", Provider: "codex", Account: "work", Workspace: Workspace{Kind: "main", ID: "Commandem"}, Revision: "codex-rev"},
			{MatrixNodeID: "matrix-exampleapp", NativeSessionID: "exampleapp-2", ProjectID: "Exampleapp", Provider: "codex", Account: "work", Workspace: Workspace{Kind: "main", ID: "Exampleapp"}, Revision: "exampleapp-rev"},
		},
		Privacy: PrivacyProof{Mode: PrivacyStandard, PreflightRef: "sha256:test", Decision: "allow", Provider: "codex", Account: "work"},
	}
}

func authorizePrivacy(req Request, snap *Snapshot) {
	snap.Privacy = PrivacyProof{Mode: req.Privacy.Mode, PreflightRef: "sha256:test", Decision: "allow",
		Provider: req.Destination.Provider, Account: req.Destination.Account}
}

func TestResolvePolicyMatrix(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Request)
		status string
		policy string
		native string
	}{
		{name: "ordinary provider switch starts clean", status: "ready", policy: PolicyStartClean},
		{name: "provider switch continue offers bridge", mutate: func(r *Request) { r.Intent = IntentContinue }, status: "needs_review", policy: PolicyMatrixBridge},
		{name: "project browse restores destination only", mutate: func(r *Request) {
			r.Reason = ReasonProjectChange
			r.Destination = identity("Exampleapp", "codex", "work", "Exampleapp", "exampleapp-2")
		}, status: "ready", policy: PolicyNativeResume, native: "exampleapp-2"},
		{name: "project continue is fresh bridge", mutate: func(r *Request) {
			r.Reason = ReasonProjectChange
			r.Intent = IntentContinue
			r.Destination = identity("Exampleapp", "codex", "work", "Exampleapp", "")
		}, status: "needs_review", policy: PolicyMatrixBridge},
		{name: "same owner model change resumes", mutate: func(r *Request) {
			r.Reason = ReasonModelChange
			r.Destination = *r.Source
			r.Destination.RequestedModel = "opus"
		}, status: "ready", policy: PolicyNativeResume, native: "claude-1"},
		{name: "fresh chat starts clean", mutate: func(r *Request) { r.Reason = ReasonFreshChat }, status: "ready", policy: PolicyStartClean},
		{name: "incognito claude starts clean", mutate: func(r *Request) {
			r.Privacy.Mode = PrivacyIncognito
			r.Destination = identity("Commandem", "claude", "personal", "Commandem", "claude-1")
		}, status: "ready", policy: PolicyStartClean},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := baseRequest()
			if tc.mutate != nil {
				tc.mutate(&req)
			}
			snap := baseSnapshot()
			authorizePrivacy(req, &snap)
			plan, err := Resolve(req, snap)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status != tc.status || plan.Policy != tc.policy || plan.NativeResume.TargetNativeSessionID != tc.native {
				t.Fatalf("plan = %+v", plan)
			}
			if tc.policy != PolicyNativeResume && plan.Destination.Session.NativeSessionID != "" {
				t.Fatalf("fresh plan leaked resume id: %+v", plan.Destination.Session)
			}
		})
	}
}

func TestExactResumeIdentityAndCapability(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Request, *Snapshot)
		code   string
	}{
		{name: "account change never native", mutate: func(r *Request, _ *Snapshot) {
			r.Reason = ReasonAccountChange
			r.RequestedPolicy = PolicyNativeResume
			r.Destination.Session.NativeSessionID = "codex-9"
		}, code: "cross_account_resume_forbidden"},
		{name: "wrong Profile", mutate: func(r *Request, _ *Snapshot) {
			r.Reason = ReasonProjectChange
			r.RequestedPolicy = PolicyNativeResume
			r.Destination = identity("Exampleapp", "codex", "other", "Exampleapp", "exampleapp-2")
		}, code: "session_identity_mismatch"},
		{name: "workbench mismatch", mutate: func(r *Request, _ *Snapshot) {
			r.Reason = ReasonProjectChange
			r.RequestedPolicy = PolicyNativeResume
			r.Destination = identity("Exampleapp", "codex", "work", "Exampleapp", "exampleapp-2")
			r.Destination.Workspace = Workspace{Kind: "workbench", ID: "Exampleapp-codex"}
		}, code: "session_identity_mismatch"},
		{name: "matrix id is not native id", mutate: func(r *Request, _ *Snapshot) {
			r.Reason = ReasonProjectChange
			r.RequestedPolicy = PolicyNativeResume
			r.Destination = identity("Exampleapp", "codex", "work", "Exampleapp", "matrix-exampleapp")
		}, code: "session_identity_mismatch"},
		{name: "model resume unsupported", mutate: func(r *Request, s *Snapshot) {
			r.Reason = ReasonModelChange
			r.RequestedPolicy = PolicyNativeResume
			r.Destination = *r.Source
			s.Capabilities[0].ResumeModelChange = false
		}, code: "model_resume_unsupported"},
		{name: "gemini effort resume unsupported", mutate: func(r *Request, _ *Snapshot) {
			source := identity("Commandem", "gemini", "default", "Commandem", "g-1")
			r.Source = &source
			r.Destination = source
			r.Reason = ReasonEffortChange
			r.RequestedPolicy = PolicyNativeResume
		}, code: "effort_unsupported"},
		{name: "codex cannot claim incognito", mutate: func(r *Request, _ *Snapshot) {
			r.Privacy.Mode = PrivacyIncognito
		}, code: "privacy_provider_unsupported"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, snap := baseRequest(), baseSnapshot()
			tc.mutate(&req, &snap)
			authorizePrivacy(req, &snap)
			plan, err := Resolve(req, snap)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status != "blocked" || len(plan.Errors) != 1 || plan.Errors[0].Code != tc.code {
				t.Fatalf("plan = %+v, want blocked %s", plan, tc.code)
			}
		})
	}
}

func TestExplicitInvalidPolicyBlocksWithoutFallback(t *testing.T) {
	req := baseRequest()
	req.RequestedPolicy = PolicyMatrixBridge
	plan, err := Resolve(req, baseSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || plan.Policy != PolicyMatrixBridge || plan.Errors[0].Code != "cross_project_context_requires_continue" {
		t.Fatalf("explicit invalid policy silently changed: %+v", plan)
	}
}

func TestDestinationRegistryAndProfileMustExist(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Request)
		code   string
	}{
		{"unknown project", func(r *Request) { r.Destination.ProjectID = "Missing"; r.Destination.Workspace.ID = "Missing" }, "project_not_registered"},
		{"unknown profile", func(r *Request) { r.Destination.Account = "missing" }, "profile_not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := baseRequest()
			tc.mutate(&req)
			plan, err := Resolve(req, baseSnapshot())
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status != "blocked" || plan.Errors[0].Code != tc.code {
				t.Fatalf("plan = %+v", plan)
			}
		})
	}
}

func TestStrictPrivacyRequiresPreflightAndFreshEphemeralProvider(t *testing.T) {
	req := baseRequest()
	req.Privacy.Mode = PrivacyStrict
	req.Destination = identity("Commandem", "claude", "personal", "Commandem", "claude-1")
	snap := baseSnapshot()
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || plan.Errors[0].Code != "privacy_ack_required" {
		t.Fatalf("strict without preflight = %+v", plan)
	}
	// Caller-supplied allow is not authoritative; only the exact snapshot proof
	// may unblock the transition.
	req.Privacy.Decision = "allow"
	plan, err = Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || plan.Errors[0].Code != "privacy_ack_required" {
		t.Fatalf("caller privacy decision bypassed preflight = %+v", plan)
	}
	authorizePrivacy(req, &snap)
	plan, err = Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "ready" || plan.Policy != PolicyStartClean || plan.Destination.Session.Kind != "fresh" || plan.Bridge.Delivery.Retention != "ephemeral" {
		t.Fatalf("strict allowed plan = %+v", plan)
	}
}

func TestAuthoritativePrivacyAcknowledgementAdvancesPlan(t *testing.T) {
	req, snap := baseRequest(), baseSnapshot()
	snap.Privacy.Decision = "require_ack"
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || plan.Errors[0].Code != "privacy_ack_required" {
		t.Fatalf("unacknowledged privacy = %+v", plan)
	}
	snap.Privacy.Acknowledged = true
	plan, err = Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "ready" || !plan.Privacy.Acknowledged || plan.Privacy.Decision != "require_ack" {
		t.Fatalf("acknowledged privacy = %+v", plan)
	}
}

func TestWorkbenchRouteCanonicalizesAgentAndRejectsMismatch(t *testing.T) {
	req, snap := baseRequest(), baseSnapshot()
	req.Reason = ReasonFreshChat
	req.Destination = identity("Exampleapp", "codex", "work", "Exampleapp-codex", "")
	req.Destination.Workspace.Kind = "workbench"
	authorizePrivacy(req, &snap)
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "ready" || plan.Destination.Workspace.WorkbenchAgent != "codex" {
		t.Fatalf("canonical workbench route = %+v", plan)
	}
	req.Destination.Workspace.WorkbenchAgent = "wrong-agent"
	plan, err = Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || plan.Errors[0].Code != "workbench_identity_mismatch" {
		t.Fatalf("wrong workbench agent = %+v", plan)
	}
}

func TestContinueWithExistingDestinationIsAmbiguous(t *testing.T) {
	req := baseRequest()
	req.Reason = ReasonProjectChange
	req.Intent = IntentContinue
	req.Destination = identity("Exampleapp", "codex", "work", "Exampleapp", "exampleapp-2")
	plan, err := Resolve(req, baseSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || plan.Errors[0].Code != "continue_existing_session_ambiguous" {
		t.Fatalf("ambiguous continue = %+v", plan)
	}
}

func TestHandoffReviewContract(t *testing.T) {
	for _, reviewed := range []bool{false, true} {
		req := baseRequest()
		req.Reason = ReasonExplicitHandoff
		req.Handoff = &Handoff{ID: "h1", Revision: "sha256:abc", Reviewed: reviewed}
		plan, err := Resolve(req, baseSnapshot())
		if err != nil {
			t.Fatal(err)
		}
		want := "needs_review"
		if reviewed {
			want = "ready"
		}
		if plan.Status != want || plan.Policy != PolicyEditableHandoff || plan.Destination.Session.Kind != "fresh" {
			t.Fatalf("reviewed=%v plan=%+v", reviewed, plan)
		}
	}
}

func TestMalformedRequestsReturnStructuredErrors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Request)
		code   string
	}{
		{"future schema", func(r *Request) { r.SchemaVersion = 2 }, "unsupported_schema"},
		{"missing destination", func(r *Request) { r.Destination.ProjectID = "" }, "invalid_identity"},
		{"bad reason", func(r *Request) { r.Reason = "magic" }, "invalid_enum"},
		{"bad fresh preference", func(r *Request) { r.Preference.FreshPolicy = "surprise" }, "invalid_enum"},
		{"path-shaped native id", func(r *Request) { r.Source.Session.NativeSessionID = "/Users/example/private" }, "invalid_identity"},
		{"oversized budget", func(r *Request) { r.Budget.MaxBytes = DefaultMaxBytes + 1 }, "budget_invalid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := baseRequest()
			tc.mutate(&req)
			_, err := Resolve(req, baseSnapshot())
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Code != tc.code {
				t.Fatalf("error = %#v, want %s", err, tc.code)
			}
		})
	}
}

func TestValidationErrorsNeverEchoCallerValues(t *testing.T) {
	for _, mutate := range []func(*Request){
		func(r *Request) { r.Reason = "synthetic-sensitive-marker" },
		func(r *Request) { r.Intent = "synthetic-sensitive-marker" },
		func(r *Request) { r.RequestedPolicy = "synthetic-sensitive-marker" },
		func(r *Request) { r.Privacy.Mode = "synthetic-sensitive-marker" },
	} {
		req := baseRequest()
		mutate(&req)
		_, err := Resolve(req, baseSnapshot())
		if err == nil || stringContains(err.Error(), "synthetic-sensitive-marker") {
			t.Fatalf("error echoed caller data: %v", err)
		}
	}
}

func TestFreshPolicyIsObservableAndSafe(t *testing.T) {
	for _, tc := range []struct {
		name       string
		preference string
		breakProof bool
		status     string
		policy     string
		basis      string
		warning    string
	}{
		{name: "offer starts clean and advertises review", preference: "offer", status: "ready", policy: PolicyStartClean, basis: "safe_fallback", warning: "matrix_bridge_available"},
		{name: "saved bridge needs review", preference: PolicyMatrixBridge, status: "needs_review", policy: PolicyMatrixBridge, basis: "saved_preference"},
		{name: "saved bridge safely falls back when source proof is stale", preference: PolicyMatrixBridge, breakProof: true, status: "ready", policy: PolicyStartClean, basis: "safe_fallback", warning: "session_identity_mismatch"},
		{name: "saved clean starts clean", preference: PolicyStartClean, status: "ready", policy: PolicyStartClean, basis: "safe_fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, snap := baseRequest(), baseSnapshot()
			req.Preference.FreshPolicy = tc.preference
			if tc.breakProof {
				req.Source.Session.NativeSessionID = "missing"
			}
			plan, err := Resolve(req, snap)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status != tc.status || plan.Policy != tc.policy || plan.Decision.Basis != tc.basis {
				t.Fatalf("plan = %+v", plan)
			}
			if tc.warning != "" && !containsString(plan.Warnings, tc.warning) {
				t.Fatalf("warnings = %v, want %s", plan.Warnings, tc.warning)
			}
		})
	}
}

func TestRequestedSelectionsNeverClaimProviderResolution(t *testing.T) {
	req, snap := baseRequest(), baseSnapshot()
	req.Destination.RequestedModel = "gpt-6-sol"
	req.Destination.RequestedEffort = "high"
	req.Destination.ResolvedModel = "caller-injected"
	req.Destination.ResolvedEffort = "caller-injected"
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Destination.ModelResolution != "explicit" || plan.Destination.EffortResolution != "explicit" ||
		plan.Destination.ResolvedModel != "" || plan.Destination.ResolvedEffort != "" {
		t.Fatalf("selection truth was mislabeled: %+v", plan.Destination)
	}
}

func TestAPIProviderIdentityPreservesConfiguredProfileCase(t *testing.T) {
	req := baseRequest()
	req.Destination.Provider = "API:TeamCase"
	req.Destination.Account = "default"
	snap := baseSnapshot()
	snap.Capabilities = append(snap.Capabilities, Capability{Provider: "api:TeamCase", SelectModel: true, AcceptsBridge: true})
	snap.Profiles = append(snap.Profiles, ProviderProfile{Provider: "api:TeamCase", Account: "default"})
	authorizePrivacy(req, &snap)
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "ready" || plan.Destination.Provider != "api:TeamCase" {
		t.Fatalf("API provider identity lost: %+v", plan)
	}
}

func TestNamedCLIProfileUsesItsCanonicalStoredCase(t *testing.T) {
	req, snap := baseRequest(), baseSnapshot()
	req.Destination.Account = "WORK"
	snap.Privacy.Account = "work"
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "ready" || plan.Destination.Account != "work" {
		t.Fatalf("Profile identity was not canonicalized: %+v", plan)
	}
}

func TestFreshGeminiEffortSelectionIsBlocked(t *testing.T) {
	req := baseRequest()
	req.Destination = identity("Commandem", "gemini", "default", "Commandem", "")
	req.Destination.RequestedEffort = "high"
	snap := baseSnapshot()
	authorizePrivacy(req, &snap)
	plan, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "blocked" || len(plan.Errors) != 1 || plan.Errors[0].Code != "effort_unsupported" {
		t.Fatalf("fresh Gemini effort = %+v", plan)
	}
}

func TestPlanIsDeterministicAndContentFree(t *testing.T) {
	req, snap := baseRequest(), baseSnapshot()
	first, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) || first.PlanRevision == "" || first.TransitionID == "" {
		t.Fatalf("same input differed:\n%s\n%s", a, b)
	}
	snap.MatrixRevision = "idx-2"
	changed, _ := Resolve(req, snap)
	if changed.PlanRevision == first.PlanRevision {
		t.Fatal("Matrix revision did not change plan revision")
	}
	for _, forbidden := range []string{"/Users/", "prompt", "tool trace", "secret"} {
		if contains := string(a); len(contains) > 0 && stringContains(contains, forbidden) {
			t.Errorf("serialized plan contains forbidden %q: %s", forbidden, a)
		}
	}
}

func TestSortCandidatesDeterministically(t *testing.T) {
	s1, s2 := 0.7, 0.9
	candidates := []Candidate{
		{ID: "z", State: "excluded", Confidence: "observed"},
		{ID: "a", State: "eligible", Confidence: "inferred", Score: &s2},
		{ID: "b", State: "eligible", Confidence: "observed", Score: &s1},
		{ID: "source", State: "eligible", CurrentSource: true, Confidence: "inferred"},
	}
	SortCandidates(candidates)
	if got := fmt.Sprintf("%s/%d %s/%d %s/%d %s/%d", candidates[0].ID, candidates[0].Rank, candidates[1].ID, candidates[1].Rank, candidates[2].ID, candidates[2].Rank, candidates[3].ID, candidates[3].Rank); got != "source/1 b/2 a/3 z/0" {
		t.Fatalf("order = %s", got)
	}
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
