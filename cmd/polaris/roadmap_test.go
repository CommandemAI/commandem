package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/example-org/private-repo/internal/registry"
)

func phaseTitles(ps []registry.Phase) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Title)
	}
	return b.String()
}

func TestMovePhase(t *testing.T) {
	mk := func(s string) []registry.Phase {
		out := make([]registry.Phase, len(s))
		for i := range s {
			out[i] = registry.Phase{Title: string(s[i])}
		}
		return out
	}
	cases := []struct {
		start    string
		from, to int
		want     string
	}{
		{"ABCD", 0, 2, "BCAD"}, // first -> 3rd
		{"ABCD", 2, 0, "CABD"}, // 3rd -> first
		{"ABC", 0, 2, "BCA"},
		{"ABC", 2, 0, "CAB"},
		{"ABC", 1, 1, "ABC"}, // no-op
	}
	for _, c := range cases {
		if got := phaseTitles(movePhase(mk(c.start), c.from, c.to)); got != c.want {
			t.Errorf("movePhase(%s, %d, %d) = %s, want %s", c.start, c.from, c.to, got, c.want)
		}
	}
}

func TestNormStatus(t *testing.T) {
	cases := []struct{ in, fallback, want string }{
		{"NOW", "next", "now"},
		{" done ", "next", "done"},
		{"next", "later", "next"},
		{"later", "now", "later"},
		{"bogus", "next", "next"},
		{"", "later", "later"},
	}
	for _, c := range cases {
		if got := normStatus(c.in, c.fallback); got != c.want {
			t.Errorf("normStatus(%q, %q) = %q, want %q", c.in, c.fallback, got, c.want)
		}
	}
}

func TestStatusMark(t *testing.T) {
	if !strings.HasPrefix(statusMark("done"), "[x]") {
		t.Errorf("done: %q", statusMark("done"))
	}
	if !strings.Contains(statusMark("now"), "NOW") {
		t.Errorf("now: %q", statusMark("now"))
	}
	if !strings.HasPrefix(statusMark("next"), "[ ]") {
		t.Errorf("next: %q", statusMark("next"))
	}
	if !strings.Contains(statusMark("bogus"), "later") {
		t.Errorf("fallback: %q", statusMark("bogus"))
	}
}

func TestProgressBar(t *testing.T) {
	if n := strings.Count(progressBar(10, 10, 10), "#"); n != 10 {
		t.Errorf("10/10 filled = %d, want 10", n)
	}
	if n := strings.Count(progressBar(0, 10, 10), "#"); n != 0 {
		t.Errorf("0/10 filled = %d, want 0", n)
	}
	if n := strings.Count(progressBar(5, 10, 10), "#"); n != 5 {
		t.Errorf("5/10 filled = %d, want 5", n)
	}
	if n := strings.Count(progressBar(0, 0, 4), "#"); n != 0 {
		t.Errorf("0/0 must not panic + be empty, got %d filled", n)
	}
	if n := strings.Count(progressBar(99, 10, 10), "#"); n != 10 {
		t.Errorf("overflow should cap at width, got %d", n)
	}
	if b := progressBar(3, 10, 10); !strings.HasPrefix(b, "[") || !strings.HasSuffix(b, "]") {
		t.Errorf("bar should be bracket-wrapped: %q", b)
	}
}

func TestRoadmapMemoryQuery(t *testing.T) {
	phases := []registry.Phase{
		{Title: "Done thing", Status: "done"},
		{Title: "Current work", Status: "now"},
		{Title: "Next A", Status: "next"},
		{Title: "Later stuff", Status: "later"},
	}
	q := roadmapMemoryQuery("MyProj", phases)
	for _, want := range []string{"MyProj", "Current work", "Next A"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q missing %q", q, want)
		}
	}
	if strings.Contains(q, "Done thing") || strings.Contains(q, "Later stuff") {
		t.Errorf("query should exclude done/later phases: %q", q)
	}
	// No active (now/next) phases -> empty query (nothing to seed on).
	if got := roadmapMemoryQuery("X", []registry.Phase{{Title: "a", Status: "done"}}); got != "" {
		t.Errorf("no active phases should yield empty query, got %q", got)
	}
}

func TestFindRoadmapDoc(t *testing.T) {
	// No doc -> nil.
	empty := t.TempDir()
	if findRoadmapDoc(empty, "") != nil {
		t.Error("empty dir should have no roadmap doc")
	}
	// Root ROADMAP.md wins by convention.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ROADMAP.md"), []byte("# Plan\n- ship it"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := findRoadmapDoc(root, "")
	if d == nil || d.Path != "ROADMAP.md" || !strings.Contains(d.Content, "ship it") {
		t.Errorf("root ROADMAP.md not resolved: %+v", d)
	}
	// docs/ROADMAP.md fallback.
	nested := t.TempDir()
	if err := os.MkdirAll(filepath.Join(nested, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "docs", "ROADMAP.md"), []byte("# Docs plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := findRoadmapDoc(nested, ""); d == nil || d.Path != filepath.Join("docs", "ROADMAP.md") {
		t.Errorf("docs/ROADMAP.md fallback not resolved: %+v", d)
	}
	// An explicit non-convention path (roadmap_doc) is honored FIRST.
	custom := t.TempDir()
	if err := os.MkdirAll(filepath.Join(custom, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("docs", "ENGINE_ROADMAP.md")
	if err := os.WriteFile(filepath.Join(custom, rel), []byte("# Engine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := findRoadmapDoc(custom, rel); d == nil || d.Path != rel || !strings.Contains(d.Content, "Engine") {
		t.Errorf("explicit roadmap_doc not honored: %+v", d)
	}
}
