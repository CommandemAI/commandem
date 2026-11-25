package sessiongraph

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// This fixture is synthetic and pure. No fitting, ledger I/O, provider, or
// model activation is needed to qualify corpus feature-revision admission.
func featureEpochQualifiedCorpus() []LinkFeedback {
	providers := []string{"claude", "codex", "gemini"}
	rows := make([]LinkFeedback, 120)
	for i := range rows {
		from := providers[i%len(providers)]
		to := from
		if i%2 == 0 {
			to = providers[(i+1)%len(providers)]
		}
		project := fmt.Sprintf("SyntheticProject-%d", i%8)
		rows[i] = LinkFeedback{
			From: fmt.Sprintf("synthetic-a-%03d", i), To: fmt.Sprintf("synthetic-b-%03d", i),
			FromProject: project, ToProject: project,
			FromProvider: from, ToProvider: to,
			FeatureRevision: CurrentLinkFeatureRevision,
			Related:         i%2 == 0,
			Features:        LinkFeatures{Similarity: 0.6, SharedFile: i%2 == 0, CrossProvider: from != to},
		}
	}
	return rows
}

func assertFeatureEpochCounts(t *testing.T, rows []LinkFeedback) TrainingCorpusStatus {
	t.Helper()
	status := InspectTrainingCorpus(rows)
	if status.Labels != 120 || status.Projects != 8 || status.Providers != 3 ||
		status.CrossProviderLabels != 60 || status.Related != 60 || status.Unrelated != 60 {
		t.Fatalf("invalid qualification fixture counts: %+v", status)
	}
	return status
}

func TestTrainingCorpusFeatureEpochCurrentHealthy(t *testing.T) {
	rows := featureEpochQualifiedCorpus()
	before := append([]LinkFeedback(nil), rows...)
	status := assertFeatureEpochCounts(t, rows)
	if !status.Ready || status.BlockedReason != "" {
		t.Fatalf("current qualified corpus must remain ready: %+v", status)
	}
	if err := ValidateTrainingCorpus(rows); err != nil {
		t.Fatalf("current qualified corpus refused: %v", err)
	}
	if !reflect.DeepEqual(rows, before) {
		t.Fatal("pure corpus validation/inspection mutated its input")
	}
}

func TestTrainingCorpusFeatureEpochRefusesUnsupported(t *testing.T) {
	const want = "training corpus contains a label with an unsupported feature revision"
	// These are synthetic incompatible values, not claims about real released epochs.
	const old = "synthetic-prior-feature-epoch-canary"
	const future = "synthetic-future-feature-epoch-canary"
	cases := []struct {
		name     string
		revision string
		mixed    bool
	}{
		{"old_only", old, false},
		{"mixed_current_old", old, true},
		{"future_only", future, false},
		{"mixed_current_future", future, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := featureEpochQualifiedCorpus()
			if err := ValidateTrainingCorpus(rows); err != nil {
				t.Fatalf("healthy precondition failed before epoch-only mutation: %v", err)
			}
			for i := range rows {
				if !tc.mixed || i == len(rows)-1 {
					rows[i].FeatureRevision = tc.revision
				}
			}
			before := append([]LinkFeedback(nil), rows...)
			status := assertFeatureEpochCounts(t, rows)
			err := ValidateTrainingCorpus(rows)
			if err == nil {
				t.Error("UNSUPPORTED_FEATURE_EPOCH_ACCEPTED: otherwise qualified old/mixed corpus must refuse")
			} else if err.Error() != want {
				t.Errorf("refusal = %q; want categorical %q", err.Error(), want)
			}
			if status.Ready || status.BlockedReason != want {
				t.Errorf("inspection must report the same categorical refusal: ready=%v reason=%q", status.Ready, status.BlockedReason)
			}
			if err != nil && strings.Contains(err.Error(), tc.revision) {
				t.Error("raw unsupported revision canary leaked into refusal")
			}
			if !reflect.DeepEqual(rows, before) {
				t.Error("refused corpus validation/inspection mutated its input")
			}
		})
	}
}

