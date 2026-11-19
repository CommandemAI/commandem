package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// Contract checks deliberately allow healthy private I/O to finish under race
// instrumentation. This is NOT the production latency budget. The separate
// real-command responsiveness tests restore and exercise the exact 20ms budget.
func matrixLearningDrainForTest(t *testing.T) {
	t.Helper()
	select {
	case matrixLearningRecorderSlot <- struct{}{}:
		<-matrixLearningRecorderSlot
	case <-time.After(5 * time.Second):
		t.Fatal("owned recorder did not release its slot")
	}
}

func matrixLearningFixture(t *testing.T, optIn bool) transitionPreviewResult {
	t.Helper()
	matrixLearningDrainForTest(t)
	oldBudget := matrixLearningWaitBudget
	matrixLearningWaitBudget = time.Second
	t.Cleanup(func() { matrixLearningDrainForTest(t); matrixLearningWaitBudget = oldBudget })
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("opportunity capture is explicitly unavailable on this platform; transition behavior is unchanged")
	}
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

	config := "name = \"P\"\n"
	if optIn {
		config += "[matrix]\nparticipate = true\n"
	}
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "preview", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", node,
		"--to-project", "P", "--to-provider", "claude", "--reason", "agent_change", "--intent", "continue", "--policy", "matrix_bridge")
	if code != 0 {
		t.Fatalf("healthy preview code=%d output=%s", code, output)
	}
	var preview transitionPreviewResult
	if err := json.Unmarshal([]byte(output), &preview); err != nil || len(preview.Preview.Items) != 2 {
		t.Fatalf("healthy preview delivery err=%v result=%+v", err, preview)
	}
	return preview
}

func matrixLearningWriteJSON(t *testing.T, name string, v any) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func matrixLearningReviewFixture(t *testing.T, p transitionPreviewResult) transitionReviewResult {
	t.Helper()
	code, out := execVerb(t, "transition", "review", "--json", "--preview-file", matrixLearningWriteJSON(t, "preview.json", p), "--select", p.Preview.Items[1].CandidateID)
	if code != 0 {
		t.Fatalf("healthy review code=%d output=%s", code, out)
	}
	var r transitionReviewResult
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Reviewed.Status != "ready" || r.Reviewed.Payload == "" {
		t.Fatalf("review receipt err=%v result=%+v", err, r)
	}
	return r
}

func matrixLearningDeliveryFixture(t *testing.T, r transitionReviewResult) transitionDeliveryInput {
	t.Helper()
	p := r.Evidence.Plan
	return transitionDeliveryInput{SchemaVersion: transitionplan.BridgeSchemaVersion, Review: r,
		Acceptance: transitionplan.BridgeDeliveryAcceptance{SchemaVersion: transitionplan.BridgeSchemaVersion,
			ProjectID: p.Destination.ProjectID, Provider: p.Destination.Provider, Account: p.Destination.Account,
			Model: p.Destination.RequestedModel, Effort: p.Destination.RequestedEffort,
			OwnerID: "synthetic-destination-owner", SessionID: "fresh-synthetic-destination", TurnID: "synthetic-turn", TurnSequence: 1,
			RequestText: "Continue this synthetic task.\n" + r.Reviewed.Payload, WrittenAt: time.Now().UTC()}}
}

func matrixLearningStageCount(t *testing.T, kind string) int {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(support.Path("matrix_learning_v1"), "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var e struct {
			Kind string `json:"kind"`
		}
		if err = json.Unmarshal(b, &e); err != nil {
			t.Fatal(err)
		}
		if e.Kind == kind {
			count++
		}
	}
	return count
}

func TestMatrixLearningCaptureProductionStages(t *testing.T) {
	for _, stage := range []string{"prepared", "reviewed", "delivered"} {
		t.Run(stage, func(t *testing.T) {
			p := matrixLearningFixture(t, true)
			if stage != "prepared" {
				r := matrixLearningReviewFixture(t, p)
				if stage == "delivered" {
					input := matrixLearningDeliveryFixture(t, r)
					code, out := execVerb(t, "transition", "deliver", "--json", "--delivery-file", matrixLearningWriteJSON(t, "delivery.json", input))
					if code != 0 {
						t.Fatalf("healthy delivery code=%d output=%s", code, out)
					}
					var result transitionDeliveryResult
					if err := json.Unmarshal([]byte(out), &result); err != nil || result.ManifestID == "" {
						t.Fatalf("delivery receipt err=%v output=%s", err, out)
					}
				}
			}
			if got := matrixLearningStageCount(t, stage); got != 1 {
				t.Errorf("CONNECTED_CAPTURE_MISSING stage=%s got=%d want=1", stage, got)
			}
		})
	}
	t.Run("no_opt_in_no_capture", func(t *testing.T) {
		matrixLearningFixture(t, false)
		if _, err := os.Stat(support.Path("matrix_learning_v1")); !os.IsNotExist(err) {
			t.Fatalf("default capture not off: %v", err)
		}
	})
}

