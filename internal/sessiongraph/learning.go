package sessiongraph

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/matrixreserve"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	MinimumTrainingLabels      = 120
	MinimumTrainingProjects    = 8
	MinimumTrainingProviders   = 3
	MinimumCrossProviderLabels = 30
	CurrentLinkFeatureRevision = "matrix-link-features-v1"
	DefaultLabelReviewPackSize = 20
)

// LinkFeatures are deliberately interpretable. They are also the stable export
// contract a future message-passing GNN can consume without rewriting operator
// feedback or causal evidence.
type LinkFeatures struct {
	Similarity    float64 `json:"similarity"`
	SharedFile    bool    `json:"shared_file"`
	SharedMission bool    `json:"shared_mission"`
	SameModel     bool    `json:"same_model"`
	CrossProvider bool    `json:"cross_provider"`
	TimeProximity float64 `json:"time_proximity"`
}

type LinkFeedback struct {
	From            string       `json:"from"`
	To              string       `json:"to"`
	FromProject     string       `json:"from_project,omitempty"`
	ToProject       string       `json:"to_project,omitempty"`
	FromProvider    string       `json:"from_provider,omitempty"`
	ToProvider      string       `json:"to_provider,omitempty"`
	FeatureRevision string       `json:"feature_revision,omitempty"`
	Related         bool         `json:"related"`
	Features        LinkFeatures `json:"features"`
	CreatedAt       time.Time    `json:"created_at"`
}

type LearningMetrics struct {
	Labels                       int                          `json:"labels"`
	Holdout                      int                          `json:"holdout"`
	BaselineAccuracy             float64                      `json:"baseline_accuracy"`
	LearnedAccuracy              float64                      `json:"learned_accuracy"`
	BaselineLogLoss              float64                      `json:"baseline_log_loss"`
	LearnedLogLoss               float64                      `json:"learned_log_loss"`
	ProjectFolds                 int                          `json:"project_folds,omitempty"`
	ImprovedFolds                int                          `json:"improved_folds,omitempty"`
	CrossProviderBaselineLogLoss float64                      `json:"cross_provider_baseline_log_loss,omitempty"`
	CrossProviderLearnedLogLoss  float64                      `json:"cross_provider_learned_log_loss,omitempty"`
	Folds                        []ProjectFoldMetrics         `json:"folds,omitempty"`
	Subgroups                    map[string]EvaluationMetrics `json:"subgroups,omitempty"`
}

type EvaluationMetrics struct {
	Examples         int     `json:"examples"`
	BaselineAccuracy float64 `json:"baseline_accuracy"`
	LearnedAccuracy  float64 `json:"learned_accuracy"`
	BaselineLogLoss  float64 `json:"baseline_log_loss"`
	LearnedLogLoss   float64 `json:"learned_log_loss"`
}

type ProjectFoldMetrics struct {
	Project string            `json:"project"`
	Train   int               `json:"train"`
	Holdout int               `json:"holdout"`
	Metrics EvaluationMetrics `json:"metrics"`
}

type LinkModel struct {
	FeatureRevision string          `json:"feature_revision,omitempty"`
	SchemaVersion   int             `json:"schema_version"`
	Version         string          `json:"version"`
	CreatedAt       time.Time       `json:"created_at"`
	Active          bool            `json:"active"`
	Weights         []float64       `json:"weights"`
	Metrics         LearningMetrics `json:"metrics"`
}

type TrainingExample struct {
	LinkFeedback
	Split string `json:"split"`
}

type TrainingDataset struct {
	SchemaVersion int               `json:"schema_version"`
	ExportedAt    time.Time         `json:"exported_at"`
	Evaluation    string            `json:"evaluation"`
	Examples      []TrainingExample `json:"examples"`
}

type TrainingCorpusStatus struct {
	Labels               int    `json:"labels"`
	MinimumLabels        int    `json:"minimum_labels"`
	Projects             int    `json:"projects"`
	MinimumProjects      int    `json:"minimum_projects"`
	Providers            int    `json:"providers"`
	MinimumProviders     int    `json:"minimum_providers"`
	CrossProviderLabels  int    `json:"cross_provider_labels"`
	MinimumCrossProvider int    `json:"minimum_cross_provider_labels"`
	Related              int    `json:"related"`
	Unrelated            int    `json:"unrelated"`
	Evaluation           string `json:"evaluation"`
	Ready                bool   `json:"ready"`
	BlockedReason        string `json:"blocked_reason,omitempty"`
}

