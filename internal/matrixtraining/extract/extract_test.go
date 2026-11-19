package extract

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/handoff"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func frozen(t *testing.T) Input {
	t.Helper()
	b, err := os.ReadFile("testdata/frozen.json")
	if err != nil {
		t.Fatal(err)
	}
	var input Input
	if err := json.Unmarshal(b, &input); err != nil {
		t.Fatal(err)
	}
	if len(input.Inventory) != 3 || input.Inventory[0].NativeID != "source-native" || input.Inventory[1].StartedAt.IsZero() {
		t.Fatal("frozen native identity/time instrument did not decode")
	}
	for _, snapshot := range input.Manifests[0].Candidates {
		digest, err := core.FeatureDigest(snapshot.Features)
		if err != nil || digest != snapshot.Features.Hash {
			t.Fatal("frozen feature digest instrument is invalid")
		}
	}
	return input
}

func transitionFixture(t *testing.T) Input {
	t.Helper()
	in := frozen(t)
	m := in.Manifests[0]
	source := transitionplan.Identity{ProjectID: "Origin", Provider: "claude", Account: "default", Workspace: transitionplan.Workspace{Kind: "main", ID: "Origin"}, Session: transitionplan.SessionIdentity{Kind: "native", NativeSessionID: "source-native", MatrixNodeID: "matrix:source"}}
	destination := transitionplan.Identity{ProjectID: "Destination", Provider: "codex", Account: "work", Workspace: transitionplan.Workspace{Kind: "main", ID: "Destination"}, Session: transitionplan.SessionIdentity{Kind: "fresh"}}
	plan, err := transitionplan.Resolve(transitionplan.Request{SchemaVersion: 1, TransitionID: "transition:example", Reason: transitionplan.ReasonProjectChange, Intent: transitionplan.IntentContinue, Source: &source, Destination: destination, Privacy: transitionplan.Privacy{Mode: "standard"}}, transitionplan.Snapshot{
		Now: time.Date(2026, 10, 15, 11, 58, 0, 0, time.UTC), MatrixRevision: "matrix-r1", MatrixState: "fresh",
		Capabilities: []transitionplan.Capability{{Provider: "codex", AcceptsBridge: true}},
		Profiles:     []transitionplan.ProviderProfile{{Provider: "claude", Account: "default"}, {Provider: "codex", Account: "work"}},
		Projects:     []transitionplan.ProjectRoute{{ProjectID: destination.ProjectID, Workspace: destination.Workspace}},
		Sessions:     []transitionplan.SessionRecord{{MatrixNodeID: "matrix:source", NativeSessionID: "source-native", ProjectID: source.ProjectID, Provider: source.Provider, Account: source.Account, Workspace: source.Workspace, Revision: "source-r1"}},
		Privacy:      transitionplan.PrivacyProof{Mode: "standard", Provider: "codex", Account: "work", PreflightRef: "fixture-privacy-proof", Decision: "allow"},
	})
	if err != nil || plan.Policy != transitionplan.PolicyMatrixBridge || plan.Status != "needs_review" {
		t.Fatalf("actual Resolve fixture did not produce explicit Matrix continuation: %+v %v", plan, err)
	}
	plan, err = transitionplan.AttachBridgeCandidates(plan, []transitionplan.Candidate{{ID: "offered-source", Kind: "session_summary", Source: *plan.Source, Revision: "source-r1", State: "selected", CurrentSource: true, Rank: 1, Confidence: "observed"}})
	if err != nil {
		t.Fatalf("actual candidate revision binding failed: %v", err)
	}
	in.Transitions = []TransitionEvidence{{ID: "explicit-transition-1", Manifest: m.Manifest,
		Plan: &plan, Snapshot: m.Candidates["offered-source"]}}
	in.Transitions[0].Manifest.Transition.TransitionID = plan.TransitionID
	in.Transitions[0].Manifest.Transition.PlanRevision = plan.PlanRevision
	in.Manifests = nil
	return in
}

func handoffFixture(t *testing.T) Input {
	t.Helper()
	in := frozen(t)
	in.Handoffs = []HandoffEvidence{{ID: "handoff-1", Briefing: handoff.Briefing{SchemaVersion: 1, Origin: "Origin", Target: "Destination", GeneratedAt: "2026-10-15T11:58:00Z"}, Snapshot: in.Manifests[0].Candidates["offered-source"]}}
	in.Manifests = nil
	return in
}

