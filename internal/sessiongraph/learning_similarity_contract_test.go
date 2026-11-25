package sessiongraph

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

const similarityContractRefusal = "training corpus contains a label with invalid similarity"

func similarityContractUnchanged(t *testing.T, before, after []LinkFeedback) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatal("corpus inspection changed input length")
	}
	for i := range before {
		a, b := before[i], after[i]
		if math.Float64bits(a.Features.Similarity) != math.Float64bits(b.Features.Similarity) {
			t.Error("corpus inspection changed supplied similarity bits")
		}
		// NaN is intentionally not equal to itself. Compare every other field
		// normally after separately witnessing the exact supplied float bits.
		a.Features.Similarity, b.Features.Similarity = 0, 0
		if !reflect.DeepEqual(a, b) {
			t.Error("corpus inspection changed supplied provenance/features")
		}
	}
}

func similarityContractHealthy(t *testing.T, rows []LinkFeedback) {
	t.Helper()
	status := assertFeatureEpochCounts(t, rows)
	if err := ValidateTrainingCorpus(rows); err != nil || !status.Ready || status.BlockedReason != "" {
		t.Fatal("INVALID_FIXTURE: literal current corpus is not qualified")
	}
}

func TestTrainingCorpusSimilarityHealthyEndpoints(t *testing.T) {
	cases := []struct {
		name  string
		value float64
	}{{"zero", 0}, {"one", 1}, {"midpoint", .5}, {"negative_zero", math.Copysign(0, -1)}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := featureEpochQualifiedCorpus()
			similarityContractHealthy(t, rows)
			rows[len(rows)-1].Features.Similarity = tc.value
			before := append([]LinkFeedback(nil), rows...)
			similarityContractHealthy(t, rows)
			if err := validateLinkFeedback(rows[len(rows)-1]); err != nil {
				t.Error("existing writer rejected healthy finite endpoint")
			}
			similarityContractUnchanged(t, before, rows)
		})
	}
}

func TestTrainingCorpusSimilarityRefusesUnsupportedFiniteValues(t *testing.T) {
	cases := []struct {
		name  string
		value float64
	}{{"below_zero", -.001}, {"above_one", 1.001}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := featureEpochQualifiedCorpus()
			similarityContractHealthy(t, rows)
			rows[len(rows)-1].Features.Similarity = tc.value
			before := append([]LinkFeedback(nil), rows...)
			// This old writer refusal establishes the already-existing numeric domain.
			if err := validateLinkFeedback(rows[len(rows)-1]); err == nil || err.Error() != "matrix feedback similarity must be between 0 and 1" {
				t.Fatal("INVALID_FIXTURE: writer did not refuse the invalid supplied finite value")
			}
			err := ValidateTrainingCorpus(rows)
			status := assertFeatureEpochCounts(t, rows)
			if err == nil || err.Error() != similarityContractRefusal || status.Ready || status.BlockedReason != similarityContractRefusal {
				t.Error("SIMILARITY_CORPUS_ADMISSION_MISSING: invalid finite similarity admitted or not categorically disclosed")
			}
			similarityContractUnchanged(t, before, rows)
		})
	}
}

func TestTrainingCorpusSimilarityNonfinitePureInputs(t *testing.T) {
	cases := []struct {
		name  string
		value float64
	}{{"nan", math.NaN()}, {"positive_infinity", math.Inf(1)}, {"negative_infinity", math.Inf(-1)}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := featureEpochQualifiedCorpus()
			similarityContractHealthy(t, rows)
			rows[len(rows)-1].Features.Similarity = tc.value
			before := append([]LinkFeedback(nil), rows...)
			err := ValidateTrainingCorpus(rows)
			status := assertFeatureEpochCounts(t, rows)
			if err == nil || err.Error() != similarityContractRefusal || status.Ready || status.BlockedReason != similarityContractRefusal {
				t.Error("SIMILARITY_CORPUS_ADMISSION_MISSING: nonfinite pure input admitted or not categorically disclosed")
			}
			similarityContractUnchanged(t, before, rows)
		})
	}
}

