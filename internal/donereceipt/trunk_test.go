package donereceipt

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

func TestCheckUsesRemoteTrackingTrunkInsteadOfStaleLocalMain(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv(buildslot.EnvSlotSupportDir, t.TempDir())
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(repo, "pkg"), 0755); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "pkg/local.go")
	gitIn(t, repo, "checkout", "-q", "-b", "remote-trunk")
	commitFile(t, repo, "upstream.go")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitIn(t, repo, "checkout", "-q", "-b", "feature")
	head := commitFile(t, repo, "feature.swift")
	// Advance the remote again without adding its new path to feature. A
	// tip-to-tip diff would wrongly attribute the deletion to feature.
	gitIn(t, repo, "checkout", "-q", "remote-trunk")
	commitFile(t, repo, "later.py")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitIn(t, repo, "checkout", "-q", "feature")

	now := time.Now()
	check := func(want ...string) {
		t.Helper()
		got := Check(t.Context(), repo, "fixture", now)
		if !got.Checked || got.Branch != "feature" || got.Head != head || !slices.Equal(got.Missing, want) {
			t.Fatalf("check = %+v, want checked feature %s with missing %v", got, head, want)
		}
	}
	check("swift")
	cwd := gitIn(t, repo, "rev-parse", "--show-toplevel")
	if err := buildslot.AppendRecord(rec(cwd, "swift test --filter TestFeature", 0, now)); err != nil {
		t.Fatal(err)
	}
	check()

	// Keep reporting tracked edits that the handoff has yet to commit.
	if err := os.WriteFile(filepath.Join(repo, "pkg", "local.go"), []byte("uncommitted change\n"), 0644); err != nil {
		t.Fatal(err)
	}
	check("pkg")
}

func TestCheckUsesLocalMainWhenNoRemoteTrackingTrunkExists(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv(buildslot.EnvSlotSupportDir, t.TempDir())
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	commitFile(t, repo, "base.go")
	gitIn(t, repo, "checkout", "-q", "-b", "feature")
	commitFile(t, repo, "feature.swift")
	got := Check(t.Context(), repo, "fixture", time.Now())
	if !got.Checked || !slices.Equal(got.Missing, []string{"swift"}) {
		t.Fatalf("check = %+v, want checked with only swift missing", got)
	}
}

func TestCheckSelectsTrunkAndClearsLandedGapsConsistently(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		diverged bool
	}{
		{name: "local ahead"},
		{name: "diverged", diverged: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			t.Setenv(buildslot.EnvSlotSupportDir, t.TempDir())
			repo := t.TempDir()
			gitIn(t, repo, "init", "-q", "-b", "main")
			base := commitFile(t, repo, "base.go")
			gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
			selected := commitFile(t, repo, "local.go")
			unselected := ""
			if scenario.diverged {
				unselected = selected
				gitIn(t, repo, "checkout", "-q", "-b", "remote-trunk", base)
				selected = commitFile(t, repo, "upstream.go")
				gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
			}
			gitIn(t, repo, "checkout", "-q", "-b", "feature")
			commitFile(t, repo, "feature.swift")
			now := time.Now()
			got := Check(t.Context(), repo, "fixture", now)
			if !got.Checked || !slices.Equal(got.Missing, []string{"swift"}) {
				t.Errorf("check = %+v, want checked with only swift missing", got)
			}
			if !landedOnBase(Row{Worktree: repo, Head: selected}) {
				t.Error("work on the selected trunk must clear a gap")
			}
			if unselected != "" && landedOnBase(Row{Worktree: repo, Head: unselected}) {
				t.Error("work unique to diverged local main must keep its gap")
			}
		})
	}
}