func TestW1SealedSelectionsAndReviewRemovals(t *testing.T) {
	in := frozen(t)
	in.Manifests[0].Manifest.Entries[0].Content = "synthetic-private-content-must-not-export"
	got := Extract(in)
	if len(got.Weak) != 2 {
		t.Fatalf("sealed card produced %d rows, want selected related and review-removed unrelated", len(got.Weak))
	}
	positive, negative := got.Weak[0], got.Weak[1]
	if !positive.Related || negative.Related || positive.Signal != "W1" || negative.Signal != "W1" || positive.Confidence <= negative.Confidence {
		t.Fatalf("wrong behavioral labels/confidence: %+v", got.Weak)
	}
	if positive.Left.NativeID != "target-native" || positive.Right.NativeID != "source-native" {
		t.Fatalf("session identity was replaced by artifact identity: %+v", positive)
	}
	if !positive.JudgmentAt.Equal(in.Manifests[0].Manifest.CapturedAt) {
		t.Fatal("judgment was not actual sealed delivery time")
	}
	b, err := json.Marshal(got)
	if err != nil || strings.Contains(string(b), "synthetic-private-content-must-not-export") {
		t.Fatal("extraction exported source content")
	}
}

func TestW1DropsUnsealedAndNonReviewNegativeEvidence(t *testing.T) {
	for _, name := range []string{"canceled", "preview", "privacy", "budget", "considered-only"} {
		t.Run(name, func(t *testing.T) {
			in := frozen(t)
			switch name {
			case "canceled":
				in.Manifests[0].Manifest.Transition = nil
			case "preview":
				in.Manifests[0].Manifest.CapturedAt = time.Time{}
			case "privacy":
				for i := range in.Manifests[0].Manifest.Entries {
					in.Manifests[0].Manifest.Entries[i].Permission = "denied"
				}
			case "budget":
				in.Manifests[0].Manifest.Entries[1].Exclusion = "budget_exceeded"
			case "considered-only":
				in.Manifests[0].Manifest.Entries[1].Exclusion = ""
			}
			got := Extract(in)
			want := 0
			if name == "budget" || name == "considered-only" {
				want = 1
			}
			if len(got.Weak) != want || len(got.Drops) == 0 {
				t.Fatalf("unknown/drop case emitted wrong result: %+v", got)
			}
		})
	}
}

func TestW2RetainedExplicitCrossOwnerPlan(t *testing.T) {
	for _, policy := range []string{transitionplan.PolicyMatrixBridge, transitionplan.PolicyEditableHandoff} {
		t.Run(policy, func(t *testing.T) {
			in := transitionFixture(t)
			in.Transitions[0].Plan.Policy = policy
			// The editable cross-reason arm is explicitly synthetic: current
			// Resolve emits explicit_handoff instead of a qualifying cross reason.
			pinPlanFixture(t, &in.Transitions[0])
			got := Extract(in)
			if len(got.Weak) != 1 || got.Weak[0].Signal != "W2" || !got.Weak[0].Related || got.Weak[0].Confidence <= 0.6 {
				t.Fatalf("explicit retained source target was not admitted: %+v", got)
			}
		})
	}
}

func TestDefaultEmptyAccountIsPreservedForW1AndW2(t *testing.T) {
	for _, signal := range []string{"W1", "W2"} {
		t.Run(signal, func(t *testing.T) {
			in := frozen(t)
			if signal == "W2" {
				in = transitionFixture(t)
			}
			for i := range in.Inventory {
				in.Inventory[i].Account = ""
			}
			for i := range in.Manifests {
				in.Manifests[i].Manifest.Account = ""
				for n := range in.Manifests[i].Manifest.Entries {
					in.Manifests[i].Manifest.Entries[n].Account = ""
				}
				for key, snapshot := range in.Manifests[i].Candidates {
					snapshot.Left.Account = ""
					snapshot.Right.Account = ""
					in.Manifests[i].Candidates[key] = snapshot
				}
			}
			for i := range in.Transitions {
				in.Transitions[i].Manifest.Account = ""
				for n := range in.Transitions[i].Manifest.Entries {
					in.Transitions[i].Manifest.Entries[n].Account = ""
				}
				in.Transitions[i].Plan.Source.Account = ""
				in.Transitions[i].Plan.Destination.Account = ""
				in.Transitions[i].Snapshot.Left.Account = ""
				in.Transitions[i].Snapshot.Right.Account = ""
				pinPlanFixture(t, &in.Transitions[i])
			}
			got := Extract(in)
			want := 2
			if signal == "W2" {
				want = 1
			}
			if len(got.Weak) != want {
				t.Fatalf("canonical default empty-account evidence was dropped: %+v", got)
			}
			for _, row := range got.Weak {
				if row.Left.Account != "" || row.Right.Account != "" {
					t.Fatal("empty account was rewritten into a named profile")
				}
			}
		})
	}
}

