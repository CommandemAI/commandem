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
	v = strings.TrimSpace(v)
	switch v {
	case "!gh auth git-credential", "osxkeychain":
		return true
	}
	// An absolute path to gh, as the gh installer writes into ~/.gitconfig.
	if p, ok := strings.CutPrefix(v, "!"); ok {
		if bin, args, found := strings.Cut(p, " "); found && args == "auth git-credential" && filepath.IsAbs(bin) && filepath.Base(bin) == "gh" && !strings.ContainsAny(bin, " \t$`;&|()<>'\"\\") {
			return true
		}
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
	kind, _ := ownCallInfo(q, home)
	return kind
}

// ownCallInfo is ownCall plus the disclosure text naming what the call does:
// the branch a reset moves and its target, or the remote, url and refspec a
// push goes to.
func ownCallInfo(q ProtectedQuery, home string) (kind, why string) {
	k := ownCallKind(q, home)
	if k == "" {
		return "", ""
	}
	root := ownWorkbenchRoot(q.ProjectRoot)
	branch := ownBranch(root)
	cmd := strings.TrimSpace(q.Command)
	if i := strings.LastIndex(cmd, " && "); i >= 0 {
		cmd = cmd[i+4:]
	}
	f := strings.Fields(cmd)
	if k == "reset" {
		target := "HEAD"
		if len(f) == 4 {
			target = f[3]
		}
		return k, "moves the lane's own branch " + branch + " to " + target + " and discards the working-tree changes of the own workbench"
	}
	rest := f[1:]
	for len(rest) > 0 && rest[0] != "push" {
		rest = rest[1:]
	}
	var ops []string
	for _, t := range rest[1:] {
		if !strings.HasPrefix(t, "-") {
			ops = append(ops, t)
		}
	}
	urls := ownRemotes(root, home)
	spec := "the current branch " + branch
	if len(ops) > 1 {
		spec = strings.Join(ops[1:], " ")
	}
	return k, "pushes " + spec + " to the configured remote " + ops[0] + " (" + urls[ops[0]] + ") with the gh credential helper; the remote and its url come from the repository config"
}

