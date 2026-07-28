package rules

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

// The smart-group expression contract: conjunction, negation, tag:,
// unknown-predicate-is-false (a typo yields an empty group, loudly).
func TestSmartMatch(t *testing.T) {
	dirty := project.Project{Git: &project.GitStatus{Dirty: true},
		Tags: []string{"client", "Go"}}
	clean := project.Project{Git: &project.GitStatus{}}

	if !SmartMatch(dirty, "dirty") || SmartMatch(clean, "dirty") {
		t.Error("dirty predicate wrong")
	}
	if !SmartMatch(dirty, "dirty tag:client") {
		t.Error("conjunction failed")
	}
	if SmartMatch(dirty, "dirty tag:acme") {
		t.Error("tag mismatch must fail the conjunction")
	}
	if !SmartMatch(clean, "!dirty") {
		t.Error("negation failed")
	}
	if SmartMatch(dirty, "dirtty") {
		t.Error("unknown predicate must be FALSE, not ignored")
	}
	if SmartMatch(dirty, "") {
		t.Error("empty filter matches nothing")
	}
	if !SmartMatch(dirty, "tag:go") {
		t.Error("tag match is case-insensitive")
	}
}
