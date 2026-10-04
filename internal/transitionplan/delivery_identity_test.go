package transitionplan

import (
	"testing"
	"time"
)

// Every case resolves its exact indexed source and reviews a fresh destination.
// Equal opaque native IDs are intentional: identity includes provider/Profile,
// not a globally unique session string. These fixtures call no live provider.
func identityBridgeDeliveryFixture(t *testing.T, source, destination Identity) (Plan, BridgePreview, BridgeReview, CurrentBridgeEvidence, ReviewedBridge, BridgeDeliveryAcceptance) {
	t.Helper()
	request := Request{SchemaVersion: SchemaVersion, TransitionID: "transition:identity",
		Reason: ReasonAgentChange, Intent: IntentContinue, RequestedPolicy: PolicyMatrixBridge,
		Source: &source, Destination: destination, Privacy: Privacy{Mode: PrivacyStandard}}
	snapshot := Snapshot{Now: fixedNow, MatrixRevision: "sha256:identity-matrix", MatrixState: "fresh",
		Capabilities: []Capability{
			{Provider: "claude", AcceptsBridge: true},
			{Provider: "codex", AcceptsBridge: true},
			{Provider: "gemini", AcceptsBridge: true},
		},
		Profiles: []ProviderProfile{
			{Provider: source.Provider, Account: normalizedBridgeAccount(source.Account)},
			{Provider: destination.Provider, Account: normalizedBridgeAccount(destination.Account)},
		},
		Projects: []ProjectRoute{{ProjectID: source.ProjectID, Workspace: source.Workspace}},
		Sessions: []SessionRecord{{MatrixNodeID: "matrix:fixture-source", NativeSessionID: source.Session.NativeSessionID,
			ProjectID: source.ProjectID, Provider: source.Provider, Account: source.Account,
			Workspace: source.Workspace, Revision: "sha256:fixture-source"}},
	}
	if destination.ProjectID != source.ProjectID || destination.Workspace != source.Workspace {
		snapshot.Projects = append(snapshot.Projects, ProjectRoute{ProjectID: destination.ProjectID, Workspace: destination.Workspace})
	}
	authorizePrivacy(request, &snapshot)
	// The authoritative preflight proves the resolved default Profile even
	// when the request omits its spelling; it is not caller-asserted evidence.
	snapshot.Privacy.Account = normalizedBridgeAccount(destination.Account)
	plan, err := Resolve(request, snapshot)
	if err != nil || plan.Status != "needs_review" || plan.Policy != PolicyMatrixBridge || plan.Source == nil {
		t.Fatalf("exact identity bridge did not resolve: plan=%+v err=%v", plan, err)
	}
	candidate := Candidate{ID: "candidate:identity", Kind: "session_summary", Source: *plan.Source,
		Revision: "sha256:fixture-source", State: "selected", CurrentSource: true, Rank: 1,
		Confidence: "observed", Bytes: 24, TokenEstimate: 6, ReasonCodes: []string{"current_source"}}
	plan, err = AttachBridgeCandidates(plan, []Candidate{candidate})
	if err != nil {
		t.Fatal(err)
	}
	proof := BridgePrivacyProof{OriginProject: candidate.Source.ProjectID, OriginWorkspace: candidate.Source.Workspace,
		DestinationProvider: plan.Destination.Provider, DestinationAccount: plan.Destination.Account,
		Mode: PrivacyStandard, PreflightRef: "sha256:identity-privacy", Decision: "allow"}
	preview, err := BuildBridgePreview(plan, []BridgeSource{{Candidate: candidate, Title: "Synthetic source",
		VisibleText: "synthetic continuity evidence", Privacy: proof}})
	if err != nil {
		t.Fatal(err)
	}
	review := BridgeReview{SchemaVersion: BridgeSchemaVersion, TransitionID: plan.TransitionID,
		PlanRevision: plan.PlanRevision, PreviewRevision: preview.PreviewRevision, SelectedIDs: []string{candidate.ID}}
	current := CurrentBridgeEvidence{MatrixRevision: plan.Matrix.Revision,
		Candidates: map[string]Candidate{candidate.ID: candidate}, PrivacyProofs: map[string]BridgePrivacyProof{candidate.ID: proof},
		DestinationPrivacy: plan.Privacy}
	reviewed := RenderReviewedBridge(plan, preview, review, current)
	if reviewed.Status != "ready" || reviewed.Payload == "" || reviewed.ManifestDraft == nil {
		t.Fatalf("exact identity bridge did not render: %+v", reviewed)
	}
	acceptance := BridgeDeliveryAcceptance{SchemaVersion: BridgeSchemaVersion,
		ProjectID: plan.Destination.ProjectID, Provider: plan.Destination.Provider, Account: plan.Destination.Account,
		OwnerID: "conversation:identity", SessionID: "session:shared", TurnID: "turn:identity", TurnSequence: 1,
		RequestText: "Continue the synthetic task.\n\n" + reviewed.Payload,
		WrittenAt:   time.Date(2026, 10, 3, 22, 0, 0, 0, time.UTC)}
	return plan, preview, review, current, reviewed, acceptance
}