// ownBranch names the branch the own workbench has checked out, from the admin
// HEAD, or "(detached)".
func ownBranch(root string) string {
	admin, _ := ownAdmin(root)
	if admin == "" {
		return "(unknown)"
	}
	b, err := os.ReadFile(filepath.Join(admin, "HEAD"))
	if err != nil {
		return "(unknown)"
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/heads/")
	if !ok {
		return "(detached)"
	}
	return ref
}

func ownCallKind(q ProtectedQuery, home string) string {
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
	effDir := q.Cwd
	if len(parts) == 2 {
		f := strings.Fields(parts[0])
		if len(f) != 2 || f[0] != "cd" || !filepath.IsAbs(f[1]) || !inOwnWorkbench(q.ProjectRoot, f[1]) {
			return ""
		}
		effDir = f[1]
		parts = parts[1:]
	}
	if !gitResolvesToOwn(q.ProjectRoot, effDir, home) {
		return ""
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

// ownAdmin validates the workbench's .git pointer structurally and returns the
// worktree admin directory and the common git directory. The pointer must name
// <common>/.git/worktrees/<name>; that folder must point back at <root>/.git
// (gitdir) and name the common directory (commondir). Anything else is "".
func ownAdmin(root string) (admin, common string) {
	fi, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil || !fi.Mode().IsRegular() {
		return "", ""
	}
	gitFile, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil || len(gitFile) > 4096 {
		return "", ""
	}
	gd, ok := strings.CutPrefix(strings.TrimSpace(string(gitFile)), "gitdir: ")
	if !ok || !filepath.IsAbs(gd) || filepath.Clean(gd) != gd {
		return "", ""
	}
	if filepath.Base(filepath.Dir(gd)) != "worktrees" || filepath.Base(filepath.Dir(filepath.Dir(gd))) != ".git" {
		return "", ""
	}
	common = filepath.Dir(filepath.Dir(gd))
	if strings.HasPrefix(common, root+string(filepath.Separator)) {
		return "", "" // a repository planted inside the workbench is not the project's
	}
	if r, err := filepath.EvalSymlinks(gd); err != nil || r != gd {
		return "", ""
	}
	back, err := os.ReadFile(filepath.Join(gd, "gitdir"))
	if err != nil || len(back) > 4096 || strings.TrimSpace(string(back)) != filepath.Join(root, ".git") {
		return "", ""
	}
	cd, err := os.ReadFile(filepath.Join(gd, "commondir"))
	if err != nil || len(cd) > 512 || filepath.Clean(filepath.Join(gd, strings.TrimSpace(string(cd)))) != common {
		return "", ""
	}
	return gd, common
}

// gitDirShaped reports a folder that git would accept as a git directory (a
// bare repository): HEAD plus objects, refs or commondir.
func gitDirShaped(d string) bool {
	if _, err := os.Lstat(filepath.Join(d, "HEAD")); err != nil {
		return false
	}
	for _, n := range []string{"objects", "refs", "commondir"} {
		if _, err := os.Lstat(filepath.Join(d, n)); err == nil {
			return true
		}
	}
	return false
}

// gitResolvesToOwn proves, from files, that git run in dir works on the lane's
// own workbench and nothing else. Filesystem edits that carry no floor hit of
// their own can redirect git: a nested .git pointer or file, a bare-shaped
// folder (git treats a folder with HEAD, objects and refs as a git directory),
// a rewritten root pointer, and a per-worktree core.worktree. So between dir
// and the root, no folder may hold a .git entry or look like a git directory;
// the root's pointer must validate structurally (ownAdmin); and the admin
// config.worktree must parse and carry nothing risky. Unreadable fails closed.
func gitResolvesToOwn(projectRoot, dir, home string) bool {
	root := ownWorkbenchRoot(projectRoot)
	d := realDir(dir)
	if root == "" || d == "" || !(d == root || strings.HasPrefix(d, root+string(filepath.Separator))) {
		return false
	}
	for d != root {
		if _, err := os.Lstat(filepath.Join(d, ".git")); !os.IsNotExist(err) || gitDirShaped(d) {
			return false
		}
		d = filepath.Dir(d)
	}
	if gitDirShaped(root) {
		return false
	}
	admin, common := ownAdmin(root)
	if admin == "" {
		return false
	}
	if !ownPushableBranch(ownBranch(root)) {
		return false // a reset would move main, master or a detached HEAD
	}
	return ownConfigsKeepWorktree(admin, common, home)
}

// ownConfigsKeepWorktree reads every config file git reads for the workbench
// (the common config and its includes, config.worktree, the user's, the XDG and
// the system files) and refuses one that sets core.worktree, since any of them
// can move the working tree. Unreadable-but-present files fail closed.
func ownConfigsKeepWorktree(admin, common, home string) bool {
	files, ok := cfgFilesGitReads(admin, common, home)
	if !ok {
		return false
	}
	for _, f := range files {
		if _, err := os.Stat(f); os.IsNotExist(err) {
			continue
		}
		// Remotes and rewrite rules do not matter to a reset; only a moved
		// working tree and unreadable or unparseable files do.
		if !walkCfg(f, home, 0, func(es []cfgEntry, _ bool) bool {
			for _, e := range es {
				if e.section == "core" && e.key == "worktree" {
					return false
				}
			}
			return true
		}) {
			return false
		}
	}
	return true
}

// ownRemotes returns each remote's url in the workbench's repository (its
// common git config), or nil when the config is unreadable or could rewrite or
// redirect a push (see cfgRisky), here or in any other file git reads. A
// remote that fails any of these is never "own".
func ownRemotes(root, home string) map[string]string {
	gd, common := ownAdmin(root)
	if gd == "" {
		return nil
	}
	files, ok := cfgFilesGitReads(gd, common, home)
	if !ok {
		return nil
	}
	var entries []cfgEntry
	for i, f := range files {
		if _, err := os.Stat(f); os.IsNotExist(err) {
			if i == 0 {
				return nil // the common config must exist
			}
			continue
		}
		// A [remote] section may live only in the common config (files[0]).
		es, ok := readCfgTree(f, home, i == 0)
		if !ok {
			return nil
		}
		if i == 0 {
			entries = es
		}
	}
	urls := map[string]string{}
	for _, e := range entries {
		if e.section != "remote" || e.key != "url" {
			continue
		}
		if _, dup := urls[e.sub]; dup {
			return nil // more than one url: a push goes to all of them
		}
		urls[e.sub] = e.val
	}
	for n, u := range urls {
		if !networkRemote(u) {
			delete(urls, n)
		}
	}
	return urls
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
	// An explicit refspec is required: a bare push follows push.default and
	// the branch's upstream, which this check cannot see through.
	if len(ops) == 0 {
		return false
	}
	branch := ownBranch(root)
	for _, spec := range ops {
		if strings.HasPrefix(spec, "+") || strings.HasPrefix(spec, ":") || strings.ContainsAny(spec, "*@") {
			return false
		}
		src, dst, hasDst := strings.Cut(spec, ":")
		if !hasDst {
			dst = src
			if src == "HEAD" {
				dst = branch
			}
		}
		if !ownPushableBranch(strings.TrimPrefix(dst, "refs/heads/")) {
			return false // never main or master on this path
		}
	}
	return true
}

// ownPushableBranch is false for the trunk branches (any destination whose last
// path component is main or master, so heads/main and refs/heads/main too) and
// for anything that is not a plain branch name. An own-workbench push or reset
// never updates main or master.
func ownPushableBranch(b string) bool {
	switch b {
	case "", "(unknown)", "(detached)", "HEAD":
		return false
	}
	last := b[strings.LastIndex(b, "/")+1:]
	if strings.EqualFold(last, "main") || strings.EqualFold(last, "master") || strings.Contains(b, "@") {
		return false
	}
	return ownRefOK.MatchString(b)
}
