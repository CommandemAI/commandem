package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/matrixlearning"
)

func TestCaptureLinkFormatterDisplaysDistinctRelationshipCategories(t *testing.T) {
	links := matrixlearning.InspectionLinks{State: "evaluated",
		Reviewed:  &matrixlearning.InspectionReviewLinkCounts{Consistent: 2, PreparedUnavailable: 3, Conflicting: 4},
		Delivered: &matrixlearning.InspectionDeliveryLinkCounts{Consistent: 5, PreparedUnavailable: 6, ReviewUnavailable: 7, Conflicting: 8}}
	var human strings.Builder
	writeMatrixCaptureLinkIntegrity(&human, links)
	want := "Link integrity: evaluated; reviewed 2 consistent, 3 preparation unavailable, 4 conflicting; delivered 5 consistent, 6 preparation unavailable, 7 review unavailable, 8 conflicting.\n"
	if human.String() != want {
		t.Fatalf("relationship categories mislabeled: %s", human.String())
	}
}

func TestCaptureLinkFormatterUnevaluatedNeverPrintsCountObjects(t *testing.T) {
	links := matrixlearning.InspectionLinks{State: "not_evaluated", Reason: "snapshot_uncoordinated",
		Reviewed:  &matrixlearning.InspectionReviewLinkCounts{Consistent: 11, PreparedUnavailable: 12, Conflicting: 13},
		Delivered: &matrixlearning.InspectionDeliveryLinkCounts{Consistent: 14, PreparedUnavailable: 15, ReviewUnavailable: 16, Conflicting: 17}}
	var human strings.Builder
	writeMatrixCaptureLinkIntegrity(&human, links)
	if human.String() != "Link integrity: not_evaluated (snapshot_uncoordinated).\n" {
		t.Fatalf("unevaluated state fabricated counts: %s", human.String())
	}
}

func TestCaptureLinkFormatterMissingProjectionDoesNotInferZeros(t *testing.T) {
	for _, tc := range []struct {
		name   string
		links  matrixlearning.InspectionLinks
		reason string
	}{
		{"zero", matrixlearning.InspectionLinks{}, "link_evidence_unavailable"},
		{"missing_both", matrixlearning.InspectionLinks{State: "evaluated"}, "link_counts_unavailable"},
		{"missing_reviewed", matrixlearning.InspectionLinks{State: "evaluated", Delivered: &matrixlearning.InspectionDeliveryLinkCounts{}}, "link_counts_unavailable"},
		{"missing_delivered", matrixlearning.InspectionLinks{State: "evaluated", Reviewed: &matrixlearning.InspectionReviewLinkCounts{}}, "link_counts_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var human strings.Builder
			writeMatrixCaptureLinkIntegrity(&human, tc.links)
			want := "Link integrity: not_evaluated (" + tc.reason + ").\n"
			if human.String() != want {
				t.Fatalf("incomplete projection fabricated counts: %s", human.String())
			}
		})
	}
}

func TestCaptureLinkFormatterRealInspectionPreservesJSONOmissionAndLimits(t *testing.T) {
	for _, withLock := range []bool{true, false} {
		t.Run(map[bool]string{true: "evaluated", false: "uncoordinated"}[withLock], func(t *testing.T) {
			report := captureLinkFormatterFixture(t, withLock)
			raw, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Capture struct {
					Store struct {
						Links map[string]json.RawMessage `json:"link_integrity"`
					} `json:"store"`
				} `json:"capture"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			links := decoded.Capture.Store.Links
			if links == nil {
				t.Fatal("link integrity missing from additive JSON projection")
			}
			var state string
			if err := json.Unmarshal(links["state"], &state); err != nil {
				t.Fatal(err)
			}
			_, reviewed := links["reviewed"]
			_, delivered := links["delivered"]
			if withLock {
				if state != "evaluated" || !reviewed || !delivered {
					t.Fatalf("evaluated counts omitted: %s", raw)
				}
			} else {
				if state != "not_evaluated" || reviewed || delivered || len(links["reason"]) == 0 {
					t.Fatalf("unevaluated JSON fabricated relationship counts: %s", raw)
				}
			}
			var human strings.Builder
			writeMatrixCaptureStatus(&human, report)
			if !strings.Contains(human.String(), "Consistency describes retained record links, not authenticated delivery or training readiness.") {
				t.Fatal("missing semantic limit", human.String())
			}
			if !strings.Contains(human.String(), "Observed global envelopes: 1 prepared, 1 reviewed, 1 delivered.") || !strings.Contains(human.String(), "Counts cover the global capture store; a project pattern checks only its current configuration gate.") {
				t.Fatal("existing global count semantics changed", human.String())
			}
			for _, s := range []string{string(raw), human.String()} {
				for _, canary := range []string{"sha256:", "private-source", "private-transition", "private-payload", "private-manifest"} {
					if strings.Contains(s, canary) {
						t.Fatalf("link projection exposed capture identity/content %q", canary)
					}
				}
			}
		})
	}
}