func TestW2RejectsContentTamperingWithoutRehash(t *testing.T) {
	for _, name := range []string{"content", "blocked", "errors"} {
		t.Run(name, func(t *testing.T) {
			in := transitionFixture(t)
			switch name {
			case "content":
				in.Transitions[0].Plan.Warnings = append(in.Transitions[0].Plan.Warnings, "tampered-retained-plan")
			case "blocked":
				in.Transitions[0].Plan.Status = "blocked"
			case "errors":
				in.Transitions[0].Plan.Errors = []transitionplan.StructuredError{{Code: "source_revalidation_failed"}}
			}
			got := Extract(in)
			if len(got.Weak) != 0 {
				t.Fatalf("same-revision tampered or blocked plan was accepted: %+v", got)
			}
		})
	}
}

// The fixture mirrors Schema 1 finish's exact representation. Production's
// content-binding check is independently checked against actual Resolve output.
func pinPlanFixture(t *testing.T, evidence *TransitionEvidence) {
	t.Helper()
	p := *evidence.Plan
	p.PlanRevision = ""
	if p.Decision.ReasonCodes == nil {
		p.Decision.ReasonCodes = []string{}
	}
	if p.Validation.SourceRevisions == nil {
		p.Validation.SourceRevisions = []string{}
	}
	if p.Bridge.Candidates == nil {
		p.Bridge.Candidates = []transitionplan.Candidate{}
	}
	digest, err := core.Digest(p)
	if err != nil {
		t.Fatal(err)
	}
	evidence.Plan.PlanRevision = digest
	evidence.Manifest.Transition.PlanRevision = digest
}

func TestW2DropsMissingMismatchedOrAutomaticPlans(t *testing.T) {
	for _, name := range []string{"missing-plan", "revision", "transition-id", "native-resume", "saved-preference", "browse", "reason", "privacy", "no-target", "contradictory-target", "not-delivered", "blocked", "errors", "editable-without-cross-reason"} {
		t.Run(name, func(t *testing.T) {
			in := transitionFixture(t)
			p := in.Transitions[0].Plan
			switch name {
			case "missing-plan":
				in.Transitions[0].Plan = nil
			case "revision":
				p.PlanRevision = "different"
			case "transition-id":
				p.TransitionID = "different"
			case "native-resume":
				p.Policy = transitionplan.PolicyNativeResume
			case "saved-preference":
				p.Decision.Basis = "saved_preference"
			case "browse":
				p.Intent = "browse"
			case "reason":
				p.Decision.ReasonCodes = []string{"saved_matrix_bridge"}
			case "privacy":
				p.Privacy.Mode = "strict"
			case "no-target":
				p.Source.Session = transitionplan.SessionIdentity{}
			case "contradictory-target":
				p.NativeResume.TargetNativeSessionID = "other-native"
			case "not-delivered":
				in.Transitions[0].Manifest.Entries[0].State = "selected"
			case "blocked":
				p.Status = "blocked"
			case "errors":
				p.Errors = []transitionplan.StructuredError{{Code: "source_revalidation_failed"}}
			case "editable-without-cross-reason":
				p.Policy = transitionplan.PolicyEditableHandoff
				p.Decision.ReasonCodes = []string{"explicit_handoff"}
			}
			if name != "missing-plan" && name != "revision" && name != "transition-id" {
				pinPlanFixture(t, &in.Transitions[0])
			}
			got := Extract(in)
			if len(got.Weak) != 0 || len(got.Drops) == 0 {
				t.Fatalf("unsupported plan inferred a label: %+v", got)
			}
		})
	}
}