func TestMatrixLearningCaptureKeepsPreOutcomeFeaturesAndIdempotentDelivery(t *testing.T) {
	p := matrixLearningFixture(t, true)
	store := matrixLearningStore()
	before, err := store.ReadPrepared(context.Background(), matrixLearningOpportunityID(p.Plan, p.Preview))
	if err != nil {
		t.Fatal(err)
	}
	digest, err := before.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Candidates) != 2 || before.Candidates[1].Features.SharedFile == nil || *before.Candidates[1].Features.SharedFile {
		t.Fatalf("unexpected pre-outcome fixture: %+v", before)
	}
	// Projection evidence can change without changing the inventory revision or
	// displayed candidate. Revalidation still succeeds, but this later feature
	// MUST NOT replace the pre-selection observation.
	idx := loadMatrixIndex(matrixIndexPath())
	idx.Projection.Graph.Evidence = []sessiongraph.EvidenceEdge{
		{Session: p.Plan.Source.Session.MatrixNodeID, Kind: "file", ID: "synthetic-delivered-file"},
		{Session: p.Plan.Bridge.Candidates[1].Source.Session.MatrixNodeID, Kind: "file", ID: "synthetic-delivered-file"},
	}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	now, _ := matrixLearningPair(idx.Projection.Graph, p.Plan.Source.Session.MatrixNodeID, p.Plan.Bridge.Candidates[1].Source.Session.MatrixNodeID)
	if now.SharedFile == nil || !*now.SharedFile {
		t.Fatal("feature-mutation opposite was not delivered")
	}
	r := matrixLearningReviewFixture(t, p)
	if matrixLearningStageCount(t, "delivered") != 0 {
		t.Fatal("review became a delivery")
	}
	input := matrixLearningDeliveryFixture(t, r)
	path := matrixLearningWriteJSON(t, "delivery.json", input)
	var first transitionDeliveryResult
	for attempt := 0; attempt < 2; attempt++ {
		code, out := execVerb(t, "transition", "deliver", "--json", "--delivery-file", path)
		if code != 0 {
			t.Fatalf("attempt=%d code=%d out=%s", attempt, code, out)
		}
		var delivered transitionDeliveryResult
		if err := json.Unmarshal([]byte(out), &delivered); err != nil {
			t.Fatal(err)
		}
		if attempt == 0 {
			first = delivered
		} else if !delivered.Duplicate || delivered.ManifestID != first.ManifestID || delivered.TurnSequence != first.TurnSequence {
			t.Fatalf("retry not idempotent: %+v %+v", first, delivered)
		}
	}
	after, err := store.ReadPrepared(context.Background(), before.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := after.Digest()
	if got != digest || *after.Candidates[1].Features.SharedFile {
		t.Fatal("late graph features replaced prepared anchor")
	}
	if matrixLearningStageCount(t, "reviewed") != 1 || matrixLearningStageCount(t, "delivered") != 1 {
		t.Fatal("retry duplicated observations")
	}
	files, _ := filepath.Glob(filepath.Join(store.Root, "*.json"))
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, canary := range []string{"continue the Matrix router", "neighbor evidence", "hidden tool payload", os.Getenv("HOME"), "fresh-synthetic-destination", "synthetic-destination-owner"} {
			if strings.Contains(string(raw), canary) {
				t.Fatalf("raw content/identity escaped in observation: %q", canary)
			}
		}
	}
}

