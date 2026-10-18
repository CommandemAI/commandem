// Package findings validates a Bug hunter style findings report -- a JSON
// array of {file, line, grade, detail} entries, the exact shape
// bug-hunter-auditor.toml's system prompt asks an auditor to emit and its
// outcome gate's check script already structurally validates (findings.json
// parses, every entry cites a file and line and carries a confirmed/
// plausible grade).
//
// That gate deliberately stops short of one thing (documented as a
// Limitations entry on the contract wherever it is instantiated, and in the
// template's own header comment): it never checks that a cited file:line
// still exists AT HEAD. A finding can cite a line that was already fixed,
// moved, or never existed, and the structural gate alone cannot catch it --
// only a real read of the repository at the revision the finding claims to
// describe can. This package is that read: Mission 778 task T2's "findings
// validator", the piece the bug-hunter-auditor gate's own limitations name
// as deferred work.
//
// It never mutates anything and never trusts the working tree, only HEAD --
// the same revision a finding is supposed to describe (an uncommitted
// change to the cited file would make a HEAD-only check wrongly convict or
// acquit a finding against stale content, which is exactly the class of
// "measuring the wrong thing" CLAUDE.md's causal-design directive warns
// against).
package findings

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const (
	GradeConfirmed = "confirmed"
	GradePlausible = "plausible"

	// MaxFindings bounds a single report the way agentdef.MaxFileBytes bounds
	// a definition file -- a findings report is read, not authored by hand,
	// but an unbounded array is still an unbounded cost to validate.
	MaxFindings = 2000
)

// Finding is one entry of a Bug hunter style findings.json report.
type Finding struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Grade  string `json:"grade"`
	Detail string `json:"detail"`
}

// Parse strictly decodes a findings report, rejecting exactly what
// bug-hunter-auditor.toml's gate check script already rejects (a parse
// error, a non-array top level, an empty array, a missing/empty file, a
// non-positive line, an ungraded or mis-graded entry, a missing detail) --
// so a malformed report fails here before ever reaching ValidateAtHEAD,
// which assumes every Finding it receives is already structurally sound.
func Parse(data []byte) ([]Finding, error) {
	var raw []json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("findings report does not parse as a JSON array: %w", err)
	}
	// Decode alone accepts a valid prefix. Observe EOF before admitting any
	// entries so a second document or malformed suffix cannot be ignored.
	var trailing json.RawMessage
	if err := dec.Decode(&trailing); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("findings report has invalid trailing data: %w", err)
		}
		return nil, fmt.Errorf("findings report must contain exactly one JSON array")
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("findings report must be a nonempty array")
	}
	if len(raw) > MaxFindings {
		return nil, fmt.Errorf("findings report exceeds %d entries", MaxFindings)
	}
	out := make([]Finding, 0, len(raw))
	for i, item := range raw {
		var f Finding
		d := json.NewDecoder(bytes.NewReader(item))
		d.DisallowUnknownFields()
		if err := d.Decode(&f); err != nil {
			return nil, fmt.Errorf("finding %d: %w", i, err)
		}
		if strings.TrimSpace(f.File) == "" {
			return nil, fmt.Errorf("finding %d: missing file", i)
		}
		if f.Line < 1 {
			return nil, fmt.Errorf("finding %d: line must be >= 1, got %d", i, f.Line)
		}
		if f.Grade != GradeConfirmed && f.Grade != GradePlausible {
			return nil, fmt.Errorf("finding %d: grade must be %q or %q, got %q", i, GradeConfirmed, GradePlausible, f.Grade)
		}
		if strings.TrimSpace(f.Detail) == "" {
			return nil, fmt.Errorf("finding %d: missing detail", i)
		}
		out = append(out, f)
	}
	return out, nil
}

// Result is one Finding's verdict against the real repository at HEAD.
type Result struct {
	Finding Finding
	Valid   bool
	// Reason is empty when Valid; otherwise a short, human-readable cause
	// ("file does not exist at HEAD", "line 412 is beyond the file's 300
	// lines at HEAD").
	Reason string
}

