package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentspec"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

func pinnedClaudeIDs(t *testing.T) []claudesrc.ModelEntry {
	spec, _ := agentspec.Lookup("claude")
	var es []claudesrc.ModelEntry
	for _, o := range spec.Models.Static {
		if strings.HasPrefix(o.ID, "claude-") {
			es = append(es, claudesrc.ModelEntry{ID: o.ID, Section: "main"})
		}
	}
	return es
}

func TestClaudeModelPinsAbsentCacheOmitsRow(t *testing.T) {
	if _, ok := claudeModelPinsDependency(nil); ok {
		t.Fatal("no cache must omit the row")
	}
}

func TestClaudeModelPinsMatchIsOK(t *testing.T) {
	c, ok := claudeModelPinsDependency(pinnedClaudeIDs(t))
	if !ok || c.Status != depOK {
		t.Fatalf("got %+v ok=%v", c, ok)
	}
}

func TestClaudeModelPinsDriftWarnsNeverFails(t *testing.T) {
	es := append(pinnedClaudeIDs(t), claudesrc.ModelEntry{ID: "claude-opus-9-9", Section: "main"})
	es = es[1:] // drop one pin from the cache
	c, ok := claudeModelPinsDependency(es)
	if !ok || c.Status != depWarn || c.Required {
		t.Fatalf("want non-required warn, got %+v", c)
	}
	if !strings.Contains(c.Detail, "claude-opus-9-9") || !strings.Contains(c.Detail, "not in cache") {
		t.Fatalf("detail should name both directions: %q", c.Detail)
	}
}
