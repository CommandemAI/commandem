package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ValidateApprovedRoots verifies that every approved root still names the
// same canonical path. It never substitutes a new symlink destination.
func ValidateApprovedRoots(roots []string) error {
	for index, root := range roots {
		canonical, err := canonicalWritableRoot(root)
		if err != nil {
			return fmt.Errorf("approved writable root %d: %w", index+1, err)
		}
		if canonical != root {
			return fmt.Errorf("approved writable root %d must use its canonical spelling", index+1)
		}
	}
	return nil
}

// WrapWithApprovedRoots combines an existing provider baseline with separately
// approved roots. It leaves protected files, private-read denials and the
// caller's existing network choice in force. Approved paths are rendered as
// supplied after validation. This is a pathname check, not a filesystem lease.
func WrapWithApprovedRoots(name string, args, baseline, approved, protected []string, loopbackOnly bool, privateReads ...string) (string, []string, error) {
	return WrapWithApprovedPaths(name, args, baseline, approved, nil, protected, loopbackOnly, privateReads...)
}

// WrapWithApprovedPaths also permits exact files, including lock files that
// are created and renamed by Git and the roadmap store.
func WrapWithApprovedPaths(name string, args, baseline, approved, files, protected []string, loopbackOnly bool, privateReads ...string) (string, []string, error) {
	return WrapWithApprovedEntries(name, args, baseline, approved, files, protected, nil, loopbackOnly, privateReads...)
}

// WrapWithApprovedEntries is WrapWithApprovedPaths plus protected ENTRIES:
// exact paths whose own directory entry may not be created, renamed, replaced
// or removed, even when that path is a directory whose contents stay writable
// (a repository's .git directory: moving it aside and putting a .git file in
// its place would redirect git's config and hooks; a writable root that holds
// a protected path: moving the root aside edits the protected file at its new
// path). Inner writes stay allowed.
func WrapWithApprovedEntries(name string, args, baseline, approved, files, protected, entries []string, loopbackOnly bool, privateReads ...string) (string, []string, error) {
	return WrapWithApprovedPatterns(name, args, baseline, approved, files, protected, entries, nil, loopbackOnly, privateReads...)
}

// WorktreePointerPattern is the sandbox regex naming every linked-worktree
// pointer file (commondir, gitdir, config.worktree, and their lock files)
// below <common>/worktrees, whether or not the worktree exists yet. Git trusts
// these files to find config and hooks, so a write redirects the owner's own
// unconfined git.
func WorktreePointerPattern(common string) (string, error) {
	if strings.ContainsAny(common, "\\\"^$*+?()[]{}|") || !filepath.IsAbs(common) {
		return "", fmt.Errorf("git directory %q cannot be protected by pattern", common)
	}
	quoted := strings.ReplaceAll(common, ".", "[.]")
	return "^" + quoted + "/worktrees/[^/]+/(commondir|gitdir|config[.]worktree)([.]lock)?$", nil
}

// WrapWithApprovedPatterns is WrapWithApprovedEntries plus regex denials for
// writes (patterns are built by helpers such as WorktreePointerPattern).
func WrapWithApprovedPatterns(name string, args, baseline, approved, files, protected, entries, patterns []string, loopbackOnly bool, privateReads ...string) (string, []string, error) {
	return WrapWithApprovedSockets(name, args, baseline, approved, files, protected, entries, patterns, nil, nil, loopbackOnly, privateReads...)
}

// WrapWithApprovedSockets is WrapWithApprovedPatterns plus exact unix socket
// paths the confined process may still connect to under a network wall (the
// chat's own approval gate: without it the PreToolUse hook cannot reach the
// gate and every tool call is denied). Only those literal paths are opened;
// other unix sockets (ssh-agent, docker) stay refused.
// allows are regex write allows (Claude's /tmp/claude-* cwd files); they are
// rendered before the protected denials so those still win.
func WrapWithApprovedSockets(name string, args, baseline, approved, files, protected, entries, patterns, sockets, allows []string, loopbackOnly bool, privateReads ...string) (string, []string, error) {
	if !Available() {
		return "", nil, errors.New("requested sandbox is unavailable; refusing to start without confinement")
	}
	if err := ValidateApprovedRoots(approved); err != nil {
		return "", nil, err
	}
	var profile strings.Builder
	if loopbackOnly {
		profile.WriteString(ConfinedProfile(baseline))
	} else {
		profile.WriteString(WriteConfinedProfile(baseline))
	}
	for _, root := range approved {
		fmt.Fprintf(&profile, `(allow file-write* (subpath %q))`, root)
	}
	for _, file := range files {
		parent := filepath.Dir(file)
		canonical, err := canonicalWritableRoot(parent)
		if err != nil || canonical != parent || filepath.Clean(file) != file {
			return "", nil, errors.New("approved writable file must have a canonical parent")
		}
		info, err := os.Lstat(file)
		if (err == nil && !info.Mode().IsRegular()) || (err != nil && !errors.Is(err, os.ErrNotExist)) {
			return "", nil, errors.New("approved writable file must be regular or absent")
		}
		fmt.Fprintf(&profile, `(allow file-write* (literal %q))`, file)
	}
	for _, allow := range allows {
		if !strings.HasPrefix(allow, "^/") || strings.ContainsAny(allow, "\"") {
			return "", nil, errors.New("allowed write pattern must be anchored and quote-free")
		}
		profile.WriteString(`(allow file-write* (regex #"` + allow + `"))`)
	}
	confined := augmentProfileWithProtectedPaths(profile.String(), protected)
	var entryRules strings.Builder
	for _, entry := range entries {
		if filepath.Clean(entry) != entry || !filepath.IsAbs(entry) {
			return "", nil, errors.New("protected entry must be a canonical absolute path")
		}
		fmt.Fprintf(&entryRules, `(deny file-write-unlink file-write-create (literal %q))`, entry)
	}
	confined += entryRules.String()
	for _, pattern := range patterns {
		if strings.ContainsAny(pattern, "\"") {
			return "", nil, errors.New("protected pattern must not contain a quote")
		}
		confined += `(deny file-write* (regex #"` + pattern + `"))`
	}
	for _, sock := range sockets {
		if !filepath.IsAbs(sock) || filepath.Clean(sock) != sock || strings.ContainsAny(sock, "\"\\") {
			return "", nil, errors.New("allowed socket must be a clean absolute path")
		}
		confined += fmt.Sprintf(`(allow network-outbound (remote unix-socket (path-literal %q)))`, sock)
	}
	return sandboxExecPath, append([]string{"-p", denyAgentReads(confined, privateReads), name}, args...), nil
}