type LabelCandidate struct {
	ID           string       `json:"candidate_id"`
	From         string       `json:"from"`
	To           string       `json:"to"`
	FromProject  string       `json:"from_project"`
	ToProject    string       `json:"to_project"`
	FromProvider string       `json:"from_provider"`
	ToProvider   string       `json:"to_provider"`
	FromTitle    string       `json:"from_title,omitempty"`
	ToTitle      string       `json:"to_title,omitempty"`
	Features     LinkFeatures `json:"features"`
	Reasons      []string     `json:"reasons"`
	Source       string       `json:"candidate_source"`
	priority     float64
}

// LabelReviewPack binds one bounded human-review batch to the exact graph
// evidence displayed when it was sampled. The ID is content-free: it is a
// digest over bounded candidate metadata and features, never transcript text.
// A changed feature revision, title, identity, reason, or measured feature
// therefore makes an unfinished pack stale instead of silently relabeling a
// different example.
type LabelReviewPack struct {
	ID                string `json:"id"`
	FeatureRevision   string `json:"feature_revision"`
	CandidateCount    int    `json:"candidate_count"`
	CrossProviderOnly bool   `json:"cross_provider_only"`
}

type LabelQueueOptions struct {
	Limit             int
	CrossProviderOnly bool
}

func NewLabelReviewPack(candidates []LabelCandidate, crossProviderOnly bool) LabelReviewPack {
	type identity struct {
		FeatureRevision   string           `json:"feature_revision"`
		CrossProviderOnly bool             `json:"cross_provider_only"`
		Candidates        []LabelCandidate `json:"candidates"`
	}
	b, _ := json.Marshal(identity{
		FeatureRevision:   CurrentLinkFeatureRevision,
		CrossProviderOnly: crossProviderOnly,
		Candidates:        candidates,
	})
	h := sha256.Sum256(b)
	return LabelReviewPack{
		ID:                "matrix-pack-" + hex.EncodeToString(h[:12]),
		FeatureRevision:   CurrentLinkFeatureRevision,
		CandidateCount:    len(candidates),
		CrossProviderOnly: crossProviderOnly,
	}
}

func labelCandidateID(candidate LabelCandidate) string {
	candidate.ID = ""
	candidate.priority = 0
	b, _ := json.Marshal(struct {
		FeatureRevision string         `json:"feature_revision"`
		Candidate       LabelCandidate `json:"candidate"`
	}{CurrentLinkFeatureRevision, candidate})
	h := sha256.Sum256(b)
	return "matrix-pair-" + hex.EncodeToString(h[:12])
}

func feedbackPath() string { return support.Path("matrix_feedback.jsonl") }
func modelPath() string    { return support.Path("matrix_link_model.json") }

func validateLinkFeedback(f LinkFeedback) error {
	if f.From == "" || f.To == "" || f.From == f.To {
		return errors.New("matrix feedback needs two distinct session ids")
	}
	if f.FromProject == "" || f.ToProject == "" || f.FromProvider == "" || f.ToProvider == "" {
		return errors.New("matrix feedback needs graph-resolved project and provider provenance")
	}
	if f.FeatureRevision == "" {
		return errors.New("matrix feedback needs a feature revision")
	}
	if f.Features.Similarity < 0 || f.Features.Similarity > 1 {
		return errors.New("matrix feedback similarity must be between 0 and 1")
	}
	return nil
}

func RecordLinkFeedback(f LinkFeedback) error {
	return RecordLinkFeedbackBatch([]LinkFeedback{f})
}

