package lanecapacity

import (
	"testing"
	"time"
)

func TestWorkbenchCapacityVariesByProvider(t *testing.T) {
	report := Derive(Report{Workbenches: []Pool{
		{Project: "fixture", Provider: "codex", Existing: 4},
		{Project: "fixture", Provider: "claude", Existing: 4},
		{Project: "fixture", Provider: "local", Existing: 3},
		{Project: "restricted", Provider: "codex", Cap: 2, Existing: 1},
	}}, time.Now())
	for _, pool := range report.Workbenches {
		wantCap, wantFree := 4, 4-pool.Existing
		if pool.Provider == "codex" || pool.Provider == "claude" {
			wantCap, wantFree = 8, 8-pool.Existing
		}
		wantProviderCap := wantCap
		if pool.Project == "restricted" {
			wantCap, wantFree = 2, 1
		}
		if pool.Cap != wantCap || pool.Free != wantFree || pool.ProviderCap != wantProviderCap {
			t.Errorf("%s/%s cap/free/provider cap = %d/%d/%d, want %d/%d/%d", pool.Project, pool.Provider,
				pool.Cap, pool.Free, pool.ProviderCap, wantCap, wantFree, wantProviderCap)
		}
	}
}
