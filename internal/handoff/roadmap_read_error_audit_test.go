package handoff

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditHandoffMalformedRoadmapIsUnknown(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}
	got := buildCurrentState(dir)
	if got.Status != StatusUnknown || !strings.Contains(got.Detail, "decode") {
		t.Errorf("malformed roadmap reads as empty: %+v", got)
	}
}

func TestAuditHandoffKnownAbsentAndCurrentRoadmaps(t *testing.T) {
	dir := t.TempDir()
	if got := buildCurrentState(dir); got.Status != StatusEmpty {
		t.Error("known missing roadmap is not empty")
	}
	body := "name=\"fixture\"\n[[mission]]\nid=\"m-11111111\"\ntitle=\"known current Mission\"\nstatus=\"now\"\n"
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if got := buildCurrentState(dir); got.Status != StatusOK || got.Mission != "known current Mission" {
		t.Errorf("healthy roadmap changed: %+v", got)
	}
}
