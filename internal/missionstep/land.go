package missionstep

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
)

// landEvidenceSetCalls counts LandEvidenceSet invocations -- a cheap spy
// counter, never read in production logic, that lets cache_test.go prove
// LandCache.Resolve actually SKIPPED the expensive git log on a cache hit
// rather than merely returning the same (coincidentally identical) answer.
var landEvidenceSetCalls atomic.Int64

// DefaultBranch is the branch LandEvidence/LandEvidenceSet read absent an
// explicit override -- the same "main" convention internal/pushaudit
// documents (CLAUDE.md "a project's default branch"). A var, not a const,
// so a caller who already knows a repo's real default branch (e.g. via
// internal/workbench.TrunkBranch) can pass it instead of guessing.
var DefaultBranch = "main"

// recordSep/fieldSep delimit LandEvidenceSet's single `git log` pass.
// Chosen as control bytes a commit message will essentially never contain,
// so no escaping is needed to split the output back into (sha, body) pairs.
const (
	recordSep = "\x1e"
	fieldSep  = "\x1f"
)

// missionTrailerRe matches the lane-rules/CLAUDE.md commit convention: a
// line reading exactly "Mission: m-xxxxxxxx" (8 lowercase-hex chars) inside
// a commit body. (?m) makes ^/$ match per line within the multi-line body.
var missionTrailerRe = regexp.MustCompile(`(?m)^Mission: (m-[0-9a-f]{8})\s*$`)

// LandEvidence probes ONE Mission's Land-step evidence: whether a commit
// reachable from the project's default branch carries a `Mission: <id>`
// trailer in its body. One `git log` subprocess call.
//
// Rendering a whole roadmap (many Missions, one project) should call
// LandEvidenceSet ONCE instead and look up each Mission's id in the
// returned map -- see docs/design-mission-phase-trust.md's "Land evidence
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
//
// UNCACHED: this function itself always runs the git log, every call.
// Callers rendering more than a handful of projects (a fleet-wide board)
// MUST go through LandCache.Resolve instead, which skips this entirely
// when a project's HEAD hasn't moved since the last call -- see cache.go's
// doc comment for the regression this fixes (a 2026-10-21 coordinator
// measurement found `roadmap --board --json` 2-3x slower than main with
// this function called once per project, uncached, including ~130
// workbench-lane clones of this very repo's own multi-thousand-commit
// history). An empty workingDir or one with no commits yet returns an
// error (TestLandEvidenceSetEmptyRepoNoCommits); LandCache's caller-facing
// Resolve degrades that to "no evidence" instead.
func LandEvidenceSet(workingDir, branch string) (map[string]string, error) {
	landEvidenceSetCalls.Add(1)
	if strings.TrimSpace(branch) == "" {
		branch = DefaultBranch
	}
	out, err := runGit(workingDir, "log", branch, "--reverse", "--format=%H"+fieldSep+"%B"+recordSep)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, rec := range strings.Split(out, recordSep) {
		rec = strings.TrimPrefix(rec, "\n")
		if strings.TrimSpace(rec) == "" {
			continue
		}
		sha, body, ok := strings.Cut(rec, fieldSep)
		if !ok {
			continue
		}
		for _, m := range missionTrailerRe.FindAllStringSubmatch(body, -1) {
			id := m[1]
			if _, exists := result[id]; !exists {
				result[id] = sha
			}
		}
	}
	return result, nil
}

// runGit runs one git subprocess in workingDir and returns raw (untrimmed)
// stdout -- LandEvidenceSet's own record format is newline/control-byte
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