func TestBridgeDeliveryOpaqueSessionIDIsProviderNamespaced(t *testing.T) {
	for _, sourceProvider := range []string{"claude", "codex", "gemini"} {
		for _, destinationProvider := range []string{"claude", "codex", "gemini"} {
			if sourceProvider == destinationProvider {
				continue
			}
			t.Run(sourceProvider+"-to-"+destinationProvider, func(t *testing.T) {
				source := identity("Fixture", sourceProvider, "default", "Fixture", "session:shared")
				destination := identity("Fixture", destinationProvider, "default", "Fixture", "")
				plan, preview, review, current, reviewed, acceptance := identityBridgeDeliveryFixture(t, source, destination)
				sealed, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
				if err != nil || sealed.Agent != destinationProvider || sealed.Account != "default" || sealed.SessionID != "session:shared" {
					t.Fatalf("independent provider namespace was treated as source-session reuse: manifest=%+v err=%v", sealed, err)
				}
			})
		}
	}
}

func TestBridgeDeliveryOpaqueSessionIDIsProfileNamespaced(t *testing.T) {
	for _, provider := range []string{"claude", "codex", "gemini"} {
		for _, profiles := range []struct{ source, destination string }{
			{"profile-a", "profile-b"}, {"", "profile-b"}, {"profile-b", "profile-a"}, {"profile-a", ""},
		} {
			t.Run(provider+"/"+normalizedBridgeAccount(profiles.source)+"-to-"+normalizedBridgeAccount(profiles.destination), func(t *testing.T) {
				source := identity("Fixture", provider, profiles.source, "Fixture", "session:shared")
				destination := identity("Fixture", provider, profiles.destination, "Fixture", "")
				plan, preview, review, current, reviewed, acceptance := identityBridgeDeliveryFixture(t, source, destination)
				sealed, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
				if err != nil || sealed.Agent != provider || sealed.Account != normalizedBridgeAccount(profiles.destination) || sealed.SessionID != "session:shared" {
					t.Fatalf("independent Profile namespace was treated as source-session reuse: manifest=%+v err=%v", sealed, err)
				}
			})
		}
	}
}

func TestBridgeDeliveryRejectsSameNamespaceSessionReuseAcrossRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, sourceAccount, destinationAccount, acceptedAccount string
		otherProject, otherWorkspace                             bool
	}{
		{name: "same-route", sourceAccount: "profile-a", destinationAccount: "profile-a", acceptedAccount: "profile-a"},
		{name: "other-project", sourceAccount: "profile-a", destinationAccount: "profile-a", acceptedAccount: "profile-a", otherProject: true},
		{name: "other-workspace", sourceAccount: "profile-a", destinationAccount: "profile-a", acceptedAccount: "profile-a", otherWorkspace: true},
		{name: "blank-source-default-acceptance", destinationAccount: "default", acceptedAccount: "default"},
		{name: "default-source-blank-acceptance", sourceAccount: "default", destinationAccount: "default"},
		{name: "blank-source-and-acceptance", destinationAccount: "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := identity("Fixture", "codex", tc.sourceAccount, "Fixture", "session:shared")
			destination := identity("Fixture", "codex", tc.destinationAccount, "Fixture", "")
			if tc.otherProject {
				destination.ProjectID, destination.Workspace.ID = "FixtureDestination", "FixtureDestination"
			}
			if tc.otherWorkspace {
				destination.Workspace = Workspace{Kind: "workbench", ID: "FixtureWorkbench", WorkbenchAgent: "codex"}
			}
			plan, preview, review, current, reviewed, acceptance := identityBridgeDeliveryFixture(t, source, destination)
			acceptance.Account = tc.acceptedAccount
			if _, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance); err == nil || err.Error() != "bridge delivery reused the source provider session" {
				t.Fatalf("same provider/Profile session reuse was not refused: %v", err)
			}
		})
	}
}

func TestBridgeDeliveryNamespaceDoesNotPermitDestinationRebinding(t *testing.T) {
	for _, field := range []string{"provider", "account"} {
		t.Run(field, func(t *testing.T) {
			source := identity("Fixture", "claude", "default", "Fixture", "session:shared")
			destination := identity("Fixture", "codex", "default", "Fixture", "")
			plan, preview, review, current, reviewed, acceptance := identityBridgeDeliveryFixture(t, source, destination)
			acceptance.SessionID = "session:fresh"
			if field == "provider" {
				acceptance.Provider = "gemini"
			} else {
				acceptance.Account = "profile-other"
			}
			if _, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance); err == nil || err.Error() != "bridge delivery destination identity changed" {
				t.Fatalf("delivery namespace allowed destination rebinding: %v", err)
			}
		})
	}
}