// RecordLinkFeedbackBatch validates every judgment before taking the ledger
// lock, then publishes the entire batch with one atomic replacement. A stale
// or malformed row therefore cannot leave an unnoticed partial batch.
func RecordLinkFeedbackBatch(batch []LinkFeedback) error {
	if len(batch) == 0 {
		return errors.New("matrix feedback batch is empty")
	}
	if len(batch) > 40 {
		return errors.New("matrix feedback batch exceeds 40 judgments")
	}
	now := time.Now().UTC()
	seen := map[string]bool{}
	lines := make([][]byte, 0, len(batch))
	for _, item := range batch {
		item = normalizeFeedback(item)
		if err := validateLinkFeedback(item); err != nil {
			return err
		}
		key := feedbackPairKey(item)
		if seen[key] {
			return errors.New("matrix feedback batch contains a duplicate pair")
		}
		seen[key] = true
		if item.CreatedAt.IsZero() {
			item.CreatedAt = now
		}
		b, err := json.Marshal(item)
		if err != nil {
			return err
		}
		lines = append(lines, b)
	}

	path := feedbackPath()
	release, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	all := store.SplitLines(existing)
	all = append(all, lines...)
	if len(all) > 5000 {
		all = all[len(all)-5000:]
	}
	var out []byte
	for _, line := range all {
		out = append(out, line...)
		out = append(out, '\n')
	}
	return store.WriteAtomic(path, out, 0o600)
}

func LoadLinkFeedback() ([]LinkFeedback, error) {
	f, err := os.Open(feedbackPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []LinkFeedback
	positions := map[string]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var item LinkFeedback
		if json.Unmarshal(sc.Bytes(), &item) == nil {
			item = normalizeFeedback(item)
			key := feedbackPairKey(item)
			if i, ok := positions[key]; ok {
				out[i] = item // append-only ledger; the newest judgment wins
			} else {
				positions[key] = len(out)
				out = append(out, item)
			}
		}
	}
	return out, sc.Err()
}

func normalizeFeedback(f LinkFeedback) LinkFeedback {
	if f.To < f.From {
		f.From, f.To = f.To, f.From
		f.FromProject, f.ToProject = f.ToProject, f.FromProject
		f.FromProvider, f.ToProvider = f.ToProvider, f.FromProvider
	}
	return f
}

func feedbackPairKey(f LinkFeedback) string { return f.From + "\x00" + f.To }

func featureVector(f LinkFeatures) []float64 {
	b := func(v bool) float64 {
		if v {
			return 1
		}
		return 0
	}
	return []float64{1, f.Similarity, b(f.SharedFile), b(f.SharedMission), b(f.SameModel), b(f.CrossProvider), f.TimeProximity}
}

func sigmoid(z float64) float64 {
	if z > 30 {
		return 1
	}
	if z < -30 {
		return 0
	}
	return 1 / (1 + math.Exp(-z))
}

func (m LinkModel) Score(f LinkFeatures) float64 {
	x := featureVector(f)
	var z float64
	for i := range x {
		if i < len(m.Weights) {
			z += x[i] * m.Weights[i]
		}
	}
	return sigmoid(z)
}

func ExportTrainingDataset(path string, all []LinkFeedback) (TrainingDataset, error) {
	if path == "" {
		return TrainingDataset{}, errors.New("Matrix dataset export needs a path")
	}
	d := TrainingDataset{SchemaVersion: 2, ExportedAt: time.Now().UTC(), Evaluation: "leave-one-project-out"}
	for _, item := range all {
		d.Examples = append(d.Examples, TrainingExample{LinkFeedback: normalizeFeedback(item), Split: "grouped"})
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return d, err
	}
	if err := store.WriteAtomic(path, append(b, '\n'), 0o600); err != nil {
		return d, err
	}
	return d, nil
}

