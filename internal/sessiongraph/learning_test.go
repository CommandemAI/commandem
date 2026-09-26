package sessiongraph

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestTrainLinkModelRequiresLabelsAndBeatsBaseline(t *testing.T) {
	if _, err := TrainLinkModel(make([]LinkFeedback, MinimumTrainingLabels-1)); err == nil {
		t.Fatal("insufficient labels should refuse activation")
	}
	var feedback []LinkFeedback
	for i := 0; i < 60; i++ {
		related := i%2 == 0
		// Similarity alone is deliberately uninformative; explicit shared-file
		// evidence carries the label. The learned scorer should discover that
		// feature and beat the deterministic similarity baseline on holdout.
		feedback = append(feedback, LinkFeedback{
			From: fmt.Sprintf("a-%02d", i), To: fmt.Sprintf("b-%02d", i), Related: related,
			Features: LinkFeatures{Similarity: 0.6, SharedFile: related},
		})
	}
	model, err := TrainLinkModel(feedback)
	if err != nil {
		t.Fatal(err)
	}
	if !model.Active || model.Version == "" {
		t.Fatalf("model was not activated: %+v", model)
	}
	if model.Metrics.LearnedAccuracy <= model.Metrics.BaselineAccuracy {
		t.Fatalf("learned %.3f did not beat baseline %.3f", model.Metrics.LearnedAccuracy, model.Metrics.BaselineAccuracy)
	}
	if model.Score(LinkFeatures{Similarity: .6, SharedFile: true}) <= model.Score(LinkFeatures{Similarity: .6}) {
		t.Fatal("learned scorer did not rank observed shared-file evidence higher")
	}
}

func TestApplyActiveModelPreservesBaselineAndVersion(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	m := LinkModel{SchemaVersion: 1, Version: "fixture-v1", Active: true, Weights: []float64{-1, 3}}
	if err := SaveLinkModel(m); err != nil {
		t.Fatal(err)
	}
	g := Graph{Nodes: []Node{{ID: "a"}, {ID: "b"}}, Edges: []Edge{{Parent: "a", Child: "b", Kind: "similar", Weight: .7}}}
	ApplyActiveModel(&g)
	if g.Edges[0].BaselineWeight != .7 || g.Edges[0].ScoreSource != "learned:fixture-v1" || g.Edges[0].Weight == .7 {
		t.Fatalf("scored edge = %+v", g.Edges[0])
	}
	if err := RollbackLinkModel(); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadLinkModel()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Active {
		t.Fatal("rollback left model active")
	}
}

func TestExportTrainingDatasetFreezesSplitAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matrix-dataset.json")
	items := make([]LinkFeedback, 25)
	for i := range items {
		items[i] = LinkFeedback{From: fmt.Sprintf("a%d", i), To: fmt.Sprintf("b%d", i)}
	}
	dataset, err := ExportTrainingDataset(path, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(dataset.Examples) != len(items) {
		t.Fatalf("examples=%d", len(dataset.Examples))
	}
	for _, item := range dataset.Examples {
		if item.Split != "train" && item.Split != "holdout" {
			t.Fatalf("split=%q", item.Split)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}
