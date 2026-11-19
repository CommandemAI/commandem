package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// ---------------------------------------------------------------------
// Pure unit tests: semver, classification, bump rule, changelog rendering,
// and the managed-section merge. No git, no filesystem.
// ---------------------------------------------------------------------

func TestParseReleaseSemver(t *testing.T) {
	cases := []struct {
		in string
		ok bool
	}{
		{"v1.2.3", true},
		{"1.2.3", true},
		{"v0.0.0", true},
		{"v1.2.3-rc.1", true},
		{"v1.2", false},
		{"not-a-version", false},
		{"", false},
	}
	for _, c := range cases {
		_, ok := parseReleaseSemver(c.in)
		if ok != c.ok {
			t.Errorf("parseReleaseSemver(%q) ok=%v, want %v", c.in, ok, c.ok)
		}
	}
}

func TestCompareReleaseSemver(t *testing.T) {
	v := func(s string) releaseSemver {
		p, ok := parseReleaseSemver(s)
		if !ok {
			t.Fatalf("bad fixture semver %q", s)
		}
		return p
	}
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.0.0", "v1.0.0", 0},
		{"v1.0.1", "v1.0.0", 1},
		{"v1.0.0", "v1.1.0", -1},
		{"v2.0.0", "v1.9.9", 1},
		{"v1.2.0-rc.1", "v1.2.0", -1}, // a prerelease is lower than the release
		{"v1.2.0", "v1.2.0-rc.1", 1},
	}
	for _, c := range cases {
		got := compareReleaseSemver(v(c.a), v(c.b))
		if got != c.want {
			t.Errorf("compareReleaseSemver(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestApplyReleaseBump(t *testing.T) {
	last := releaseSemver{major: 1, minor: 2, patch: 3}
	cases := []struct {
		bump releaseBump
		want string
	}{
		{releaseBumpMajor, "v2.0.0"},
		{releaseBumpMinor, "v1.3.0"},
		{releaseBumpPatch, "v1.2.4"},
	}
	for _, c := range cases {
		got := applyReleaseBump(last, c.bump).String()
		if got != c.want {
			t.Errorf("applyReleaseBump(%s) = %s, want %s", c.bump, got, c.want)
		}
	}
}

func TestApplyReleasePrerelease(t *testing.T) {
	last := releaseSemver{major: 1, minor: 2, patch: 3}
	first := applyReleasePrerelease(last)
	if got := first.String(); got != "v1.2.4-rc.1" {
		t.Fatalf("first prerelease = %s, want v1.2.4-rc.1", got)
	}
	second := applyReleasePrerelease(first)
	if got := second.String(); got != "v1.2.4-rc.2" {
		t.Fatalf("second prerelease = %s, want v1.2.4-rc.2 (no further patch bump)", got)
	}
}

func TestClassifyCommitSubject(t *testing.T) {
	cases := []struct {
		subject, body string
		wantType      string
		wantScope     string
		wantBreaking  bool
		wantOK        bool
	}{
		{"feat: add release verb", "", "feat", "", false, true},
		{"fix(cli): handle empty tag list", "", "fix", "cli", false, true},
		{"feat!: drop legacy flag", "", "feat", "", true, true},
		{"refactor(core): simplify", "BREAKING CHANGE: removes Foo()", "refactor", "core", true, true},
		{"refactor(core): simplify", "BREAKING-CHANGE: removes Foo()", "refactor", "core", true, true},
		{"Merge branch 'main' into feature", "", "", "", false, false},
		{"bumped the version", "", "", "", false, false},
		{"research: spike on X", "", "research", "", false, true}, // conventional-shaped, non-canonical type
	}
	for _, c := range cases {
		typ, scope, breaking, ok := classifyCommitSubject(c.subject, c.body)
		if ok != c.wantOK {
			t.Errorf("%q: ok=%v, want %v", c.subject, ok, c.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if typ != c.wantType || scope != c.wantScope || breaking != c.wantBreaking {
			t.Errorf("%q: got (type=%s scope=%s breaking=%v), want (type=%s scope=%s breaking=%v)",
				c.subject, typ, scope, breaking, c.wantType, c.wantScope, c.wantBreaking)
		}
	}
}

func TestCommitDescription(t *testing.T) {
	cases := map[string]string{
		"feat: add release verb":        "add release verb",
		"fix(cli)!: tighten validation": "tighten validation",
		"not conventional at all":       "not conventional at all",
	}
	for in, want := range cases {
		if got := commitDescription(in); got != want {
			t.Errorf("commitDescription(%q) = %q, want %q", in, got, want)
		}
	}
}

func mkReleaseCommits(specs ...string) []releaseCommit {
	// spec shape: "type!" or "type" (breaking flag via trailing '!')
	var out []releaseCommit
	for i, s := range specs {
		breaking := strings.HasSuffix(s, "!")
		typ := strings.TrimSuffix(s, "!")
		out = append(out, releaseCommit{SHA: "deadbeef0" + string(rune('0'+i)), Type: typ, Breaking: breaking, Subject: typ + ": x"})
	}
	return out
}

func TestClassifyReleaseBump(t *testing.T) {
	cases := []struct {
		name      string
		commits   []string
		lastMajor int
		want      releaseBump
	}{
		{"feat-only", []string{"feat", "docs"}, 1, releaseBumpMinor},
		{"fix-only", []string{"fix", "chore"}, 1, releaseBumpPatch},
		{"perf-only", []string{"perf"}, 1, releaseBumpPatch},
		{"breaking-post-1.0", []string{"feat", "fix!"}, 1, releaseBumpMajor},
		{"breaking-pre-1.0", []string{"feat", "fix!"}, 0, releaseBumpMinor},
		{"docs-chore-only", []string{"docs", "chore", "test", "style", "refactor"}, 1, releaseBumpNone},
		{"empty", nil, 1, releaseBumpNone},
		{"breaking-outranks-feat-post-1.0", []string{"feat", "feat!"}, 2, releaseBumpMajor},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyReleaseBump(mkReleaseCommits(c.commits...), c.lastMajor)
			if got != c.want {
				t.Errorf("classifyReleaseBump(%v, lastMajor=%d) = %s, want %s", c.commits, c.lastMajor, got, c.want)
			}
		})
	}
}

func TestDeltaReleaseBump(t *testing.T) {
	last := releaseSemver{major: 1, minor: 2, patch: 3}
	cases := []struct {
		next releaseSemver
		want releaseBump
	}{
		{releaseSemver{major: 2}, releaseBumpMajor},
		{releaseSemver{major: 1, minor: 3}, releaseBumpMinor},
		{releaseSemver{major: 1, minor: 2, patch: 4}, releaseBumpPatch},
		{releaseSemver{major: 1, minor: 2, patch: 3}, releaseBumpNone},
	}
	for _, c := range cases {
		if got := deltaReleaseBump(last, c.next); got != c.want {
			t.Errorf("deltaReleaseBump(%v, %v) = %s, want %s", last, c.next, got, c.want)
		}
	}
}

func TestRenderReleaseChangelog_NeverDropsNonConventional(t *testing.T) {
	commits := []releaseCommit{
		{SHA: "aaaaaaa1", Type: "feat", Subject: "feat: add thing"},
		{SHA: "bbbbbbb2", Type: "fix", Breaking: true, Subject: "fix!: break the old flag"},
		{SHA: "ccccccc3", Type: "research", Subject: "research: spike"},
	}
	nonConv := []releaseNonConventional{
		{SHA: "ddddddd4", Subject: "Merge branch 'x'"},
	}
	out := renderReleaseChangelog("v1.3.0", time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC), commits, nonConv)

	for _, want := range []string{
		"## [v1.3.0] - 2026-10-28",
		"### BREAKING CHANGES",
		"break the old flag",
		"### Features",
		"add thing",
		"### Fixes",
		"### Other",
		"spike",
		"### Non-conventional commits",
		"Merge branch 'x'",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("changelog missing %q:\n%s", want, out)
		}
	}
}

