package transitionplan

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
)

// Resolve a supported private destination and explicitly review its bridge;
// do not manufacture a privacy plan by mutating a standard reviewed artifact.
func privacyBridgeDeliveryFixture(t *testing.T, mode string) (Plan, BridgePreview, BridgeReview, CurrentBridgeEvidence, ReviewedBridge, BridgeDeliveryAcceptance) {
	t.Helper()
	request, snapshot := baseRequest(), baseSnapshot()
	source := identity("Commandem", "codex", "work", "Commandem", "codex-9")
	request.Source = &source
	request.Destination = identity("Commandem", "claude", "personal", "Commandem", "")
	request.Intent, request.RequestedPolicy = IntentContinue, PolicyMatrixBridge
	request.Privacy.Mode = mode
	authorizePrivacy(request, &snapshot)
	plan, err := Resolve(request, snapshot)
	if err != nil || plan.Status != "needs_review" || plan.Policy != PolicyMatrixBridge || plan.Privacy.Mode != mode {
		t.Fatalf("valid privacy transition did not resolve: plan=%+v err=%v", plan, err)
	}
	candidate := Candidate{ID: "candidate:privacy", Kind: "session_summary", Source: *plan.Source,
		Revision: "sha256:privacy-source", State: "selected", CurrentSource: true, Rank: 1,
		Confidence: "observed", Bytes: 20, TokenEstimate: 5, ReasonCodes: []string{"current_source"}}
	plan, err = AttachBridgeCandidates(plan, []Candidate{candidate})
	if err != nil {
		t.Fatal(err)
	}
	proof := BridgePrivacyProof{OriginProject: candidate.Source.ProjectID, OriginWorkspace: candidate.Source.Workspace,
		DestinationProvider: plan.Destination.Provider, DestinationAccount: plan.Destination.Account,
		Mode: mode, PreflightRef: "sha256:origin-privacy", Decision: "allow"}
	preview, err := BuildBridgePreview(plan, []BridgeSource{{Candidate: candidate, Title: "Fixture source",
		VisibleText: "private fixture context", Privacy: proof}})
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
		t.Fatalf("valid privacy bridge did not render: %+v", reviewed)
	}
	acceptance := BridgeDeliveryAcceptance{SchemaVersion: BridgeSchemaVersion,
		ProjectID: plan.Destination.ProjectID, Provider: plan.Destination.Provider, Account: plan.Destination.Account,
		OwnerID: "conversation:privacy", SessionID: "provider-session:private", TurnID: "turn:private", TurnSequence: 1,
		RequestText: "Continue the fixture task.\n\n" + reviewed.Payload, WrittenAt: time.Date(2026, 10, 3, 22, 0, 0, 0, time.UTC)}
	return plan, preview, review, current, reviewed, acceptance
}

func TestPrivateBridgeDeliveryCannotCreateDurableArtifacts(t *testing.T) {
	for _, mode := range []string{PrivacyIncognito, PrivacyStrict} {
		for _, existing := range []bool{false, true} {
			name := mode + "/missing-support"
			if existing {
				name = mode + "/existing-support"
			}
			t.Run(name, func(t *testing.T) {
				parent := t.TempDir()
				home := filepath.Join(parent, "support")
				if existing {
					if err := os.Mkdir(home, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("COMMANDEM_HOME", home)
				assertNoArtifacts := func() {
					t.Helper()
					if existing {
						entries, err := os.ReadDir(home)
						if err != nil || len(entries) != 0 {
							t.Fatalf("created durable artifacts or locks: count=%d err=%v", len(entries), err)
						}
					} else if _, err := os.Lstat(home); !os.IsNotExist(err) {
						t.Fatalf("created the support root: err=%v", err)
					}
				}
				plan, preview, review, current, reviewed, acceptance := privacyBridgeDeliveryFixture(t, mode)
				if plan.Bridge.Delivery.Retention != "ephemeral" {
					t.Fatal("resolver did not mark private delivery ephemeral")
				}
				// Sealing is pure and may still return in-memory evidence of actual
				// delivery; refusing persistence must not erase that capability.
				sealed, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
				if err != nil || sealed.SessionID != acceptance.SessionID || sealed.Transition == nil {
					t.Fatalf("pure private delivery seal failed: manifest=%+v err=%v", sealed, err)
				}
				assertNoArtifacts()
				manifest, id, duplicate, err := WriteBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
				if err == nil || id != "" || duplicate || manifest.RunID != "" {
					persisted, _, readErr := contextmanifest.Read(acceptance.OwnerID, acceptance.TurnSequence)
					t.Fatalf("private bridge was durably persisted: id=%q duplicate=%v err=%v readable=%v readErr=%v",
						id, duplicate, err, persisted.SessionID == acceptance.SessionID, readErr)
				}
				assertNoArtifacts()
			})
		}
	}
}

func TestBridgePersistenceRequiresBothStandardPrivacyAndDurableRetention(t *testing.T) {
	for _, tc := range []struct{ mode, retention string }{
		{PrivacyIncognito, "durable"}, {PrivacyStrict, "durable"}, {PrivacyStandard, "ephemeral"},
		{"", "durable"}, {PrivacyStandard, ""}, {PrivacyStandard, "unknown"},
	} {
		t.Run(tc.mode+"/"+tc.retention, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "support")
			t.Setenv("COMMANDEM_HOME", home)
			plan, preview, review, current, reviewed, acceptance := privacyBridgeDeliveryFixture(t, PrivacyStandard)
			// Contradictory/unknown declarations are refused before other stale
			// evidence validation can create a persistence directory or lock.
			plan.Privacy.Mode, plan.Bridge.Delivery.Retention = tc.mode, tc.retention
			_, _, _, err := WriteBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
			if err == nil || err.Error() != "bridge delivery persistence requires standard privacy and durable retention" {
				t.Fatalf("non-durable privacy declaration was not refused: %v", err)
			}
			if _, err := os.Lstat(home); !os.IsNotExist(err) {
				t.Fatalf("refusal created the support root: %v", err)
			}
		})
	}
}

func TestStandardBridgeDeliveryStillPersistsReviewedEvidence(t *testing.T) {
	home := filepath.Join(t.TempDir(), "support")
	t.Setenv("COMMANDEM_HOME", home)
	plan, preview, review, current, reviewed, acceptance := privacyBridgeDeliveryFixture(t, PrivacyStandard)
	if plan.Bridge.Delivery.Retention != "durable" {
		t.Fatal("standard fixture is not durable")
	}
	manifest, id, duplicate, err := WriteBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
	if err != nil || id == "" || duplicate || manifest.RunID != acceptance.OwnerID {
		t.Fatalf("standard delivery did not persist: id=%q duplicate=%v err=%v", id, duplicate, err)
	}
	loaded, path, err := contextmanifest.Read(acceptance.OwnerID, acceptance.TurnSequence)
	if err != nil || loaded.SessionID != acceptance.SessionID || loaded.TurnID != acceptance.TurnID {
		t.Fatalf("standard evidence not readable: manifest=%+v err=%v", loaded, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("standard manifest permissions: info=%v err=%v", info, err)
	}
}
