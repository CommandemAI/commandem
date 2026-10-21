package missionstep

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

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
// Uncached by design: docs/design-mission-phase-trust.md's "Land evidence
// cost" owner decision is to ship uncached first and only add caching once
// measured latency warrants it (the causal-design doctrine's "fix only
// what the evidence convicts"). An empty workingDir or one with no commits
// yet returns an empty map, not an error.
func LandEvidenceSet(workingDir, branch string) (map[string]string, error) {
	if strings.TrimSpace(branch) == "" {
		branch = DefaultBranch
	}
	cmd := exec.Command("git", "-C", workingDir, "log", branch, "--reverse",
		"--format=%H"+fieldSep+"%B"+recordSep)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git log %s: %s", branch, msg)
	}
	result := map[string]string{}
	for _, rec := range strings.Split(out.String(), recordSep) {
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
