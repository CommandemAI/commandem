package roadmap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestRoadmapDesignFallbackAndCap(t *testing.T) {
	wd := t.TempDir()
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if err := os.MkdirAll(filepath.Join(wd, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	body := "# Exact bytes\r\n\r\nEvidence.\r\n"
	for _, name := range []string{"design-1-z.md", "design-1-a.md"} {
		if err := os.WriteFile(filepath.Join(wd, "docs", name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	d, err := ReadDesign(wd, "", 1)
	if err != nil || !strings.HasSuffix(d.Resolved, "design-1-a.md") || d.Body != body || d.Status != "draft" {
		t.Fatalf("fallback: %+v %v", d, err)
	}
	if err := ApproveDesign(wd, "", 1); err != nil {
		t.Fatal(err)
	}
	d, err = ReadDesign(wd, "", 1)
	if err != nil || d.Status != "approved" || d.Body != body {
		t.Fatalf("approval changed body: %+v %v", d, err)
	}
	capped, cut := CapDesignBody("# Heading\n" + strings.Repeat("é", 50_000))
	if !cut || capped != "# Heading\n" {
		t.Fatalf("cap: %q %v", capped, cut)
	}
}

func TestRoadmapDesignScaffoldPreservesExisting(t *testing.T) {
	wd := t.TempDir()
	link, err := ScaffoldDesign(wd, "phase", 1, "A title")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wd, link)
	if err := os.WriteFile(path, []byte("# Owner changes\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ScaffoldDesign(wd, "phase", 1, "A title"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "# Owner changes\n" {
		t.Fatalf("overwritten: %s %v", raw, err)
	}
}

func TestRoadmapDesignDistinctLinksSurviveWriter(t *testing.T) {
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte("name = \"Designs\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	r := registry.Roadmap{
		Phases:     []registry.Phase{{Title: "Same", Design: "a.md"}, {Title: "Same", Design: "b.md"}},
		Milestones: []registry.Milestone{{Title: "Same", Design: "a.md"}, {Title: "Same", Design: "b.md"}},
	}
	if err := registry.WriteRoadmap(wd, r); err != nil {
		t.Fatal(err)
	}
	cfg, err := registry.LoadManifest(wd)
	if err != nil || len(cfg.Phases) != 2 || len(cfg.Milestones) != 2 {
		t.Fatalf("lost distinct designs: %+v %v", cfg, err)
	}
}