func TestMatrixLearningCaptureDoesNotBackfillAfterSelectionOrFailedDelivery(t *testing.T) {
	for _, opposite := range []string{"missing-prepared", "failed-seal", "start-clean", "opt-out-after-preview"} {
		t.Run(opposite, func(t *testing.T) {
			p := matrixLearningFixture(t, true)
			if opposite == "missing-prepared" {
				paths, _ := filepath.Glob(filepath.Join(matrixLearningStore().Root, "prepared-*.json"))
				if len(paths) != 1 {
					t.Fatalf("healthy prepared count=%d", len(paths))
				}
				if err := os.Remove(paths[0]); err != nil {
					t.Fatal(err)
				}
			}
			if opposite == "opt-out-after-preview" {
				configs, err := registry.Load()
				if err != nil || len(configs) != 1 {
					t.Fatalf("registry %v %v", configs, err)
				}
				if err := os.WriteFile(filepath.Join(configs[0].WorkingDir, "commandem.toml"), []byte("name=\"P\"\n[matrix]\nparticipate=false\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var r transitionReviewResult
			if opposite == "start-clean" {
				code, out := execVerb(t, "transition", "review", "--json", "--preview-file", matrixLearningWriteJSON(t, "preview.json", p), "--start-clean")
				if code != 0 {
					t.Fatalf("clean review code=%d out=%s", code, out)
				}
				if err := json.Unmarshal([]byte(out), &r); err != nil {
					t.Fatal(err)
				}
			} else {
				r = matrixLearningReviewFixture(t, p)
			}
			input := matrixLearningDeliveryFixture(t, r)
			if opposite == "failed-seal" {
				input.Acceptance.RequestText = "no reviewed payload"
			}
			code, out := execVerb(t, "transition", "deliver", "--json", "--delivery-file", matrixLearningWriteJSON(t, "delivery.json", input))
			want := 0
			if opposite == "failed-seal" || opposite == "start-clean" {
				want = 1
			}
			if code != want {
				t.Fatalf("delivery code=%d want=%d out=%s", code, want, out)
			}
			if matrixLearningStageCount(t, "delivered") != 0 {
				t.Fatal("unproven/unanchored/opted-out outcome captured")
			}
		})
	}
}

func TestMatrixLearningCaptureRetentionFloorBeforeAnyRecorderIO(t *testing.T) {
	p := matrixLearningFixture(t, false)
	idx := loadMatrixIndex(matrixIndexPath())
	for _, mode := range []string{"incognito", "strict", "unknown", ""} {
		t.Run(mode, func(t *testing.T) {
			plan := p.Plan
			plan.Privacy.Mode = mode
			matrixLearningPrepare(context.Background(), plan, p.Preview, idx, nil)
			if _, err := os.Stat(matrixLearningStore().Root); !os.IsNotExist(err) {
				t.Fatalf("private capture wrote artifacts: %v", err)
			}
		})
	}
	plan := p.Plan
	plan.Bridge.Delivery.Retention = "ephemeral"
	matrixLearningPrepare(context.Background(), plan, p.Preview, idx, nil)
	if _, err := os.Stat(matrixLearningStore().Root); !os.IsNotExist(err) {
		t.Fatalf("ephemeral capture wrote artifacts: %v", err)
	}
}

func TestMatrixLearningCaptureRelationScoresAndUnknownFeatures(t *testing.T) {
	g := sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "a", Source: "codex"}, {ID: "b", Source: "claude"}}, Edges: []sessiongraph.Edge{{Parent: "a", Child: "b", Kind: "branch", Weight: 1}}}
	f, basis := matrixLearningPair(g, "a", "b")
	if f.Similarity != nil || basis != "unavailable" || f.TimeProximity != nil || f.SameModel != nil || f.CrossProvider == nil || !*f.CrossProvider {
		t.Fatalf("invented similarity/model/time: %+v basis=%s", f, basis)
	}
	g.Edges = append(g.Edges, sessiongraph.Edge{Parent: "a", Child: "b", Kind: "similar", Weight: .4, ScoreSource: "deterministic"})
	f, basis = matrixLearningPair(g, "a", "b")
	if f.Similarity == nil || *f.Similarity != .4 || basis != "deterministic-similarity" {
		t.Fatalf("independent real semantic edge was lost: %+v %s", f, basis)
	}
	g.Edges = g.Edges[:1]
	g.Edges[0] = sessiongraph.Edge{Parent: "a", Child: "b", Kind: "similar", Weight: .9, ScoreSource: "learned:synthetic", BaselineWeight: .3}
	f, basis = matrixLearningPair(g, "a", "b")
	if f.Similarity == nil || *f.Similarity != .3 || basis != "learned-baseline" {
		t.Fatalf("learned score substituted for baseline: %+v %s", f, basis)
	}
	g.Edges[0].BaselineWeight = 0
	f, basis = matrixLearningPair(g, "a", "b")
	if f.Similarity != nil || basis != "unavailable" {
		t.Fatal("ambiguous omitted zero baseline invented")
	}
}

