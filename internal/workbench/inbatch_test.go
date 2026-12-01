package workbench

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func commitFile(t *testing.T, repo, name, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", msg)
}

// A lane head contained in a batch/* ref is "in batch X" on the board; the
// state is derived from git on every read and persisted nowhere.
func TestObserveReportsBatchesHoldingTheLaneHead(t *testing.T) {
	repo := newRepo(t)
	run(t, repo, "checkout", "-q", "-b", "lane")
	commitFile(t, repo, "lane.txt", "lane work")
	run(t, repo, "branch", "batch/A", "lane") // batch holds the lane head
	run(t, repo, "checkout", "-q", "-b", "batch/B", "main")
	run(t, repo, "cherry-pick", "lane") // batch holds the lane's patch, new commit
	run(t, repo, "checkout", "-q", "-b", "batch/C", "main")
	commitFile(t, repo, "other.txt", "unrelated")
	run(t, repo, "checkout", "-q", "lane")

	s, err := Observe(repo, "lane", "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"A", "B"}; !reflect.DeepEqual(s.Batches(), want) {
		t.Fatalf("InBatches = %v, want %v", s.Batches(), want)
	}
	if !strings.Contains(s.Summary(), "in batch A, B") {
		t.Errorf("summary %q lacks the batch note", s.Summary())
	}
}

func TestObserveNoBatchWhenInSyncOrUnbatched(t *testing.T) {
	repo := newRepo(t)
	run(t, repo, "branch", "batch/A", "main")
	run(t, repo, "checkout", "-q", "-b", "lane")
	s, err := Observe(repo, "lane", "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Batches()) != 0 {
		t.Errorf("in-sync lane reported batches %v", s.Batches())
	}
	commitFile(t, repo, "x.txt", "x")
	if s, _ = Observe(repo, "lane", "main"); len(s.Batches()) != 0 {
		t.Errorf("unbatched lane reported batches %v", s.Batches())
	}
}
