package codescan

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

// maxFileBytes skips a file larger than this (a vendored bundle, a data
// blob) -- the same bounded-index doctrine as internal/coderag, applied to a
// per-file read instead of a chunk ceiling.
const maxFileBytes = 1 << 20 // 1 MiB

// maxFilesPerProject caps how many files one project scan reads, so a
// single enormous repo can't make a fleet-wide `commandem codescan` hang.
// Truncation is disclosed (ProjectReport.Truncated), never silent.
const maxFilesPerProject = 5000

// skipExts is a DENYLIST of extensions never worth reading as text: images,
// archives, compiled binaries, fonts, and other opaque formats a regex scan
// can never meaningfully match. A denylist, not an allowlist, is the right
// shape here: secrets-hardcoded-credential has NO PathFilter (it is
// deliberately broad -- a credential can leak into a shell script, a config
// file, a Dockerfile, anything), so an allowlist narrow enough for the
// language-specific rules would silently starve that one of input.
// codescan_test.go's TestScanExtsCoversRulePathFilters guards against a rule
// whose own labelled true-positive example would be skipped by this list.
var skipExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".ico": true, ".webp": true, ".bmp": true,
	".zip": true, ".tar": true, ".gz": true, ".tgz": true, ".jar": true, ".whl": true, ".7z": true,
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".a": true, ".o": true, ".bin": true,
	".woff": true, ".woff2": true, ".ttf": true, ".eot": true, ".otf": true,
	".mp4": true, ".mov": true, ".mp3": true, ".wav": true, ".pdf": true,
	".pyc": true, ".class": true, ".wasm": true,
}

// worthReading reports whether path is plausible TEXT source worth reading
// and checking -- everything except the denylist above, bounded elsewhere by
// maxFileBytes (a binary file without a recognized extension is still
// filtered out by Check simply finding nothing, at the cost of one read; the
// size cap keeps that cost bounded).
func worthReading(path string) bool {
	return !skipExts[strings.ToLower(filepath.Ext(path))]
}

// ProjectScanRequest pairs a project name with the working dir to scan.
type ProjectScanRequest struct {
	Name string
	Dir  string
	// Diff, when true, scans only files with uncommitted changes
	// (`git diff --name-only` + staged), instead of the whole tracked tree --
	// the fast pre-commit-shaped mode (`commandem codescan --diff`).
	Diff bool
}

// ProjectReport is one project's scan outcome.
type ProjectReport struct {
	Findings     []Finding
	ScannedAt    time.Time
	FilesScanned int
	Truncated    bool
	// NoGit marks a project with no .git (or a git error listing files) --
	// a disclosed skip, matching `search`'s non-git handling, never a
	// silent empty "clean" result.
	NoGit bool
}

// ScanOutcome is one project's scan result (or the error that prevented it).
type ScanOutcome struct {
	Name   string
	Report ProjectReport
	Err    error
}

// ScanProject scans one project: lists candidate files (git-tracked, so
// .gitignore is honored, matching `search`'s posture), reads each one worth
// reading, and runs Check against it. Pure read-only I/O; never writes.
func ScanProject(ctx context.Context, req ProjectScanRequest) (ProjectReport, error) {
	now := time.Now().UTC()
	if !isGitDir(req.Dir) {
		return ProjectReport{ScannedAt: now, NoGit: true}, nil
	}

	files, err := listCandidateFiles(ctx, req.Dir, req.Diff)
	if err != nil {
		return ProjectReport{}, err
	}

	truncated := false
	if len(files) > maxFilesPerProject {
		files = files[:maxFilesPerProject]
		truncated = true
	}

	var findings []Finding
	scanned := 0
	for _, rel := range files {
		if ctx.Err() != nil {
			return ProjectReport{}, ctx.Err()
		}
		if !worthReading(rel) {
			continue
		}
		full := filepath.Join(req.Dir, rel)
		info, statErr := os.Lstat(full)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
			continue
		}
		data, readErr := os.ReadFile(full)
		if readErr != nil {
			continue // unreadable file (race, permissions) -- skip, don't fail the batch
		}
		scanned++
		findings = append(findings, Check(rel, string(data))...)
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		return findings[i].Line < findings[j].Line
	})

	return ProjectReport{
		Findings: findings, ScannedAt: now,
		FilesScanned: scanned, Truncated: truncated,
	}, nil
}

// fanout caps concurrent project scans. File reads + regex matching are
// cheap CPU work (no subprocess per file), so this is generous relative to
// vulnscan's subprocess-bound scanFanout.
const fanout = 8

// ScanAll scans each project concurrently (bounded) and returns one outcome
// per project, in input order. A per-project error is captured in its own
// outcome (never aborts the batch) -- the same offline-tolerant discipline
// as the snapshot fan-out and vulnscan.ScanAll.
func ScanAll(ctx context.Context, reqs []ProjectScanRequest) []ScanOutcome {
	outcomes := make([]ScanOutcome, len(reqs))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(fanout)
	for i, r := range reqs {
		i, r := i, r
		g.Go(func() error {
			rep, err := ScanProject(gctx, r)
			outcomes[i] = ScanOutcome{Name: r.Name, Report: rep, Err: err}
			return nil
		})
	}
	_ = g.Wait()
	return outcomes
}

func isGitDir(dir string) bool {
	if dir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	return st.IsDir() || st.Mode().IsRegular() // a regular file for a worktree's .git pointer
}

// listCandidateFiles returns repo-relative paths. diffOnly scopes to files
// with uncommitted changes (working tree + staged, deduplicated); otherwise
// every git-tracked file (so .gitignore and .git/info/exclude are honored,
// same posture as `search`'s git grep).
func listCandidateFiles(ctx context.Context, dir string, diffOnly bool) ([]string, error) {
	if diffOnly {
		return listDiffFiles(ctx, dir)
	}
	out, err := runGitCmd(ctx, dir, "ls-files")
	if err != nil {
		return nil, err
	}
	return splitNonEmptyLines(out), nil
}

func listDiffFiles(ctx context.Context, dir string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, args := range [][]string{
		{"diff", "--name-only"},
		{"diff", "--cached", "--name-only"},
	} {
		o, err := runGitCmd(ctx, dir, args...)
		if err != nil {
			return nil, fmt.Errorf("git %s failed while listing changed files: %w", strings.Join(args, " "), err)
		}
		for _, f := range splitNonEmptyLines(o) {
			if !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func runGitCmd(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

func splitNonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