func TestMatrixLearningCaptureOutputPrecedesSlowRecorderAndOnlyOneWorker(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old; r.Close(); w.Close() }()
	output := make(chan bool, 1)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		var got transitionDeliveryResult
		err := json.NewDecoder(r).Decode(&got)
		output <- err == nil && got.ManifestID == "sealed-result"
	}()
	release := make(chan struct{})
	workerDone := make(chan struct{})
	observed := make(chan bool, 1)
	started := time.Now()
	code := matrixLearningFinishDelivery(transitionDeliveryResult{ManifestID: "sealed-result"}, true, func(ctx context.Context) {
		defer close(workerDone)
		select {
		case ok := <-output:
			observed <- ok
		case <-ctx.Done():
			observed <- false
		}
		<-release // deliberately noncooperative I/O; caller must still return
	})
	if code != 0 {
		t.Errorf("recorder changed delivery result: %d", code)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Errorf("caller not bounded under slow recorder: %s", elapsed)
	}
	select {
	case ok := <-observed:
		if !ok {
			t.Error("output was not available before recorder")
		}
	case <-time.After(time.Second):
		t.Error("recording/output observer did not run")
	}
	var second atomic.Bool
	matrixLearningAfterOutput(func(context.Context) { second.Store(true) })
	if second.Load() {
		t.Error("second recorder spawned while first remained in flight")
	}
	close(release)
	select {
	case <-workerDone:
	case <-time.After(time.Second):
		t.Fatal("owned fake recorder did not join")
	}
	select {
	case matrixLearningRecorderSlot <- struct{}{}:
		<-matrixLearningRecorderSlot
	case <-time.After(time.Second):
		t.Fatal("owned recorder slot was not released")
	}
	w.Close()
	<-readerDone
}

func TestMatrixLearningCaptureStoreFailureDoesNotChangeDelivery(t *testing.T) {
	p := matrixLearningFixture(t, true)
	r := matrixLearningReviewFixture(t, p)
	root := matrixLearningStore().Root
	// The root is ours in this isolated fixture. Refuse the next recorder write
	// without changing any manifest/provider operation.
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := dir.Chmod(0500); err != nil {
		t.Fatal(err)
	}
	defer dir.Chmod(0700)
	input := matrixLearningDeliveryFixture(t, r)
	code, out := execVerb(t, "transition", "deliver", "--json", "--delivery-file", matrixLearningWriteJSON(t, "delivery.json", input))
	var got transitionDeliveryResult
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got.ManifestID == "" {
		t.Fatalf("capture storage failure changed valid delivery: code=%d out=%s", code, out)
	}
	if matrixLearningStageCount(t, "delivered") != 0 {
		t.Fatal("unsafe store accepted delivery capture")
	}
}

func TestMatrixLearningCaptureLockedStoreDoesNotDelayDeliveredResult(t *testing.T) {
	p := matrixLearningFixture(t, true)
	r := matrixLearningReviewFixture(t, p)
	lock, err := os.OpenFile(filepath.Join(matrixLearningStore().Root, ".lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ok, err := filelock.TryLock(lock)
	if err != nil || !ok {
		t.Fatalf("lock control was not delivered: %v %v", ok, err)
	}
	defer filelock.Unlock(lock)
	input := matrixLearningDeliveryFixture(t, r)
	matrixLearningWaitBudget = matrixLearningDeliveryBudget
	started := time.Now()
	code, out := execVerb(t, "transition", "deliver", "--json", "--delivery-file", matrixLearningWriteJSON(t, "delivery.json", input))
	if code != 0 || !strings.Contains(out, "manifest_id") {
		t.Fatalf("locked recorder changed delivered result: %d %s", code, out)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Errorf("locked recorder delayed result/exit: %s", elapsed)
	}
	if matrixLearningStageCount(t, "delivered") != 0 {
		t.Fatal("capture continued unlocked")
	}
}
