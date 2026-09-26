package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestResolveMatrixPairIdentityUsesObservedSessionProvenance(t *testing.T) {
	data := []sessiongraph.SessionData{
		{ID: "claude-1", Project: "Alpha", Source: "claude"},
		{ID: "codex-1", Project: "Beta", Source: "codex"},
	}
	from, to, err := resolveMatrixPairIdentity(data, "claude-1", "codex-1")
	if err != nil {
		t.Fatal(err)
	}
	if from.Project != "Alpha" || from.Provider != "claude" || to.Project != "Beta" || to.Provider != "codex" {
		t.Fatalf("resolved identities = %+v %+v", from, to)
	}
}

func TestResolveMatrixPairIdentityRejectsMissingAndAmbiguousSession(t *testing.T) {
	data := []sessiongraph.SessionData{
		{ID: "same", Project: "Alpha", Source: "claude"},
		{ID: "same", Project: "Beta", Source: "codex"},
		{ID: "other", Project: "Gamma", Source: "gemini"},
	}
	if _, _, err := resolveMatrixPairIdentity(data, "missing", "other"); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Fatalf("missing error = %v", err)
	}
	if _, _, err := resolveMatrixPairIdentity(data, "same", "other"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous error = %v", err)
	}
}
