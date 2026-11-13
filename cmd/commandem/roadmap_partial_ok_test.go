package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// One undecodable manifest elsewhere must not blank a fleet read for a client
// that can read partial results (the 2026-11-12 red-team: the board turned
// exit 1 with a complete payload into an EMPTY board). --partial-ok is that
// client's opt-in: the payload still names the bad project in source_errors,
// stderr still carries the diagnostic, only the exit code differs. The default
// stays non-zero so a script never mistakes a partial read for a full one.
func TestRoadmapFleetReadPartialOKExitsZeroButStillNamesTheBadProject(t *testing.T) {
	bad := roleFixture(t, "")
	healthy := t.TempDir()
	body := "name=\"healthy\"\n[[mission]]\nid=\"m-22222222\"\ntitle=\"readable fixture\"\nstatus=\"now\"\n"
	if err := os.WriteFile(filepath.Join(healthy, registry.ManifestName), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "healthy", WorkingDir: healthy}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, registry.ManifestName), []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"roadmap", "--board", "--json"}, {"roadmap", "--json"}} {
		code, _, _ := roleVerb(t, args...)
		if code == 0 {
			t.Fatalf("%v: default must stay non-zero on a partial read", args)
		}
		code, out, diag := roleVerb(t, append(args, "--partial-ok")...)
		if code != 0 {
			t.Fatalf("%v --partial-ok: code=%d %s %s", args, code, out, diag)
		}
		var payload struct {
			SourceErrors map[string]string `json:"source_errors"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if len(payload.SourceErrors) != 1 {
			t.Fatalf("%v: source_errors must still name the bad project: %v", args, payload.SourceErrors)
		}
		if !strings.Contains(out, "healthy") {
			t.Fatalf("%v: readable project was dropped: %s", args, out)
		}
	}
}
