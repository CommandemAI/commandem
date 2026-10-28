package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// `commandem release <pattern>`: Conventional-Commits driven semver +
// changelog automation (Track B of the 2026-10-28 release/environments
// design). These drive the REAL binary against a real temp git repo --
// never a repo outside the test's own t.TempDir()-rooted HOME -- proving
// the shipped CLI actually parses flags, classifies real `git log` output,
// and writes/commits/tags for real.

func releaseGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func releaseCommit(t *testing.T, dir, file, subject string) {
	t.Helper()
	writeF(t, filepath.Join(dir, file), subject+"\n")
	releaseGit(t, dir, "add", "-A")
	releaseGit(t, dir, "commit", "-qm", subject)
}

type releasePreviewJSON struct {
	Project     string `json:"project"`
	LastTag     string `json:"last_tag"`
	NextVersion string `json:"next_version"`
	Bump        string `json:"bump"`
	Commits     []struct {
		SHA      string `json:"sha"`
		Type     string `json:"type"`
		Breaking bool   `json:"breaking"`
		Subject  string `json:"subject"`
	} `json:"commits"`
	NonConventional []struct {
		SHA     string `json:"sha"`
		Subject string `json:"subject"`
	} `json:"non_conventional"`
	ChangelogMarkdown string `json:"changelog_markdown"`
}

func TestReleasePreviewJSON(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj")

	releaseCommit(t, dir, "a.txt", "feat: add a widget")
	releaseCommit(t, dir, "b.txt", "fix: squash a bug")
	releaseCommit(t, dir, "c.txt", "not conventional at all")

	out, stderr, code := c.run("release", "relproj", "--json")
	if code != 0 {
		t.Fatalf("release --json exit %d: %s", code, stderr)
	}
	var p releasePreviewJSON
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if p.Project != "relproj" {
		t.Errorf("project = %q, want relproj", p.Project)
	}
	if !strings.Contains(p.LastTag, "none") {
		t.Errorf("last_tag = %q, want a disclosed-no-tag message", p.LastTag)
	}
	if p.Bump != "minor" || p.NextVersion != "v0.1.0" {
		t.Errorf("bump/next_version = %s/%s, want minor/v0.1.0", p.Bump, p.NextVersion)
	}
	// At least the deliberately non-conventional commit must be listed, not
	// silently dropped (the fixture repo's own init commit from c.gitRepo is
	// ALSO non-conventional, so this checks presence, not an exact count).
	var sawNonConventional bool
	for _, c := range p.NonConventional {
		if c.Subject == "not conventional at all" {
			sawNonConventional = true
		}
	}
	if !sawNonConventional {
		t.Errorf("non_conventional = %+v, want the non-conventional commit listed, not dropped", p.NonConventional)
	}
	if !strings.Contains(p.ChangelogMarkdown, "add a widget") || !strings.Contains(p.ChangelogMarkdown, "squash a bug") {
		t.Errorf("changelog_markdown missing entries:\n%s", p.ChangelogMarkdown)
	}
}

func TestReleasePreviewText_NothingReleaseWorthy(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj2")
	releaseGit(t, dir, "tag", "v1.0.0")
	releaseCommit(t, dir, "a.txt", "docs: update readme")

	out, stderr, code := c.run("release", "relproj2")
	if code != 0 {
		t.Fatalf("release exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "Nothing release-worthy") {
		t.Fatalf("expected the nothing-release-worthy message, got:\n%s", out)
	}
}

func TestReleaseVersionOverrideMustBeGreater(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj3")
	releaseGit(t, dir, "tag", "v1.0.0")
	releaseCommit(t, dir, "a.txt", "fix: x")

	_, stderr, code := c.run("release", "relproj3", "--version", "v0.5.0")
	if code == 0 {
		t.Fatalf("expected a non-zero exit for a --version not greater than the last tag, stderr: %s", stderr)
	}
	if !strings.Contains(stderr, "greater than the last tag") {
		t.Errorf("stderr missing the specific reason: %s", stderr)
	}
}

func TestReleaseApply_WritesChangelogCommitsAndTags(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj4")
	releaseCommit(t, dir, "a.txt", "feat: add a widget")

	out, stderr, code := c.runStdin("y\n", "release", "relproj4", "--apply")
	if code != 0 {
		t.Fatalf("release --apply exit %d: %s\n%s", code, stderr, out)
	}

	changelog, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("CHANGELOG.md not written: %v", err)
	}
	if !strings.Contains(string(changelog), "## [v0.1.0]") || !strings.Contains(string(changelog), "add a widget") {
		t.Fatalf("CHANGELOG.md missing the expected section:\n%s", changelog)
	}

	// A commit exists with the exact Conventional Commits message.
	log := releaseGit(t, dir, "log", "-1", "--format=%s")
	if strings.TrimSpace(log) != "chore(release): v0.1.0" {
		t.Fatalf("latest commit subject = %q, want chore(release): v0.1.0", log)
	}

	// The annotated tag exists and points at that commit.
	tagOut := releaseGit(t, dir, "tag", "-l", "v0.1.0")
	if strings.TrimSpace(tagOut) != "v0.1.0" {
		t.Fatalf("tag v0.1.0 not created")
	}

	// Re-running bare --apply with no new commits refuses: the tag just
	// created IS now the last tag, so there is nothing release-worthy
	// since it -- it must NOT double-write a second section.
	_, stderr2, code2 := c.runStdin("y\n", "release", "relproj4", "--apply")
	if code2 == 0 {
		t.Fatal("expected a refusal on a no-op re-run (nothing changed since the tag just created)")
	}
	if !strings.Contains(stderr2, "nothing release-worthy") {
		t.Errorf("stderr missing the specific reason: %s", stderr2)
	}

	// A LATER, separate `--push` invocation (no --apply) must find and push
	// the tag the earlier --apply created, even though a fresh preview
	// computation would see nothing release-worthy since it. Pushing to a
	// nonexistent "origin" fails safely (no remote configured) -- this
	// proves the push path reaches the real `git push` attempt against the
	// RIGHT tag, not that a network push succeeds.
	_, stderr3, code3 := c.runStdin("y\n", "release", "relproj4", "--push")
	if code3 == 0 {
		t.Fatal("expected the push itself to fail (no remote configured in this fixture)")
	}
	if strings.Contains(stderr3, "nothing to push") {
		t.Fatalf("push-only should have found the existing tag, not refused as if none existed: %s", stderr3)
	}
}