func TestTrainingCorpusSimilarityExistingRefusalsRemain(t *testing.T) {
	const missing = "training corpus contains a label without project/provider/feature provenance"
	const pair = "training corpus contains an invalid or duplicate session pair"
	const epoch = "training corpus contains a label with an unsupported feature revision"
	cases := []struct {
		name     string
		mutate   func([]LinkFeedback) []LinkFeedback
		want     string
		contains bool
	}{
		{"too_few", func(r []LinkFeedback) []LinkFeedback { return r[:119] }, "need at least 120 labels; have 119", false},
		{"missing_from", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].From = ""; return r }, pair, false},
		{"missing_to", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].To = ""; return r }, pair, false},
		{"same_pair", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].To = r[len(r)-1].From; return r }, pair, false},
		{"duplicate_pair", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1] = r[0]; return r }, pair, false},
		{"reverse_duplicate", func(r []LinkFeedback) []LinkFeedback {
			r[len(r)-1] = r[0]
			x := &r[len(r)-1]
			x.From, x.To = x.To, x.From
			x.FromProject, x.ToProject = x.ToProject, x.FromProject
			x.FromProvider, x.ToProvider = x.ToProvider, x.FromProvider
			return r
		}, pair, false},
		{"missing_project", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].FromProject = ""; return r }, missing, false},
		{"missing_provider", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].ToProvider = ""; return r }, missing, false},
		{"missing_revision", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].FeatureRevision = ""; return r }, missing, false},
		{"held_out", func(r []LinkFeedback) []LinkFeedback { r[len(r)-1].FromProject = "kEyStOnE"; return r }, "the reserved project is held for external transfer evaluation and cannot enter training", false},
		{"provider_feature_disagrees", func(r []LinkFeedback) []LinkFeedback {
			r[len(r)-1].Features.CrossProvider = !r[len(r)-1].Features.CrossProvider
			return r
		}, "training corpus provider provenance disagrees with its cross-provider feature", false},
		{"project_coverage", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].FromProject = fmt.Sprintf("SyntheticProject-%d", i%7)
				r[i].ToProject = r[i].FromProject
			}
			return r
		}, "need at least 8 projects; have 7", false},
		{"provider_coverage", func(r []LinkFeedback) []LinkFeedback {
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
		{"cross_coverage", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].ToProvider = r[i].FromProvider
				r[i].Features.CrossProvider = false
			}
			return r
		}, "need at least 30 cross-provider labels; have 0", false},
		{"class_balance", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].Related = true
			}
			return r
		}, "related and unrelated labels must each represent at least 40% of the corpus", false},
		{"project_contribution", func(r []LinkFeedback) []LinkFeedback {
			for i := 0; i < 40; i++ {
				r[i].FromProject = "SyntheticProject-0"
				r[i].ToProject = "SyntheticProject-0"
			}
			return r
		}, "maximum is 25%", true},
		{"unsupported_all", func(r []LinkFeedback) []LinkFeedback {
			for i := range r {
				r[i].FeatureRevision = "synthetic-unknown-epoch-canary"
			}
			return r
		}, epoch, false},
		{"unsupported_mixed", func(r []LinkFeedback) []LinkFeedback {
			r[len(r)-1].FeatureRevision = "synthetic-unknown-epoch-canary"
			return r
		}, epoch, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := featureEpochQualifiedCorpus()
			similarityContractHealthy(t, rows)
			rows = tc.mutate(rows)
			rows[0].Features.Similarity = 1.001
			before := append([]LinkFeedback(nil), rows...)
			err := ValidateTrainingCorpus(rows)
			status := InspectTrainingCorpus(rows)
			if err == nil {
				t.Error("prior corpus refusal disappeared")
			} else if tc.contains {
				if !strings.Contains(err.Error(), tc.want) {
					t.Error("prior corpus refusal reason changed")
				}
			} else if err.Error() != tc.want {
				t.Error("prior corpus refusal reason changed")
			}
			if status.Ready || status.BlockedReason == "" || (err != nil && status.BlockedReason != err.Error()) {
				t.Error("inspector did not retain the prior refusal")
			}
			similarityContractUnchanged(t, before, rows)
		})
	}
}