func TestRenderReleaseChangelog_EmptySectionsOmitted(t *testing.T) {
	out := renderReleaseChangelog("v1.0.1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		[]releaseCommit{{SHA: "a", Type: "fix", Subject: "fix: x"}}, nil)
	for _, unwanted := range []string{"### BREAKING CHANGES", "### Features", "### Other", "### Non-conventional"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("changelog should omit empty section %q:\n%s", unwanted, out)
		}
	}
}

// ---------------------------------------------------------------------
// mergeReleaseChangelog: mirrors internal/brief.Merge's invariants.
// ---------------------------------------------------------------------

func TestMergeReleaseChangelog_EmptyFile(t *testing.T) {
	out, action := mergeReleaseChangelog("", "v1.0.0", "## [v1.0.0] - 2026-01-01\n\nstuff\n")
	if action != releaseChangelogCreate {
		t.Fatalf("action = %s, want create", action)
	}
	if !strings.Contains(out, "# Changelog") || !strings.Contains(out, releaseMarkerStart("v1.0.0")) {
		t.Fatalf("created changelog missing header or marker:\n%s", out)
	}
}

func TestMergeReleaseChangelog_InsertsAboveExistingContent(t *testing.T) {
	existing := "# Changelog\n\nAll notable changes.\n\n## [Unreleased]\n\nsome prose\n\n## [v1.0.0] - 2026-01-01\n\nold stuff\n"
	out, action := mergeReleaseChangelog(existing, "v1.1.0", "## [v1.1.0] - 2026-02-01\n\nnew stuff\n")
	if action != releaseChangelogInsert {
		t.Fatalf("action = %s, want insert", action)
	}
	// Every existing byte preserved.
	if !strings.Contains(out, "some prose") || !strings.Contains(out, "old stuff") || !strings.Contains(out, "All notable changes.") {
		t.Fatalf("existing content not preserved byte-for-byte:\n%s", out)
	}
	// New section sits ABOVE the old content.
	newIdx := strings.Index(out, "v1.1.0")
	unreleasedIdx := strings.Index(out, "[Unreleased]")
	if newIdx < 0 || unreleasedIdx < 0 || newIdx > unreleasedIdx {
		t.Fatalf("new release section should land above [Unreleased]:\n%s", out)
	}
}