func TrainLinkModel(all []LinkFeedback) (LinkModel, error) {
	if err := ValidateTrainingCorpus(all); err != nil {
		return LinkModel{}, err
	}
	m := fitLinkModel(all)
	metrics, err := evaluateProjectGrouped(all)
	if err != nil {
		return LinkModel{}, err
	}
	m.Metrics = metrics
	m.Metrics.Labels = len(all)
	if m.Metrics.LearnedLogLoss >= m.Metrics.BaselineLogLoss {
		return m, fmt.Errorf("learned scorer did not lower project-held-out log loss")
	}
	if m.Metrics.LearnedAccuracy < m.Metrics.BaselineAccuracy {
		return m, fmt.Errorf("learned scorer reduced project-held-out accuracy")
	}
	if m.Metrics.ImprovedFolds*4 < m.Metrics.ProjectFolds*3 {
		return m, fmt.Errorf("learned scorer improved %d/%d project folds; need at least 75%%", m.Metrics.ImprovedFolds, m.Metrics.ProjectFolds)
	}
	if m.Metrics.CrossProviderLearnedLogLoss > m.Metrics.CrossProviderBaselineLogLoss+0.05 {
		return m, fmt.Errorf("learned scorer regressed cross-provider log loss by more than 0.05")
	}
	b, _ := json.Marshal(struct {
		Weights []float64
		Metrics LearningMetrics
	}{m.Weights, m.Metrics})
	h := sha256.Sum256(b)
	m.Version = "matrix-link-" + hex.EncodeToString(h[:6])
	m.Active = true
	return m, nil
}

func fitLinkModel(all []LinkFeedback) LinkModel {
	w := make([]float64, 7)
	for epoch := 0; epoch < 500; epoch++ {
		grad := make([]float64, len(w))
		for _, item := range all {
			x := featureVector(item.Features)
			y := 0.0
			if item.Related {
				y = 1
			}
			var z float64
			for i := range w {
				z += w[i] * x[i]
			}
			err := sigmoid(z) - y
			for i := range w {
				grad[i] += err*x[i] + 0.001*w[i]
			}
		}
		for i := range w {
			w[i] -= 0.15 * grad[i] / float64(len(all))
		}
	}
	return LinkModel{SchemaVersion: 2, FeatureRevision: CurrentLinkFeatureRevision, CreatedAt: time.Now().UTC(), Weights: w}
}

func ValidateTrainingCorpus(all []LinkFeedback) error {
	if len(all) < MinimumTrainingLabels {
		return fmt.Errorf("need at least %d labels; have %d", MinimumTrainingLabels, len(all))
	}
	projects, providers, contributions := map[string]bool{}, map[string]bool{}, map[string]int{}
	related, crossProvider := 0, 0
	unsupportedFeatureRevision := false
	invalidSimilarity := false
	seen := map[string]bool{}
	reserved := matrixreserve.Name()
	for _, raw := range all {
		item := normalizeFeedback(raw)
		if item.From == "" || item.To == "" || item.From == item.To || seen[feedbackPairKey(item)] {
			return errors.New("training corpus contains an invalid or duplicate session pair")
		}
		seen[feedbackPairKey(item)] = true
		if item.FromProject == "" || item.ToProject == "" || item.FromProvider == "" || item.ToProvider == "" || item.FeatureRevision == "" {
			return errors.New("training corpus contains a label without project/provider/feature provenance")
		}
		if item.FeatureRevision != CurrentLinkFeatureRevision {
			unsupportedFeatureRevision = true
		}
		if math.IsNaN(item.Features.Similarity) || math.IsInf(item.Features.Similarity, 0) || item.Features.Similarity < 0 || item.Features.Similarity > 1 {
			invalidSimilarity = true
		}
		if reserved != "" && (strings.EqualFold(item.FromProject, reserved) || strings.EqualFold(item.ToProject, reserved)) {
			return errors.New(matrixreserve.RefusalText)
		}
		projects[item.FromProject], projects[item.ToProject] = true, true
		providers[item.FromProvider], providers[item.ToProvider] = true, true
		contributions[item.FromProject]++
		if item.ToProject != item.FromProject {
			contributions[item.ToProject]++
		}
		if item.Related {
			related++
		}
		observedCrossProvider := item.FromProvider != item.ToProvider
		if item.Features.CrossProvider != observedCrossProvider {
			return errors.New("training corpus provider provenance disagrees with its cross-provider feature")
		}
		if observedCrossProvider {
			crossProvider++
		}
	}
	if len(projects) < MinimumTrainingProjects {
		return fmt.Errorf("need at least %d projects; have %d", MinimumTrainingProjects, len(projects))
	}
	if len(providers) < MinimumTrainingProviders {
		return fmt.Errorf("need at least %d providers; have %d", MinimumTrainingProviders, len(providers))
	}
	if crossProvider < MinimumCrossProviderLabels {
		return fmt.Errorf("need at least %d cross-provider labels; have %d", MinimumCrossProviderLabels, crossProvider)
	}
	if related*10 < len(all)*4 || (len(all)-related)*10 < len(all)*4 {
		return errors.New("related and unrelated labels must each represent at least 40% of the corpus")
	}
	for project, count := range contributions {
		if count*4 > len(all) {
			return fmt.Errorf("project %s contributes %d/%d labels; maximum is 25%%", project, count, len(all))
		}
	}
	if unsupportedFeatureRevision {
		return errors.New("training corpus contains a label with an unsupported feature revision")
	}
	// Persisted rows can bypass the writer. Refuse the corpus without dropping
	// rows, rewriting history or changing any pre-existing refusal priority.
	if invalidSimilarity {
		return errors.New("training corpus contains a label with invalid similarity")
	}
	return nil
}

