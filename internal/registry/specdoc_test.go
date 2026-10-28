package registry

import (
	"os"
	"strings"
	"testing"
)

// TestSpecDocumentsDeployCommandAndEnvironments guards two real, convicted
// doc gaps against regressing:
//
//  1. `deploy_command` is a real, working ManifestFields key (consumed by
//     `commandem deploy`, exposed in the app's manifest form) that SPEC.md's
//     field table never mentioned (INVENTORY.md section 3, 2026-10-28).
//  2. The new `[[environment]]` block (staging/production deploy
//     environments) needs the same documentation discipline from day one.
//
// This is deliberately narrower than "every ManifestFields key must appear
// in SPEC.md" -- a real audit found SEVERAL other pre-existing undocumented
// fields (agent, tags, pinned_links, mem_limit_mb, budget_tokens_week,
// limits, roles*) that are out of scope for this change. Closing those is a
// separate, larger doc-debt pass; this test only pins the two fields this
// change is responsible for, so it can't silently regress alongside them.
func TestSpecDocumentsDeployCommandAndEnvironments(t *testing.T) {
	doc, err := os.ReadFile("../../SPEC.md")
	if err != nil {
		t.Skipf("SPEC.md not readable from test cwd: %v", err)
	}
	text := string(doc)

	for _, want := range []string{"deploy_command", "[[environment]]", "rollback_command", "promote_window"} {
		if !strings.Contains(text, want) {
			t.Errorf("SPEC.md field table missing documentation for %q", want)
		}
	}
}
