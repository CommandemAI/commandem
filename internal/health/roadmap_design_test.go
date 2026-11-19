package health

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestRoadmapDesignHealthNote(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	wd := t.TempDir()
	manifest := "name = \"Design health\"\n[roadmap]\ndesign = \"approve\"\n[[phase]]\ntitle = \"Current\"\nstatus = \"now\"\ndesign = \"design.md\"\n"
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "design.md"), []byte("# Draft\n"), 0644); err != nil {
		t.Fatal(err)
	}
	r := checkRoadmapCurrency(wd)
	if r.Status != StatusPass || !strings.Contains(r.Message, "design unapproved") {
		t.Fatalf("draft should nudge, not fail: %+v", r)
	}
	if err := roadmap.ApproveDesign(wd, "design.md", 1); err != nil {
		t.Fatal(err)
	}
	r = checkRoadmapCurrency(wd)
	if r.Status != StatusPass || strings.Contains(r.Message, "design unapproved") {
		t.Fatalf("approved: %+v", r)
	}
}
