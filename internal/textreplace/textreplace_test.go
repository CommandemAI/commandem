package textreplace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func trackedFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	files := map[string]string{
		"a.txt":        "alpha needle omega\nneedle again\n",
		"nested/b.txt": "NEEDLE upper\n",
		"ignored.go":   "needle in go\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "add", "a.txt", "nested/b.txt", "ignored.go").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	return dir
}

func TestBuildAndApplyLiteralReplacement(t *testing.T) {
	dir := trackedFixture(t)
	opts := Options{Find: "needle", Replacement: "thread", Extension: ".txt"}
	plan, err := Build(context.Background(), dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Files != 1 || plan.Replacements != 2 || plan.Hash == "" {
		t.Fatalf("plan = files %d replacements %d hash %q", plan.Files, plan.Replacements, plan.Hash)
	}
	if !strings.Contains(plan.Diff, "diff --git a/a.txt b/a.txt") ||
		!strings.Contains(plan.Diff, "-alpha needle omega") ||
		!strings.Contains(plan.Diff, "+alpha thread omega") {
		t.Fatalf("preview diff is not reviewable:\n%s", plan.Diff)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if !strings.Contains(string(before), "needle") {
		t.Fatal("Build changed the file")
	}
	if err := Apply(dir, plan); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if strings.Contains(string(after), "needle") || strings.Count(string(after), "thread") != 2 {
		t.Fatalf("applied content = %q", after)
	}
	untracked, _ := os.ReadFile(filepath.Join(dir, "untracked.txt"))
	if string(untracked) != "needle\n" {
		t.Fatalf("untracked file changed: %q", untracked)
	}
}

func TestCaseInsensitiveReplacementAndStaleApply(t *testing.T) {
	dir := trackedFixture(t)
	plan, err := Build(context.Background(), dir, Options{
		Find: "needle", Replacement: "pin", Extension: ".txt", CaseInsensitive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Files != 2 || plan.Replacements != 3 {
		t.Fatalf("case-insensitive plan = files %d replacements %d", plan.Files, plan.Replacements)
	}
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("changed after preview\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Apply(dir, plan); err == nil || !strings.Contains(err.Error(), "changed after") {
		t.Fatalf("stale apply error = %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "changed after preview\n" {
		t.Fatalf("stale apply overwrote the file: %q", got)
	}
}

func TestApplyRollsBackEarlierFilesAfterRace(t *testing.T) {
	dir := trackedFixture(t)
	plan, err := Build(context.Background(), dir, Options{
		Find: "needle", Replacement: "pin", Extension: ".txt", CaseInsensitive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(dir, "a.txt")
	firstBefore, _ := os.ReadFile(firstPath)
	secondPath := filepath.Join(dir, "nested/b.txt")
	if err := os.WriteFile(secondPath, []byte("changed after preview\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Apply(dir, plan); err == nil || !strings.Contains(err.Error(), "changed after") {
		t.Fatalf("stale apply error = %v", err)
	}
	firstAfter, _ := os.ReadFile(firstPath)
	if string(firstAfter) != string(firstBefore) {
		t.Fatalf("earlier file was not rolled back: got %q want %q", firstAfter, firstBefore)
	}
}

func TestTruncatedDiffRemainsValidUTF8(t *testing.T) {
	dir := trackedFixture(t)
	path := filepath.Join(dir, "a.txt")
	content := strings.Repeat("needle ééééé\n", 180_000)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := Build(context.Background(), dir, Options{
		Find: "needle", Replacement: "thread", Extension: ".txt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.DiffTruncated {
		t.Fatal("large diff should be truncated")
	}
	if len(plan.Diff) > maxDiffBytes || !utf8.ValidString(plan.Diff) {
		t.Fatalf("truncated diff len=%d validUTF8=%t", len(plan.Diff), utf8.ValidString(plan.Diff))
	}
}

func TestBuildRejectsEmptyFind(t *testing.T) {
	if _, err := Build(context.Background(), t.TempDir(), Options{}); err == nil {
		t.Fatal("empty find should fail")
	}
}
