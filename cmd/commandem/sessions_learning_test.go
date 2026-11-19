package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestCanonicalMatrixProjectsCollapsesWorkbenchesToLongestBase(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "Commandem"},
		{Name: "MIDS"},
		{Name: "MIDS-Capstone"},
		{Name: "Commandem-sonnet", Tags: []string{workbench.Tag}},
		{Name: "MIDS-Capstone-codex", Tags: []string{"swift", workbench.Tag}},
		{Name: "MIDS-claude", Tags: []string{workbench.Tag}},
		{Name: "Cardem-demo"},
		{Name: "orphan-agent", Tags: []string{workbench.Tag}},
	}
	got := canonicalMatrixProjects(configs)
	for name, want := range map[string]string{
		"Commandem":           "Commandem",
		"Commandem-sonnet":    "Commandem",
		"MIDS":                "MIDS",
		"MIDS-claude":         "MIDS",
		"MIDS-Capstone":       "MIDS-Capstone",
		"MIDS-Capstone-codex": "MIDS-Capstone",
		"Cardem-demo":         "Cardem-demo",
	} {
		if got[name] != want {
			t.Errorf("canonical project for %q = %q, want %q", name, got[name], want)
		}
	}
	if _, ok := got["orphan-agent"]; ok {
		t.Fatalf("orphan tagged workbench must be excluded, got %q", got["orphan-agent"])
	}
}

func TestResolveMatrixPairIdentityUsesObservedSessionProvenance(t *testing.T) {
	nodes := []sessiongraph.Node{
		{ID: "matrix-claude", SessionID: "claude-1", Project: "Alpha", Source: "claude"},
		{ID: "matrix-codex", SessionID: "codex-1", Project: "Beta", Source: "codex"},
	}
	from, to, err := resolveMatrixPairIdentity(nodes, "matrix-claude", "matrix-codex")
	if err != nil {
		t.Fatal(err)
	}
	if from.Project != "Alpha" || from.Provider != "claude" || to.Project != "Beta" || to.Provider != "codex" {
		t.Fatalf("resolved identities = %+v %+v", from, to)
	}
}

func TestResolveMatrixPairIdentityKeepsNativeSessionCompatibility(t *testing.T) {
	nodes := []sessiongraph.Node{
		{ID: "matrix-claude", SessionID: "claude-1", Project: "Alpha", Source: "claude"},
		{ID: "matrix-codex", SessionID: "codex-1", Project: "Beta", Source: "codex"},
	}
	from, to, err := resolveMatrixPairIdentity(nodes, "claude-1", "codex-1")
	if err != nil {
		t.Fatal(err)
	}
	if from.Project != "Alpha" || to.Project != "Beta" {
		t.Fatalf("resolved identities = %+v %+v", from, to)
	}
}

func TestResolveMatrixPairIdentityRejectsMissingAndAmbiguousSession(t *testing.T) {
	nodes := []sessiongraph.Node{
		{ID: "matrix-a", SessionID: "same", Project: "Alpha", Source: "claude"},
		{ID: "matrix-b", SessionID: "same", Project: "Beta", Source: "codex"},
		{ID: "matrix-other", SessionID: "other", Project: "Gamma", Source: "gemini"},
	}
	if _, _, err := resolveMatrixPairIdentity(nodes, "missing", "other"); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Fatalf("missing error = %v", err)
	}
	if _, _, err := resolveMatrixPairIdentity(nodes, "same", "other"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous error = %v", err)
	}
}

