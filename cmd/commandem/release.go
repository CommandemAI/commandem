package main

// cmdRelease implements `commandem release <pattern>`: Conventional-Commits
// driven semver + changelog automation (Track B of the 2026-10-28 release/
// environments design). It is the CLI answer to
// the release proposal note (internal), which documents a human doing this
// exact classification BY HAND (a manual `git log v1.1.0..HEAD --oneline`
// count + a manual type breakdown) because no tool in the repo did it.
//
// Three modes, dry-run-first per the CLI conventions' "audit-shaped verbs
// are dry-run-first" rule:
//   - bare `release <pat>`: preview only. Never touches disk or git state.
//   - `--apply`: writes a managed CHANGELOG.md section, commits it, and
//     creates an annotated tag. Refuses on a dirty tree, a detached HEAD,
//     or an existing tag.
//   - `--push`: a SEPARATE, separately-confirmed step that pushes the
//     tagging commit's branch and the tag to origin. Never force-pushes.
//
// Deterministic only -- no LLM call, no spend, consistent with the
// "measured, not vibes" doctrine (an LLM changelog-polish pass is a stated
// stretch goal, never the default path).
import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/registry"
	gitsrc "github.com/CommandemAI/commandem/internal/sources/git"
)

// ---------------------------------------------------------------------
// semver: a small, self-contained parser/comparator. Deliberately not a
// general-purpose semver library -- just enough to parse a `vX.Y.Z[-pre]`
// git tag, compare two of them, and apply a bump. Kept local to this file
// (cmd/commandem/version.go already has its own, package-private, decorated-
// string variant for `commandem version --check`; a THIRD consumer would be
// the extraction trigger, not a second one).
// ---------------------------------------------------------------------

type releaseSemver struct {
	major, minor, patch int
	pre                 string // prerelease identifier (e.g. "rc.1"); "" = none
}

var releaseSemverRE = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

// parseReleaseSemver parses a strict `[v]X.Y.Z[-pre]` string. Unlike
// version.go's tolerant baseSemver/parseSemver (which extract a version from
// decorated git-describe output), this is the VALIDATING parser release.go
// needs for a `--version` override: it reports ok=false on anything that
// isn't exactly a semver string, rather than best-effort extraction.
func parseReleaseSemver(s string) (releaseSemver, bool) {
	m := releaseSemverRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return releaseSemver{}, false
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	pat, _ := strconv.Atoi(m[3])
	return releaseSemver{major: maj, minor: min, patch: pat, pre: m[4]}, true
}

func (v releaseSemver) String() string {
	s := fmt.Sprintf("v%d.%d.%d", v.major, v.minor, v.patch)
	if v.pre != "" {
		s += "-" + v.pre
	}
	return s
}

// compareReleaseSemver returns -1/0/1 for a<b / a==b / a>b. A prerelease
// version is LOWER than the same major.minor.patch without one (semver
// precedence); among two prereleases this uses a plain string compare of the
// identifier, which is not full semver prerelease-field precedence (numeric
// vs alphanumeric fields) but is sufficient for the one thing release.go
// needs it for: "is this strictly newer than the last tag".
func compareReleaseSemver(a, b releaseSemver) int {
	for _, d := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	default:
		return strings.Compare(a.pre, b.pre)
	}
}

// releaseBump is the computed (or overridden) semver bump kind.
type releaseBump string

const (
	releaseBumpMajor releaseBump = "major"
	releaseBumpMinor releaseBump = "minor"
	releaseBumpPatch releaseBump = "patch"
	releaseBumpNone  releaseBump = "none"
)

func applyReleaseBump(last releaseSemver, bump releaseBump) releaseSemver {
	switch bump {
	case releaseBumpMajor:
		return releaseSemver{major: last.major + 1}
	case releaseBumpMinor:
		return releaseSemver{major: last.major, minor: last.minor + 1}
	case releaseBumpPatch:
		return releaseSemver{major: last.major, minor: last.minor, patch: last.patch + 1}
	default:
		return last
	}
}

