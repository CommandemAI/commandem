package main

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// landGit deliberately separates inspection from the one hook-enabled write.
// Tests supply a transcript runner: they never merge into a real checkout.
type landGit func(write bool, args ...string) (string, error)

var landSHA = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
var landSubject = regexp.MustCompile(`^(feat|fix|docs|test|chore|refactor|perf|build|ci|style|revert)(\([a-z0-9._/-]+\))?!?: .+`)

func validateLandInput(sha, message string) error {
	if !landSHA.MatchString(sha) {
		return fmt.Errorf("land requires a hexadecimal commit ID, not a branch or Git option")
	}
	subject := strings.Split(message, "\n")[0]
	if utf8.RuneCountInString(subject) > 72 || (!strings.HasPrefix(subject, "Merge: ") && !landSubject.MatchString(subject)) || strings.TrimSpace(subject) == "Merge:" {
		return fmt.Errorf("land message requires a conventional subject or 'Merge: <description>', at most 72 characters")
	}
	for _, line := range strings.Split(message, "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "co-authored-by:") {
			return fmt.Errorf("land message must not contain a Co-Authored-By trailer")
		}
	}
	return nil
}

// runLand reuses the caller's existing admission guard before inspection and
// immediately before mutation. merge-tree detects conflicts without changing
// HEAD/index/worktree; Git's commit-msg hook remains authoritative for trailers.
// This is admission, not a lock against unrelated raw Git writers.
func runLand(sha, message string, check func() error, git landGit) (string, error) {
	if err := validateLandInput(sha, message); err != nil {
		return "", err
	}
	if err := check(); err != nil {
		return "", err
	}
	clean := func() error {
		branch, err := git(false, "symbolic-ref", "--quiet", "--short", "HEAD")
		if err != nil || branch != "main" {
			return fmt.Errorf("land requires the primary checkout on main")
		}
		status, err := git(false, "status", "--porcelain", "--untracked-files=all")
		if err != nil {
			return err
		}
		if status != "" {
			return fmt.Errorf("land requires a clean index and worktree; preserve or commit existing changes first")
		}
		return nil
	}
	if err := clean(); err != nil {
		return "", err
	}
	head, err := git(false, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", err
	}
	target, err := git(false, "rev-parse", "--verify", "--end-of-options", sha+"^{commit}")
	if err != nil {
		return "", err
	}
	if _, err := git(false, "merge-tree", "--write-tree", head, target); err != nil {
		return "", fmt.Errorf("land conflict preflight failed; main was not merged: %w", err)
	}
	if err := check(); err != nil {
		return "", err
	}
	if err := clean(); err != nil {
		return "", err
	}
	fresh, err := git(false, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", err
	}
	if fresh != head {
		return "", fmt.Errorf("main changed during land preflight; retry against its new HEAD")
	}
	// Force a merge commit so pre-merge-commit and commit-msg run even when
	// the target could fast-forward. Never accept extra Git flags or skip hooks.
	return git(true, "merge", "--no-ff", "--no-edit", "-m", message, "--", target)
}
