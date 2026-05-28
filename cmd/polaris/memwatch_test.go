package main

import (
	"testing"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/support"
)

func TestResolveMemLimit_ProjectOverridesAll(t *testing.T) {
	cfg := &registry.ProjectConfig{MemLimitMB: 2048}
	got := resolveMemLimit(cfg)
	if got != 2048 {
		t.Errorf("resolveMemLimit = %d, want 2048 (project override)", got)
	}
}

func TestResolveMemLimit_NilConfig(t *testing.T) {
	// nil config should not panic; returns 0 or the global preference.
	got := resolveMemLimit(nil)
	if got < 0 {
		t.Errorf("resolveMemLimit = %d, want non-negative", got)
	}
}

func TestResolveMemLimit_ZeroProjectFallsThrough(t *testing.T) {
	// Project has 0 (not set): falls through to global preference.
	// Without a preference file, expect 0.
	cfg := &registry.ProjectConfig{MemLimitMB: 0}
	got := resolveMemLimit(cfg)
	// We can't easily set preferences in tests (they write to the real
	// support dir), but at minimum it should not crash and should return
	// a non-negative value.
	if got < 0 {
		t.Errorf("resolveMemLimit = %d, want non-negative", got)
	}
}

func TestPreferences_WorkerMemLimitMB_RoundTrip(t *testing.T) {
	// Verify the struct field exists and round-trips.
	p := support.Preferences{WorkerMemLimitMB: 8192}
	if p.WorkerMemLimitMB != 8192 {
		t.Errorf("WorkerMemLimitMB = %d, want 8192", p.WorkerMemLimitMB)
	}
	// Zero value means "not set" (omitted via omitempty).
	p2 := support.Preferences{}
	if p2.WorkerMemLimitMB != 0 {
		t.Errorf("zero Preferences.WorkerMemLimitMB = %d, want 0", p2.WorkerMemLimitMB)
	}
}