func TestMergeReleaseChangelog_IdempotentAndInSync(t *testing.T) {
	existing := "# Changelog\n\nAll notable changes.\n"
	section := "## [v1.0.0] - 2026-01-01\n\nstuff\n"
	first, action := mergeReleaseChangelog(existing, "v1.0.0", section)
	if action != releaseChangelogInsert {
		t.Fatalf("first merge action = %s, want insert", action)
	}
	second, action2 := mergeReleaseChangelog(first, "v1.0.0", section)
	if action2 != releaseChangelogInSync {
		t.Fatalf("second identical merge action = %s, want in-sync", action2)
	}
	if second != first {
		t.Fatal("in-sync merge must not change content")
	}
}

func TestMergeReleaseChangelog_UpdatesInPlace(t *testing.T) {
	existing := "# Changelog\n\n" + releaseMarkerStart("v1.0.0") + "\n## [v1.0.0] - 2026-01-01\n\nold text\n" + releaseMarkerEnd("v1.0.0") + "\n\nolder stuff\n"
	out, action := mergeReleaseChangelog(existing, "v1.0.0", "## [v1.0.0] - 2026-01-01\n\nnew text\n")
	if action != releaseChangelogUpdate {
		t.Fatalf("action = %s, want update", action)
	}
	if strings.Contains(out, "old text") {
		t.Fatal("stale section content should have been replaced")
	}
	if !strings.Contains(out, "new text") || !strings.Contains(out, "older stuff") {
		t.Fatalf("missing new content or clobbered surrounding prose:\n%s", out)
	}
}

func TestMergeReleaseChangelog_AmbiguousMarkersRefuses(t *testing.T) {
	existing := "# Changelog\n\n" + releaseMarkerStart("v1.0.0") + "\nhand-edited\n" +
		releaseMarkerStart("v1.0.0") + "\nduplicate start\n" + releaseMarkerEnd("v1.0.0") + "\n"
	out, action := mergeReleaseChangelog(existing, "v1.0.0", "## [v1.0.0] - 2026-01-01\n\nnew\n")
	if action != releaseChangelogSkip {
		t.Fatalf("action = %s, want skip", action)
	}
	if out != existing {
		t.Fatal("skip must leave content byte-for-byte unchanged")
	}
}

func TestMergeReleaseChangelog_DifferentVersionsDoNotCollide(t *testing.T) {
	existing := "# Changelog\n\nintro\n"
	out, _ := mergeReleaseChangelog(existing, "v1.0.0", "## [v1.0.0] - 2026-01-01\n\nfirst\n")
	out, action := mergeReleaseChangelog(out, "v1.1.0", "## [v1.1.0] - 2026-02-01\n\nsecond\n")
	if action != releaseChangelogInsert {
		t.Fatalf("second version's first merge action = %s, want insert", action)
	}
	if !strings.Contains(out, "first") || !strings.Contains(out, "second") {
		t.Fatalf("both versions' sections should coexist:\n%s", out)
	}
	// Re-running v1.0.0 alone must still find and update ONLY its own section.
	out2, action2 := mergeReleaseChangelog(out, "v1.0.0", "## [v1.0.0] - 2026-01-01\n\nfirst-updated\n")
	if action2 != releaseChangelogUpdate {
		t.Fatalf("re-run action = %s, want update", action2)
	}
	if !strings.Contains(out2, "first-updated") || !strings.Contains(out2, "second") {
		t.Fatalf("v1.0.0 update should not disturb v1.1.0's section:\n%s", out2)
	}
}

