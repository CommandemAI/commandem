package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestStripLeadingComment(t *testing.T) {
	cases := []struct{ in, want string }{
		{"<!-- guidance -->\n\nreal text", "real text"},
		{"  <!-- a -->\nbody", "body"},
		{"no comment here", "no comment here"},
		{"<!-- unterminated comment\nbody", "<!-- unterminated comment\nbody"}, // left as-is
	}
	for _, c := range cases {
		if got := brief.StripLeadingComment(c.in); got != c.want {
			t.Errorf("brief.StripLeadingComment(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLoadOrScaffoldGroupDirectives(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// First call scaffolds an editable template; its leading comment is
	// stripped, so the propagated content is empty.
	content, created, err := loadOrScaffoldGroupDirectives("Personal")
	if err != nil || !created {
		t.Fatalf("scaffold: content=%q created=%v err=%v", content, created, err)
	}
	if content != "" {
		t.Errorf("fresh scaffold should propagate empty content, got %q", content)
	}
	if _, err := os.Stat(brief.GroupDirectivesPath("Personal")); err != nil {
		t.Errorf("group directives file not created: %v", err)
	}

	// A second call loads (no longer "created").
	if _, created2, _ := loadOrScaffoldGroupDirectives("Personal"); created2 {
		t.Error("second call should not re-create")
	}

	// Real content is loaded with its guidance comment stripped.
	p := brief.GroupDirectivesPath("Personal")
	if err := os.WriteFile(p, []byte("<!-- edit me -->\nUse OrbStack."), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := brief.LoadGroupDirectives("Personal"); got != "Use OrbStack." {
		t.Errorf("loadGroupDirectives = %q, want %q", got, "Use OrbStack.")
	}
}

// TestBriefGroupComposition is the end-to-end check: a member project's
// CLAUDE.md gets the global directives PLUS its group's section; the
// group scopes the write set.
func TestBriefGroupComposition(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// Global directives.
	if err := os.MkdirAll(support.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brief.DirectivesPath(), []byte("GLOBAL_DIRECTIVE_XYZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A registered project with a real working dir (no CLAUDE.md yet).
	projDir := filepath.Join(home, "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	regDir := registry.Dir()
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := "name = \"proj\"\nworking_dir = \"" + projDir + "\"\n"
	if err := os.WriteFile(filepath.Join(regDir, "proj.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}

	// A group containing proj, with its own directives.
	if _, err := registry.SaveGroup(registry.Group{Name: "Personal", Members: []string{"proj"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brief.GroupDirectivesPath("Personal"), []byte("GROUP_DIRECTIVE_ABC"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, _ := execVerb(t, "brief", "--group", "Personal", "--apply"); code != 0 {
		t.Fatalf("cmdBrief --group exit = %d", code)
	}

	b, err := os.ReadFile(filepath.Join(projDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("CLAUDE.md not written: %v", err)
	}
	got := string(b)
	for _, want := range []string{"GLOBAL_DIRECTIVE_XYZ", "## Group: Personal", "GROUP_DIRECTIVE_ABC"} {
		if !strings.Contains(got, want) {
			t.Errorf("CLAUDE.md missing %q\n---\n%s", want, got)
		}
	}
}