// ValidateAtHEAD checks every finding's File:Line against workingDir's git
// HEAD: a canonical repository-relative path must name a regular blob at
// that revision, and Line must fall within
// [1, N] where N is the file's line count at that same revision. Findings
// citing the same file share one blob read rather than one subprocess per
// finding. HEAD is resolved once to a full commit ID before any file read;
// a concurrent ref advance cannot combine different revisions in one report.
//
// It returns an error only for an infrastructure problem (workingDir is not
// a git repository, or a git invocation itself fails for a reason other
// than "path does not exist at HEAD", e.g. a corrupt repository) -- a
// finding citing an absent, nonregular or otherwise wrong location is NOT an error, it is a Result
// with Valid=false, exactly like the structural gate script's own
// discipline of reporting rather than panicking.
func ValidateAtHEAD(ctx context.Context, workingDir string, fs []Finding) ([]Result, error) {
	if err := requireGitRepo(ctx, workingDir); err != nil {
		return nil, err
	}
	revision, err := resolveHEADCommit(ctx, workingDir)
	if err != nil {
		return nil, err
	}

	type fileState struct {
		lines  int
		reason string // known absence, nonregular entry or noncanonical citation
	}
	cache := map[string]fileState{}

	results := make([]Result, 0, len(fs))
	for _, f := range fs {
		state, cached := cache[f.File]
		if !cached {
			reason, err := classifyHEADLocation(ctx, workingDir, revision, f.File)
			if err != nil {
				return nil, err
			}
			state.reason = reason
			if reason == "" {
				n, err := lineCountAtHEAD(ctx, workingDir, revision, f.File)
				if err != nil {
					return nil, fmt.Errorf("read committed finding evidence: %w", err)
				}
				state.lines = n
			}
			cache[f.File] = state
		}
		if state.reason != "" {
			results = append(results, Result{Finding: f, Valid: false, Reason: fmt.Sprintf("%s %s", f.File, state.reason)})
			continue
		}
		if f.Line > state.lines {
			results = append(results, Result{Finding: f, Valid: false, Reason: fmt.Sprintf("line %d is beyond %s's %d lines at HEAD", f.Line, f.File, state.lines)})
			continue
		}
		results = append(results, Result{Finding: f, Valid: true})
	}
	return results, nil
}

// AllValid is the convenience a gate CHECK command wants: true only when
// every result discriminated clean (mirrors AggregateAll).
func AllValid(results []Result) bool {
	for _, r := range results {
		if !r.Valid {
			return false
		}
	}
	return len(results) > 0
}

func requireGitRepo(ctx context.Context, workingDir string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir, "rev-parse", "--git-dir")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s is not a git repository: %w", workingDir, err)
	}
	return nil
}

// resolveHEADCommit anchors this invocation to the observed commit, not a
// mutable ref name. A missing/unborn/noncommit HEAD cannot anchor a report.
func resolveHEADCommit(ctx context.Context, workingDir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir, "rev-parse", "--verify", "HEAD^{commit}")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("resolve HEAD commit: %w", err)
	}
	oid := strings.TrimSpace(string(out))
	if len(oid) != 40 && len(oid) != 64 {
		return "", fmt.Errorf("resolve HEAD commit: Git returned an invalid full object ID")
	}
	if _, err := hex.DecodeString(oid); err != nil {
		return "", fmt.Errorf("resolve HEAD commit: Git returned an invalid full object ID")
	}
	return oid, nil
}

// lineCountAtHEAD reads path's content at the pinned HEAD commit via `git show`, never the
// working tree -- an uncommitted edit to the cited file must not change a
// finding's verdict, since the finding describes HEAD. Returns an error
// (never a line count) when the blob cannot be read. Exact tree inspection
// established presence first; read failure is unavailable infrastructure,
// not an observation that the path is absent.
func lineCountAtHEAD(ctx context.Context, workingDir, revision, path string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir, "show", revision+":"+path)
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("read %s at HEAD: %w", path, err)
	}
	text := string(out)
	if text == "" {
		return 0, nil
	}
	n := strings.Count(text, "\n")
	if !strings.HasSuffix(text, "\n") {
		n++ // a final line with no trailing newline still counts
	}
	return n, nil
}
