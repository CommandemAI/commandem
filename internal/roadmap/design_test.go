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
	link, err := ScaffoldDesign(wd, "mission", 1, "A title")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wd, link)
	if err := os.WriteFile(path, []byte("# Owner changes\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ScaffoldDesign(wd, "mission", 1, "A title"); err != nil {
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
		Missions:  []registry.Mission{{Title: "Same", Design: "a.md"}, {Title: "Same", Design: "b.md"}},
		Campaigns: []registry.Campaign{{Title: "Same", Design: "a.md"}, {Title: "Same", Design: "b.md"}},
	}
	if err := registry.WriteRoadmap(wd, r); err != nil {
		t.Fatal(err)
	}
	cfg, err := registry.LoadManifest(wd)
	if err != nil || len(cfg.Missions) != 2 || len(cfg.Campaigns) != 2 {
		t.Fatalf("lost distinct designs: %+v %v", cfg, err)
	}
}

// Mission N and campaign N must never resolve to each other's convention doc,
// and the list view must not inline bodies (the app decodes ~500 missions per
// tab open; bodies ride on the per-item read only).
func TestDesignConventionsAreDisjointAndListHasNoBody(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	pl, err := ScaffoldDesign(wd, "mission", 7, "Seven the Mission")
	if err != nil {
		t.Fatal(err)
	}
	ml, err := ScaffoldDesign(wd, "campaign", 7, "Seven the Campaign")
	if err != nil {
		t.Fatal(err)
	}
	if pl == ml || !strings.Contains(ml, "design-campaign-7-") || strings.Contains(pl, "campaign") {
		t.Fatalf("convention names collide: phase=%s milestone=%s", pl, ml)
	}
	p, err := ReadDesignKind(wd, "mission", "", 7)
	if err != nil || filepath.Base(p.Resolved) != filepath.Base(pl) {
		t.Fatalf("phase 7 resolved %q (%v), want %s", p.Resolved, err, pl)
	}
	m, err := ReadDesignKind(wd, "campaign", "", 7)
	if err != nil || filepath.Base(m.Resolved) != filepath.Base(ml) {
		t.Fatalf("milestone 7 resolved %q (%v), want %s", m.Resolved, err, ml)
	}
	views := MissionViews(wd, make([]registry.Mission, 7))
	if views[6].DesignBody != "" || views[6].DesignStatus != "draft" || views[6].DesignResolved == "" {
		t.Fatalf("list view must carry status+path and no body: %+v", views[6].DesignInfo)
	}
	if views[0].DesignStatus != "none" {
		t.Fatalf("an unlinked phase with no convention doc reads none, got %q", views[0].DesignStatus)
	}
	info, err := DesignInfoWithBody(wd, "mission", "", 7)
	if err != nil || !strings.Contains(info.DesignBody, "# Seven the Mission") {
		t.Fatalf("per-item read must carry the body: %+v %v", info, err)
	}
}
