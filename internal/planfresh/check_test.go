package planfresh

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gitenvtest"
)

func TestMain(m *testing.M) {
	gitenvtest.Scrub()
	os.Exit(m.Run())
}

func TestCheckAgainstMainHistory(t *testing.T) {
	repo, common := initRepo(t)
	git(t, repo, "checkout", "-b", "slice")
	candidate := commit(t, repo, "slice")
	git(t, repo, "checkout", "main")
	main := commit(t, repo, "main progress")
	git(t, repo, "checkout", "slice")

	fresh, err := Check(context.Background(), repo, Slice{Commit: "slice"})
	if want := (Result{Status: Fresh, BaseCommit: main, MergeBase: common}); err != nil || fresh != want {
		t.Errorf("divergent slice = %+v, %v, want %+v", fresh, err, want)
	}

	git(t, repo, "checkout", "main")
	git(t, repo, "merge", "--no-ff", "slice")
	main = git(t, repo, "rev-parse", "HEAD")
	landed, err := Check(context.Background(), repo, Slice{Commit: candidate})
	if want := (Result{Status: AlreadyLanded, BaseCommit: main, MergeBase: candidate}); err != nil || landed != want {
		t.Errorf("merged slice = %+v, %v, want %+v", landed, err, want)
	}
}

func TestCheckRecognizesCherryPickedPatch(t *testing.T) {
	repo, common := initRepo(t)
	git(t, repo, "checkout", "-b", "slice")
	candidate := commitFile(t, repo, "feature.go", "package feature\n")
	unrelated := commitFile(t, repo, "later.go", "package later\n")

	git(t, repo, "checkout", "main")
	commitFile(t, repo, "other.go", "package other\n")
	git(t, repo, "cherry-pick", candidate)
	matchingMain := git(t, repo, "rev-parse", "HEAD")
	main := commit(t, repo, "main advanced after cherry-pick")
	git(t, repo, "checkout", "slice")
	if candidate == matchingMain || main == matchingMain {
		t.Fatal("fixture must distinguish candidate, cherry-pick, and main tip")
	}

	landed, err := Check(context.Background(), repo, Slice{Commit: candidate})
	if err != nil || landed.Status != AlreadyLanded || landed.BaseCommit != main || landed.MergeBase != common {
		t.Errorf("cherry-picked slice = %+v, %v, want already_landed at main %s with merge base %s", landed, err, main, common)
	}
	data, err := json.Marshal(landed)
	var wire struct {
		MatchingCommit string `json:"matching_commit"`
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &wire); err != nil || wire.MatchingCommit != matchingMain {
		t.Errorf("matching_commit in %s, %v, want cherry-pick on main %s", data, err, matchingMain)
	}

	fresh, err := Check(context.Background(), repo, Slice{Commit: unrelated})
	if err != nil || fresh.Status != Fresh || fresh.BaseCommit != main || fresh.MergeBase != common {
		t.Errorf("unrelated slice = %+v, %v, want fresh at main %s with merge base %s", fresh, err, main, common)
	}
}

func TestCheckDoesNotBorrowPatchFromMergeParent(t *testing.T) {
	repo, common := initRepo(t)
	git(t, repo, "checkout", "-b", "side")
	commitFile(t, repo, "side.go", "package side\n")
	git(t, repo, "checkout", "-b", "slice", common)
	candidate := commitFile(t, repo, "feature.go", "package feature\n")
	git(t, repo, "merge", "--no-ff", "side")
	merge := git(t, repo, "rev-parse", "HEAD")

	git(t, repo, "checkout", "main")
	commit(t, repo, "unrelated main change")
	git(t, repo, "cherry-pick", candidate)
	main := git(t, repo, "rev-parse", "HEAD")

	fresh, err := Check(context.Background(), repo, Slice{Commit: merge})
	if want := (Result{Status: Fresh, BaseCommit: main, MergeBase: common}); err != nil || fresh != want {
		t.Errorf("divergent merge = %+v, %v, want %+v", fresh, err, want)
	}
}

func TestCheckUsesLiteralPathsInPinnedTree(t *testing.T) {
	repo, initial := initRepo(t)
	for _, name := range []string{"feature.go", "proof[1]", "proof1"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, repo, "--literal-pathspecs", "add", "--", "feature.go", "proof1")
	main := commit(t, repo, "partial markers")
	if main == initial {
		t.Fatal("marker commit did not advance main")
	}

	paths := Slice{Paths: []string{"feature.go", "proof[1]"}}
	fresh, err := Check(context.Background(), repo, paths)
	if want := (Result{Status: Fresh, BaseCommit: main}); err != nil || fresh != want {
		t.Errorf("untracked literal marker = %+v, %v, want %+v", fresh, err, want)
	}

	git(t, repo, "--literal-pathspecs", "add", "--", "proof[1]")
	main = commit(t, repo, "remaining marker")
	landed, err := Check(context.Background(), repo, paths)
	if want := (Result{Status: AlreadyLanded, BaseCommit: main}); err != nil || landed != want {
		t.Errorf("all committed markers = %+v, %v, want %+v", landed, err, want)
	}
}

func TestCheckPassesPinnedMainToProbe(t *testing.T) {
	repo, main := initRepo(t)
	called := false
	probe := func(_ context.Context, dir, base string) (bool, error) {
		called = true
		if dir != repo || base != main {
			t.Errorf("probe got repo %q at %q, want %q at %q", dir, base, repo, main)
		}
		commit(t, repo, "advance main during probe")
		return true, nil
	}
	result, err := Check(context.Background(), repo, Slice{Probe: probe})
	if want := (Result{Status: AlreadyLanded, BaseCommit: main}); err != nil || result != want || !called {
		t.Errorf("probe result = %+v, %v (called %t), want %+v", result, err, called, want)
	}

	probeErr := errors.New("probe unavailable")
	result, err = Check(context.Background(), repo, Slice{Probe: func(context.Context, string, string) (bool, error) {
		return false, probeErr
	}})
	if !errors.Is(err, probeErr) || result.Status != "" || result.BaseCommit == "" {
		t.Errorf("failed probe = %+v, %v, want checked base and probe error", result, err)
	}
}

func TestCheckRejectsInvalidEvidence(t *testing.T) {
	repo, main := initRepo(t)
	for _, tc := range []struct {
		name string
		in   Slice
	}{
		{"empty", Slice{}},
		{"ambiguous", Slice{Commit: main, Paths: []string{"marker"}}},
		{"unknown commit", Slice{Commit: "missing"}},
		{"invalid path", Slice{Paths: []string{"../marker"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Check(context.Background(), repo, tc.in); err == nil || got.Status != "" {
				t.Errorf("Check = %+v, %v, want error and no status", got, err)
			}
		})
	}
}

func initRepo(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Fixture")
	git(t, repo, "config", "user.email", "fixture@example.invalid")
	git(t, repo, "config", "commit.gpgsign", "false")
	return repo, commit(t, repo, "common ancestor")
}

func commitFile(t *testing.T, repo, name, content string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "--", name)
	return commit(t, repo, "add "+name)
}

func commit(t *testing.T, repo, message string) string {
	t.Helper()
	git(t, repo, "commit", "--allow-empty", "-m", message)
	return git(t, repo, "rev-parse", "HEAD")
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
