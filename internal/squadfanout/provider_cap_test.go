package squadfanout

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlanValidatesProviderPoolSizes(t *testing.T) {
	for _, tc := range []struct {
		provider   string
		configured int
		slices     int
		wantCap    int
	}{
		{"codex", 0, 8, 8},
		{"codex", 12, 9, 8},
		{"claude", 12, 5, 4},
		{"codex", 2, 3, 2},
	} {
		t.Run(fmt.Sprintf("%s/%d/%d", tc.provider, tc.configured, tc.slices), func(t *testing.T) {
			plan := Plan{SchemaVersion: SchemaVersion, Title: "Fixture fanout", Mission: "fixture"}
			for n := 1; n <= tc.slices; n++ {
				id := fmt.Sprintf("slice-%d", n)
				path := id + ".go"
				plan.Slices = append(plan.Slices, Slice{
					ID: id, Provider: tc.provider, Objective: id, Verify: "go test ./...",
					Paths: []string{path}, Freshness: Freshness{Paths: []string{path}},
				})
			}
			err := plan.Validate(tc.configured)
			if tc.slices <= tc.wantCap {
				if err != nil {
					t.Fatalf("valid plan refused: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("capacity is %d slices", tc.wantCap)) {
				t.Fatalf("over-cap plan returned %v", err)
			}
		})
	}
}