func InspectTrainingCorpus(all []LinkFeedback) TrainingCorpusStatus {
	status := TrainingCorpusStatus{
		Labels: len(all), MinimumLabels: MinimumTrainingLabels,
		MinimumProjects: MinimumTrainingProjects, MinimumProviders: MinimumTrainingProviders,
		MinimumCrossProvider: MinimumCrossProviderLabels, Evaluation: "leave-one-project-out",
	}
	projects, providers := map[string]bool{}, map[string]bool{}
	for _, item := range all {
		if item.FromProject != "" {
			projects[item.FromProject] = true
		}
		if item.ToProject != "" {
			projects[item.ToProject] = true
		}
		if item.FromProvider != "" {
			providers[item.FromProvider] = true
		}
		if item.ToProvider != "" {
			providers[item.ToProvider] = true
		}
		if item.FromProvider != "" && item.ToProvider != "" && item.FromProvider != item.ToProvider {
			status.CrossProviderLabels++
		}
		if item.Related {
			status.Related++
		} else {
			status.Unrelated++
		}
	}
	status.Projects, status.Providers = len(projects), len(providers)
	if err := ValidateTrainingCorpus(all); err != nil {
		status.BlockedReason = err.Error()
	} else {
		status.Ready = true
	}
	return status
}

// BuildLabelQueue turns the existing Matrix into a bounded review queue. It
// never reads transcript text: titles and features are already-bounded graph
// metadata. The seeded hash term preserves exploration while keeping output
// byte-stable for a fixed graph and feedback ledger.
func BuildLabelQueue(g Graph, feedback []LinkFeedback, limit int) []LabelCandidate {
	return BuildLabelQueueWithOptions(g, feedback, LabelQueueOptions{Limit: limit})
}