func TestW3UniqueBoundedTimeJoinUsesActualHandoffTime(t *testing.T) {
	in := handoffFixture(t)
	got := Extract(in)
	if len(got.Weak) != 1 || got.Weak[0].Signal != "W3" || !got.Weak[0].Related || got.Weak[0].Confidence >= 0.5 {
		t.Fatalf("inferential handoff join missing or overstated: %+v", got)
	}
	if got.Weak[0].Left.NativeID != "source-native" || got.Weak[0].Right.NativeID != "target-native" {
		t.Fatalf("wrong joined pair: %+v", got.Weak[0])
	}
	at, _ := time.Parse(time.RFC3339, in.Handoffs[0].Briefing.GeneratedAt)
	if !got.Weak[0].JudgmentAt.Equal(at) {
		t.Fatal("handoff judgment backdated to session time")
	}
}

func TestW3DropsAmbiguousBroadcastAndUnboundedJoins(t *testing.T) {
	for _, name := range []string{"broadcast", "all-target", "missing-origin", "same-project", "zero-window", "rule", "bad-time", "outside-window", "ambiguous-origin", "ambiguous-target"} {
		t.Run(name, func(t *testing.T) {
			in := handoffFixture(t)
			switch name {
			case "broadcast":
				in.Handoffs[0].Broadcast = true
			case "all-target":
				in.Handoffs[0].Briefing.Target = "all"
			case "missing-origin":
				in.Handoffs[0].Briefing.Origin = ""
			case "same-project":
				in.Handoffs[0].Briefing.Target = "Origin"
			case "zero-window":
				in.Join.WindowSeconds = 0
			case "rule":
				in.Join.Name = "implicit-nearest"
			case "bad-time":
				in.Handoffs[0].Briefing.GeneratedAt = "unknown"
			case "outside-window":
				in.Join.WindowSeconds = 1
			case "ambiguous-origin":
				duplicate := in.Inventory[0]
				duplicate.NativeID = "another-source"
				duplicate.MatrixID = "matrix:another-source"
				in.Inventory = append(in.Inventory, duplicate)
			case "ambiguous-target":
				duplicate := in.Inventory[1]
				duplicate.NativeID = "another-target"
				duplicate.MatrixID = "matrix:another-target"
				in.Inventory = append(in.Inventory, duplicate)
			}
			got := Extract(in)
			if len(got.Weak) != 0 || len(got.Drops) == 0 {
				t.Fatalf("unknown/broadcast join inferred label: %+v", got)
			}
		})
	}
}

func TestW3AdmitRespectsSessionCutoffWithoutBackdatingJudgment(t *testing.T) {
	for _, tc := range []struct {
		name         string
		cutoff       time.Time
		unusedFuture bool
		wantReject   bool
	}{
		{name: "target-after-cutoff", cutoff: time.Date(2026, 10, 15, 11, 58, 30, 0, time.UTC), wantReject: true},
		{name: "target-at-cutoff", cutoff: time.Date(2026, 10, 15, 11, 59, 0, 0, time.UTC)},
		{name: "target-before-cutoff", cutoff: time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)},
		{name: "unused-future-inventory", cutoff: time.Date(2026, 10, 15, 11, 59, 0, 0, time.UTC), unusedFuture: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := handoffFixture(t)
			if tc.unusedFuture {
				in.Inventory = append(in.Inventory, core.Session{Provider: "local", NativeID: "future-unused", Project: "Unrelated", StartedAt: tc.cutoff.Add(time.Minute)})
			}
			rows := Extract(in).Weak
			judgmentAt := time.Date(2026, 10, 15, 11, 58, 0, 0, time.UTC)
			if len(rows) != 1 || rows[0].Signal != "W3" || !rows[0].JudgmentAt.Equal(judgmentAt) {
				t.Fatalf("raw extraction must preserve the actual pre-cutoff handoff: %+v", rows)
			}
			spec := core.RunSpec{Revision: "matrix-link-features-v1", EffectiveAt: time.Date(2026, 10, 15, 11, 0, 0, 0, time.UTC), Cutoff: tc.cutoff, Seed: "seed-one", Fold: "fold-one", W3JoinRule: JoinLastOriginFirstTarget, FeatureHash: rows[0].Features.Hash, InputHashes: map[string]string{"synthetic": core.BytesDigest([]byte("frozen synthetic handoff cutoff fixture"))}}
			got, err := core.Admit(spec, in.Inventory, rows, nil)
			if err != nil {
				t.Fatalf("admit frozen handoff: %v", err)
			}
			if tc.wantReject {
				if len(got.Weak) != 0 || len(got.Rejected) != 1 || got.Rejected[0].Reason != "session_after_frozen_cutoff" {
					t.Fatalf("future joined target crossed the frozen cutoff: %+v", got)
				}
				return
			}
			if len(got.Weak) != 1 || len(got.Rejected) != 0 || !got.Weak[0].JudgmentAt.Equal(judgmentAt) {
				t.Fatalf("eligible joined pair must retain the actual handoff time: %+v", got)
			}
		})
	}
}

