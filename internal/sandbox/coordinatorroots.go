package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// personalDirs are home subdirectories no widened root may contain or sit in.
var personalDirs = []string{".ssh", ".gnupg", ".aws", ".config/gh", ".netrc", "Library/Keychains", "Documents", "Desktop", "Downloads"}

// CoordinatorLaneRoots returns the extra writable roots and regex write
// allows a coordinator lane needs (Mission m-f3cedb8a): the lane worktrees,
// the repository's git common dir, the SwiftPM and Go caches, and Claude
// Code's /tmp/claude-* cwd files. Every path is resolved through
// EvalSymlinks. A root that is, contains, or sits inside a personal directory
// (~/.ssh and the like) or the home itself is refused.
func CoordinatorLaneRoots(home, gitCommon string) (roots, allows []string, err error) {
	return laneRoots(home, gitCommon, []string{filepath.Join(home, "Code", "worktrees")})
}

// AdmiralAppBundle is the installed app bundle the Admiral may replace.
const AdmiralAppBundle = "/Applications/Commandem.app"

// AdmiralInstallRoots returns the extra write reach for the Admiral lane
// only (owner decision 2026-12-09, Mission m-f3cedb8a). From the Go install
// dir (GOBIN, else the first GOPATH entry's bin, else ~/go/bin) only the
// installed CLI <gobin>/commandem is an exact writable file, plus a regex
// allow for the installer's staging folders <gobin>/.commandem-install-*
// (scripts/cli-install-receipt.py builds there and os.replace()s onto the
// CLI). The rest of GOBIN stays unwritable: a binary planted there would run
// unconfined from the owner's PATH (sandbox review 2026-12-09, finding 7).
// The app allow covers /Applications/Commandem.app plus build.sh's
// atomic-swap path Commandem.app.old.<pid>. Nothing else in /Applications is
// reachable.
func AdmiralInstallRoots(home string) (gobin string, files, allows []string, err error) {
	gobin = os.Getenv("GOBIN")
	if gobin == "" {
		if gp := filepath.SplitList(os.Getenv("GOPATH")); len(gp) > 0 && gp[0] != "" {
			gobin = filepath.Join(gp[0], "bin")
		} else {
			gobin = filepath.Join(home, "go", "bin")
		}
	}
	if err := os.MkdirAll(gobin, 0o755); err != nil {
		return "", nil, nil, fmt.Errorf("create Go install dir: %w", err)
	}
	rp, err := filepath.EvalSymlinks(gobin)
	if err != nil {
		return "", nil, nil, fmt.Errorf("resolve Go install dir: %w", err)
	}
	if rhome, herr := filepath.EvalSymlinks(home); herr == nil && (rp == rhome || strings.HasPrefix(rhome, rp+string(filepath.Separator))) {
		return "", nil, nil, fmt.Errorf("Go install dir %s contains the home directory", rp)
	}
	allows = []string{
		"^" + regexp.QuoteMeta(AdmiralAppBundle) + `(\.old\.[0-9]+)?(/|$)`,
		"^" + regexp.QuoteMeta(rp) + `/\.commandem-install-[^/]+(/|$)`,
	}
	cli := filepath.Join(rp, "commandem")
	if info, err := os.Lstat(cli); err == nil && !info.Mode().IsRegular() {
		// An exact-file grant must be a regular file; a symlinked CLI is not
		// granted (the install then fails with EPERM) rather than stopping
		// the chat from starting.
		return rp, nil, allows, nil
	}
	return rp, []string{cli}, allows, nil
}

// PrimaryCheckoutRoots returns the landing roots for a Claude chat whose
// workspace is a registered project's primary checkout (Mission m-f3cedb8a):
// the repository's git common dir, that repository's own linked worktrees
// (from `git worktree list`, never the whole ~/Code/worktrees), the SwiftPM
// and Go caches, and the /tmp/claude-* allow. The personal-path and home
// refusals of CoordinatorLaneRoots apply to every root.
func PrimaryCheckoutRoots(home, gitCommon string, worktrees []string) (roots, allows []string, err error) {
	return laneRoots(home, gitCommon, worktrees)
}

func laneRoots(home, gitCommon string, worktrees []string) (roots, allows []string, err error) {
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve home: %w", err)
	}
	var personal []string
	for _, d := range personalDirs {
		p := filepath.Join(home, d)
		if rp, err := filepath.EvalSymlinks(p); err == nil {
			p = rp
		}
		personal = append(personal, p)
	}
	within := func(root, path string) bool {
		return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
	}
	add := func(path string, create bool) error {
		if path == "" {
			return nil
		}
		if create {
			if err := os.MkdirAll(path, 0o700); err != nil {
				return err
			}
		}
		rp, err := filepath.EvalSymlinks(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if within(rp, home) {
			return fmt.Errorf("coordinator root %s contains the home directory", rp)
		}
		for _, p := range personal {
			if within(p, rp) || within(rp, p) {
				return fmt.Errorf("coordinator root %s overlaps personal path %s", rp, p)
			}
		}
		for _, r := range roots {
			if r == rp {
				return nil
			}
		}
		roots = append(roots, rp)
		return nil
	}
	goCache := os.Getenv("GOCACHE")
	if goCache == "" {
		goCache = filepath.Join(home, "Library", "Caches", "go-build")
	}
	goMod := os.Getenv("GOMODCACHE")
	if goMod == "" {
		goMod = filepath.Join(home, "go", "pkg", "mod")
	}
	for _, w := range worktrees {
		if err := add(w, false); err != nil {
			return nil, nil, err
		}
	}
	for _, c := range []struct {
		path   string
		create bool
	}{
		{gitCommon, false},
		{filepath.Join(home, "Library", "org.swift.swiftpm"), true},
		{filepath.Join(home, "Library", "Caches", "org.swift.swiftpm"), true},
		{goCache, true},
		{goMod, true},
	} {
		if err := add(c.path, c.create); err != nil {
			return nil, nil, err
		}
	}
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		return nil, nil, fmt.Errorf("resolve /tmp: %w", err)
	}
	allows = append(allows, "^"+regexp.QuoteMeta(tmp)+"/claude-")
	return roots, allows, nil
}
