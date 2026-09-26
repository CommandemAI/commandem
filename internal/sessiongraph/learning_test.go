package sessiongraph

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestTrainLinkModelRequiresLabelsAndBeatsBaseline(t *testing.T) {
	if _, err := TrainLinkModel(trainingFeedback(MinimumTrainingLabels - 1)); err == nil {
		t.Fatal("insufficient labels should refuse activation")
	}
	feedback := trainingFeedback(MinimumTrainingLabels)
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
	if model.Metrics.ProjectFolds != MinimumTrainingProjects || model.Metrics.ImprovedFolds != MinimumTrainingProjects {
		t.Fatalf("project folds = %d improved=%d", model.Metrics.ProjectFolds, model.Metrics.ImprovedFolds)
	}
	if len(model.Metrics.Folds) != MinimumTrainingProjects {
		t.Fatalf("fold reports = %d", len(model.Metrics.Folds))
	}
	for _, name := range []string{"related", "unrelated", "same_provider", "cross_provider"} {
		if model.Metrics.Subgroups[name].Examples == 0 {
			t.Fatalf("missing subgroup %q: %+v", name, model.Metrics.Subgroups)
		}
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
	items := trainingFeedback(25)
	dataset, err := ExportTrainingDataset(path, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(dataset.Examples) != len(items) {
		t.Fatalf("examples=%d", len(dataset.Examples))
	}
	for _, item := range dataset.Examples {
		if item.Split != "grouped" {
			t.Fatalf("split=%q", item.Split)
		}
	}
	if dataset.SchemaVersion != 2 || dataset.Evaluation != "leave-one-project-out" {
		t.Fatalf("dataset contract = %+v", dataset)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}

func TestFeedbackDeduplicatesReversePairAndKeepsNewestJudgment(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	first := LinkFeedback{
		From: "a", To: "b", FromProject: "Alpha", ToProject: "Beta",
		FromProvider: "claude", ToProvider: "codex", FeatureRevision: CurrentLinkFeatureRevision,
		Related: true, Features: LinkFeatures{CrossProvider: true},
	}
	if err := RecordLinkFeedback(first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.From, second.To = second.To, second.From
	second.FromProject, second.ToProject = second.ToProject, second.FromProject
	second.FromProvider, second.ToProvider = second.ToProvider, second.FromProvider
	second.Related = false
	if err := RecordLinkFeedback(second); err != nil {
		t.Fatal(err)
	}
	got, err := LoadLinkFeedback()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].From != "a" || got[0].To != "b" || got[0].Related {
		t.Fatalf("deduped feedback = %+v", got)
	}
}

func TestTrainingCorpusRejectsCardemAndMissingProvenance(t *testing.T) {
	items := trainingFeedback(MinimumTrainingLabels)
	items[0].FromProject = "Project3"
	if err := ValidateTrainingCorpus(items); err == nil {
		t.Fatal("Project3 contamination should be rejected")
	}
	items = trainingFeedback(MinimumTrainingLabels)
	items[0].FromProvider = ""
	if err := ValidateTrainingCorpus(items); err == nil {
		t.Fatal("missing provenance should be rejected")
	}
}

func TestBuildLabelQueueIsDeterministicDiverseAndExcludesCardem(t *testing.T) {
	g := Graph{Nodes: []Node{
		{ID: "a1", Project: "Alpha", Source: "claude", Title: "alpha one"},
		{ID: "a2", Project: "Alpha", Source: "codex", Title: "alpha two"},
		{ID: "b1", Project: "Beta", Source: "gemini", Title: "beta"},
		{ID: "c1", Project: "Project3", Source: "claude", Title: "reserved"},
	}, Edges: []Edge{
		{Parent: "a1", Child: "a2", Kind: "similar", Weight: .51},
		{Parent: "a1", Child: "b1", Kind: "similar", Weight: .9},
		{Parent: "a2", Child: "b1", Kind: "similar", Weight: .4},
		{Parent: "a1", Child: "c1", Kind: "similar", Weight: .5},
	}}
	feedback := []LinkFeedback{{From: "b1", To: "a2", FromProject: "Beta", ToProject: "Alpha"}}
	first := BuildLabelQueue(g, feedback, 10)
	second := BuildLabelQueue(g, feedback, 10)
	if len(first) != 2 || fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatalf("queue not stable or filtered: first=%+v second=%+v", first, second)
	}
	for _, item := range first {
		if item.FromProject == "Project3" || item.ToProject == "Project3" || (item.From == "a2" && item.To == "b1") {
			t.Fatalf("excluded pair returned: %+v", item)
		}
		if len(item.Reasons) == 0 {
			t.Fatalf("candidate has no sampling reason: %+v", item)
		}
	}
	if first[0].From != "a1" || first[0].To != "a2" || !first[0].Features.CrossProvider {
		t.Fatalf("uncertain cross-provider pair should rank first: %+v", first)
	}
}

func trainingFeedback(n int) []LinkFeedback {
	providers := []string{"claude", "codex", "gemini"}
	items := make([]LinkFeedback, 0, n)
	for i := 0; i < n; i++ {
		related := i%2 == 0
		project := fmt.Sprintf("Project-%d", i%MinimumTrainingProjects)
		fromProvider := providers[i%len(providers)]
		toProvider := fromProvider
		if related {
			toProvider = providers[(i+1)%len(providers)]
		}
		items = append(items, LinkFeedback{
			From: fmt.Sprintf("a-%03d", i), To: fmt.Sprintf("b-%03d", i),
			FromProject: project, ToProject: project,
			FromProvider: fromProvider, ToProvider: toProvider,
			FeatureRevision: CurrentLinkFeatureRevision, Related: related,
			// Similarity predicts every pair as related. SharedFile carries the
			// portable signal that grouped evaluation should learn.
			Features: LinkFeatures{Similarity: 0.6, SharedFile: related, CrossProvider: fromProvider != toProvider},
		})
	}
	return items
}
