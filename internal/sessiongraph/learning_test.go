package sessiongraph

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/matrixreserve"
)

// The reserved project is local configuration; tests pin a neutral fixture.
func init() { os.Setenv(matrixreserve.EnvVar, "Keystone") }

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
	m := LinkModel{SchemaVersion: 2, FeatureRevision: CurrentLinkFeatureRevision, Version: "fixture-v1", Active: true, Weights: []float64{-1, 3, 0, 0, 0, 0, 0}}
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

func TestRecordLinkFeedbackBatchIsAllOrNothing(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	valid := LinkFeedback{
		From: "a", To: "b", FromProject: "Alpha", ToProject: "Beta",
		FromProvider: "claude", ToProvider: "codex", FeatureRevision: CurrentLinkFeatureRevision,
		Related: true, Features: LinkFeatures{Similarity: .4, CrossProvider: true},
	}
	if err := RecordLinkFeedback(valid); err != nil {
		t.Fatal(err)
	}
	second := valid
	second.From, second.To = "c", "d"
	second.FromProject, second.ToProject = "Gamma", "Delta"
	broken := second
	broken.ToProject = ""
	if err := RecordLinkFeedbackBatch([]LinkFeedback{second, broken}); err == nil {
		t.Fatal("invalid batch should fail before writing")
	}
	got, err := LoadLinkFeedback()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].From != "a" {
		t.Fatalf("partial batch reached ledger: %+v", got)
	}
	if err := RecordLinkFeedbackBatch([]LinkFeedback{second, second}); err == nil {
		t.Fatal("duplicate pair in one batch should fail")
	}
	if err := RecordLinkFeedbackBatch([]LinkFeedback{second}); err != nil {
		t.Fatal(err)
	}
	got, _ = LoadLinkFeedback()
	if len(got) != 2 {
		t.Fatalf("valid atomic batch length = %d", len(got))
	}
}

func TestTrainingCorpusRejectsReservedAndMissingProvenance(t *testing.T) {
	items := trainingFeedback(MinimumTrainingLabels)
	items[0].FromProject = "Keystone"
	if err := ValidateTrainingCorpus(items); err == nil {
		t.Fatal("reserved-project contamination should be rejected")
	}
	items = trainingFeedback(MinimumTrainingLabels)
	items[0].FromProvider = ""
	if err := ValidateTrainingCorpus(items); err == nil {
		t.Fatal("missing provenance should be rejected")
	}
}

func TestBuildLabelQueueIsDeterministicDiverseAndExcludesReserved(t *testing.T) {
	g := Graph{Nodes: []Node{
		{ID: "a1", Project: "Alpha", Source: "claude", Title: "alpha one"},
		{ID: "a2", Project: "Alpha", Source: "codex", Title: "alpha two"},
		{ID: "b1", Project: "Beta", Source: "gemini", Title: "beta"},
		{ID: "c1", Project: "Keystone", Source: "claude", Title: "reserved"},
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
		if item.FromProject == "Keystone" || item.ToProject == "Keystone" || (item.From == "a2" && item.To == "b1") {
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

func TestLabelReviewPackIdentityBindsDisplayedEvidence(t *testing.T) {
	g := Graph{Nodes: []Node{
		{ID: "a", Project: "Alpha", Source: "claude", Title: "Audit objective"},
		{ID: "b", Project: "Beta", Source: "codex", Title: "Audit evidence"},
		{ID: "keystone", Project: "Keystone", Source: "gemini", Title: "Reserved transfer"},
	}, Edges: []Edge{
		{Parent: "b", Child: "a", Kind: "similar", Weight: .51},
		{Parent: "a", Child: "b", Kind: "similar", Weight: .51}, // reverse duplicate
		{Parent: "a", Child: "keystone", Kind: "similar", Weight: .49},
	}}
	candidates := BuildLabelQueue(g, nil, DefaultLabelReviewPackSize)
	if len(candidates) != 1 {
		t.Fatalf("review candidates = %+v", candidates)
	}
	if candidates[0].ID == "" {
		t.Fatal("candidate identity is empty")
	}
	first := NewLabelReviewPack(candidates, false)
	second := NewLabelReviewPack(BuildLabelQueue(g, nil, DefaultLabelReviewPackSize), false)
	if first != second || first.FeatureRevision != CurrentLinkFeatureRevision {
		t.Fatalf("review pack is not stable: first=%+v second=%+v", first, second)
	}
	changed := append([]LabelCandidate(nil), candidates...)
	changed[0].FromTitle = "Different objective"
	changed[0].ID = labelCandidateID(changed[0])
	if changed[0].ID == candidates[0].ID || NewLabelReviewPack(changed, false).ID == first.ID {
		t.Fatal("displayed-evidence change did not stale candidate and pack identities")
	}
}

func TestCrossProviderQueueUsesMeasuredReviewPairsWithoutCreatingEdges(t *testing.T) {
	data := []SessionData{
		{ID: "a", Project: "Alpha", Source: "claude", Summary: "ocean telescope copper", Title: "Ocean"},
		{ID: "b", Project: "Beta", Source: "codex", Summary: "forest violin granite", Title: "Forest"},
		{ID: "c", Project: "Gamma", Source: "gemini", Summary: "desert lantern cobalt", Title: "Desert"},
		{ID: "d", Project: "Delta", Source: "claude", Summary: "harbor piano quartz", Title: "Harbor"},
		{ID: "e", Project: "Epsilon", Source: "codex", Summary: "meadow trumpet silver", Title: "Meadow"},
		{ID: "f", Project: "Zeta", Source: "gemini", Summary: "tundra cello bronze", Title: "Tundra"},
		{ID: "thin", Project: "Eta", Source: "codex", Summary: "hello", Title: "Hello"},
	}
	g := Generate("", data, nil, nil)
	if len(g.ReviewPairs) < 5 {
		t.Fatalf("review pairs = %d, want at least five", len(g.ReviewPairs))
	}
	for _, edge := range g.Edges {
		if edge.Kind == "similar" {
			t.Fatalf("below-threshold review pair became graph edge: %+v", edge)
		}
	}
	for _, pair := range g.ReviewPairs {
		if pair.From == "thin" || pair.To == "thin" {
			t.Fatalf("insufficient-text session entered review pool: %+v", pair)
		}
	}
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "review") || strings.Contains(string(b), "ocean telescope") {
		t.Fatalf("transient review pool leaked into graph JSON: %s", b)
	}

	queue := BuildLabelQueueWithOptions(g, nil, LabelQueueOptions{Limit: 5, CrossProviderOnly: true})
	if len(queue) != 5 {
		t.Fatalf("cross-provider queue = %d, want five: %+v", len(queue), queue)
	}
	for _, item := range queue {
		if !item.Features.CrossProvider || item.Source != "measured_below_threshold" || item.Features.Similarity != 0 {
			t.Fatalf("dishonest review candidate: %+v", item)
		}
	}
	if got := BuildLabelQueue(g, nil, 5); len(got) != 0 {
		t.Fatalf("general queue should remain edge-only, got %+v", got)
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
