package missionstep

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// landScanCalls counts scanLand invocations -- the shared, expensive
// full-history git log every exported Land-evidence function reduces to.
// A cheap spy counter, never read in production logic, that lets
// cache_test.go prove LandCache.Resolve actually SKIPPED the git log on a
// cache hit rather than merely returning the same (coincidentally
// identical) answer.
var landScanCalls atomic.Int64

// DefaultBranch is the branch LandEvidence/LandEvidenceSet read absent an
// explicit override -- the same "main" convention internal/pushaudit
// documents (CLAUDE.md "a project's default branch"). A var, not a const,
// so a caller who already knows a repo's real default branch (e.g. via
// internal/workbench.TrunkBranch) can pass it instead of guessing.
var DefaultBranch = "main"

// recordSep/fieldSep delimit the single `git log` pass scanLand runs.
// Chosen as control bytes a commit message will essentially never contain,
// so no escaping is needed to split the output back into (sha, date, body)
// triples.
const (
	recordSep = "\x1e"
	fieldSep  = "\x1f"
)

// missionLineRe matches one `Mission:` trailer LINE (the lane-rules/
// CLAUDE.md commit convention) and captures everything after the colon.
// (?m) makes ^/$ match per line within the multi-line body, so a mid-
// sentence mention ("docs: mention Mission: m-dddddddd in prose") is
// correctly rejected -- the line must START with "Mission:", but what
// follows the colon is handled by extractMissionIDs below, not by this
// regex, because real history uses several different shapes there.
var missionLineRe = regexp.MustCompile(`(?m)^Mission:[ \t]*(.+)$`)

// midRe matches one durable Mission ID shape (m-xxxxxxxx, 8 lowercase-hex
// chars) anywhere in a string, word-bounded so it can't partially match
// inside a longer hex run.
var midRe = regexp.MustCompile(`\bm-[0-9a-f]{8}\b`)

// extractMissionIDs returns every durable Mission ID found across all
// `Mission:` trailer lines in body, in the order encountered. Scanning
// the whole line with midRe (rather than requiring the line to be EXACTLY
// "Mission: m-xxxxxxxx") is deliberate: a repo-wide survey of this
// project's own history (2026-10-21, the coordinator's real-output review)
// found several real, legitimate forms a stricter single-ID regex
// silently dropped --
//
//   - "Mission: m-cbf4e861; task: t-af239b39" (the Codex dispatch
//     convention: the id plus a trailing `; key: value` fragment on the
//     same line)
//   - "Mission: 772 (m-7aaf3a41)" (a legacy ordinal immediately followed
//     by the durable id in parens, from a transition period)
//   - "Mission: m-a83c107e (comment added via the claude-flakyperf
//     workbench...)" (an id followed by free-text commentary)
//
// Word-bounding the id pattern and scanning the rest of the line for it
// handles all of these (and any `;`/`,`/whitespace-separated multi-id
// line) without a dedicated grammar per separator: whatever follows a
// valid id is, by construction, not itself a hex character abutting the
// id, so the `\b` boundary holds regardless of what punctuation or prose
// comes next. A line using ONLY a bare ordinal ("Mission: 697") or a
// comma list of ordinals ("Mission: 415, 801") yields no ids here by
// design -- see scanLand's doc comment for why ordinals are not resolved.
func extractMissionIDs(body string) []string {
	var ids []string
	for _, m := range missionLineRe.FindAllStringSubmatch(body, -1) {
		ids = append(ids, midRe.FindAllString(m[1], -1)...)
	}
	return ids
}

// LandEvidence probes ONE Mission's Land-step evidence: whether a commit
// reachable from the project's default branch carries a `Mission: <id>`
// trailer in its body. One `git log` subprocess call.
//
// Rendering a whole roadmap (many Missions, one project) should call
// LandEvidenceSet ONCE instead and look up each Mission's id in the
// returned map -- see the mission phase trust design note (internal)'s "Land evidence
// cost" owner decision (ship uncached, measure, batch if the per-Mission
// cost is real) and the Performance section in this Mission's commit for
// the before/after numbers that convicted the batched path for
// `commandem roadmap`.
func LandEvidence(workingDir, missionID, branch string) (landed bool, commitSHA string, err error) {
	set, err := LandEvidenceSet(workingDir, branch)
	if err != nil {
		return false, "", err
	}
	sha, ok := set[missionID]
	return ok, sha, nil
}

// LandEvidenceSet runs ONE `git log` pass over the project's default
// branch and returns every Mission ID with a landed `Mission: <id>`
// trailer, mapped to the EARLIEST commit that carries it (--reverse, so
// "when did this land" is the first landing, not the most recent mention
// -- a Mission's trailer often repeats across several follow-up commits).
// Thin wrapper over scanLand (LandScan.Land) for callers that don't need
// the earliest-trailer timestamp.
//
// UNCACHED: this function itself always runs the git log, every call.
// Callers rendering more than a handful of projects (a fleet-wide board)
// MUST go through LandCache.Resolve instead, which skips this entirely
// when a project's HEAD hasn't moved since the last call -- see cache.go's
// doc comment for the regression this fixes. An empty workingDir or one
// with no commits yet returns an error (TestLandEvidenceSetEmptyRepoNoCommits);
// LandCache's caller-facing Resolve degrades that to "no evidence" instead.
func LandEvidenceSet(workingDir, branch string) (map[string]string, error) {
	scan, err := scanLand(workingDir, branch)
	if err != nil {
		return nil, err
	}
	return scan.Land, nil
}

