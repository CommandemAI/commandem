package tomledit

import (
	"strings"
	"testing"
)

// --- section-scoped editing -------------------------------------------------

const manifestFixture = `# my project
name = "demo"
check_command = "go test ./..."

[monitor]
url = "http://localhost:1234"

# >>> commandem roadmap (managed) >>>
[[phase]]
  title = "Ship it"
  status = "now"
# <<< commandem roadmap <<<
`

func lines(s string) []string { return strings.Split(s, "\n") }

// Creating a missing [policy] section must land BEFORE the managed roadmap
// block -- landing inside/after it caused the 36->258 phase-corruption class.
func TestSetKeyInSectionCreatesBeforeManagedBlock(t *testing.T) {
	out := strings.Join(SetKeyInSection(lines(manifestFixture), "policy",
		"ask", `["docker push"]`, "# >>>"), "\n")
	pIdx := strings.Index(out, "[policy]")
	mIdx := strings.Index(out, "# >>> commandem roadmap")
	if pIdx < 0 || mIdx < 0 || pIdx > mIdx {
		t.Fatalf("[policy] must be created before the managed block:\n%s", out)
	}
	if !strings.Contains(out, `ask = ["docker push"]`) {
		t.Fatalf("key missing:\n%s", out)
	}
	// Everything else byte-identical: comments, monitor section, phases.
	for _, want := range []string{"# my project", "[monitor]", `title = "Ship it"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("lost %q:\n%s", want, out)
		}
	}
}

// Updating an existing key edits in place; other section keys untouched.
func TestSetKeyInSectionInPlace(t *testing.T) {
	src := lines(manifestFixture)
	src = SetKeyInSection(src, "policy", "ask", `["a"]`, "# >>>")
	src = SetKeyInSection(src, "policy", "deny", `["b"]`, "# >>>")
	src = SetKeyInSection(src, "policy", "ask", `["a", "c"]`, "# >>>")
	out := strings.Join(src, "\n")
	if !strings.Contains(out, `ask = ["a", "c"]`) || !strings.Contains(out, `deny = ["b"]`) {
		t.Fatalf("in-place update failed:\n%s", out)
	}
	if strings.Count(out, "[policy]") != 1 {
		t.Fatalf("duplicate [policy] sections:\n%s", out)
	}
}

// Removing the last key removes the now-empty section header too.
func TestRemoveKeyInSectionDropsEmptyHeader(t *testing.T) {
	src := SetKeyInSection(lines(manifestFixture), "policy", "ask", `["a"]`, "# >>>")
	out := strings.Join(RemoveKeyInSection(src, "policy", "ask", "# >>>"), "\n")
	if strings.Contains(out, "[policy]") {
		t.Fatalf("empty [policy] header should be dropped:\n%s", out)
	}
	if !strings.Contains(out, `title = "Ship it"`) {
		t.Fatalf("managed block damaged:\n%s", out)
	}
}

// SectionBounds must treat [[phase]] array headers and the managed marker as
// boundaries (a [policy] body must never bleed into either).
func TestSectionBoundsStopsAtArrayTablesAndManaged(t *testing.T) {
	src := lines("[policy]\nask = [\"a\"]\n\n[[phase]]\n  title = \"x\"\n")
	_, end, found := SectionBounds(src, "policy", "# >>>")
	if !found || end != 3 {
		t.Fatalf("bounds wrong: end=%d found=%v", end, found)
	}
}