func BuildLabelQueueWithOptions(g Graph, feedback []LinkFeedback, options LabelQueueOptions) []LabelCandidate {
	limit := options.Limit
	if limit <= 0 {
		limit = 40
	}
	nodes := map[string]Node{}
	for _, node := range g.Nodes {
		nodes[node.ID] = node
	}
	labeled, projectLabels, providerLabels := map[string]bool{}, map[string]int{}, map[string]int{}
	for _, item := range feedback {
		item = normalizeFeedback(item)
		labeled[feedbackPairKey(item)] = true
		projectLabels[item.FromProject]++
		if item.ToProject != item.FromProject {
			projectLabels[item.ToProject]++
		}
		providerLabels[item.FromProvider]++
		if item.ToProvider != item.FromProvider {
			providerLabels[item.ToProvider]++
		}
	}
	type scoredPair struct {
		from, to   string
		similarity float64
		source     string
	}
	var pairs []scoredPair
	for _, edge := range g.Edges {
		if edge.Kind != "similar" {
			continue
		}
		similarity := edge.Weight
		if edge.ScoreSource != "" {
			similarity = edge.BaselineWeight
		}
		pairs = append(pairs, scoredPair{from: edge.Parent, to: edge.Child, similarity: similarity, source: "similar_edge"})
	}
	if options.CrossProviderOnly {
		for _, pair := range g.ReviewPairs {
			pairs = append(pairs, scoredPair{from: pair.From, to: pair.To, similarity: pair.Similarity, source: "measured_below_threshold"})
		}
	}

	candidates := make([]LabelCandidate, 0)
	seenCandidates := map[string]bool{}
	reserved := matrixreserve.Name()
	for _, pair := range pairs {
		a, aok := nodes[pair.from]
		b, bok := nodes[pair.to]
		if !aok || !bok || a.Project == "" || b.Project == "" || a.Source == "" || b.Source == "" {
			continue
		}
		if reserved != "" && (strings.EqualFold(a.Project, reserved) || strings.EqualFold(b.Project, reserved)) {
			continue
		}
		from, to := a, b
		if to.ID < from.ID {
			from, to = to, from
		}
		pairKey := from.ID + "\x00" + to.ID
		if labeled[pairKey] || seenCandidates[pairKey] {
			continue
		}
		seenCandidates[pairKey] = true
		similarity := pair.similarity
		features := FeaturesForPair(g, from.ID, to.ID, similarity)
		if options.CrossProviderOnly && !features.CrossProvider {
			continue
		}
		var reasons []string
		priority := 0.0
		if projectLabels[from.Project] == 0 || projectLabels[to.Project] == 0 {
			reasons = append(reasons, "new project coverage")
			priority += 4
		}
		if providerLabels[from.Source] == 0 || providerLabels[to.Source] == 0 {
			reasons = append(reasons, "new provider coverage")
			priority += 3
		}
		if features.CrossProvider {
			reasons = append(reasons, "cross-provider coverage")
			priority += 2
		}
		if pair.source == "measured_below_threshold" {
			reasons = append(reasons, "measured below graph threshold")
		}
		uncertainty := 1 - math.Min(1, math.Abs(similarity-.5)*2)
		if uncertainty >= .6 {
			reasons = append(reasons, "uncertain baseline")
		}
		priority += uncertainty * 2
		h := sha256.Sum256([]byte(from.ID + "\x00" + to.ID))
		priority += float64(h[0]) / 1024 // deterministic exploration tie-break
		if len(reasons) == 0 {
			reasons = append(reasons, "seeded exploration")
		}
		candidate := LabelCandidate{
			From: from.ID, To: to.ID, FromProject: from.Project, ToProject: to.Project,
			FromProvider: from.Source, ToProvider: to.Source, FromTitle: from.Title, ToTitle: to.Title,
			Features: features, Reasons: reasons, Source: pair.source, priority: priority,
		}
		candidate.ID = labelCandidateID(candidate)
		candidates = append(candidates, candidate)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority > candidates[j].priority
		}
		return candidates[i].From+"\x00"+candidates[i].To < candidates[j].From+"\x00"+candidates[j].To
	})
	if len(candidates) <= limit {
		return candidates
	}
	// First pass caps any one project at 25% of the queue. A second pass fills
	// sparse inventories without silently returning fewer than requested.
	capPerProject := (limit + 3) / 4
	counts, selected := map[string]int{}, make([]LabelCandidate, 0, limit)
	used := map[string]bool{}
	for _, candidate := range candidates {
		if len(selected) == limit {
			break
		}
		if counts[candidate.FromProject] >= capPerProject || counts[candidate.ToProject] >= capPerProject {
			continue
		}
		selected = append(selected, candidate)
		used[candidate.From+"\x00"+candidate.To] = true
		counts[candidate.FromProject]++
		if candidate.ToProject != candidate.FromProject {
			counts[candidate.ToProject]++
		}
	}
	for _, candidate := range candidates {
		if len(selected) == limit {
			break
		}
		if used[candidate.From+"\x00"+candidate.To] {
			continue
		}
		selected = append(selected, candidate)
	}
	return selected
}

