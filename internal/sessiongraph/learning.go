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
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const MinimumTrainingLabels = 20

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
	From      string       `json:"from"`
	To        string       `json:"to"`
	Related   bool         `json:"related"`
	Features  LinkFeatures `json:"features"`
	CreatedAt time.Time    `json:"created_at"`
}

type LearningMetrics struct {
	Labels           int     `json:"labels"`
	Holdout          int     `json:"holdout"`
	BaselineAccuracy float64 `json:"baseline_accuracy"`
	LearnedAccuracy  float64 `json:"learned_accuracy"`
	BaselineLogLoss  float64 `json:"baseline_log_loss"`
	LearnedLogLoss   float64 `json:"learned_log_loss"`
}

type LinkModel struct {
	SchemaVersion int             `json:"schema_version"`
	Version       string          `json:"version"`
	CreatedAt     time.Time       `json:"created_at"`
	Active        bool            `json:"active"`
	Weights       []float64       `json:"weights"`
	Metrics       LearningMetrics `json:"metrics"`
}

type TrainingExample struct {
	LinkFeedback
	Split string `json:"split"`
}

type TrainingDataset struct {
	SchemaVersion int               `json:"schema_version"`
	ExportedAt    time.Time         `json:"exported_at"`
	Examples      []TrainingExample `json:"examples"`
}

func feedbackPath() string { return support.Path("matrix_feedback.jsonl") }
func modelPath() string    { return support.Path("matrix_link_model.json") }

func RecordLinkFeedback(f LinkFeedback) error {
	if f.From == "" || f.To == "" || f.From == f.To {
		return errors.New("matrix feedback needs two distinct session ids")
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(feedbackPath(), b, 0o600, 5000)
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
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var item LinkFeedback
		if json.Unmarshal(sc.Bytes(), &item) == nil {
			out = append(out, item)
		}
	}
	return out, sc.Err()
}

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

func splitFeedback(all []LinkFeedback) (train, holdout []LinkFeedback) {
	for _, item := range all {
		h := sha256.Sum256([]byte(item.From + "\x00" + item.To))
		if int(h[0])%5 == 0 {
			holdout = append(holdout, item)
		} else {
			train = append(train, item)
		}
	}
	if len(holdout) < 4 {
		sorted := append([]LinkFeedback(nil), all...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].From+sorted[i].To < sorted[j].From+sorted[j].To })
		n := len(sorted) / 5
		if n < 4 {
			n = 4
		}
		if n >= len(sorted) {
			n = len(sorted) - 1
		}
		holdout, train = sorted[:n], sorted[n:]
	}
	return train, holdout
}

func ExportTrainingDataset(path string, all []LinkFeedback) (TrainingDataset, error) {
	if path == "" {
		return TrainingDataset{}, errors.New("Matrix dataset export needs a path")
	}
	train, holdout := splitFeedback(all)
	d := TrainingDataset{SchemaVersion: 1, ExportedAt: time.Now().UTC()}
	for _, item := range train {
		d.Examples = append(d.Examples, TrainingExample{LinkFeedback: item, Split: "train"})
	}
	for _, item := range holdout {
		d.Examples = append(d.Examples, TrainingExample{LinkFeedback: item, Split: "holdout"})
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
	if len(all) < MinimumTrainingLabels {
		return LinkModel{}, fmt.Errorf("need at least %d labels; have %d", MinimumTrainingLabels, len(all))
	}
	train, holdout := splitFeedback(all)
	w := make([]float64, 7)
	for epoch := 0; epoch < 500; epoch++ {
		grad := make([]float64, len(w))
		for _, item := range train {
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
			w[i] -= 0.15 * grad[i] / float64(len(train))
		}
	}
	m := LinkModel{SchemaVersion: 1, CreatedAt: time.Now().UTC(), Weights: w}
	m.Metrics = evaluate(m, holdout)
	m.Metrics.Labels, m.Metrics.Holdout = len(all), len(holdout)
	if m.Metrics.LearnedAccuracy < m.Metrics.BaselineAccuracy ||
		(m.Metrics.LearnedAccuracy == m.Metrics.BaselineAccuracy && m.Metrics.LearnedLogLoss >= m.Metrics.BaselineLogLoss) {
		return m, fmt.Errorf("learned scorer did not beat deterministic baseline on holdout")
	}
	b, _ := json.Marshal(struct {
		Weights []float64
		Metrics LearningMetrics
	}{w, m.Metrics})
	h := sha256.Sum256(b)
	m.Version = "matrix-link-" + hex.EncodeToString(h[:6])
	m.Active = true
	return m, nil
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

func SaveLinkModel(m LinkModel) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(modelPath(), append(b, '\n'), 0o600)
}
func LoadLinkModel() (LinkModel, error) {
	var m LinkModel
	b, err := os.ReadFile(modelPath())
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	return m, err
}
func RollbackLinkModel() error {
	m, err := LoadLinkModel()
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