func TestTrainingCorpusFeatureEpochExistingGatesRemain(t *testing.T) {
	const missing = "training corpus contains a label without project/provider/feature provenance"
	const duplicate = "training corpus contains an invalid or duplicate session pair"
	cases := []struct {
		name     string
		mutate   func([]LinkFeedback) []LinkFeedback
		want     string
		contains bool
	}{
		{"too_few_labels", func(r []LinkFeedback) []LinkFeedback { return r[:119] }, "need at least 120 labels; have 119", false},
		{"missing_revision", func(r []LinkFeedback) []LinkFeedback { r[0].FeatureRevision = ""; return r }, missing, false},
		{"missing_project", func(r []LinkFeedback) []LinkFeedback { r[0].FromProject = ""; return r }, missing, false},
		{"missing_provider", func(r []LinkFeedback) []LinkFeedback { r[0].FromProvider = ""; return r }, missing, false},
		{"keystone", func(r []LinkFeedback) []LinkFeedback { r[0].FromProject = "kEyStOnE"; return r }, "the reserved project is held for external transfer evaluation and cannot enter training", false},
		{"duplicate_pair", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1] = r[0]; return r }, duplicate, false},
		{"reverse_duplicate_pair", func(r []LinkFeedback) []LinkFeedback {
			r[len(r)-1] = r[0]
			x := &r[len(r)-1]
			x.From, x.To = x.To, x.From
			x.FromProject, x.ToProject = x.ToProject, x.FromProject
			x.FromProvider, x.ToProvider = x.ToProvider, x.FromProvider
			return r
		}, duplicate, false},
		{"cross_provider_provenance", func(r []LinkFeedback) []LinkFeedback {
			r[0].Features.CrossProvider = !r[0].Features.CrossProvider
			return r
		}, "training corpus provider provenance disagrees with its cross-provider feature", false},
		{"too_few_projects", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].FromProject = fmt.Sprintf("SyntheticProject-%d", i%7)
				r[i].ToProject = r[i].FromProject
			}
			return r
		}, "need at least 8 projects; have 7", false},
		{"too_few_providers", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				if r[i].FromProvider == "gemini" {
					r[i].FromProvider = "claude"
				}
				if r[i].ToProvider == "gemini" {
					r[i].ToProvider = "claude"
				}
				r[i].Features.CrossProvider = r[i].FromProvider != r[i].ToProvider
			}
			return r
		}, "need at least 3 providers; have 2", false},
		{"too_few_cross_provider", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].ToProvider = r[i].FromProvider
				r[i].Features.CrossProvider = false
			}
			return r
		}, "need at least 30 cross-provider labels; have 0", false},
		{"class_imbalance", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].Related = true
			}
			return r
		}, "related and unrelated labels must each represent at least 40% of the corpus", false},
		{"project_dominance", func(r []LinkFeedback) []LinkFeedback {
			for i := 0; i < 40; i++ {
				r[i].FromProject = "SyntheticProject-0"
				r[i].ToProject = "SyntheticProject-0"
			}
			return r
		}, "maximum is 25%", true},
	}
	// The new epoch refusal is intentionally lowest priority: preserve the
	// existing diagnostic even when an unsupported row appears earlier.
	cases = append(cases,
		struct {
			name     string
			mutate   func([]LinkFeedback) []LinkFeedback
			want     string
			contains bool
		}{
			"unsupported_then_missing_provenance", func(r []LinkFeedback) []LinkFeedback {
				r[0].FeatureRevision = "synthetic-old-canary"
				r[len(r)-1].FromProject = ""
				return r
			}, missing, false},
		struct {
			name     string
			mutate   func([]LinkFeedback) []LinkFeedback
			want     string
			contains bool
		}{
			"unsupported_then_keystone", func(r []LinkFeedback) []LinkFeedback {
				r[0].FeatureRevision = "synthetic-old-canary"
				r[len(r)-1].FromProject = "Keystone"
				return r
			}, "the reserved project is held for external transfer evaluation and cannot enter training", false},
		struct {
			name     string
			mutate   func([]LinkFeedback) []LinkFeedback
			want     string
			contains bool
		}{
			"unsupported_and_global_coverage", func(r []LinkFeedback) []LinkFeedback {
				r[0].FeatureRevision = "synthetic-old-canary"
				for i := range r {
					r[i].ToProvider = r[i].FromProvider
					r[i].Features.CrossProvider = false
				}
				return r
			}, "need at least 30 cross-provider labels; have 0", false},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := featureEpochQualifiedCorpus()
			if err := ValidateTrainingCorpus(rows); err != nil {
				t.Fatalf("healthy precondition: %v", err)
			}
			rows = tc.mutate(rows)
			before := append([]LinkFeedback(nil), rows...)
			err := ValidateTrainingCorpus(rows)
			if err == nil {
				t.Fatal("existing corpus gate unexpectedly admitted invalid fixture")
			}
			if (!tc.contains && err.Error() != tc.want) || (tc.contains && !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("existing refusal = %q; want %q (contains=%v)", err.Error(), tc.want, tc.contains)
			}
			if !reflect.DeepEqual(rows, before) {
				t.Error("existing gate mutated input")
			}
		})
	}
}
