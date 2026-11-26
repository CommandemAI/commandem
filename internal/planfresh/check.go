// Package planfresh checks a proposed dispatch slice against local main.
package planfresh

import (
	"context"
	"fmt"
	"io/fs"
	"os/exec"
	"strings"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/safegit"
)

// Status is the outcome of a completed freshness check.
type Status string

const (
	Fresh         Status = "fresh"
	AlreadyLanded Status = "already_landed"
)

// Slice supplies exactly one kind of evidence for detecting completed work.
type Slice struct {
	// Commit is a Git commit or ref expected to be reachable from main once
	// landed. A divergent commit can also match a stable patch ID on main.
	// Merge commits and empty commits are compared by ancestry only.
	Commit string
	// Paths are literal repository-relative landing markers. All must exist in
	// main's committed tree to indicate landed work. An absent marker counts as
	// fresh for this check. Only use paths whose presence indicates completion.
	Paths []string
	// Probe is a caller-supplied read-only check. It returns true if the work
	// has landed at baseCommit and must inspect that commit instead of HEAD.
	Probe func(ctx context.Context, repoDir, baseCommit string) (bool, error)
}

// Result records the main SHA inspected and, for a commit check, its common
// ancestor with the slice. MatchingCommit names the equivalent commit on main
// when the check found a patch match. Status is unset if the check fails.
type Result struct {
	Status         Status `json:"status"`
	BaseCommit     string `json:"base_commit"`
	MergeBase      string `json:"merge_base,omitempty"`
	MatchingCommit string `json:"matching_commit,omitempty"`
}

// Check pins local main and evaluates the slice against that snapshot. A
// dispatcher can admit the slice when Check returns Fresh without an error.
func Check(ctx context.Context, repoDir string, slice Slice) (Result, error) {
	if repoDir == "" {
		return Result{}, fmt.Errorf("plan freshness requires a repository directory")
	}
	if err := slice.validate(); err != nil {
		return Result{}, err
	}
	base, err := resolveCommit(ctx, repoDir, "refs/heads/main")
	if err != nil {
		return Result{}, err
	}
	result := Result{BaseCommit: base}

	var landed bool
	switch {
	case slice.Commit != "":
		var candidate string
		candidate, err = resolveCommit(ctx, repoDir, slice.Commit)
		if err == nil {
			result.MergeBase, err = mergeBase(ctx, repoDir, base, candidate)
			landed = result.MergeBase == candidate
			if err == nil && !landed && result.MergeBase != base {
				result.MatchingCommit, err = matchingPatch(ctx, repoDir, base, result.MergeBase, candidate)
				landed = result.MatchingCommit != ""
			}
		}
	case len(slice.Paths) > 0:
		landed, err = pathsExist(ctx, repoDir, base, slice.Paths)
	default:
		landed, err = slice.Probe(ctx, repoDir, base)
		if err != nil {
			err = fmt.Errorf("probe plan freshness at %s: %w", base, err)
		}
	}
	if err != nil {
		return result, err
	}
	result.Status = Fresh
	if landed {
		result.Status = AlreadyLanded
	}
	return result, nil
}

func (s Slice) validate() error {
	count := 0
	if s.Commit != "" {
		count++
	}
	if len(s.Paths) > 0 {
		count++
	}
	if s.Probe != nil {
		count++
	}
	if count != 1 {
		return fmt.Errorf("plan freshness requires exactly one of a commit, marker paths, or a probe")
	}
	for _, path := range s.Paths {
		if !fs.ValidPath(path) || path == "." || strings.ContainsRune(path, 0) {
			return fmt.Errorf("invalid repository-relative marker path %q", path)
		}
	}
	return nil
}

func resolveCommit(ctx context.Context, repoDir, ref string) (string, error) {
	out, err := readGit(ctx, repoDir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve plan freshness commit %q: %w", ref, err)
	}
	return strings.TrimSpace(out), nil
}

func mergeBase(ctx context.Context, repoDir, base, candidate string) (string, error) {
	out, err := readGit(ctx, repoDir, "merge-base", "--all", base, candidate)
	if err != nil {
		return "", fmt.Errorf("find merge base for main %s and slice %s: %w", base, candidate, err)
	}
	bases := strings.Fields(out)
	if len(bases) != 1 {
		return "", fmt.Errorf("expected one merge base for main %s and slice %s, found %d", base, candidate, len(bases))
	}
	return bases[0], nil
}

func pathsExist(ctx context.Context, repoDir, base string, paths []string) (bool, error) {
	args := []string{"--literal-pathspecs", "ls-tree", "-t", "-z", "--full-tree", "--name-only", base, "--"}
	out, err := readGit(ctx, repoDir, append(args, paths...)...)
	if err != nil {
		return false, fmt.Errorf("read plan freshness markers at %s: %w", base, err)
	}
	found := make(map[string]bool)
	for _, path := range strings.Split(out, "\x00") {
		found[path] = true
	}
	for _, path := range paths {
		if !found[path] {
			return false, nil
		}
	}
	return true, nil
}

func readGit(ctx context.Context, repoDir string, args ...string) (string, error) {
	out, err := gitCommand(ctx, repoDir, args...).Output()
	return string(out), err
}

func gitCommand(ctx context.Context, repoDir string, args ...string) *exec.Cmd {
	cmd := gitro.Apply(safegit.Command(ctx, repoDir, args...))
	cmd.Env = append(cmd.Env, "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1")
	return cmd
}