func evaluateProjectGrouped(all []LinkFeedback) (LearningMetrics, error) {
	projects := map[string]bool{}
	for _, item := range all {
		projects[item.FromProject], projects[item.ToProject] = true, true
	}
	names := make([]string, 0, len(projects))
	for project := range projects {
		names = append(names, project)
	}
	sort.Strings(names)
	out := LearningMetrics{Subgroups: map[string]EvaluationMetrics{}}
	for _, project := range names {
		var train, holdout []LinkFeedback
		for _, item := range all {
			if item.FromProject == project || item.ToProject == project {
				holdout = append(holdout, item)
			} else {
				train = append(train, item)
			}
		}
		if len(train) == 0 || len(holdout) == 0 {
			continue
		}
		foldModel := fitLinkModel(train)
		fold := evaluate(foldModel, holdout)
		out.BaselineAccuracy += fold.BaselineAccuracy
		out.LearnedAccuracy += fold.LearnedAccuracy
		out.BaselineLogLoss += fold.BaselineLogLoss
		out.LearnedLogLoss += fold.LearnedLogLoss
		out.Holdout += len(holdout)
		out.ProjectFolds++
		if fold.LearnedLogLoss < fold.BaselineLogLoss {
			out.ImprovedFolds++
		}
		out.Folds = append(out.Folds, ProjectFoldMetrics{Project: project, Train: len(train), Holdout: len(holdout), Metrics: evaluationMetrics(fold, len(holdout))})
		groups := map[string]func(LinkFeedback) bool{
			"related":        func(item LinkFeedback) bool { return item.Related },
			"unrelated":      func(item LinkFeedback) bool { return !item.Related },
			"same_provider":  func(item LinkFeedback) bool { return item.FromProvider == item.ToProvider },
			"cross_provider": func(item LinkFeedback) bool { return item.FromProvider != item.ToProvider },
		}
		for name, include := range groups {
			var subset []LinkFeedback
			for _, item := range holdout {
				if include(item) {
					subset = append(subset, item)
				}
			}
			if len(subset) > 0 {
				out.Subgroups[name] = accumulateEvaluation(out.Subgroups[name], evaluate(foldModel, subset), len(subset))
			}
		}
	}
	if out.ProjectFolds < MinimumTrainingProjects {
		return out, fmt.Errorf("need %d evaluable project folds; have %d", MinimumTrainingProjects, out.ProjectFolds)
	}
	n := float64(out.ProjectFolds)
	out.BaselineAccuracy /= n
	out.LearnedAccuracy /= n
	out.BaselineLogLoss /= n
	out.LearnedLogLoss /= n
	for name, metrics := range out.Subgroups {
		out.Subgroups[name] = finalizeEvaluation(metrics)
	}
	if cross, ok := out.Subgroups["cross_provider"]; ok {
		out.CrossProviderBaselineLogLoss = cross.BaselineLogLoss
		out.CrossProviderLearnedLogLoss = cross.LearnedLogLoss
	}
	return out, nil
}

func evaluationMetrics(m LearningMetrics, examples int) EvaluationMetrics {
	return EvaluationMetrics{Examples: examples, BaselineAccuracy: m.BaselineAccuracy, LearnedAccuracy: m.LearnedAccuracy,
		BaselineLogLoss: m.BaselineLogLoss, LearnedLogLoss: m.LearnedLogLoss}
}

// accumulateEvaluation stores weighted sums until finalizeEvaluation divides
// them. This keeps subgroup results example-weighted even when project folds
// have different sizes.
func accumulateEvaluation(total EvaluationMetrics, m LearningMetrics, examples int) EvaluationMetrics {
	total.Examples += examples
	total.BaselineAccuracy += m.BaselineAccuracy * float64(examples)
	total.LearnedAccuracy += m.LearnedAccuracy * float64(examples)
	total.BaselineLogLoss += m.BaselineLogLoss * float64(examples)
	total.LearnedLogLoss += m.LearnedLogLoss * float64(examples)
	return total
}

func finalizeEvaluation(m EvaluationMetrics) EvaluationMetrics {
	if m.Examples == 0 {
		return m
	}
	n := float64(m.Examples)
	m.BaselineAccuracy /= n
	m.LearnedAccuracy /= n
	m.BaselineLogLoss /= n
	m.LearnedLogLoss /= n
	return m
}

