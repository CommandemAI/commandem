package ownereye

import (
	"encoding/json"
	"strings"
	"testing"
)

// Each input has exactly one age leaf: an unrelated negative sibling cannot
// make a missing non-finite-duration detector look successful.
func TestScanSentinelsNonFiniteAgeUnits(t *testing.T) {
	units := []string{"ns", "us", "µs", "μs", "ms", "s", "m", "h"}
	keys := []string{"age", "wait_age", "started_ago", "elapsed_ms", "duration_seconds", "request_elapsed"}
	for tokenIndex, token := range []string{"NaN", "Inf", "+Inf", "-Inf"} {
		for unitIndex, unit := range units {
			t.Run(token+"_"+unit, func(t *testing.T) {
				key := keys[(tokenIndex+unitIndex)%len(keys)]
				path := "runs[0]." + key
				got := scanOneAgeFixture(t, map[string]any{"runs": []any{map[string]any{key: token + unit}}})
				if len(got) != 1 || got[0].Status != StatusFail {
					t.Fatalf("NONFINITE_AGE_CONTRACT: isolated %s=%q must fail: %+v", path, token+unit, got)
				}
				hits, ok := got[0].Evidence["hits"].([]string)
				if !ok || len(hits) != 1 || !strings.HasPrefix(hits[0], path+" = ") || !strings.HasSuffix(hits[0], "(non-finite)") {
					t.Errorf("NONFINITE_AGE_CAUSE: exactly the isolated age must be classified non-finite: %+v", got[0])
				}
			})
		}
	}
}

func TestScanSentinelsNonFiniteAgeControls(t *testing.T) {
	cases := []struct {
		name string
		data map[string]any
		fail bool
	}{
		{"negative_numeric_only", map[string]any{"age_seconds": -42}, true},
		{"negative_duration_only", map[string]any{"age": "-2h"}, true},
		{"sane_duration", map[string]any{"age": "2h"}, false},
		{"sane_numeric", map[string]any{"age_seconds": 42}, false},
		{"zero_duration", map[string]any{"age": "0s"}, false},
		{"zero_numeric", map[string]any{"age_ms": 0}, false},
		{"non_age_nan_unit_name", map[string]any{"name": "NaNh"}, false},
		{"non_age_inf_unit_title", map[string]any{"title": "Infh"}, false},
		{"non_age_signed_inf_name", map[string]any{"name": "+Infms"}, false},
		{"non_age_nan_words", map[string]any{"project": "NaN analytics"}, false},
		{"non_age_inf_words", map[string]any{"name": "Infrastructure"}, false},
		{"age_nan_word_suffix", map[string]any{"age": "NaNoseconds"}, false},
		{"age_inf_word_suffix", map[string]any{"age": "Infinity"}, false},
		{"age_unsupported_unit_suffix", map[string]any{"age": "NaNwatts"}, false},
	}
	for _, unit := range []string{"ns", "us", "µs", "μs", "ms", "s", "m", "h"} {
		cases = append(cases, struct {
			name string
			data map[string]any
			fail bool
		}{"finite_" + unit, map[string]any{"age": "2" + unit}, false})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := scanOneAgeFixture(t, tc.data)
			if len(got) != 1 {
				t.Fatalf("one surface must produce one finding: %+v", got)
			}
			want := StatusPass
			if tc.fail {
				want = StatusFail
			}
			if got[0].Status != want {
				t.Errorf("independent healthy/negative control want %s: %+v", want, got[0])
			}
		})
	}
}

func scanOneAgeFixture(t *testing.T, value map[string]any) []Finding {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil || !json.Valid(raw) {
		t.Fatal("INVALID fixture: synthetic age did not produce valid JSON")
	}
	return ScanSentinels([]SurfaceJSON{{Surface: "synthetic-age", JSON: raw}})
}
