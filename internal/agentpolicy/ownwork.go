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

// ownCharset is every character an own-workbench call may use. No quote,
// semicolon, pipe, ampersand, dollar, backtick, parenthesis, brace, redirect,
// backslash or newline: the call is one plain git segment, so no shell
// construct (cd override, trap, source, CDPATH, a quoted name, a function) can
// change where it runs.
var ownCharset = regexp.MustCompile(`^[A-Za-z0-9_./=:@,+^~ -]+$`)

// harmlessGitEnv are the GIT_ variables that cannot move the repository,
// config, remote or hooks; every other GIT_ name in the gate's environment
// refuses the disclosure.
var harmlessGitEnv = map[string]bool{"GIT_EDITOR": true, "GIT_SEQUENCE_EDITOR": true, "GIT_PAGER": true, "GIT_TERMINAL_PROMPT": true, "GIT_MERGE_AUTOEDIT": true}

var ownRefOK = regexp.MustCompile(`^[A-Za-z0-9_./@^~+-]+$`)

// ownCall is the allow list for the owner's 2026-12-10 decision. It returns
// "reset" or "push" only when the whole Bash call is exactly one
// `git reset --hard [ref]` or `git [-c <safe credential helper>] push ...`
// segment, optionally after `cd <absolute own path> &&`, run by a caller that
// has the call's live cwd (OwnWorkbenchGit) inside the lane's real workbench.
// Every other shape returns "" and keeps the floor hit.
func ownCall(q ProtectedQuery, home string) string {
	if !q.OwnWorkbenchGit || q.Tool != "Bash" || !inOwnWorkbench(q.ProjectRoot, q.Cwd) {
		return ""
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") && !harmlessGitEnv[k] {
			return "" // git's own environment can redirect the call
		}
	}
	cmd := strings.TrimSpace(q.Command)
	cmd = strings.ReplaceAll(cmd, "credential.helper='!gh auth git-credential'", "credential.helper=GHHELPER")
	parts := strings.Split(cmd, " && ")
	if len(parts) > 2 {
		return ""
	}
	for _, p := range parts {
		if !ownCharset.MatchString(p) {
			return ""
		}
	}
	if len(parts) == 2 {
		f := strings.Fields(parts[0])
		if len(f) != 2 || f[0] != "cd" || !filepath.IsAbs(f[1]) || !inOwnWorkbench(q.ProjectRoot, f[1]) {
			return ""
		}
		parts = parts[1:]
	}
	f := strings.Fields(parts[0])
	if len(f) < 2 || f[0] != "git" {
		return ""
	}
	if f[1] == "reset" {
		if len(f) >= 3 && f[2] == "--hard" && (len(f) == 3 || len(f) == 4 && ownRefOK.MatchString(f[3]) && !strings.HasPrefix(f[3], "-")) {
			return "reset"
		}
		return ""
	}
	i := 1
	if f[i] == "-c" {
		if i+2 >= len(f) || (f[i+1] != "credential.helper=GHHELPER" && f[i+1] != "credential.helper=osxkeychain") {
			return ""
		}
		i += 2
	}
	if f[i] != "push" || !ownPush(q.ProjectRoot, home, f[i+1:]) {
		return ""
	}
	return "push"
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
	// Every other file git reads: the worktree's own config, the user's, the
	// XDG one and the system one. An unreadable-but-present file fails closed.
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" && home != "" {
		xdg = filepath.Join(home, ".config")
	}
	others := []string{filepath.Join(gd, "config.worktree"), "/etc/gitconfig"}
	if home != "" {
		others = append(others, filepath.Join(home, ".gitconfig"))
	}
	if xdg != "" {
		others = append(others, filepath.Join(xdg, "git", "config"))
	}
	for _, o := range others {
		g, err := os.ReadFile(o)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil
		}
		if len(g) > 1<<20 || rewritesRemotes(string(g)) {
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
	for _, bad := range []string{"insteadof", "[include", "pushurl", "pushdefault", "pushremote"} {
		if strings.Contains(low, bad) {
			return true
		}
	}
	return false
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
func ownPush(projectRoot, home string, rest []string) bool {
	root := ownWorkbenchRoot(projectRoot)
	if root == "" {
		return false
	}
	urls := ownRemotes(root, home)
	if len(urls) == 0 {
		return false
	}
	var ops []string
	for _, t := range rest {
		if strings.HasPrefix(t, "-") {
			if !ownPushFlags[t] {
				return false
			}
			continue
		}
		ops = append(ops, t)
	}
	if len(ops) == 0 {
		return false // an explicit remote name is required
	}
	remote := ops[0]
	ops = ops[1:]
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