func TestSnapshotPairMustMatchResolvedBehavioralPair(t *testing.T) {
	for _, signal := range []string{"W1", "W2", "W3"} {
		t.Run(signal, func(t *testing.T) {
			var in Input
			switch signal {
			case "W1":
				in = frozen(t)
				s := in.Manifests[0].Candidates["offered-source"]
				s.Right = in.Manifests[0].Candidates["offered-other"].Right
				in.Manifests[0].Candidates["offered-source"] = s
				delete(in.Manifests[0].Candidates, "offered-other")
			case "W2":
				in = transitionFixture(t)
				in.Transitions[0].Snapshot.Right.NativeID = "wrong-session"
			case "W3":
				in = handoffFixture(t)
				in.Handoffs[0].Snapshot.Right.NativeID = "wrong-session"
			}
			got := Extract(in)
			if len(got.Weak) != 0 || len(got.Drops) == 0 {
				t.Fatalf("wrong feature pair was silently attached: %+v", got)
			}
		})
	}
}

func TestLabelsIgnoreFeatureValuesAndRetrievalRank(t *testing.T) {
	inputs := []Input{frozen(t), transitionFixture(t), handoffFixture(t)}
	for index, in := range inputs {
		before := Extract(in)
		if len(before.Weak) == 0 {
			t.Fatalf("signal %d has no delivered positive; invariance instrument is invalid", index)
		}
		for i := range in.Manifests {
			for n := range in.Manifests[i].Manifest.Entries {
				in.Manifests[i].Manifest.Entries[n].Retrieval = &contextmanifest.Retrieval{Score: 0.999, Rank: 999}
			}
			for key, s := range in.Manifests[i].Candidates {
				s.Features.Values = perturbedFeatures()
				s.Features.Hash = mustFeatureDigest(t, s.Features)
				in.Manifests[i].Candidates[key] = s
			}
		}
		for i := range in.Transitions {
			in.Transitions[i].Snapshot.Features.Values = perturbedFeatures()
			in.Transitions[i].Snapshot.Features.Hash = mustFeatureDigest(t, in.Transitions[i].Snapshot.Features)
			for n := range in.Transitions[i].Plan.Bridge.Candidates {
				in.Transitions[i].Plan.Bridge.Candidates[n].Rank = 999
			}
			pinPlanFixture(t, &in.Transitions[i])
		}
		for i := range in.Handoffs {
			in.Handoffs[i].Snapshot.Features.Values = perturbedFeatures()
			in.Handoffs[i].Snapshot.Features.Hash = mustFeatureDigest(t, in.Handoffs[i].Snapshot.Features)
		}
		after := Extract(in)
		labels := func(rows []core.WeakRow) []bool {
			var result []bool
			for _, r := range rows {
				result = append(result, r.Related)
			}
			return result
		}
		if !reflect.DeepEqual(labels(before.Weak), labels(after.Weak)) {
			t.Fatalf("signal %d copied a feature/rank into labels", index)
		}
	}
}

func perturbedFeatures() map[string]float64 {
	return map[string]float64{"similarity": 0.999, "shared_file": 1, "shared_mission": 1, "same_model": 1, "cross_provider": 0, "time_proximity": 1}
}