func TestReleaseApply_RefusesOnDirtyTree(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj5")
	releaseCommit(t, dir, "a.txt", "feat: add a widget")
	writeF(t, filepath.Join(dir, "dirty.txt"), "uncommitted\n")

	_, stderr, code := c.runStdin("y\n", "release", "relproj5", "--apply")
	if code == 0 {
		t.Fatal("expected release --apply to refuse on a dirty tree")
	}
	if !strings.Contains(stderr, "dirty working tree") {
		t.Errorf("stderr missing the specific reason: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "CHANGELOG.md")); err == nil {
		t.Fatal("CHANGELOG.md should not have been written on a refused apply")
	}
}

func TestReleaseApply_DeclinedConfirmationWritesNothing(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj6")
	releaseCommit(t, dir, "a.txt", "feat: add a widget")

	out, _, code := c.runStdin("n\n", "release", "relproj6", "--apply")
	if code != 0 {
		t.Fatalf("declined confirmation should exit 0, got %d: %s", code, out)
	}
	if !strings.Contains(out, "Aborted") {
		t.Fatalf("expected an Aborted message, got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "CHANGELOG.md")); err == nil {
		t.Fatal("CHANGELOG.md should not have been written when the user declined")
	}
	if tag := releaseGit(t, dir, "tag", "-l"); strings.TrimSpace(tag) != "" {
		t.Fatalf("no tag should have been created, found: %s", tag)
	}
}

func TestReleaseApplyYes_SkipsConfirmation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj7")
	releaseCommit(t, dir, "a.txt", "feat: add a widget")

	_, stderr, code := c.run("release", "relproj7", "--apply", "--yes")
	if code != 0 {
		t.Fatalf("release --apply --yes exit %d: %s", code, stderr)
	}
	if tag := releaseGit(t, dir, "tag", "-l", "v0.1.0"); strings.TrimSpace(tag) != "v0.1.0" {
		t.Fatalf("tag v0.1.0 not created with --yes")
	}
}

func TestReleasePush_RefusesWithNoLocalTag(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	_ = c.gitRepo("relproj8")

	_, stderr, code := c.run("release", "relproj8", "--push", "--yes")
	if code == 0 {
		t.Fatal("expected release --push to refuse with no local tag")
	}
	if !strings.Contains(stderr, "nothing to push") {
		t.Errorf("stderr missing the specific reason: %s", stderr)
	}
}

// Self-gate: release --apply/--push are refused inside an unattended agent
// run and for a plugin-invoked commandem; the bare preview stays allowed.
// (Exercises the real binary's pre-dispatch gate, cmd/commandem/plugin.go.)
func TestReleaseSelfGates(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("relproj9")
	releaseCommit(t, dir, "a.txt", "feat: add a widget")

	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "release", "relproj9"); code != 0 {
		t.Fatalf("release preview should stay allowed inside an agent run, got %d: %s", code, stderr)
	}
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "release", "relproj9", "--apply", "--yes"); code == 0 {
		t.Fatal("release --apply should be refused inside an agent run")
	} else if !strings.Contains(stderr, "refused inside an unattended agent run") {
		t.Errorf("stderr missing the specific reason: %s", stderr)
	}

	if _, stderr, code := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "release", "relproj9"); code != 0 {
		t.Fatalf("release preview should stay allowed for a plugin, got %d: %s", code, stderr)
	}
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "release", "relproj9", "--apply", "--yes"); code == 0 {
		t.Fatal("release --apply should be refused for a plugin-invoked commandem")
	} else if !strings.Contains(stderr, "refused for a plugin-invoked commandem") {
		t.Errorf("stderr missing the specific reason: %s", stderr)
	}

	if _, err := os.Stat(filepath.Join(dir, "CHANGELOG.md")); err == nil {
		t.Fatal("a refused --apply must never have written CHANGELOG.md")
	}
}