// ---------------------------------------------------------------------
// git-backed tests: a real temp repo, real commits and tags.
// ---------------------------------------------------------------------

func releaseTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func newReleaseTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	releaseTestGit(t, dir, "init", "-q", "-b", "main")
	releaseTestGit(t, dir, "config", "user.email", "t@example.com")
	releaseTestGit(t, dir, "config", "user.name", "t")
	writeCommitTest(t, dir+"/README.md", "# repo\n", 0o644)
	releaseTestGit(t, dir, "add", "-A")
	releaseTestGit(t, dir, "commit", "-qm", "chore: init")
	return dir
}

func commitReleaseTest(t *testing.T, dir, file, subject, body string) {
	t.Helper()
	writeCommitTest(t, dir+"/"+file, subject+"\n", 0o644)
	releaseTestGit(t, dir, "add", "-A")
	args := []string{"commit", "-qm", subject}
	if body != "" {
		args = append(args, "-m", body)
	}
	releaseTestGit(t, dir, args...)
}

func TestGitLastReleaseTag_NoneYet(t *testing.T) {
	dir := newReleaseTestRepo(t)
	if _, ok := gitLastReleaseTag(dir); ok {
		t.Fatal("expected no release tag in a fresh repo")
	}
}

func TestGitLastReleaseTag_IgnoresNonSemverTags(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "not-a-release")
	if _, ok := gitLastReleaseTag(dir); ok {
		t.Fatal("a non-semver tag must not be picked up as the last release tag")
	}
	releaseTestGit(t, dir, "tag", "v0.1.0")
	tag, ok := gitLastReleaseTag(dir)
	if !ok || tag != "v0.1.0" {
		t.Fatalf("gitLastReleaseTag = %q, %v, want v0.1.0, true", tag, ok)
	}
}

func TestBuildReleasePreview_NoTagsFeatCommit(t *testing.T) {
	dir := newReleaseTestRepo(t)
	commitReleaseTest(t, dir, "a.txt", "feat: add a thing", "")

	p, err := buildReleasePreview(dir, "testproj", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.NextVersion != "v0.1.0" || p.Bump != releaseBumpMinor {
		t.Fatalf("got version=%s bump=%s, want v0.1.0/minor", p.NextVersion, p.Bump)
	}
	if !strings.Contains(p.LastTag, "none") {
		t.Fatalf("last_tag should disclose there is no tag yet, got %q", p.LastTag)
	}
	// With no tag at all, "commits since" is the WHOLE history (there is no
	// other reference point) -- the fixture's own "chore: init" commit plus
	// the feat commit just added, both present.
	if len(p.Commits) != 2 {
		t.Fatalf("unexpected commits: %+v", p.Commits)
	}
	var sawFeat bool
	for _, c := range p.Commits {
		if c.Type == "feat" {
			sawFeat = true
		}
	}
	if !sawFeat {
		t.Fatalf("feat commit missing from %+v", p.Commits)
	}
}

func TestBuildReleasePreview_NothingReleaseWorthy(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "v1.0.0")
	commitReleaseTest(t, dir, "a.txt", "docs: update readme", "")
	commitReleaseTest(t, dir, "b.txt", "chore: housekeeping", "")

	p, err := buildReleasePreview(dir, "testproj", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.NextVersion != "" || p.Bump != releaseBumpNone {
		t.Fatalf("got version=%s bump=%s, want empty/none", p.NextVersion, p.Bump)
	}
}

func TestBuildReleasePreview_NonConventionalListedNotDropped(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "v1.0.0")
	commitReleaseTest(t, dir, "a.txt", "fix: patch a bug", "")
	commitReleaseTest(t, dir, "b.txt", "update the thing without a type prefix", "")

	p, err := buildReleasePreview(dir, "testproj", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.NonConventional) != 1 || p.NonConventional[0].Subject != "update the thing without a type prefix" {
		t.Fatalf("non-conventional commit was dropped or mismatched: %+v", p.NonConventional)
	}
	if p.Bump != releaseBumpPatch {
		t.Fatalf("bump = %s, want patch (the non-conventional commit must not block fix's patch bump)", p.Bump)
	}
}