func evaluate(m LinkModel, set []LinkFeedback) LearningMetrics {
	var learnedOK, baseOK int
	var ll, bl float64
	for _, item := range set {
		y := 0.0
		if item.Related {
			y = 1
		}
		p := m.Score(item.Features)
		base := item.Features.Similarity
		if item.Features.SharedFile || item.Features.SharedMission {
			base = math.Max(base, 0.75)
		}
		if (p >= .5) == item.Related {
			learnedOK++
		}
		if (base >= .5) == item.Related {
			baseOK++
		}
		clip := func(v float64) float64 { return math.Max(.000001, math.Min(.999999, v)) }
		p, base = clip(p), clip(base)
		ll += -(y*math.Log(p) + (1-y)*math.Log(1-p))
		bl += -(y*math.Log(base) + (1-y)*math.Log(1-base))
	}
	n := math.Max(1, float64(len(set)))
	return LearningMetrics{BaselineAccuracy: float64(baseOK) / n, LearnedAccuracy: float64(learnedOK) / n, BaselineLogLoss: bl / n, LearnedLogLoss: ll / n}
}

// validateActiveLinkModel admits only the current feature contract for serving.
// Inactive legacy artifacts remain readable and can be explicitly rolled back
// without inventing provenance or migrating their weights.
func validateActiveLinkModel(m LinkModel) error {
	if !m.Active {
		return nil
	}
	if m.SchemaVersion != 2 {
		return errors.New("matrix active model has an incompatible schema version")
	}
	if m.FeatureRevision != CurrentLinkFeatureRevision {
		return errors.New("matrix active model has an incompatible feature revision")
	}
	if len(m.Weights) != len(featureVector(LinkFeatures{})) {
		return errors.New("matrix active model has an incompatible weight dimension")
	}
	for _, weight := range m.Weights {
		if math.IsNaN(weight) || math.IsInf(weight, 0) {
			return errors.New("matrix active model has a nonfinite weight")
		}
	}
	if m.Version == "" || m.Version != strings.TrimSpace(m.Version) || strings.IndexFunc(m.Version, unicode.IsControl) >= 0 {
		return errors.New("matrix active model has an unusable version")
	}
	return nil
}

func SaveLinkModel(m LinkModel) error {
	if err := validateActiveLinkModel(m); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(modelPath(), append(b, '\n'), 0o600)
}
func LoadLinkModel() (LinkModel, error) {
	m, err := readLinkModel()
	if err != nil {
		return m, err
	}
	return m, validateActiveLinkModel(m)
}

// readLinkModel decodes without granting serving admission. Rollback must be
// able to deactivate an incompatible artifact while retaining its evidence.
func readLinkModel() (LinkModel, error) {
	var m LinkModel
	b, err := os.ReadFile(modelPath())
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	return m, err
}
func RollbackLinkModel() error {
	m, err := readLinkModel()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	m.Active = false
	return SaveLinkModel(m)
}

func FeaturesForPair(g Graph, from, to string, similarity float64) LinkFeatures {
	nodes := map[string]Node{}
	refs := map[string]map[string]bool{}
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	for _, e := range g.Evidence {
		if e.Kind != "file" && e.Kind != "mission" {
			continue
		}
		if refs[e.Session] == nil {
			refs[e.Session] = map[string]bool{}
		}
		refs[e.Session][e.Kind+"\x00"+e.ID] = true
	}
	shared := func(kind string) bool {
		for key := range refs[from] {
			if len(key) > len(kind) && key[:len(kind)] == kind && refs[to][key] {
				return true
			}
		}
		return false
	}
	a, b := nodes[from], nodes[to]
	return LinkFeatures{Similarity: similarity, SharedFile: shared("file"), SharedMission: shared("mission"),
		SameModel: a.Model != "" && a.Model == b.Model, CrossProvider: a.Source != "" && b.Source != "" && a.Source != b.Source}
}

// ApplyActiveModel re-ranks only deterministic similarity candidates. It never
// invents lineage or evidence and preserves the baseline score for rollback and
// explanation.
func ApplyActiveModel(g *Graph) {
	if g == nil {
		return
	}
	m, err := LoadLinkModel()
	if err != nil || !m.Active {
		return
	}
	for i := range g.Edges {
		e := &g.Edges[i]
		if e.Kind != "similar" {
			continue
		}
		e.BaselineWeight = e.Weight
		e.Weight = math.Round(m.Score(FeaturesForPair(*g, e.Parent, e.Child, e.Weight))*100) / 100
		e.ScoreSource = "learned:" + m.Version
	}
}
