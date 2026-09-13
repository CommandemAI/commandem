package memory

import (
	"testing"
	"time"
)

func TestSupersessionSurvivesReimportAndAllRetrieval(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_EMBED_URL", "")
	old, err := Add(Entry{Project: "fixture", Text: "old release decision", CreatedAt: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	newer, err := Add(Entry{Project: "fixture", Text: "new release decision", Supersedes: []string{old.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add(Entry{Project: "fixture", Text: old.Text}); err != nil {
		t.Fatal(err)
	}
	all, _ := All()
	if len(all) != 3 {
		t.Fatal("audit history lost")
	}
	active, _ := Active()
	if len(active) != 1 || active[0].ID != newer.ID {
		t.Fatalf("active %+v", active)
	}
	top, _ := TopForProject("fixture", 3)
	recent, _ := Recent(3)
	search, _ := Search("release", "fixture", 3)
	if len(top) != 1 || len(recent) != 1 || len(search) != 1 {
		t.Fatal("stale retrieval", top, recent, search)
	}
	if _, err := Add(Entry{Project: "other", Text: "foreign", Supersedes: []string{old.ID}}); err == nil {
		t.Fatal("cross-project replacement")
	}
	if _, err := Add(Entry{Project: "fixture", Text: "missing", Supersedes: []string{"missing"}}); err == nil {
		t.Fatal("unknown replacement")
	}
	restored, err := Add(Entry{Project: "fixture", Text: old.Text, Supersedes: []string{newer.ID}})
	if err != nil {
		t.Fatal(err)
	}
	active, _ = Active()
	if len(active) != 1 || active[0].ID != restored.ID {
		t.Fatal("explicit restoration failed", active)
	}
}