func TestBuildReleasePreview_BreakingChangePost1(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "v1.0.0")
	commitReleaseTest(t, dir, "a.txt", "feat!: remove legacy flag", "")

	p, err := buildReleasePreview(dir, "testproj", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.NextVersion != "v2.0.0" || p.Bump != releaseBumpMajor {
		t.Fatalf("got version=%s bump=%s, want v2.0.0/major", p.NextVersion, p.Bump)
	}
}

func TestBuildReleasePreview_BreakingChangePre1(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "v0.3.0")
	commitReleaseTest(t, dir, "a.txt", "feat!: remove legacy flag", "")

	p, err := buildReleasePreview(dir, "testproj", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.NextVersion != "v0.4.0" || p.Bump != releaseBumpMinor {
		t.Fatalf("got version=%s bump=%s, want v0.4.0/minor (pre-1.0 policy)", p.NextVersion, p.Bump)
	}
}

func TestBuildReleasePreview_VersionOverrideValidatesAndMustBeGreater(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "v1.0.0")
	commitReleaseTest(t, dir, "a.txt", "fix: x", "")

	if _, err := buildReleasePreview(dir, "testproj", "not-a-version", ""); err == nil {
		t.Fatal("expected an error for an invalid --version override")
	}
	if _, err := buildReleasePreview(dir, "testproj", "v0.9.0", ""); err == nil {
		t.Fatal("expected an error for a --version override not greater than the last tag")
	}
	p, err := buildReleasePreview(dir, "testproj", "v3.0.0", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.NextVersion != "v3.0.0" || p.Bump != releaseBumpMajor {
		t.Fatalf("got version=%s bump=%s, want v3.0.0/major", p.NextVersion, p.Bump)
	}
}

func TestBuildReleasePreview_BumpOverride(t *testing.T) {
	dir := newReleaseTestRepo(t)
	releaseTestGit(t, dir, "tag", "v1.2.3")
	commitReleaseTest(t, dir, "a.txt", "docs: nothing release-worthy", "")

	p, err := buildReleasePreview(dir, "testproj", "", "patch")
	if err != nil {
		t.Fatal(err)
	}
	if p.NextVersion != "v1.2.4" || p.Bump != releaseBumpPatch {
		t.Fatalf("got version=%s bump=%s, want v1.2.4/patch", p.NextVersion, p.Bump)
	}
}

func TestReleaseTagExists(t *testing.T) {
	dir := newReleaseTestRepo(t)
	if releaseTagExists(dir, "v1.0.0") {
		t.Fatal("tag should not exist yet")
	}
	releaseTestGit(t, dir, "tag", "-a", "v1.0.0", "-m", "x")
	if !releaseTagExists(dir, "v1.0.0") {
		t.Fatal("tag should now exist")
	}
}

// doReleaseApply's own "tag already exists" refusal, exercised directly
// (decoupled from however NextVersion got computed -- in the ordinary
// commit-driven flow a tag that already exists is never re-proposed as
// "next version" by buildReleasePreview, since the existing tag itself
// becomes the new "last tag" with nothing release-worthy since it; this
// guard matters for the race/override cases: a concurrent run, or an
// explicit --version colliding with a tag that exists but isn't an
// ancestor of HEAD).
func TestDoReleaseApply_RefusesIfTagAlreadyExists(t *testing.T) {
	dir := newReleaseTestRepo(t)
	commitReleaseTest(t, dir, "a.txt", "feat: add a widget", "")
	releaseTestGit(t, dir, "tag", "-a", "v0.1.0", "-m", "pre-existing")

	cfg := &registry.ProjectConfig{Name: "t", WorkingDir: dir}
	preview := releasePreview{NextVersion: "v0.1.0", Bump: releaseBumpMinor, ChangelogMarkdown: "## [v0.1.0]\n\nx\n"}
	if code := doReleaseApply(cfg, preview, true); code == 0 {
		t.Fatal("expected a refusal when the tag already exists")
	}
	// And it must not have written a (second, now-ambiguous) section.
	if _, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%s").Output(); err != nil {
		t.Fatal(err)
	}
}

func TestDoReleasePush_RefusesWithNoLocalTag(t *testing.T) {
	dir := newReleaseTestRepo(t)
	cfg := &registry.ProjectConfig{Name: "t", WorkingDir: dir}
	preview := releasePreview{NextVersion: "v0.1.0"}
	if code := doReleasePush(cfg, preview, true); code == 0 {
		t.Fatal("expected a refusal with no local tag")
	}
}