func mustFeatureDigest(t *testing.T, features core.FeatureSnapshot) string {
	t.Helper()
	digest, err := core.FeatureDigest(features)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func TestActualExtractedRowsPassRealGuardAndCheatersDoNot(t *testing.T) {
	for _, in := range []Input{frozen(t), transitionFixture(t), handoffFixture(t)} {
		rows := Extract(in).Weak
		if len(rows) == 0 {
			t.Fatal("no extracted healthy row; guard discrimination instrument is invalid")
		}
		row := rows[0]
		t.Run(row.Signal, func(t *testing.T) {
			spec := core.RunSpec{Revision: "matrix-link-features-v1", EffectiveAt: time.Date(2026, 10, 15, 11, 0, 0, 0, time.UTC), Cutoff: time.Date(2026, 10, 15, 13, 0, 0, 0, time.UTC), Seed: "seed-one", Fold: "fold-one", W3JoinRule: JoinLastOriginFirstTarget, FeatureHash: row.Features.Hash, InputHashes: map[string]string{"synthetic": core.BytesDigest([]byte("frozen synthetic extractor fixture"))}}
			healthy, err := core.Admit(spec, in.Inventory, []core.WeakRow{row}, nil)
			if err != nil || len(healthy.Weak) != 1 {
				t.Fatalf("real guard refused healthy behavioral provenance: %+v %v", healthy, err)
			}
			for _, disguise := range []string{"direct-feature-copy", "rank-disguise"} {
				t.Run(disguise, func(t *testing.T) {
					bad := row
					bad.Reads = append([]core.ReadField{}, row.Reads...)
					if disguise == "direct-feature-copy" {
						bad.Related = row.Features.Values["similarity"] > 0.5
						bad.Reads = append(bad.Reads, core.ReadField{Source: "FeatureSnapshot", Field: "values.similarity"})
					} else {
						choiceIndex := 1
						if row.Features.Values["similarity"] < 0.5 {
							choiceIndex = 2
						}
						bad.Related = choiceIndex == 1
						bad.Reads = append(bad.Reads, core.ReadField{Source: "presentation", Field: "choice_index"})
					}
					got, err := core.Admit(spec, in.Inventory, []core.WeakRow{bad}, nil)
					if err != nil || len(got.Weak) != 0 || len(got.Rejected) != 1 || got.Rejected[0].Reason != "L2_unapproved_label_read" {
						t.Fatalf("synthetic cheater crossed real guard: %+v %v", got, err)
					}
				})
			}
		})
	}
}

// A pair can be judged again in a later delivered bridge. A continuation from
// an old event must not erase the user's newer review removal in another event.
func TestExtractedNewerW1RemovalSupersedesOlderW2(t *testing.T) {
	oldInput := transitionFixture(t)
	oldRows := Extract(oldInput).Weak
	if len(oldRows) != 1 || oldRows[0].Signal != "W2" || !oldRows[0].Related {
		t.Fatalf("old explicit-continuation instrument invalid: %+v", oldRows)
	}
	newerInput := frozen(t)
	newerInput.Manifests[0].Manifest.CapturedAt = oldRows[0].JudgmentAt.Add(time.Minute)
	newerInput.Manifests[0].Manifest.Entries[0].State = "considered"
	newerInput.Manifests[0].Manifest.Entries[0].Exclusion = "removed_by_review"
	newerInput.Manifests[0].Manifest.Entries[1].State = "delivered"
	newerInput.Manifests[0].Manifest.Entries[1].Exclusion = ""
	var newerRows []core.WeakRow
	for _, row := range Extract(newerInput).Weak {
		if row.Right.NativeID == "source-native" {
			newerRows = append(newerRows, row)
		}
	}
	if len(newerRows) != 1 || newerRows[0].Signal != "W1" || newerRows[0].Related {
		t.Fatalf("newer review-removal instrument invalid: %+v", newerRows)
	}
	for _, reverse := range []bool{false, true} {
		name := "forward"
		if reverse {
			name = "reversed"
		}
		t.Run(name, func(t *testing.T) {
			rows := []core.WeakRow{oldRows[0], newerRows[0]}
			if reverse {
				rows[0], rows[1] = rows[1], rows[0]
			}
			spec := core.RunSpec{Revision: "matrix-link-features-v1", EffectiveAt: time.Date(2026, 10, 15, 11, 0, 0, 0, time.UTC), Cutoff: time.Date(2026, 10, 15, 13, 0, 0, 0, time.UTC), Seed: "seed-one", Fold: "fold-one", W3JoinRule: JoinLastOriginFirstTarget, FeatureHash: rows[0].Features.Hash, InputHashes: map[string]string{"synthetic": core.BytesDigest([]byte("frozen distinct judgment event fixture"))}}
			got, err := core.Admit(spec, oldInput.Inventory, rows, nil)
			if err != nil || len(got.Weak) != 1 || got.Weak[0].Signal != "W1" || got.Weak[0].Related || got.Weak[0].ID != newerRows[0].ID {
				t.Fatalf("older W2 erased newer extracted review removal: admitted=%+v error=%v", got, err)
			}
		})
	}
}

func pairedManifestFixture(t *testing.T) Input {
	t.Helper()
	in := transitionFixture(t)
	encoded, err := json.Marshal(in.Transitions[0].Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var manifest contextmanifest.Manifest
	if err := json.Unmarshal(encoded, &manifest); err != nil {
		t.Fatal(err)
	}
	in.Manifests = []ManifestEvidence{{ID: "another-wrapper-for-the-same-sealed-bridge", Manifest: manifest, Candidates: frozen(t).Manifests[0].Candidates}}
	return in
}

func sourceJudgmentRows(t *testing.T, in Input) []core.WeakRow {
	t.Helper()
	var rows []core.WeakRow
	for _, row := range Extract(in).Weak {
		if row.Right.NativeID == "source-native" {
			rows = append(rows, row)
		}
	}
	if len(rows) != 2 || rows[0].Signal != "W1" || rows[1].Signal != "W2" {
		t.Fatalf("same sealed event instrument missing source rows: %+v", rows)
	}
	return rows
}

// Read the exported contract, so this control also fails semantically (rather
// than failing to compile) when an older WeakRow omits the required event field.
func exportedJudgmentEventID(t *testing.T, row core.WeakRow) string {
	t.Helper()
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		JudgmentEventID string `json:"judgment_event_id"`
	}
	if err := json.Unmarshal(encoded, &metadata); err != nil {
		t.Fatal(err)
	}
	return metadata.JudgmentEventID
}

func TestW1W2BindCanonicalSealedJudgmentEvent(t *testing.T) {
	in := pairedManifestFixture(t)
	rows := sourceJudgmentRows(t, in)
	_, revision, err := contextmanifest.RequireDeliveredBridge(in.Transitions[0].Manifest, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "contextmanifest:" + revision
	for _, row := range rows {
		if got := exportedJudgmentEventID(t, row); got != want {
			t.Fatalf("same sealed manifest must bind canonical event: signal=%s got=%q want=%q", row.Signal, got, want)
		}
	}
	for _, reverse := range []bool{false, true} {
		name := "forward"
		if reverse {
			name = "reversed"
		}
		t.Run(name, func(t *testing.T) {
			input := append([]core.WeakRow{}, rows...)
			if reverse {
				input[0], input[1] = input[1], input[0]
			}
			spec := core.RunSpec{Revision: "matrix-link-features-v1", EffectiveAt: time.Date(2026, 10, 15, 11, 0, 0, 0, time.UTC), Cutoff: time.Date(2026, 10, 15, 13, 0, 0, 0, time.UTC), Seed: "seed-one", Fold: "fold-one", W3JoinRule: JoinLastOriginFirstTarget, FeatureHash: input[0].Features.Hash, InputHashes: map[string]string{"synthetic": core.BytesDigest([]byte("frozen same judgment event fixture"))}}
			got, err := core.Admit(spec, in.Inventory, input, nil)
			if err != nil || len(got.Weak) != 1 || got.Weak[0].Signal != "W2" || !got.Weak[0].Related {
				t.Fatalf("same-event consistent W2 must supersede W1: %+v %v", got, err)
			}
		})
	}
}

func TestManifestEventIntegrityChangesWithoutChangingLabelPredicate(t *testing.T) {
	for _, name := range []string{"captured-at", "turn-id", "content", "retrieval-rank"} {
		t.Run(name, func(t *testing.T) {
			in := pairedManifestFixture(t)
			before := sourceJudgmentRows(t, in)
			mutate := func(m *contextmanifest.Manifest) {
				switch name {
				case "captured-at":
					m.CapturedAt = m.CapturedAt.Add(time.Minute)
				case "turn-id":
					m.TurnID = "different-turn"
				case "content":
					m.Entries[0].Content = "synthetic-content-for-integrity-only"
				case "retrieval-rank":
					m.Entries[0].Retrieval = &contextmanifest.Retrieval{Score: 0.999, Rank: 999}
				}
			}
			mutate(&in.Manifests[0].Manifest)
			mutate(&in.Transitions[0].Manifest)
			after := sourceJudgmentRows(t, in)
			for i, row := range after {
				oldID, newID := exportedJudgmentEventID(t, before[i]), exportedJudgmentEventID(t, row)
				if oldID == "" || newID == "" || oldID == newID {
					t.Fatalf("different sealed manifest collapsed event identity: %q -> %q", oldID, newID)
				}
				if row.Related != before[i].Related || row.Confidence != before[i].Confidence || !reflect.DeepEqual(row.Reads, before[i].Reads) {
					t.Fatal("integrity metadata became a label predicate or provenance read")
				}
			}
			if exportedJudgmentEventID(t, after[0]) != exportedJudgmentEventID(t, after[1]) {
				t.Fatal("same revised manifest split W1/W2 events")
			}
			encoded, err := json.Marshal(after)
			if err != nil || strings.Contains(string(encoded), "synthetic-content-for-integrity-only") {
				t.Fatal("event binding exported source content")
			}
		})
	}
}

func TestManifestEventIgnoresWrapperAndFeatureSnapshotMetadata(t *testing.T) {
	in := pairedManifestFixture(t)
	before := sourceJudgmentRows(t, in)
	in.Manifests[0].ID = "different-manifest-evidence-wrapper"
	in.Transitions[0].ID = "different-transition-evidence-wrapper"
	for key, snapshot := range in.Manifests[0].Candidates {
		snapshot.Features.Values = perturbedFeatures()
		snapshot.Features.Hash = mustFeatureDigest(t, snapshot.Features)
		in.Manifests[0].Candidates[key] = snapshot
	}
	in.Transitions[0].Snapshot.Features.Values = perturbedFeatures()
	in.Transitions[0].Snapshot.Features.Hash = mustFeatureDigest(t, in.Transitions[0].Snapshot.Features)
	after := sourceJudgmentRows(t, in)
	for i, row := range after {
		if id := exportedJudgmentEventID(t, row); id == "" || id != exportedJudgmentEventID(t, before[i]) {
			t.Fatal("wrapper or attached feature metadata split one sealed event")
		}
	}
}

func TestW3EventBindingUsesOnlyExplicitMetadataAndCanonicalTime(t *testing.T) {
	rowFor := func(t *testing.T, in Input) core.WeakRow {
		t.Helper()
		rows := Extract(in).Weak
		if len(rows) != 1 || rows[0].Signal != "W3" {
			t.Fatalf("handoff event instrument invalid: %+v", rows)
		}
		return rows[0]
	}
	baseline := rowFor(t, handoffFixture(t))
	baselineID := exportedJudgmentEventID(t, baseline)
	if baselineID == "" {
		t.Fatal("handoff event identity is absent")
	}
	for _, name := range []string{"same-instant-offset", "text-and-features", "evidence-id", "origin", "target", "time"} {
		t.Run(name, func(t *testing.T) {
			in := handoffFixture(t)
			sameEvent := false
			switch name {
			case "same-instant-offset":
				in.Handoffs[0].Briefing.GeneratedAt = "2026-10-15T13:58:00+02:00"
				sameEvent = true
			case "text-and-features":
				in.Handoffs[0].Briefing.Goal = "synthetic-private-goal"
				in.Handoffs[0].Briefing.Context = "synthetic-private-note"
				in.Handoffs[0].Snapshot.Features.Values = perturbedFeatures()
				in.Handoffs[0].Snapshot.Features.Hash = mustFeatureDigest(t, in.Handoffs[0].Snapshot.Features)
				sameEvent = true
			case "evidence-id":
				in.Handoffs[0].ID = "another-handoff-evidence"
			case "origin":
				in.Handoffs[0].Briefing.Origin = "AnotherOrigin"
				in.Inventory[0].Project = "AnotherOrigin"
			case "target":
				in.Handoffs[0].Briefing.Target = "AnotherTarget"
				in.Inventory[1].Project = "AnotherTarget"
			case "time":
				in.Handoffs[0].Briefing.GeneratedAt = "2026-10-15T11:58:01Z"
			}
			row := rowFor(t, in)
			id := exportedJudgmentEventID(t, row)
			if id == "" || (id == baselineID) != sameEvent {
				t.Fatalf("wrong handoff event binding: same=%v before=%q after=%q", sameEvent, baselineID, id)
			}
			if row.Related != baseline.Related || row.Confidence != baseline.Confidence || !reflect.DeepEqual(row.Reads, baseline.Reads) {
				t.Fatal("handoff integrity identity became a label predicate")
			}
			encoded, err := json.Marshal(row)
			if err != nil || strings.Contains(string(encoded), "synthetic-private") {
				t.Fatal("handoff event identity exported content")
			}
		})
	}
}
