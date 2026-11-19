package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func transitionFixture(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	project := filepath.Join(home, "repo")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	registryDir := filepath.Join(supportDir, "projects")
	if err := os.MkdirAll(registryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", "P", project)
	if err := os.WriteFile(filepath.Join(registryDir, "P.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{{Name: "P", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	now := time.Now().UTC()
	entry := matrixIndexEntry{Provider: "codex", Account: "default", Root: filepath.Join(home, ".codex"),
		Path: filepath.Join(home, ".codex", "sessions", "s1.jsonl"), SourceKey: "source-1", CWD: project,
		Parser: "codex-v1", Size: 100, Digest: "sha256:session", Valid: true, Activity: now,
		Data: sessiongraph.SessionData{ID: "s1", Source: "codex", Account: "default", Project: "P"}}
	index := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
		Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: now,
		Entries: map[string]matrixIndexEntry{matrixEntryKey(entry): entry}, Tombstones: map[string]matrixTombstone{}}
	if err := saveMatrixIndex(matrixIndexPath(), index); err != nil {
		t.Fatal(err)
	}
	return project, sessiongraph.MatrixNodeID("codex", "default", "s1")
}

func TestTransitionCLIUsesNativeSessionNotMatrixNode(t *testing.T) {
	_, node := transitionFixture(t)
	code, output := execVerb(t, "transition", "plan", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", node,
		"--to-project", "P", "--to-provider", "codex", "--to-session", "s1", "--to-node", node,
		"--reason", "model_change", "--to-model", "gpt-6-sol")
	if code != 0 {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var plan transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &plan); err != nil {
		t.Fatalf("decode %q: %v", output, err)
	}
	if plan.Status != "ready" || !plan.NativeResume.Eligible ||
		plan.NativeResume.TargetNativeSessionID != "s1" || plan.NativeResume.TargetMatrixNodeID != node {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.NativeResume.TargetNativeSessionID == node {
		t.Fatal("Matrix node id escaped as provider resume id")
	}
}

func TestTransitionPreviewReadsOnlyExactRevalidatedVisibleSource(t *testing.T) {
	project, node := transitionFixture(t)
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	transcript := fmt.Sprintf(`{"timestamp":"2026-09-27T10:00:00Z","type":"session_meta","payload":{"id":"s1","cwd":%q}}
{"timestamp":"2026-09-27T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"continue the Matrix router"}}
{"timestamp":"2026-09-27T10:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"the reviewed bridge is ready"}}
{"timestamp":"2026-09-27T10:00:03Z","type":"event_msg","payload":{"type":"tool_call","message":"hidden tool payload"}}
`, project)
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := matrixDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	idx := loadMatrixIndex(matrixIndexPath())
	var entry matrixIndexEntry
	for _, existing := range idx.Entries {
		entry = existing
	}
	entry.Path, entry.Digest, entry.Size = path, digest, int64(len(transcript))
	entry.Data.Title = "Matrix router"
	neighborPath := filepath.Join(t.TempDir(), "neighbor.jsonl")
	neighborTranscript := fmt.Sprintf(`{"timestamp":"2026-09-27T09:00:00Z","type":"session_meta","payload":{"id":"s2","cwd":%q}}
{"timestamp":"2026-09-27T09:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"neighbor evidence"}}
`, project)
	if err := os.WriteFile(neighborPath, []byte(neighborTranscript), 0o600); err != nil {
		t.Fatal(err)
	}
	neighborDigest, err := matrixDigest(neighborPath)
	if err != nil {
		t.Fatal(err)
	}
	neighbor := entry
	neighbor.Path, neighbor.Digest, neighbor.Size, neighbor.Data.ID = neighborPath, neighborDigest, int64(len(neighborTranscript)), "s2"
	neighbor.SourceKey, neighbor.Data.Title = "source-2", "Direct neighbor"
	idx.Entries = map[string]matrixIndexEntry{matrixEntryKey(entry): entry, matrixEntryKey(neighbor): neighbor}
	neighborNode := sessiongraph.MatrixNodeID("codex", "default", "s2")
	twoHopNode := sessiongraph.MatrixNodeID("codex", "default", "s3")
	idx.Projection = &matrixGraphProjection{EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: idx.UpdatedAt,
		Graph: sessiongraph.Graph{Nodes: []sessiongraph.Node{
			{ID: node, SessionID: "s1", Project: "P", Source: "codex", Account: "default"},
			{ID: neighborNode, SessionID: "s2", Project: "P", Source: "codex", Account: "default"},
			{ID: twoHopNode, SessionID: "s3", Project: "P", Source: "codex", Account: "default"},
		}, Edges: []sessiongraph.Edge{
			{Parent: node, Child: neighborNode, Kind: "similar", Weight: .9, ScoreSource: "deterministic"},
			{Parent: neighborNode, Child: twoHopNode, Kind: "similar", Weight: .8, ScoreSource: "deterministic"},
		}},
		ProjectsWithSession: 1}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}

	code, output := execVerb(t, "transition", "preview", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", node,
		"--to-project", "P", "--to-provider", "claude", "--reason", "agent_change", "--intent", "continue", "--policy", "matrix_bridge")
	if code != 0 {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var result transitionPreviewResult
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode preview: %v output=%s", err, output)
	}
	if len(result.Plan.Bridge.Candidates) != 2 || len(result.Preview.Items) != 2 {
		t.Fatalf("preview result = %+v", result)
	}
	item := result.Preview.Items[0]
	if !strings.Contains(item.DisplayText, "continue the Matrix router") ||
		!strings.Contains(item.DisplayText, "the reviewed bridge is ready") ||
		strings.Contains(item.DisplayText, "hidden tool payload") || item.SourceRevision != digest {
		t.Fatalf("visible preview = %+v", item)
	}
	if !strings.Contains(result.Preview.Items[1].DisplayText, "neighbor evidence") {
		t.Fatalf("direct neighbor missing: %+v", result.Preview.Items)
	}
	for _, candidate := range result.Plan.Bridge.Candidates {
		if candidate.Source.Session.MatrixNodeID == twoHopNode {
			t.Fatalf("two-hop candidate escaped the disclosed prefilter: %+v", candidate)
		}
	}
	if result.Plan.Matrix.ScorerKind != "deterministic" || result.Plan.Matrix.ScorerVersion == "" || result.Preview.PreviewRevision == "" {
		t.Fatalf("scorer/revisions missing: plan=%+v preview=%+v", result.Plan.Matrix, result.Preview)
	}
	previewPath := filepath.Join(t.TempDir(), "preview.json")
	previewJSON, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(previewPath, previewJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	tampered := result
	tampered.Preview.Items = append([]transitionplan.BridgePreviewItem(nil), result.Preview.Items...)
	tampered.Preview.Items[0].DisplayText = "caller-supplied replacement content"
	tampered.Preview.PreviewRevision = ""
	tamperedBytes, _ := json.Marshal(tampered.Preview)
	tamperedSum := sha256.Sum256(tamperedBytes)
	tampered.Preview.PreviewRevision = "sha256:" + hex.EncodeToString(tamperedSum[:])
	tamperedPath := filepath.Join(t.TempDir(), "tampered-preview.json")
	tamperedJSON, err := json.Marshal(tampered)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tamperedPath, tamperedJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	code, output = execVerb(t, "transition", "review", "--json", "--preview-file", tamperedPath,
		"--select", tampered.Preview.Items[0].CandidateID)
	if code != 1 || !strings.Contains(output, "review_revalidation_failed") || strings.Contains(output, "caller-supplied replacement content") {
		t.Fatalf("forged preview code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "transition", "review", "--json", "--preview-file", previewPath,
		"--select", result.Preview.Items[0].CandidateID)
	if code != 0 {
		t.Fatalf("review code=%d output=%s", code, output)
	}
	var reviewed transitionReviewResult
	if err := json.Unmarshal([]byte(output), &reviewed); err != nil {
		t.Fatalf("decode review: %v output=%s", err, output)
	}
	if reviewed.Reviewed.Status != "ready" || reviewed.Reviewed.Payload == "" ||
		reviewed.Reviewed.ManifestDraft == nil || !reviewed.Reviewed.ManifestDraft.CapturedAt.IsZero() ||
		reviewed.Reviewed.ManifestDraft.RunID != "" || reviewed.Reviewed.ManifestDraft.SessionID != "" ||
		reviewed.Evidence.Review.SelectedIDs[0] != result.Preview.Items[0].CandidateID {
		t.Fatalf("reviewed bridge = %+v", reviewed)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	source := *reviewed.Evidence.Plan.Source
	destination := reviewed.Evidence.Plan.Destination
	run := &agents.AgentRun{RunID: "relay-run", Project: "P", Agent: source.Provider, Account: source.Account,
		Model: source.RequestedModel, SessionID: source.Session.NativeSessionID, Phase: agents.Executing,
		LimitRuleRevision: "sha256:rule", NearLimitRoute: &agents.NearLimitRoute{State: "prepared",
			SourceIdentity: identityDispatchName(source), DestinationIdentity: identityDispatchName(destination),
			SourceSignalRevision: "sha256:source-signal", DestinationSignalRevision: "sha256:destination-signal",
			RuleRevision: "sha256:rule"}}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	code, output = execVerb(t, "transition", "review", "--json", "--preview-file", previewPath,
		"--select", result.Preview.Items[0].CandidateID, "--arm-run", run.RunID)
	if code != 0 {
		t.Fatalf("arm review code=%d output=%s", code, output)
	}
	var armed transitionReviewResult
	if err := json.Unmarshal([]byte(output), &armed); err != nil || armed.Armed == nil ||
		armed.Armed.RunID != run.RunID || armed.Armed.Status != continuationrelay.ReviewedRelayArmed {
		t.Fatalf("armed review = %+v err=%v output=%s", armed, err, output)
	}
	persistedReview, err := continuationrelay.ReadReviewedRelay(run.RunID)
	if err != nil || persistedReview.ReviewRevision != armed.Armed.ReviewRevision ||
		persistedReview.Reviewed.Payload != reviewed.Reviewed.Payload {
		t.Fatalf("persisted review = %+v err=%v", persistedReview, err)
	}
	from := roleRow{Agent: source.Provider, Account: source.Account, Model: source.RequestedModel}
	to := roleRow{Agent: destination.Provider, Account: destination.Account, Model: destination.RequestedModel}
	transition := failoverTransition(from, to, "quota_exhausted")
	stampTaskOnlyRelay(&transition, run.SessionID, "")
	prepared, err := prepareReviewedRelayForRun(run, persistedReview, transition, from, to)
	if err != nil || prepared == nil || prepared.Bridge.PayloadRevision != persistedReview.Reviewed.PayloadRevision ||
		prepared.Route.ContextState != continuationrelay.StateReviewed {
		t.Fatalf("prepared relay = %+v err=%v", prepared, err)
	}
	run.ContextReview = &agents.ContextReview{State: "resolved", Decision: agents.ContextDecisionReviewedMatrix,
		DecisionReviewRevision: persistedReview.ReviewRevision}
	hooks := reviewedRelayHooksForRun(run)
	if prepared, err := hooks.Prepare(transition, from, to); err != nil || prepared == nil {
		t.Fatalf("explicit reviewed decision prepared=%+v err=%v", prepared, err)
	}
	run.ContextReview.DecisionReviewRevision = "sha256:changed"
	if prepared, err := hooks.Prepare(transition, from, to); err == nil || prepared != nil ||
		!strings.Contains(err.Error(), "selected review changed") {
		t.Fatalf("changed reviewed decision prepared=%+v err=%v", prepared, err)
	}
	run.ContextReview.Decision = agents.ContextDecisionTaskOnly
	if prepared, err := hooks.Prepare(transition, from, to); err != nil || prepared != nil {
		t.Fatalf("explicit task-only decision prepared=%+v err=%v", prepared, err)
	}
	run.ContextReview = nil
	code, output = execVerb(t, "transition", "review", "--json", "--preview-file", previewPath, "--start-clean")
	if code != 0 {
		t.Fatalf("start clean review code=%d output=%s", code, output)
	}
	var clean transitionReviewResult
	if err := json.Unmarshal([]byte(output), &clean); err != nil || clean.Reviewed.Status != "ready" || clean.Reviewed.Payload != "" || !clean.Evidence.Review.StartClean {
		t.Fatalf("start clean review = %+v err=%v output=%s", clean, err, output)
	}
	code, output = execVerb(t, "transition", "review", "--json", "--preview-file", previewPath,
		"--start-clean", "--arm-run", run.RunID)
	if code != 1 || !strings.Contains(output, "review_payload_required") {
		t.Fatalf("armed start clean code=%d output=%s", code, output)
	}

	if err := os.WriteFile(path, append([]byte(transcript), []byte("tampered\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output = execVerb(t, "transition", "review", "--json", "--preview-file", previewPath,
		"--select", result.Preview.Items[0].CandidateID)
	if code != 1 || !strings.Contains(output, "source_identity_changed") {
		t.Fatalf("stale review code=%d output=%s", code, output)
	}
	if prepared, err := prepareReviewedRelayForRun(run, persistedReview, transition, from, to); err == nil || prepared != nil ||
		!strings.Contains(err.Error(), "context review required") {
		t.Fatalf("stale armed relay prepared=%+v err=%v", prepared, err)
	}
	code, output = execVerb(t, "transition", "preview", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", node,
		"--to-project", "P", "--to-provider", "claude", "--reason", "agent_change", "--intent", "continue", "--policy", "matrix_bridge")
	if code != 1 || !strings.Contains(output, "source changed after Matrix indexing") {
		t.Fatalf("tampered source code=%d output=%s", code, output)
	}
}

func TestTransitionCLIBlockedPlanIsValidExitZero(t *testing.T) {
	transitionFixture(t)
	code, output := execVerb(t, "transition", "plan", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1",
		"--to-project", "P", "--to-provider", "codex", "--policy", "matrix_bridge",
		"--reason", "agent_change", "--intent", "browse")
	if code != 0 {
		t.Fatalf("blocked plan code=%d output=%s", code, output)
	}
	var plan transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &plan); err != nil || plan.Status != "blocked" ||
		len(plan.Errors) != 1 || plan.Errors[0].Code != "cross_project_context_requires_continue" {
		t.Fatalf("blocked plan = %+v err=%v", plan, err)
	}
}

func TestTransitionCLIRejectsMalformedRequestAtExitTwo(t *testing.T) {
	transitionFixture(t)
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "plan", "--json", "--request", path)
	if code != 2 || output == "" {
		t.Fatalf("code=%d output=%q", code, output)
	}
	var envelope struct {
		Error transitionplan.ValidationError `json:"error"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || envelope.Error.Code != "unsupported_schema" {
		t.Fatalf("error envelope = %+v err=%v", envelope, err)
	}
}

func TestTransitionCLIGeneratesFreshTransitionIdentityPerInvocation(t *testing.T) {
	transitionFixture(t)
	var ids []string
	for i := 0; i < 2; i++ {
		code, output := execVerb(t, "transition", "plan", "--json",
			"--to-project", "P", "--to-provider", "codex", "--reason", "fresh_chat")
		if code != 0 {
			t.Fatalf("invocation %d code=%d output=%s", i, code, output)
		}
		var plan transitionplan.Plan
		if err := json.Unmarshal([]byte(output), &plan); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, plan.TransitionID)
	}
	if ids[0] == ids[1] || !strings.HasPrefix(ids[0], "transition:") || !strings.HasPrefix(ids[1], "transition:") {
		t.Fatalf("transition ids = %v", ids)
	}
}

func TestTransitionCLIUsesOnlyConfiguredAPIProfiles(t *testing.T) {
	transitionFixture(t)
	code, output := execVerb(t, "transition", "plan", "--json",
		"--to-project", "P", "--to-provider", "api:Missing", "--reason", "fresh_chat")
	if code != 0 {
		t.Fatalf("missing API profile code=%d output=%s", code, output)
	}
	var blocked transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &blocked); err != nil || blocked.Status != "blocked" ||
		len(blocked.Errors) != 1 || blocked.Errors[0].Code != "provider_unsupported" {
		t.Fatalf("missing API profile plan=%+v err=%v", blocked, err)
	}

	providers := `[[profiles]]
name = "TeamCase"
family = "openai-compatible"
base_url = "https://example.invalid/v1"
models = ["demo-model"]
default_model = "demo-model"
`
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "providers.toml"), []byte(providers), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output = execVerb(t, "transition", "plan", "--json",
		"--to-project", "P", "--to-provider", "API:TeamCase", "--to-model", "demo-model", "--reason", "fresh_chat")
	if code != 0 {
		t.Fatalf("configured API profile code=%d output=%s", code, output)
	}
	var ready transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &ready); err != nil || ready.Status != "ready" || ready.Destination.Provider != "api:TeamCase" {
		t.Fatalf("configured API profile plan=%+v err=%v", ready, err)
	}
}

func TestTransitionCLIRejectsPathShapedOpaqueIDsWithoutEcho(t *testing.T) {
	transitionFixture(t)
	request := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion, TransitionID: "transition:test",
		Reason: transitionplan.ReasonAgentChange, Intent: transitionplan.IntentBrowse, RequestedPolicy: transitionplan.PolicyAuto,
		Source: &transitionplan.Identity{ProjectID: "P", Provider: "codex", Account: "default",
			Workspace: transitionplan.Workspace{Kind: "main", ID: "P"},
			Session:   transitionplan.SessionIdentity{Kind: "native", NativeSessionID: "/Users/example/private"}},
		Destination: transitionplan.Identity{ProjectID: "P", Provider: "codex", Account: "default",
			Workspace: transitionplan.Workspace{Kind: "main", ID: "P"}, Session: transitionplan.SessionIdentity{Kind: "fresh"}},
		Privacy: transitionplan.Privacy{Mode: transitionplan.PrivacyStandard}}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "plan", "--json", "--request", path)
	if code != 2 || strings.Contains(output, "/Users/example/private") {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var envelope struct {
		Error transitionplan.ValidationError `json:"error"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || envelope.Error.Code != "invalid_identity" {
		t.Fatalf("error envelope=%+v err=%v", envelope, err)
	}
}

func TestTransitionCLIPrivacyAcknowledgementIsAuthoritative(t *testing.T) {
	project, _ := transitionFixture(t)
	manifest := "name = \"P\"\nworking_dir = \"" + project + "\"\n[privacy]\nclassification = \"internal\"\ncategories = [\"health\"]\n"
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"transition", "plan", "--json", "--to-project", "P", "--to-provider", "codex", "--reason", "fresh_chat"}
	code, output := execVerb(t, args...)
	var blocked transitionplan.Plan
	if code != 0 || json.Unmarshal([]byte(output), &blocked) != nil || blocked.Status != "blocked" || blocked.Errors[0].Code != "privacy_ack_required" {
		t.Fatalf("unacknowledged code=%d plan=%+v output=%s", code, blocked, output)
	}
	code, output = execVerb(t, append(args, "--acknowledge-privacy")...)
	var ready transitionplan.Plan
	if code != 0 || json.Unmarshal([]byte(output), &ready) != nil || ready.Status != "ready" || !ready.Privacy.Acknowledged {
		t.Fatalf("acknowledged code=%d plan=%+v output=%s", code, ready, output)
	}
}

func TestTransitionCLIInputErrorsDoNotEchoCallerData(t *testing.T) {
	transitionFixture(t)
	marker := "synthetic-sensitive-marker"
	request := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion, TransitionID: "transition:test",
		Reason: marker, Intent: transitionplan.IntentBrowse, RequestedPolicy: transitionplan.PolicyAuto,
		Destination: transitionplan.Identity{ProjectID: "P", Provider: "codex", Account: "default",
			Workspace: transitionplan.Workspace{Kind: "main", ID: "P"}}, Privacy: transitionplan.Privacy{Mode: transitionplan.PrivacyStandard}}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "plan", "--json", "--request", path)
	if code != 2 || strings.Contains(output, marker) {
		t.Fatalf("enum error echoed caller data: code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "transition", "plan", "--json", "--request", "/Users/"+marker+"/request.json")
	if code != 2 || strings.Contains(output, marker) || strings.Contains(output, "/Users/") {
		t.Fatalf("open error echoed path: code=%d output=%s", code, output)
	}
}