// applyReleasePrerelease is the `--bump prerelease` override: if the last tag
// carries no prerelease identifier, it bumps patch and starts "rc.1"; if the
// last tag already ends in a numeric dotted component (the "rc.N" shape this
// function itself produces), it increments that trailing number in place
// (no further patch bump -- still the same unreleased candidate).
func applyReleasePrerelease(last releaseSemver) releaseSemver {
	if last.pre == "" {
		return releaseSemver{major: last.major, minor: last.minor, patch: last.patch + 1, pre: "rc.1"}
	}
	if i := strings.LastIndex(last.pre, "."); i >= 0 {
		if n, err := strconv.Atoi(last.pre[i+1:]); err == nil {
			return releaseSemver{major: last.major, minor: last.minor, patch: last.patch, pre: last.pre[:i+1] + strconv.Itoa(n+1)}
		}
	}
	return releaseSemver{major: last.major, minor: last.minor, patch: last.patch, pre: last.pre + ".1"}
}

// ---------------------------------------------------------------------
// Conventional Commits classification (pure).
// ---------------------------------------------------------------------

// releaseCommit is one commit that parsed as a Conventional Commit. Subject
// is the FULL original subject line (not just the description after the
// type prefix) -- commitDescription strips the prefix on demand for
// rendering, so the `--json` contract always shows exactly what git log
// reported.
type releaseCommit struct {
	SHA      string `json:"sha"`
	Type     string `json:"type"`
	Scope    string `json:"scope,omitempty"`
	Breaking bool   `json:"breaking"`
	Subject  string `json:"subject"`
}

// releaseNonConventional is a commit that did NOT parse as a Conventional
// Commit (a merge commit, a typo'd type, free-text) -- CLAUDE.md's "never
// silently drop" directive means every one of these is still listed, never
// just discarded from the bump calculation.
type releaseNonConventional struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

// conventionalCommitRE matches `type(scope)!: description` / `type: description`.
var conventionalCommitRE = regexp.MustCompile(`^([A-Za-z]+)(\(([^)]*)\))?(!)?:\s*(.+)$`)

// releaseCanonicalTypes are CLAUDE.md's own commit-type vocabulary (the
// "Commit conventions" section's table). A conventional commit using some
// other type word (e.g. "research", "ui", "ci") still parses -- it is NOT
// non-conventional -- it just groups under "Other" in the changelog and
// never contributes to the bump.
var releaseCanonicalTypes = map[string]bool{
	"feat": true, "fix": true, "perf": true, "refactor": true,
	"chore": true, "docs": true, "test": true, "style": true,
}

// releaseTypeOrder is the changelog section order, matching CLAUDE.md's own
// commit-type table ordering.
var releaseTypeOrder = []string{"feat", "fix", "perf", "refactor", "chore", "docs", "test", "style"}

var releaseTypeLabels = map[string]string{
	"feat": "Features", "fix": "Fixes", "perf": "Performance",
	"refactor": "Refactoring", "chore": "Chores", "docs": "Docs",
	"test": "Tests", "style": "Style",
}

// classifyCommitSubject parses one commit's subject + body. ok=false means
// the subject did not match the Conventional Commits grammar at all (the
// non-conventional bucket). Breaking is true for a `!` right after the
// type/scope, OR a "BREAKING CHANGE:"/"BREAKING-CHANGE:" footer line in the
// body (both forms per the Conventional Commits spec, which normalizes the
// hyphenated form to the spaced one).
func classifyCommitSubject(subject, body string) (typ, scope string, breaking, ok bool) {
	m := conventionalCommitRE.FindStringSubmatch(strings.TrimSpace(subject))
	if m == nil {
		return "", "", false, false
	}
	typ = strings.ToLower(m[1])
	scope = m[3]
	breaking = m[4] == "!"
	if !breaking && hasBreakingFooter(body) {
		breaking = true
	}
	return typ, scope, breaking, true
}

func hasBreakingFooter(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "BREAKING CHANGE:") || strings.HasPrefix(t, "BREAKING-CHANGE:") {
			return true
		}
	}
	return false
}