// LandScan is scanLand's full result: the Land evidence map plus the
// earliest commit (anywhere in the scanned history) that carried a valid
// `Mission: m-xxxxxxxx` trailer -- the repo-wide cutoff the "legacy"
// trust value (missionstep.go's declared-done override) is computed
// against. Zero EarliestTrailerAt means the project's history has no
// m-id trailer at all (either it never adopted the convention, or only
// ever used the legacy numeric/`Phase:` forms scanLand does not resolve).
type LandScan struct {
	Land map[string]string
	// LandAt is the committer time of each Mission's Land commit (the same
	// earliest commit Land names). Mission m-3dcd3ddc: the Timeline's
	// "actually landed" marker. A Mission in Land always has an entry when
	// the commit's %cI parsed; a parse failure leaves it absent, never zero.
	LandAt            map[string]time.Time
	EarliestTrailerAt time.Time
}

// scanLand is the one, shared, full-history `git log` pass every exported
// Land-evidence function reduces to.
//
// ORDINALS ARE DELIBERATELY NOT RESOLVED. The coordinator's 2026-10-21
// real-output review found the dominant historical form by far is a bare
// roadmap ordinal ("Mission: 697", or several comma-separated: "Mission:
// 415, 801") -- 624 of 808 `Mission:` trailer commits in this repo's own
// history, vs 184 carrying a durable id. roadmap.ParseRef/CanonicalizeRef
// CAN resolve a "Project#N" ordinal, but only against the manifest's
// CURRENT positions -- and cmd/commandem/roadmap.go's own `--rm`/`--move`
// handlers splice/reorder that slice in place (rmIdx removal shifts every
// later Mission's 1-based position down by one; moveMission reorders
// arbitrarily), explicitly disclosing exactly this consequence back into
// the moved/shifted Missions' own comments ("later display positions
// changed"). So a historical ordinal trailer resolved against TODAY's
// manifest can silently name the WRONG Mission if any removal/move
// happened in between -- the mapping is NOT stable, and this package does
// not attempt it. (`Phase: N` -- an even older, now-renamed convention,
// 272 commits -- is left alone for the same reason, and is additionally
// uncertain to even share today's roadmap's ordinal numbering at all.) A
// Mission whose only historical evidence is an ordinal trailer therefore
// reads as having "no linkage data" to this package, which is exactly the
// bucket the "legacy" trust value (missionstep.go) is designed to treat
// quietly rather than as a declared-done-without-evidence mismatch.
func scanLand(workingDir, branch string) (LandScan, error) {
	landScanCalls.Add(1)
	if strings.TrimSpace(branch) == "" {
		branch = DefaultBranch
	}
	out, err := runGit(workingDir, "log", branch, "--reverse",
		"--format=%H"+fieldSep+"%cI"+fieldSep+"%B"+recordSep)
	if err != nil {
		return LandScan{}, err
	}
	scan := LandScan{Land: map[string]string{}, LandAt: map[string]time.Time{}}
	for _, rec := range strings.Split(out, recordSep) {
		rec = strings.TrimPrefix(rec, "\n")
		if strings.TrimSpace(rec) == "" {
			continue
		}
		sha, rest, ok := strings.Cut(rec, fieldSep)
		if !ok {
			continue
		}
		committedAt, body, ok := strings.Cut(rest, fieldSep)
		if !ok {
			continue
		}
		ids := extractMissionIDs(body)
		if len(ids) == 0 {
			continue
		}
		at, atErr := time.Parse(time.RFC3339, committedAt)
		if atErr == nil && scan.EarliestTrailerAt.IsZero() {
			// --reverse means the first commit we see with >=1 id IS the
			// earliest such commit; keep its time.
			scan.EarliestTrailerAt = at
		}
		for _, id := range ids {
			if _, exists := scan.Land[id]; !exists {
				scan.Land[id] = sha
				if atErr == nil {
					scan.LandAt[id] = at
				}
			}
		}
	}
	return scan, nil
}

// runGit runs one git subprocess in workingDir and returns raw (untrimmed)
// stdout -- scanLand's own record format is newline/control-byte
// sensitive, so trimming here would be wrong for it; callers that want a
// single trimmed value (headInfo) trim themselves.
func runGit(workingDir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", workingDir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return out.String(), nil
}

// headInfo resolves BOTH the current branch and its HEAD sha with a
// SINGLE git subprocess call: `git rev-parse HEAD --abbrev-ref HEAD`
// emits the full sha (line 1, --abbrev-ref not yet in effect for this
// arg) then the branch name (line 2, --abbrev-ref now in effect --
// confirmed empirically, since the flag is a per-argument mode git
// applies left-to-right, not a global switch). One call instead of two
// matters here: LandCache.Resolve runs this once per project in a
// fan-out that can cover 100+ projects. A detached HEAD (branch=="HEAD")
// falls back to DefaultBranch.
func headInfo(workingDir string) (sha, branch string, err error) {
	out, err := runGit(workingDir, "rev-parse", "HEAD", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", "", err
	}
	lines := strings.SplitN(strings.TrimRight(out, "\n"), "\n", 2)
	if len(lines) != 2 {
		return "", "", fmt.Errorf("unexpected `git rev-parse` output: %q", out)
	}
	sha = strings.TrimSpace(lines[0])
	branch = strings.TrimSpace(lines[1])
	if branch == "" || branch == "HEAD" {
		branch = DefaultBranch
	}
	return sha, branch, nil
}
