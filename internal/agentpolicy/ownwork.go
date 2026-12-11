package agentpolicy

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Own-workbench git facts (owner decision 2026-12-10): a lane that resets its
// own workbench, or pushes with gh credentials to its own project's remote,
// runs outside Ask mode with a disclosure. Deterministic filesystem checks on
// real paths only; anything unresolvable is "not own", so the floor hit stays.

// safeCredentialHelper reports the helper values a lane may pass with -c: the
// gh helper and the macOS keychain helper. Any other value runs arbitrary code.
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

// ownUnmodelable matches shell text whose effect on git's repository or
// directory the classifier cannot order: git's own environment, function and
// alias definitions (a function can shadow cd or git), eval, a nested shell,
// env, exec and xargs wrappers, and the flags that point git elsewhere.
var ownUnmodelable = regexp.MustCompile(`GIT_[A-Z_]+|--git-dir|--work-tree|\b[A-Za-z_][A-Za-z0-9_-]*\s*\(\)|\bfunction\s|\balias\s|\beval\b|\bexec\b|\bxargs\b|\benv\b|\b(sh|bash|zsh|dash|ksh)\s+-[A-Za-z]*c\b`)

// ownGitCwd reports whether every directory git may run in is the lane's own
// workbench: the live cwd, the directory after any -C, and the target of every
// cd or pushd in the command, whether or not that cd runs (a cd after && or ||
// may be skipped). A command the classifier cannot order is never own.
func ownGitCwd(projectRoot, liveCwd, gitCwd string, cds []string, command string, redirected bool) bool {
	if redirected || ownUnmodelable.MatchString(command) {
		return false
	}
	for _, d := range append([]string{liveCwd, gitCwd}, cds...) {
		if !inOwnWorkbench(projectRoot, d) {
			return false
		}
	}
	return true
}

// ownRemotes returns each remote's url in the workbench's repository (its
// common git config), or nil when the config is unreadable or could rewrite or
// redirect a push: a pushurl, an insteadOf or pushInsteadOf rule (here or in
// the user's ~/.gitconfig), an include, or a url that is not a plain network
// transport. A remote that fails any of these is never "own".
func ownRemotes(root, home string) map[string]string {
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
	if err != nil || len(cfg) > 1<<20 || rewritesRemotes(string(cfg)) {
		return nil
	}
	if home != "" {
		if g, err := os.ReadFile(filepath.Join(home, ".gitconfig")); err == nil && (len(g) > 1<<20 || rewritesRemotes(string(g))) {
			return nil
		}
	}
	urls := map[string]string{}
	cur := ""
	for _, line := range strings.Split(string(cfg), "\n") {
		l := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(l, `[remote "`); ok {
			cur, _, _ = strings.Cut(rest, `"]`)
			continue
		}
		if strings.HasPrefix(l, "[") {
			cur = ""
			continue
		}
		if cur == "" {
			continue
		}
		k, v, _ := strings.Cut(l, "=")
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "pushurl":
			return nil
		case "url":
			urls[cur] = strings.TrimSpace(v)
		}
	}
	for n, u := range urls {
		if !networkRemote(u) {
			delete(urls, n)
		}
	}
	return urls
}

// rewritesRemotes reports a config that can rewrite push targets or pull in
// more configuration.
func rewritesRemotes(cfg string) bool {
	low := strings.ToLower(cfg)
	return strings.Contains(low, "insteadof") || strings.Contains(low, "[include")
}

// networkRemote accepts https, ssh and scp-style git@host:path urls only: no
// local path, file:// or helper transport (ext::, fd::).
func networkRemote(u string) bool {
	if strings.ContainsAny(u, " \t") {
		return false
	}
	switch {
	case strings.HasPrefix(u, "https://"), strings.HasPrefix(u, "ssh://"):
		return true
	case strings.HasPrefix(u, "git@"):
		host, _, ok := strings.Cut(strings.TrimPrefix(u, "git@"), ":")
		return ok && host != "" && !strings.Contains(host, "/")
	}
	return false
}

// ownPushFlags are the only options an own-remote push may carry. Anything
// else (-o, --force, --mirror, --delete, --all, --receive-pack, --exec, --repo,
// --no-verify) keeps the floor hit.
var ownPushFlags = map[string]bool{"-u": true, "--set-upstream": true, "-q": true, "--quiet": true, "-v": true, "--verbose": true}

// ownPush reports whether a git push (args after the subcommand) targets only
// a bare remote name configured in the lane's own repository, with no option
// outside ownPushFlags and no forced, delete or glob refspec.
func ownPush(projectRoot, home string, rest []word) bool {
	root := ownWorkbenchRoot(projectRoot)
	if root == "" {
		return false
	}
	urls := ownRemotes(root, home)
	if len(urls) == 0 {
		return false
	}
	var ops []string
	for _, w := range rest {
		t := w.text
		if strings.HasPrefix(t, "-") {
			if !ownPushFlags[t] {
				return false
			}
			continue
		}
		ops = append(ops, t)
	}
	remote := "origin"
	if len(ops) > 0 {
		remote, ops = ops[0], ops[1:]
	}
	if strings.ContainsAny(remote, `:/@\`) {
		return false
	}
	if _, ok := urls[remote]; !ok {
		return false
	}
	for _, spec := range ops {
		if strings.HasPrefix(spec, "+") || strings.HasPrefix(spec, ":") || strings.Contains(spec, "*") {
			return false
		}
	}
	return true
}
