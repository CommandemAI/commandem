package agentpolicy

import (
	"os"
	"path/filepath"
	"strings"
)

// Own-workbench git facts (owner decision 2026-12-10): a lane that resets its
// own workbench, or pushes with gh credentials to its own project's remote,
// runs outside Ask mode with a disclosure. Deterministic filesystem checks on
// real paths only; anything unresolvable is "not own", so the floor hit stays.

// safeCredentialHelpers are the helper values a lane may pass with -c: the gh
// helper and the macOS keychain helper. Any other value runs arbitrary code.
func safeCredentialHelper(v string) bool {
	switch strings.TrimSpace(v) {
	case "!gh auth git-credential", "osxkeychain":
		return true
	}
	return false
}

// realDir resolves symlinks and .. of an absolute directory, or "".
func realDir(p string) string {
	if p == "" || !filepath.IsAbs(p) || strings.ContainsAny(p, "$`") {
		return ""
	}
	r, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return ""
	}
	if fi, err := os.Stat(r); err != nil || !fi.IsDir() {
		return ""
	}
	return r
}

// ownWorkbenchRoot returns the real path of the lane's workspace when it is a
// linked workbench: a direct child of a "worktrees" folder whose .git is a
// regular file (a pointer), never the main checkout's .git directory.
func ownWorkbenchRoot(projectRoot string) string {
	root := realDir(projectRoot)
	if root == "" || filepath.Base(filepath.Dir(root)) != "worktrees" {
		return ""
	}
	fi, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return root
}

// inOwnWorkbench reports whether git's directory is the lane's own workbench
// or inside it, judged on real paths.
func inOwnWorkbench(projectRoot, gitCwd string) bool {
	root := ownWorkbenchRoot(projectRoot)
	dir := realDir(gitCwd)
	if root == "" || dir == "" {
		return false
	}
	return dir == root || strings.HasPrefix(dir, root+string(filepath.Separator))
}

// ownRemoteNames returns the remote names configured in the workbench's
// repository (its common git config) and whether the lookup succeeded.
func ownRemoteNames(root string) map[string]bool {
	gitFile, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil || len(gitFile) > 4096 {
		return nil
	}
	gd, ok := strings.CutPrefix(strings.TrimSpace(string(gitFile)), "gitdir: ")
	if !ok || !filepath.IsAbs(gd) {
		return nil
	}
	common := filepath.Clean(filepath.Join(gd, "..", ".."))
	if b, err := os.ReadFile(filepath.Join(gd, "commondir")); err == nil && len(b) < 512 {
		common = filepath.Clean(filepath.Join(gd, strings.TrimSpace(string(b))))
	}
	cfg, err := os.ReadFile(filepath.Join(common, "config"))
	if err != nil || len(cfg) > 1<<20 {
		return nil
	}
	names := map[string]bool{}
	for _, line := range strings.Split(string(cfg), "\n") {
		l := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(l, `[remote "`); ok {
			if n, _, ok := strings.Cut(rest, `"]`); ok && n != "" {
				names[n] = true
			}
		}
	}
	return names
}

// ownPush reports whether a git push (args after the subcommand) targets only
// a remote configured in the lane's own repository, named bare. A URL, path,
// unknown name, option that redirects the transport, or no remote at all with
// no configured origin is not own.
func ownPush(projectRoot string, rest []word) bool {
	root := ownWorkbenchRoot(projectRoot)
	if root == "" {
		return false
	}
	names := ownRemoteNames(root)
	if len(names) == 0 {
		return false
	}
	remote := ""
	for _, w := range rest {
		t := w.text
		switch {
		case strings.HasPrefix(t, "-"):
			if strings.HasPrefix(t, "--receive-pack") || strings.HasPrefix(t, "--exec") || strings.HasPrefix(t, "--repo") {
				return false
			}
		case remote == "":
			remote = t
		}
	}
	if remote == "" {
		return names["origin"]
	}
	return names[remote] && !strings.ContainsAny(remote, ":/@\\")
}