// commitDescription strips the "type(scope)!: " prefix for display, so the
// changelog doesn't read "### Features\n- feat: add X" redundantly under its
// own heading. Falls back to the full subject if it somehow doesn't
// re-parse (defensive; callers only pass subjects that already classified).
func commitDescription(subject string) string {
	m := conventionalCommitRE.FindStringSubmatch(strings.TrimSpace(subject))
	if m == nil {
		return subject
	}
	return m[5]
}

// classifyReleaseBump is the pure bump-rule decision: any breaking commit ->
// major; else any feat -> minor; else any fix/perf -> patch; else (only
// chore/docs/test/style/refactor/other/non-conventional) -> none.
//
// PRE-1.0 POLICY (documented + tested, per the design doc's explicit ask):
// while the last tag's major version is 0, a breaking change bumps MINOR,
// not major. Rationale: semver itself grants 0.x no stability guarantee, so
// there is nothing for a breaking change to "break" that 1.0 promises yet,
// and promoting 0.x to 1.0.0 is an owner decision this tool must never make
// automatically. feat/fix/perf bumps are unaffected by this policy.
func classifyReleaseBump(commits []releaseCommit, lastMajor int) releaseBump {
	hasBreaking, hasFeat, hasFixPerf := false, false, false
	for _, c := range commits {
		if c.Breaking {
			hasBreaking = true
		}
		switch c.Type {
		case "feat":
			hasFeat = true
		case "fix", "perf":
			hasFixPerf = true
		}
	}
	switch {
	case hasBreaking:
		if lastMajor == 0 {
			return releaseBumpMinor
		}
		return releaseBumpMajor
	case hasFeat:
		return releaseBumpMinor
	case hasFixPerf:
		return releaseBumpPatch
	default:
		return releaseBumpNone
	}
}

// ---------------------------------------------------------------------
// Changelog rendering (pure).
// ---------------------------------------------------------------------

func shortReleaseSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// renderReleaseChangelog builds the "## [vX.Y.Z] - date" section (no
// managed markers -- those are added by mergeReleaseChangelog). Grouping
// order: BREAKING CHANGES first (a breaking commit ALSO appears under its
// own type section below, so it's visible both ways), then each canonical
// type in CLAUDE.md's own table order, then "Other" for a conventional-
// shaped commit using a non-canonical type, then non-conventional commits
// listed explicitly (never silently dropped).
func renderReleaseChangelog(version string, date time.Time, commits []releaseCommit, nonConv []releaseNonConventional) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## [%s] - %s\n\n", version, date.Format("2006-01-02"))

	var breaking, other []releaseCommit
	byType := map[string][]releaseCommit{}
	for _, c := range commits {
		if c.Breaking {
			breaking = append(breaking, c)
		}
		if releaseCanonicalTypes[c.Type] {
			byType[c.Type] = append(byType[c.Type], c)
		} else {
			other = append(other, c)
		}
	}

	writeSection := func(heading string, items []releaseCommit) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "### %s\n\n", heading)
		for _, c := range items {
			fmt.Fprintf(&b, "- %s (%s)\n", commitDescription(c.Subject), shortReleaseSHA(c.SHA))
		}
		b.WriteString("\n")
	}

	writeSection("BREAKING CHANGES", breaking)
	for _, t := range releaseTypeOrder {
		writeSection(releaseTypeLabels[t], byType[t])
	}
	writeSection("Other", other)

	if len(nonConv) > 0 {
		b.WriteString("### Non-conventional commits\n\n")
		b.WriteString("_Did not follow Conventional Commits; listed so nothing is silently dropped._\n\n")
		for _, c := range nonConv {
			fmt.Fprintf(&b, "- %s (%s)\n", c.Subject, shortReleaseSHA(c.SHA))
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// ---------------------------------------------------------------------
// Managed CHANGELOG.md section merge (pure) -- same invariants as
// internal/brief.Merge's CLAUDE.md block: content outside the markers is
// preserved byte-for-byte, a byte-identical block is a no-op, and ambiguous
// markers refuse rather than risk corrupting a hand-edited file. Markers are
// scoped PER VERSION (unlike brief's single project-wide block) so each
// release gets its own idempotent section and re-running --apply for the
// SAME version (before it's pushed) updates that one section in place
// without disturbing any other release's section or the user's own prose.
// ---------------------------------------------------------------------

// releaseMarkerAnyPrefix matches ANY version's managed-block marker
// (version-agnostic) -- used only to find where an already-inserted block
// from a PRIOR release.go run begins, never to parse a specific version.
const releaseMarkerAnyPrefix = "<!-- commandem:release:"

func releaseMarkerStart(version string) string {
	return releaseMarkerAnyPrefix + version + ":start -->"
}
func releaseMarkerEnd(version string) string { return releaseMarkerAnyPrefix + version + ":end -->" }

type releaseChangelogAction string

const (
	releaseChangelogCreate releaseChangelogAction = "create"
	releaseChangelogInsert releaseChangelogAction = "insert"
	releaseChangelogUpdate releaseChangelogAction = "update"
	releaseChangelogInSync releaseChangelogAction = "in-sync"
	releaseChangelogSkip   releaseChangelogAction = "skip"
)

const releaseChangelogHeader = "# Changelog\n\nAll notable changes to this project are documented here. Versions follow semver tags.\n"

// mergeReleaseChangelog splices `section` (the unmarked "## [...]" text from
// renderReleaseChangelog) into `existing` CHANGELOG.md content, wrapped in
// this version's markers.
func mergeReleaseChangelog(existing, version, section string) (string, releaseChangelogAction) {
	startM, endM := releaseMarkerStart(version), releaseMarkerEnd(version)
	block := startM + "\n" + strings.TrimRight(section, "\n") + "\n" + endM

	if strings.TrimSpace(existing) == "" {
		return releaseChangelogHeader + "\n" + block + "\n", releaseChangelogCreate
	}

	sc := strings.Count(existing, startM)
	ec := strings.Count(existing, endM)
	si := strings.Index(existing, startM)
	ei := strings.Index(existing, endM)

	switch {
	case sc == 0 && ec == 0:
		// No section for THIS version yet: insert right before the first
		// existing "## " heading (Unreleased, or a prior release section)
		// OR the first ALREADY-managed release block from an earlier run,
		// whichever comes first -- so the newest release always lands at
		// the top, every existing byte (Unreleased's prose included) is
		// preserved untouched, and a second/third release's insertion
		// stops BEFORE a prior release's own markers rather than matching
		// the "## [vX.Y.Z]" heading nested inside them (that heading also
		// starts with "\n## ", so searching for it alone would insert
		// INSIDE the previous version's block and corrupt it).
		idx := -1
		if i := strings.Index(existing, "\n## "); i >= 0 {
			idx = i + 1 // position right after the newline, at "#"
		}
		if j := strings.Index(existing, releaseMarkerAnyPrefix); j >= 0 && (idx < 0 || j < idx) {
			idx = j
		}
		if idx < 0 {
			sep := "\n\n"
			if strings.HasSuffix(existing, "\n\n") {
				sep = ""
			} else if strings.HasSuffix(existing, "\n") {
				sep = "\n"
			}
			return existing + sep + block + "\n", releaseChangelogInsert
		}
		head := existing[:idx]
		tail := existing[idx:]
		return head + block + "\n\n" + tail, releaseChangelogInsert

	case sc != 1 || ec != 1 || ei < si:
		// Ambiguous (prose quoting the literal marker, or a hand-edited
		// boundary): refuse surgery, same as internal/brief.Merge.
		return existing, releaseChangelogSkip

	default:
		endAfter := ei + len(endM)
		newContent := existing[:si] + block + existing[endAfter:]
		if newContent == existing {
			return existing, releaseChangelogInSync
		}
		return newContent, releaseChangelogUpdate
	}
}

// ---------------------------------------------------------------------
// Git plumbing (side-effecting).
// ---------------------------------------------------------------------

type releaseRawCommit struct {
	SHA, Subject, Body string
}

const releaseLogSep1 = "\x01"
const releaseLogSep2 = "\x02"

// gitLastReleaseTag returns the nearest semver-shaped tag reachable from
// HEAD (`git describe --tags --abbrev=0`, filtered to a vX.Y.Z-only glob so
// an unrelated tag never gets mistaken for a release tag), or ok=false if
// there is none.
func gitLastReleaseTag(dir string) (string, bool) {
	out, err := exec.Command("git", "-C", dir, "describe", "--tags", "--abbrev=0",
		"--match", "v[0-9]*.[0-9]*.[0-9]*").Output()
	if err != nil {
		return "", false
	}
	tag := strings.TrimSpace(string(out))
	if _, ok := parseReleaseSemver(tag); !ok {
		return "", false
	}
	return tag, true
}

// gitCommitsSinceRelease lists every commit from lastTag (exclusive, or the
// whole history if lastTag is "") to HEAD, oldest-first-is-NOT-guaranteed
// (git log is newest-first; renderReleaseChangelog doesn't depend on order
// beyond grouping, so this is left in git's natural order).
func gitCommitsSinceRelease(dir, lastTag string) ([]releaseRawCommit, error) {
	rangeArg := "HEAD"
	if lastTag != "" {
		rangeArg = lastTag + "..HEAD"
	}
	out, err := exec.Command("git", "-C", dir, "log", rangeArg,
		"--pretty=format:%H"+releaseLogSep1+"%s"+releaseLogSep1+"%b"+releaseLogSep2).Output()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	var commits []releaseRawCommit
	for _, chunk := range strings.Split(string(out), releaseLogSep2) {
		chunk = strings.TrimPrefix(chunk, "\n")
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		parts := strings.SplitN(chunk, releaseLogSep1, 3)
		if len(parts) != 3 {
			continue
		}
		commits = append(commits, releaseRawCommit{
			SHA:     strings.TrimSpace(parts[0]),
			Subject: strings.TrimSpace(parts[1]),
			Body:    strings.TrimRight(parts[2], "\n"),
		})
	}
	return commits, nil
}

func buildReleaseCommits(raws []releaseRawCommit) (commits []releaseCommit, nonConv []releaseNonConventional) {
	for _, r := range raws {
		typ, scope, breaking, ok := classifyCommitSubject(r.Subject, r.Body)
		if !ok {
			nonConv = append(nonConv, releaseNonConventional{SHA: r.SHA, Subject: r.Subject})
			continue
		}
		commits = append(commits, releaseCommit{SHA: r.SHA, Type: typ, Scope: scope, Breaking: breaking, Subject: r.Subject})
	}
	return commits, nonConv
}

func releaseTagExists(dir, tag string) bool {
	err := exec.Command("git", "-C", dir, "rev-parse", "-q", "--verify", "refs/tags/"+tag).Run()
	return err == nil
}

func currentReleaseBranch(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runReleaseGit(dir string, args ...string) error {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ---------------------------------------------------------------------
// Preview assembly + the cobra entrypoint.
// ---------------------------------------------------------------------

// releasePreview is the full `release <pat>` dry-run contract, and also
// `--json`'s top-level object.
type releasePreview struct {
	Project           string                   `json:"project"`
	LastTag           string                   `json:"last_tag"`
	NextVersion       string                   `json:"next_version,omitempty"`
	Bump              releaseBump              `json:"bump"`
	Commits           []releaseCommit          `json:"commits"`
	NonConventional   []releaseNonConventional `json:"non_conventional"`
	ChangelogMarkdown string                   `json:"changelog_markdown"`
}

// buildReleasePreview is the pure-ish core (one git fan-out, no writes):
// resolve the last tag, classify every commit since it, compute (or accept
// an override for) the next version, and render the changelog section.
func buildReleasePreview(workingDir, projectName, versionOverride, bumpOverride string) (releasePreview, error) {
	lastTag, hadTag := gitLastReleaseTag(workingDir)
	lastVersion := releaseSemver{} // v0.0.0 when there is no tag yet
	if hadTag {
		lastVersion, _ = parseReleaseSemver(lastTag)
	}
	displayLastTag := lastTag
	if !hadTag {
		displayLastTag = "none (treating as v0.0.0)"
	}

	raws, err := gitCommitsSinceRelease(workingDir, lastTag)
	if err != nil {
		return releasePreview{}, err
	}
	commits, nonConv := buildReleaseCommits(raws)

	var bump releaseBump
	var next releaseSemver
	haveNext := false

	switch {
	case versionOverride != "":
		v, ok := parseReleaseSemver(versionOverride)
		if !ok {
			return releasePreview{}, fmt.Errorf("--version %q is not a valid semver (expected vX.Y.Z or X.Y.Z)", versionOverride)
		}
		if hadTag && compareReleaseSemver(v, lastVersion) <= 0 {
			return releasePreview{}, fmt.Errorf("--version %s must be greater than the last tag %s", v, lastTag)
		}
		next = v
		haveNext = true
		bump = deltaReleaseBump(lastVersion, next)
	case bumpOverride != "":
		if bumpOverride == "prerelease" {
			next = applyReleasePrerelease(lastVersion)
		} else {
			next = applyReleaseBump(lastVersion, releaseBump(bumpOverride))
		}
		haveNext = true
		bump = releaseBump(bumpOverride)
		if bumpOverride == "prerelease" {
			bump = deltaReleaseBump(lastVersion, next)
		}
	default:
		bump = classifyReleaseBump(commits, lastVersion.major)
		if bump != releaseBumpNone {
			next = applyReleaseBump(lastVersion, bump)
			haveNext = true
		}
	}

	nextStr := ""
	changelogMD := ""
	if haveNext {
		nextStr = next.String()
		changelogMD = renderReleaseChangelog(nextStr, time.Now(), commits, nonConv)
	}

	return releasePreview{
		Project:           projectName,
		LastTag:           displayLastTag,
		NextVersion:       nextStr,
		Bump:              bump,
		Commits:           commits,
		NonConventional:   nonConv,
		ChangelogMarkdown: changelogMD,
	}, nil
}

// deltaReleaseBump reports which semver field actually changed between last
// and next -- used so an explicit `--version`/`--bump prerelease` override
// still reports an honest "bump" classification (the field is a single
// source of truth regardless of how next_version was derived).
func deltaReleaseBump(last, next releaseSemver) releaseBump {
	switch {
	case next.major != last.major:
		return releaseBumpMajor
	case next.minor != last.minor:
		return releaseBumpMinor
	case next.patch != last.patch:
		return releaseBumpPatch
	default:
		return releaseBumpNone
	}
}

func emitReleasePreview(p releasePreview, jsonOut bool) int {
	if jsonOut {
		return emitJSON(p)
	}
	fmt.Printf("Project: %s\n", p.Project)
	fmt.Printf("Last tag: %s\n", p.LastTag)
	if p.NextVersion == "" {
		fmt.Println("\nNothing release-worthy since the last tag (only chore/docs/test/style/refactor commits, or none at all).")
		fmt.Println("Pass --version or --bump to force a release anyway.")
	} else {
		fmt.Printf("Next version: %s (%s bump)\n", p.NextVersion, p.Bump)
	}
	if len(p.NonConventional) > 0 {
		fmt.Printf("\n%d commit(s) did not follow Conventional Commits:\n", len(p.NonConventional))
		for _, c := range p.NonConventional {
			fmt.Printf("  %s %s\n", shortReleaseSHA(c.SHA), c.Subject)
		}
	}
	if p.ChangelogMarkdown != "" {
		fmt.Println("\n--- changelog preview ---")
		fmt.Println(p.ChangelogMarkdown)
	}
	return 0
}

func cmdRelease(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: release requires a single <project> pattern.")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	versionOverride, _ := cmd.Flags().GetString("version")
	bumpOverride, _ := cmd.Flags().GetString("bump")
	apply, _ := cmd.Flags().GetBool("apply")
	push, _ := cmd.Flags().GetBool("push")
	yes, _ := cmd.Flags().GetBool("yes")

	if bumpOverride != "" {
		switch bumpOverride {
		case "major", "minor", "patch", "prerelease":
		default:
			fmt.Fprintf(os.Stderr, "commandem: --bump must be major, minor, patch, or prerelease (got %q).\n", bumpOverride)
			return 2
		}
	}
	if versionOverride != "" && bumpOverride != "" {
		fmt.Fprintln(os.Stderr, "commandem: pass only one of --version / --bump.")
		return 2
	}

	if !apply && !push {
		preview, err := buildReleasePreview(cfg.WorkingDir, cfg.Name, versionOverride, bumpOverride)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		return emitReleasePreview(preview, jsonOut)
	}

	// --push WITHOUT --apply targets whatever release tag ALREADY exists
	// locally (presumably from an earlier, separate `--apply` run) -- it
	// deliberately does NOT recompute "next version from commits since the
	// last tag", because by the time a prior --apply has run, that tag IS
	// the last tag and there are (normally) no new commits since it: a
	// fresh computation would see "nothing release-worthy" and refuse even
	// though there is a real, unpushed tag sitting right there. --version
	// names a specific existing tag to push instead of the latest one.
	if push && !apply {
		target := versionOverride
		if target == "" {
			tag, ok := gitLastReleaseTag(cfg.WorkingDir)
			if !ok {
				fmt.Fprintf(os.Stderr, "commandem: nothing to push -- no local release tag in %s (run `commandem release %s --apply` first).\n", cfg.Name, cfg.Name)
				return 1
			}
			target = tag
		} else if _, ok := parseReleaseSemver(target); !ok {
			fmt.Fprintf(os.Stderr, "commandem: --version %q is not a valid semver (expected vX.Y.Z or X.Y.Z).\n", target)
			return 2
		}
		preview := releasePreview{Project: cfg.Name, NextVersion: target}
		if code := doReleasePush(cfg, preview, yes); code != 0 {
			return code
		}
		if jsonOut {
			return emitJSON(map[string]any{"project": cfg.Name, "version": target, "applied": false, "pushed": true})
		}
		return 0
	}

	preview, err := buildReleasePreview(cfg.WorkingDir, cfg.Name, versionOverride, bumpOverride)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if preview.NextVersion == "" {
		fmt.Fprintln(os.Stderr, "commandem: nothing release-worthy since the last tag -- pass --version or --bump to force a release.")
		return 1
	}

	combined := apply && push
	confirmed := yes
	if combined && !yes {
		fmt.Printf("\nRelease %s %s on %s? writes CHANGELOG.md, commits `chore(release): %s`, "+
			"tags %s, and pushes the commit + tag to origin.\n[y/N] ",
			preview.NextVersion, preview.Bump, cfg.Name, preview.NextVersion, preview.NextVersion)
		if !confirmStdin() {
			fmt.Println("Aborted.")
			return 0
		}
		confirmed = true
	}

	if apply {
		if code := doReleaseApply(cfg, preview, confirmed); code != 0 {
			return code
		}
	}
	if push {
		if code := doReleasePush(cfg, preview, confirmed); code != 0 {
			return code
		}
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"project": cfg.Name,
			"version": preview.NextVersion,
			"bump":    preview.Bump,
			"applied": apply,
			"pushed":  push,
		})
	}
	return 0
}

// confirmStdin reads one line from stdin and reports whether it was an
// affirmative y/yes answer -- the shared [y/N] idiom cmdDeploy already uses.
func confirmStdin() bool {
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// doReleaseApply refuses on a dirty tree, a detached HEAD, or an existing
// tag; otherwise it writes the managed CHANGELOG.md section, commits it, and
// creates the annotated tag. confirmed=true skips its own [y/N] prompt (the
// combined --apply --push path already confirmed once).
func doReleaseApply(cfg *registry.ProjectConfig, preview releasePreview, confirmed bool) int {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	gs := gitsrc.Fetch(ctx, []string{cfg.WorkingDir})[cfg.WorkingDir]
	if gs.Dirty {
		fmt.Fprintln(os.Stderr, "commandem: release --apply refuses on a dirty working tree -- commit or stash first.")
		return 1
	}
	if gs.Branch == "" || gs.Branch == "(detached)" {
		fmt.Fprintln(os.Stderr, "commandem: release --apply refuses on a detached HEAD -- check out a branch first.")
		return 1
	}
	if releaseTagExists(cfg.WorkingDir, preview.NextVersion) {
		fmt.Fprintf(os.Stderr, "commandem: tag %s already exists in %s.\n", preview.NextVersion, cfg.Name)
		return 1
	}

	changelogPath := cfg.WorkingDir + "/CHANGELOG.md"
	existing, readErr := os.ReadFile(changelogPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		fmt.Fprintf(os.Stderr, "commandem: reading CHANGELOG.md: %v\n", readErr)
		return 1
	}
	newContent, action := mergeReleaseChangelog(string(existing), preview.NextVersion, preview.ChangelogMarkdown)
	if action == releaseChangelogSkip {
		fmt.Fprintf(os.Stderr, "commandem: CHANGELOG.md has ambiguous commandem:release:%s markers -- refusing to touch it. Fix by hand.\n", preview.NextVersion)
		return 1
	}

	if !confirmed {
		fmt.Printf("\nRelease %s %s on %s? writes CHANGELOG.md, commits `chore(release): %s`, tags %s.\n[y/N] ",
			preview.NextVersion, preview.Bump, cfg.Name, preview.NextVersion, preview.NextVersion)
		if !confirmStdin() {
			fmt.Println("Aborted.")
			return 0
		}
	}

	if action != releaseChangelogInSync {
		if err := brief.AtomicWrite(changelogPath, []byte(newContent)); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: writing CHANGELOG.md: %v\n", err)
			return 1
		}
		if err := runReleaseGit(cfg.WorkingDir, "add", "CHANGELOG.md"); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		commitMsg := "chore(release): " + preview.NextVersion
		if err := runReleaseGit(cfg.WorkingDir, "commit", "-m", commitMsg); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}

	if err := runReleaseGit(cfg.WorkingDir, "tag", "-a", preview.NextVersion, "-m", preview.ChangelogMarkdown); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: tagged %s on %s.\n", preview.NextVersion, cfg.Name)
	return 0
}

// doReleasePush pushes the tagging commit's branch and the tag to origin.
// Refuses if the local tag doesn't exist (the "run --apply first" case).
// Never force-pushes.
func doReleasePush(cfg *registry.ProjectConfig, preview releasePreview, confirmed bool) int {
	if !releaseTagExists(cfg.WorkingDir, preview.NextVersion) {
		fmt.Fprintf(os.Stderr, "commandem: nothing to push -- no local tag %s (run `commandem release %s --apply` first).\n",
			preview.NextVersion, cfg.Name)
		return 1
	}
	branch := currentReleaseBranch(cfg.WorkingDir)
	if branch == "" || branch == "HEAD" {
		fmt.Fprintln(os.Stderr, "commandem: release --push refuses on a detached HEAD -- check out a branch first.")
		return 1
	}

	if !confirmed {
		fmt.Printf("\nPush %s and tag %s to origin? [y/N] ", branch, preview.NextVersion)
		if !confirmStdin() {
			fmt.Println("Aborted.")
			return 0
		}
	}

	if err := runReleaseGit(cfg.WorkingDir, "push", "origin", branch); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: pushing %s failed: %v\n", branch, err)
		return 1
	}
	if err := runReleaseGit(cfg.WorkingDir, "push", "origin", preview.NextVersion); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: pushing tag %s failed: %v\n", preview.NextVersion, err)
		return 1
	}
	fmt.Printf("commandem: pushed %s and tag %s to origin.\n", branch, preview.NextVersion)
	return 0
}
