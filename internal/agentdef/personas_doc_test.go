package agentdef

import (
	"os"
	"strings"
	"testing"
)

// TestAgentTeamPersonaDocBlocksValidate parses every ```toml fenced block in
// docs/agent-team-personas.md (the four owner-approved portable team
// personas: Owner's Eye, Feedback Triager, Release Manager, Research Lead)
// as a commandem.agent definition, through the real codec and validator --
// the same Decode + Validate path a real project instance or template goes
// through. The doc is prose plus drafts, not yet wired to any verb, so this
// is the only thing keeping its TOML honest as the schema evolves.
//
// Red-before: run against an empty persona doc fixture (0 blocks found) --
// the slug-count assertion below fails with "found 0 persona blocks, want
// 4" (confirmed by hand by pointing this test at a temp file containing
// only the "Status" prose paragraph, no fenced blocks).
func TestAgentTeamPersonaDocBlocksValidate(t *testing.T) {
	data, err := os.ReadFile("../../docs/agent-team-personas.md")
	if err != nil {
		t.Fatalf("read docs/agent-team-personas.md: %v", err)
	}
	blocks := extractTOMLFences(string(data))
	wantSlugs := []string{"owners-eye", "feedback-triager", "release-manager", "research-lead"}
	if len(blocks) != len(wantSlugs) {
		t.Fatalf("found %d persona blocks, want %d", len(blocks), len(wantSlugs))
	}
	seen := map[string]bool{}
	for i, block := range blocks {
		def, err := Decode([]byte(block), FormatTOML)
		if err != nil {
			t.Fatalf("persona block %d failed to decode/validate: %v\n%s", i, err, block)
		}
		if err := Validate(def); err != nil {
			t.Fatalf("persona block %d (%s) failed validation: %v", i, def.Slug, err)
		}
		if !IsSlug(def.Slug) {
			t.Fatalf("persona block %d has an invalid slug %q", i, def.Slug)
		}
		if seen[def.Slug] {
			t.Fatalf("persona slug %q appears twice in the doc", def.Slug)
		}
		seen[def.Slug] = true
		if def.Permissions.Policy != "fleet" {
			t.Fatalf("persona %q permissions.policy = %q, want fleet (a persona must never drop the policy floor)", def.Slug, def.Permissions.Policy)
		}
	}
	for _, want := range wantSlugs {
		if !seen[want] {
			t.Fatalf("persona doc is missing the %q persona", want)
		}
	}
}

// extractTOMLFences pulls the content of every ```toml ... ``` fenced code
// block out of a markdown document, in order. It is a narrow doc-test
// helper, not a markdown parser: it looks only for the exact "```toml" /
// "```" fence pair this document uses.
func extractTOMLFences(markdown string) []string {
	var blocks []string
	lines := strings.Split(markdown, "\n")
	inBlock := false
	var current []string
	for _, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		switch {
		case !inBlock && trimmed == "```toml":
			inBlock = true
			current = nil
		case inBlock && trimmed == "```":
			inBlock = false
			blocks = append(blocks, strings.Join(current, "\n"))
		case inBlock:
			current = append(current, line)
		}
	}
	return blocks
}
