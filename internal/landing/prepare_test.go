package landing

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareLandingTestsTheMergedTreeWithoutChangingMain(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	primary := filepath.Join(root, "primary")
	if err := os.Mkdir(primary, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = primary
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(path, message string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(primary, path), []byte(path), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", path)
		git("commit", "-qm", message)
		return git("rev-parse", "HEAD")
	}
	git("init", "--template=", "-qb", "main")
	git("config", "user.name", "Fixture")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "core.hooksPath", filepath.Join(root, "nonexistent-hooks"))
	commit("base", "chore: base")
	git("checkout", "-qb", "candidate")
	head := commit("candidate-only", "fix: candidate")
	git("checkout", "-q", "main")
	base := commit("main-only", "fix: current main")
	destination := filepath.Join(root, "gate")
	prepared, err := PrepareMergeTree(t.Context(), primary, destination, head)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Base != base || prepared.Candidate != head || prepared.Tree == git("rev-parse", head+"^{tree}") {
		t.Fatalf("prepare did not pin the actual merge tree: %+v", prepared)
	}
	for _, path := range []string{"base", "main-only", "candidate-only"} {
		if data, err := os.ReadFile(filepath.Join(destination, path)); err != nil || string(data) != path {
			t.Fatalf("candidate checkout %s: %q %v", path, data, err)
		}
	}
	if got := git("rev-parse", "refs/heads/main"); got != base || git("status", "--porcelain") != "" {
		t.Fatalf("primary changed during prepare: %s", got)
	}
	if _, err := os.Stat(filepath.Join(primary, "candidate-only")); !os.IsNotExist(err) {
		t.Fatalf("candidate file escaped the scratch tree: %v", err)
	}

	t.Run("conflict", func(t *testing.T) {
		git("checkout", "-q", "candidate")
		if err := os.WriteFile(filepath.Join(primary, "base"), []byte("candidate version"), 0600); err != nil {
			t.Fatal(err)
		}
		git("commit", "-qam", "fix: candidate base edit")
		conflicting := git("rev-parse", "HEAD")
		git("checkout", "-q", "main")
		if err := os.WriteFile(filepath.Join(primary, "base"), []byte("main version"), 0600); err != nil {
			t.Fatal(err)
		}
		git("commit", "-qam", "fix: main base edit")
		base := git("rev-parse", "HEAD")
		_, err := PrepareMergeTree(t.Context(), primary, filepath.Join(root, "conflict"), conflicting)
		if !errors.Is(err, ErrCandidateConflict) {
			t.Fatalf("want conflict, got %v", err)
		}
		if git("rev-parse", "refs/heads/main") != base || git("status", "--porcelain") != "" {
			t.Fatal("conflict changed primary")
		}
	})

	t.Run("wip", func(t *testing.T) {
		git("checkout", "-qb", "unfinished")
		wip := commit("unfinished", "wip(gate): unfinished")
		git("checkout", "-q", "main")
		_, err := PrepareMergeTree(t.Context(), primary, filepath.Join(root, "wip"), wip)
		if err == nil || !strings.Contains(err.Error(), "contains a WIP commit") {
			t.Fatalf("want WIP refusal, got %v", err)
		}
	})

}

func TestIsWIPSubject(t *testing.T) {
	for subject, want := range map[string]bool{
		"wip": true, "WIP": true, "Wip: x": true, "WIP(gate): x": true, "wip!: x": true, "wip - x": true,
		"fixup! feat: x": true, "Squash! feat: x": true, "amend! fix: x": true,
		"wipe: cache": false, "feat(wip): flag": false, "fix: wiper": false, "feat: x": false,
	} {
		if got := isWIPSubject(subject); got != want {
			t.Errorf("isWIPSubject(%q) = %t, want %t", subject, got, want)
		}
	}
}
