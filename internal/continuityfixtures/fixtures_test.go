// Package continuityfixtures exercises frozen synthetic contracts through the
// real local APIs. It is not a training corpus or a hosted-model benchmark.
package continuityfixtures

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/store"
	tp "github.com/CommandemAI/commandem/internal/transitionplan"
)

var fixtureNow = time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)

type fixtureCase struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Scenario string         `json:"scenario"`
	Expected map[string]any `json:"expected"`
}
type fixtureVerdict struct {
	ID       string         `json:"id"`
	Verdict  string         `json:"verdict"`
	Expected map[string]any `json:"expected"`
	Observed map[string]any `json:"observed"`
}

func fixtureIdentity(project, provider, account, session string) tp.Identity {
	kind := "fresh"
	if session != "" {
		kind = "native"
	}
	return tp.Identity{ProjectID: project, Provider: provider, Account: account, Workspace: tp.Workspace{Kind: "main", ID: project}, Session: tp.SessionIdentity{Kind: kind, NativeSessionID: session}}
}
func transitionFixture(scenario string) (tp.Request, tp.Snapshot) {
	source := fixtureIdentity("FixtureAlpha", "claude", "default", "session-shared")
	req := tp.Request{SchemaVersion: 1, TransitionID: "transition:offline", RequestedAt: fixtureNow, Reason: tp.ReasonAgentChange, Intent: tp.IntentContinue, RequestedPolicy: tp.PolicyAuto, Source: &source, Destination: fixtureIdentity("FixtureAlpha", "codex", "default", ""), Privacy: tp.Privacy{Mode: tp.PrivacyStandard}}
	snap := tp.Snapshot{Now: fixtureNow, MatrixRevision: "sha256:synthetic-index", MatrixState: "fresh", ScorerKind: "deterministic", ScorerVersion: "offline-contract",
		Capabilities: []tp.Capability{{Provider: "claude", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true, EphemeralRetention: true}, {Provider: "codex", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true}},
		Profiles:     []tp.ProviderProfile{{Provider: "claude", Account: "default"}, {Provider: "claude", Account: "reserve"}, {Provider: "codex", Account: "default"}},
		Projects:     []tp.ProjectRoute{{ProjectID: "FixtureAlpha", Workspace: source.Workspace}, {ProjectID: "FixtureBeta", Workspace: tp.Workspace{Kind: "main", ID: "FixtureBeta"}}},
		Sessions:     []tp.SessionRecord{{MatrixNodeID: sessiongraph.MatrixNodeID("claude", "default", "session-shared"), NativeSessionID: "session-shared", ProjectID: "FixtureAlpha", Provider: "claude", Account: "default", Workspace: source.Workspace, Revision: "sha256:source"}, {MatrixNodeID: sessiongraph.MatrixNodeID("codex", "default", "session-beta"), NativeSessionID: "session-beta", ProjectID: "FixtureBeta", Provider: "codex", Account: "default", Workspace: tp.Workspace{Kind: "main", ID: "FixtureBeta"}, Revision: "sha256:beta"}},
	}
	switch scenario {
	case "model", "effort", "tombstoned":
		req.Reason = tp.ReasonModelChange
		req.Destination = source
		req.Destination.RequestedModel = "fixture-model-b"
		if scenario == "effort" {
			req.Reason = tp.ReasonEffortChange
			req.Destination.RequestedEffort = "high"
		}
		if scenario == "tombstoned" {
			snap.Sessions[0].Tombstoned = true
		}
	case "provider":
	case "browse":
		req.Intent = tp.IntentBrowse
	case "profile":
		req.Reason = tp.ReasonAccountChange
		req.Destination = fixtureIdentity("FixtureAlpha", "claude", "reserve", "")
	case "project", "project-browse":
		req.Reason = tp.ReasonProjectChange
		req.Destination = fixtureIdentity("FixtureBeta", "codex", "default", "")
		if scenario == "project-browse" {
			req.Intent = tp.IntentBrowse
			req.Destination.Session = tp.SessionIdentity{Kind: "native", NativeSessionID: "session-beta"}
		}
	case "missing-profile":
		req.Destination.Account = "missing"
	case "incognito":
		req.Privacy.Mode = tp.PrivacyIncognito
		req.Intent = tp.IntentBrowse
		req.Destination = fixtureIdentity("FixtureAlpha", "claude", "default", "")
	case "private-unsupported":
		req.Privacy.Mode = tp.PrivacyStrict
	case "privacy-block":
	case "unproven":
		req.Source.Session.NativeSessionID = "not-indexed"
	default:
		panic("unknown frozen scenario: " + scenario)
	}
	req.Destination.ResolvedModel = "caller-fabricated"
	req.Destination.ResolvedEffort = "caller-fabricated"
	snap.Privacy = tp.PrivacyProof{Mode: req.Privacy.Mode, Provider: req.Destination.Provider, Account: req.Destination.Account, PreflightRef: "sha256:privacy", Decision: "allow"}
	if scenario == "privacy-block" {
		snap.Privacy.Decision = "block"
	}
	return req, snap
}
func observedTransition(t *testing.T, scenario string) map[string]any {
	t.Helper()
	req, snap := transitionFixture(scenario)
	p, err := tp.Resolve(req, snap)
	if err != nil {
		t.Fatal(err)
	}
	if p.Destination.ResolvedModel != "" || p.Destination.ResolvedEffort != "" {
		t.Fatal("requested attribution fabricated provider resolution")
	}
	if p.Destination.RequestedModel != req.Destination.RequestedModel || p.Destination.RequestedEffort != req.Destination.RequestedEffort {
		t.Fatal("requested route lost")
	}
	out := map[string]any{"status": p.Status, "policy": p.Policy, "native": p.NativeResume.TargetNativeSessionID}
	if len(p.Errors) > 0 {
		out["error"] = p.Errors[0].Code
	}
	return out
}
func seedMemory(t *testing.T) {
	t.Helper()
	for _, e := range []memory.Entry{
		{ID: "stale-decision", Project: "FixtureAlpha", Kind: memory.KindDecision, Text: "quartztransport uses the old framing protocol", CreatedAt: fixtureNow, Provider: "claude", Profile: "default", SessionID: "session-shared"},
		{ID: "current-decision", Project: "FixtureAlpha", Kind: memory.KindDecision, Text: "quartztransport uses the new framing protocol", Supersedes: []string{"stale-decision"}, CreatedAt: fixtureNow, Provider: "codex", Profile: "default", SessionID: "session-fresh"},
		{ID: "cross-project", Project: "FixtureBeta", Kind: memory.KindPattern, Text: "quartztransport adapter uses bounded frames", CreatedAt: fixtureNow, Provider: "claude", Profile: "reserve", SessionID: "session-beta"},
		{ID: "unrelated", Project: "FixtureBeta", Kind: memory.KindNote, Text: "heliograph rendering uses a blue background", CreatedAt: fixtureNow},
	} {
		if _, err := memory.Add(e); err != nil {
			t.Fatal(err)
		}
	}
}
func observedRetrieval(t *testing.T, scenario string) map[string]any {
	t.Helper()
	query, project := "quartztransport", "FixtureAlpha"
	switch scenario {
	case "project":
	case "cross":
		project = ""
	case "unrelated":
		query = "needleabsentxy"
		project = ""
	case "scoped":
		project = "FixtureBeta"
	default:
		t.Fatal("unknown retrieval scenario")
	}
	rows, err := memory.Search(query, project, 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	sort.Strings(ids)
	return map[string]any{"ids": ids}
}
func observedIdentity() map[string]any {
	g := sessiongraph.Generate("", []sessiongraph.SessionData{
		{ID: "same-opaque", Source: "claude", Account: "default", Project: "FixtureAlpha", Summary: "quartz protocol"},
		{ID: "same-opaque", Source: "codex", Account: "default", Project: "FixtureAlpha", Summary: "heliograph background"},
		{ID: "same-opaque", Source: "codex", Account: "reserve", Project: "FixtureBeta", Summary: "violet syntax"},
	}, nil, nil)
	ids := map[string]bool{}
	for _, node := range g.Nodes {
		ids[node.ID] = true
	}
	return map[string]any{"nodes": len(g.Nodes), "unique": len(ids)}
}
func observedBridge(t *testing.T, scenario string) map[string]any {
	t.Helper()
	req, snap := transitionFixture("provider")
	p, err := tp.Resolve(req, snap)
	if err != nil || p.Status != "needs_review" {
		t.Fatalf("bridge plan %+v %v", p, err)
	}
	if scenario == "empty" {
		_, err := tp.AttachBridgeCandidates(p, nil)
		if err == nil {
			t.Fatal("empty evidence accepted")
		}
		return map[string]any{"status": "refused"}
	}
	retrieved, err := memory.Search("quartztransport", "FixtureAlpha", 10)
	if err != nil || len(retrieved) != 1 {
		t.Fatalf("real retrieval %+v %v", retrieved, err)
	}
	lesson := retrieved[0].Entry
	summary := "Synthetic source summary"
	c := tp.Candidate{ID: "candidate:synthetic", Kind: "session_summary", Source: *p.Source, Revision: "sha256:source", State: "selected", CurrentSource: true, Rank: 1, Confidence: "observed", Bytes: len(summary), TokenEstimate: (len(summary) + 3) / 4, ReasonCodes: []string{"current_source"}}
	origin := fixtureIdentity(lesson.Project, lesson.Provider, lesson.Profile, lesson.SessionID)
	origin.Session.MatrixNodeID = sessiongraph.MatrixNodeID(lesson.Provider, lesson.Profile, lesson.SessionID)
	digest := sha256.Sum256([]byte(lesson.Text))
	mc := tp.Candidate{ID: "memory:" + lesson.ID, Kind: "memory", Source: origin, Revision: "sha256:" + hex.EncodeToString(digest[:]), State: "eligible", Rank: 2, Confidence: "observed", Bytes: len(lesson.Text), TokenEstimate: (len(lesson.Text) + 3) / 4, ReasonCodes: []string{"local_retrieval"}}
	p, err = tp.AttachBridgeCandidates(p, []tp.Candidate{c, mc})
	if err != nil {
		t.Fatal(err)
	}
	proof := tp.BridgePrivacyProof{OriginProject: c.Source.ProjectID, OriginWorkspace: c.Source.Workspace, DestinationProvider: p.Destination.Provider, DestinationAccount: p.Destination.Account, Mode: tp.PrivacyStandard, PreflightRef: "sha256:source-privacy", Decision: "allow"}
	if scenario == "denied" {
		proof.Decision = "block"
	}
	preview, err := tp.BuildBridgePreview(p, []tp.BridgeSource{{Candidate: c, Title: "Synthetic task", VisibleText: summary, Privacy: proof}, {Candidate: mc, Title: "Synthetic retrieved decision", VisibleText: lesson.Text, Privacy: proof}})
	if err != nil || len(preview.Items) != 2 {
		t.Fatalf("preview %+v %v", preview, err)
	}
	review := tp.BridgeReview{SchemaVersion: 1, TransitionID: p.TransitionID, PlanRevision: p.PlanRevision, PreviewRevision: preview.PreviewRevision, SelectedIDs: []string{c.ID, mc.ID}}
	current := tp.CurrentBridgeEvidence{MatrixRevision: p.Matrix.Revision, Candidates: map[string]tp.Candidate{c.ID: c, mc.ID: mc}, PrivacyProofs: map[string]tp.BridgePrivacyProof{c.ID: proof, mc.ID: proof}, DestinationPrivacy: p.Privacy}
	if scenario == "stale" {
		current.MatrixRevision = "sha256:changed"
	}
	result := tp.RenderReviewedBridge(p, preview, review, current)
	if result.Status == "blocked" && result.Payload != "" {
		t.Fatal("blocked bridge retained payload")
	}
	if scenario == "allowed" && (result.ManifestDraft == nil || result.ManifestDraft.SessionID != "" || !result.ManifestDraft.CapturedAt.IsZero()) {
		t.Fatal("preview invented provider delivery")
	}
	return map[string]any{"state": preview.Items[0].State, "status": result.Status, "visible": preview.Items[0].DisplayText != "", "retrieved_ids": []string{lesson.ID}, "payload_current": strings.Contains(result.Payload, "new framing protocol"), "payload_stale": strings.Contains(result.Payload, "old framing protocol"), "payload_empty": result.Payload == ""}
}
func TestFrozenContinuityManifest(t *testing.T) {
	// Prevent even a configured machine from calling an embedding/model helper.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	t.Setenv("COMMANDEM_EMBED_URL", "")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	data, err := os.ReadFile("testdata/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Schema int           `json:"schema_version"`
		Cases  []fixtureCase `json:"cases"`
	}
	if err = json.Unmarshal(data, &manifest); err != nil || manifest.Schema != 1 || len(manifest.Cases) != 22 {
		t.Fatalf("invalid frozen manifest %v", err)
	}
	seedMemory(t)
	seen := map[string]bool{}
	verdicts := []fixtureVerdict{}
	for _, c := range manifest.Cases {
		if c.ID == "" || seen[c.ID] || len(c.Expected) == 0 {
			t.Fatal("missing or duplicate fixture id")
		}
		seen[c.ID] = true
		t.Run(c.ID, func(t *testing.T) {
			var actual map[string]any
			recorded := false
			defer func() {
				if !recorded {
					verdicts = append(verdicts, fixtureVerdict{ID: c.ID, Verdict: "fail", Expected: c.Expected,
						Observed: map[string]any{"status": "fixture_error"}})
				}
			}()
			switch c.Kind {
			case "transition":
				actual = observedTransition(t, c.Scenario)
			case "retrieval":
				actual = observedRetrieval(t, c.Scenario)
			case "identity":
				actual = observedIdentity()
			case "bridge":
				actual = observedBridge(t, c.Scenario)
			default:
				t.Fatal("unsupported frozen kind")
			}
			// Normalize numbers/slices through JSON; expected values never derive from observations.
			encoded, _ := json.Marshal(actual)
			_ = json.Unmarshal(encoded, &actual)
			verdict := "pass"
			for key, want := range c.Expected {
				if !reflect.DeepEqual(actual[key], want) {
					verdict = "fail"
					t.Errorf("%s: got %#v, frozen want %#v", key, actual[key], want)
				}
			}
			verdicts = append(verdicts, fixtureVerdict{ID: c.ID, Verdict: verdict, Expected: c.Expected, Observed: actual})
			recorded = true
		})
	}
	if len(verdicts) != len(manifest.Cases) {
		t.Fatal("missing per-case result")
	}
	if path := os.Getenv("COMMANDEM_FIXTURE_RESULTS"); path != "" {
		digest := sha256.Sum256(data)
		report := struct {
			Schema   int              `json:"schema_version"`
			Mode     string           `json:"mode"`
			Manifest string           `json:"manifest_sha256"`
			Results  []fixtureVerdict `json:"results"`
		}{1, "offline_synthetic_contract", hex.EncodeToString(digest[:]), verdicts}
		encoded, _ := json.MarshalIndent(report, "", "  ")
		if err := store.WriteAtomic(path, append(encoded, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