func TestResolveMatrixLabelBatchUsesCurrentCandidateFeatures(t *testing.T) {
	g := sessiongraph.Graph{
		Nodes: []sessiongraph.Node{
			{ID: "a", Project: "Alpha", Source: "claude", Model: "opus"},
			{ID: "b", Project: "Beta", Source: "codex", Model: "gpt"},
			{ID: "c", Project: "Gamma", Source: "gemini", Model: "gemini"},
		},
		Edges:       []sessiongraph.Edge{{Parent: "a", Child: "c", Kind: "similar", Weight: .61}},
		ReviewPairs: []sessiongraph.ReviewPair{{From: "a", To: "b", Similarity: .12}},
	}
	batch, err := resolveMatrixLabelBatch(g, nil, []matrixBatchJudgment{
		{From: "b", To: "a", Label: "unrelated"},
		{From: "a", To: "c", Label: "related"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch) != 2 || batch[0].Features.Similarity != .12 || !batch[0].Features.CrossProvider || batch[0].Related {
		t.Fatalf("server-derived review feedback = %+v", batch)
	}
	if batch[1].Features.Similarity != .61 || !batch[1].Related {
		t.Fatalf("server-derived edge feedback = %+v", batch[1])
	}
	if _, err := resolveMatrixLabelBatch(g, nil, []matrixBatchJudgment{
		{From: "a", To: "b", Label: "related"},
		{From: "b", To: "a", Label: "unrelated"},
	}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate batch error = %v", err)
	}
	if _, err := resolveMatrixLabelBatch(g, nil, []matrixBatchJudgment{{From: "a", To: "missing", Label: "related"}}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale batch error = %v", err)
	}
}

func TestResolveMatrixReviewPackRequiresCompleteHumanDecisions(t *testing.T) {
	g := sessiongraph.Graph{
		Nodes: []sessiongraph.Node{
			{ID: "a", Project: "Alpha", Source: "claude", Title: "Audit objective", Model: "opus"},
			{ID: "b", Project: "Beta", Source: "codex", Title: "Audit evidence", Model: "gpt"},
			{ID: "c", Project: "Gamma", Source: "gemini", Title: "Release criteria", Model: "gemini"},
		},
		Edges: []sessiongraph.Edge{
			{Parent: "a", Child: "b", Kind: "similar", Weight: .51},
			{Parent: "a", Child: "c", Kind: "similar", Weight: .42},
			{Parent: "b", Child: "c", Kind: "similar", Weight: .61},
		},
	}
	candidates := sessiongraph.BuildLabelQueue(g, nil, sessiongraph.DefaultLabelReviewPackSize)
	pack := sessiongraph.NewLabelReviewPack(candidates, false)
	request := matrixReviewPackSubmission{
		PackID: pack.ID, FeatureRevision: pack.FeatureRevision,
		CandidateCount: pack.CandidateCount,
	}
	for i, candidate := range candidates {
		label := "related"
		if i == 1 {
			label = "skip"
		} else if i == 2 {
			label = "unrelated"
		}
		request.Decisions = append(request.Decisions, matrixBatchJudgment{
			CandidateID: candidate.ID, From: candidate.From, To: candidate.To, Label: label,
		})
	}
	batch, gotPack, skipped, err := resolveMatrixReviewPack(g, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	if gotPack.ID != pack.ID || len(batch) != 2 || skipped != 1 || !batch[0].Related || batch[1].Related {
		t.Fatalf("resolved review pack = pack %+v batch %+v skipped %d", gotPack, batch, skipped)
	}

	incomplete := request
	incomplete.Decisions = incomplete.Decisions[:2]
	if _, _, _, err := resolveMatrixReviewPack(g, nil, incomplete); err == nil || !strings.Contains(err.Error(), "every candidate") {
		t.Fatalf("incomplete review pack error = %v", err)
	}
}

func TestResolveMatrixReviewPackRefusesStaleFeatureAndEvidence(t *testing.T) {
	g := sessiongraph.Graph{
		Nodes: []sessiongraph.Node{
			{ID: "a", Project: "Alpha", Source: "claude", Title: "Audit objective"},
			{ID: "b", Project: "Beta", Source: "codex", Title: "Audit evidence"},
		},
		Edges: []sessiongraph.Edge{{Parent: "a", Child: "b", Kind: "similar", Weight: .51}},
	}
	candidates := sessiongraph.BuildLabelQueue(g, nil, sessiongraph.DefaultLabelReviewPackSize)
	pack := sessiongraph.NewLabelReviewPack(candidates, false)
	request := matrixReviewPackSubmission{
		PackID: pack.ID, FeatureRevision: pack.FeatureRevision, CandidateCount: 1,
		Decisions: []matrixBatchJudgment{{
			CandidateID: candidates[0].ID, From: candidates[0].From, To: candidates[0].To, Label: "related",
		}},
	}
	wrongRevision := request
	wrongRevision.FeatureRevision = "matrix-link-features-old"
	if _, _, _, err := resolveMatrixReviewPack(g, nil, wrongRevision); err == nil || !strings.Contains(err.Error(), "features changed") {
		t.Fatalf("feature revision error = %v", err)
	}
	changed := g
	changed.Nodes = append([]sessiongraph.Node(nil), g.Nodes...)
	changed.Nodes[0].Title = "Different objective"
	if _, _, _, err := resolveMatrixReviewPack(changed, nil, request); err == nil || !strings.Contains(err.Error(), "evidence changed") {
		t.Fatalf("evidence change error = %v", err)
	}
	reversed := request
	reversed.Decisions = append([]matrixBatchJudgment(nil), request.Decisions...)
	reversed.Decisions[0].From, reversed.Decisions[0].To = reversed.Decisions[0].To, reversed.Decisions[0].From
	if _, _, _, err := resolveMatrixReviewPack(g, nil, reversed); err == nil || !strings.Contains(err.Error(), "mismatched") {
		t.Fatalf("pair reversal error = %v", err)
	}
}
