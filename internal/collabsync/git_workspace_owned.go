package collabsync

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

// GitSelection is the exact destination tuple reviewed and retained by Git
// delivery. RemoteURL has no password, token, query or fragment. Authentication
// remains delegated to the user's noninteractive Git credential/SSH helper.
type GitSelection struct {
	Repository string `json:"repository"`
	Remote     string `json:"remote"`
	RemoteURL  string `json:"remote_url"`
	Branch     string `json:"branch"`
	Namespace  string `json:"namespace"`
}

func resolveGitSelection(ctx context.Context, selection GitSelection) (GitSelection, string, error) {
	if ctx == nil {
		return GitSelection{}, "", errors.New("Git selection requires a context")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if !validLocalMarkdownSetupIdentity(selection.Repository) || !validLocalMarkdownSetupIdentity(selection.Remote) || strings.HasPrefix(selection.Remote, "-") || !gitInspectionNamespaceValid(selection.Namespace) {
		return GitSelection{}, "", errors.New("Git repository, remote and namespace must be explicit valid selections")
	}
	root, err := filepath.Abs(selection.Repository)
	if err != nil {
		return GitSelection{}, "", errors.New("Git repository path is invalid")
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil || !realGitInspectionDirectory(root) {
		return GitSelection{}, "", errors.New("Git repository must be an existing checkout")
	}
	reader := gitWorkspaceReader{root: root}
	read := func(args ...string) (string, error) {
		out, code, err := reader.run(ctx, args...)
		if err != nil || code != 0 {
			return "", errors.New("Git selection could not be inspected")
		}
		return strings.TrimSuffix(string(out), "\n"), nil
	}
	keys, err := read("config", "--list", "--name-only")
	if err != nil {
		return GitSelection{}, "", err
	}
	for _, key := range strings.Split(keys, "\n") {
		if gitURLRewriteKey(key) {
			return GitSelection{}, "", errors.New("Git URL rewrite configuration is unsupported by exact reviewed delivery")
		}
	}
	top, err := read("rev-parse", "--show-toplevel")
	if err != nil || top != root {
		return GitSelection{}, "", errors.New("Git repository must be an exact checkout root")
	}
	if selection.Branch == "" || selection.Branch == "HEAD" || selection.Branch == "@" || strings.HasPrefix(selection.Branch, "-") || strings.HasPrefix(selection.Branch, "refs/") || !validLocalMarkdownSetupIdentity(selection.Branch) {
		return GitSelection{}, "", errors.New("Git branch is invalid")
	}
	if _, err := read("check-ref-format", "refs/heads/"+selection.Branch); err != nil {
		return GitSelection{}, "", errors.New("Git branch is invalid")
	}
	gitDir, err := read("rev-parse", "--absolute-git-dir")
	if err != nil {
		return GitSelection{}, "", err
	}
	gitDir, err = filepath.EvalSymlinks(gitDir)
	if err != nil || !realGitInspectionDirectory(gitDir) {
		return GitSelection{}, "", errors.New("Git metadata directory is invalid")
	}
	fetchURL, err := read("remote", "get-url", "--all", selection.Remote)
	if err != nil || strings.Contains(fetchURL, "\n") || !gitRemoteURLValid(fetchURL) {
		return GitSelection{}, "", errors.New("Git remote requires one credential-free explicit endpoint")
	}
	pushURL, err := read("remote", "get-url", "--push", "--all", selection.Remote)
	if err != nil || pushURL != fetchURL {
		return GitSelection{}, "", errors.New("Git fetch and push must select the same single endpoint")
	}
	if selection.RemoteURL != "" && selection.RemoteURL != fetchURL {
		return GitSelection{}, "", errors.New("Git remote endpoint changed since review")
	}
	selection.Repository, selection.RemoteURL = root, fetchURL
	return selection, gitDir, nil
}

func gitRemoteURLValid(value string) bool {
	if !validLocalMarkdownSetupIdentity(value) || strings.HasPrefix(value, "-") {
		return false
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value) == value
	}
	// The ordinary SSH scp form has a username, not a password. Do not accept
	// Git's executable remote-helper `scheme::address` syntax.
	if !strings.Contains(value, "://") {
		parts := strings.SplitN(value, ":", 2)
		return len(parts) == 2 && parts[0] != "" && parts[1] != "" && !strings.ContainsAny(parts[0], "/\\") && !strings.Contains(parts[1], ":")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	switch parsed.Scheme {
	case "https":
		return parsed.Host != "" && parsed.User == nil
	case "ssh":
		if parsed.Host == "" {
			return false
		}
		if parsed.User != nil {
			_, password := parsed.User.Password()
			return !password
		}
		return true
	case "file":
		return parsed.User == nil && (parsed.Host == "" || parsed.Host == "localhost") && filepath.IsAbs(parsed.Path)
	}
	return false
}

func (a *GitAdapter) selection() GitSelection {
	return GitSelection{Repository: a.repository, Remote: a.remote, RemoteURL: a.remoteURL, Branch: a.branch, Namespace: a.namespace}
}

func (a *GitAdapter) checkSelection(ctx context.Context) error {
	selection, _, err := resolveGitSelection(ctx, a.selection())
	if err != nil || canonicalJSON(selection) != canonicalJSON(a.selection()) {
		return errors.New("Git destination selection changed since review")
	}
	return nil
}

// A marker binds the owned clone to its exact tuple. Never reuse a user-supplied
// checkout as a sync working tree, even when its managed namespace is clean.
func (a *GitAdapter) ensureOwnedWorkspace(ctx context.Context) (gitSyncRunner, func(), error) {
	if err := a.checkSelection(ctx); err != nil {
		return gitSyncRunner{}, nil, err
	}
	base := filepath.Dir(a.worktree)
	if err := makeGitOwnedDirectory(base); err != nil {
		return gitSyncRunner{}, nil, err
	}
	release, err := gitOwnedLock(base)
	if err != nil {
		return gitSyncRunner{}, nil, err
	}
	fail := func(err error) (gitSyncRunner, func(), error) { release(); return gitSyncRunner{}, nil, err }
	marker := filepath.Join(base, "selection.json")
	if raw, err := os.ReadFile(marker); err == nil {
		var saved GitSelection
		if refuseSymlink(marker) != nil || decodeOwnedMarkdownJSON(raw, &saved) != nil || canonicalJSON(saved) != canonicalJSON(a.selection()) {
			return fail(errors.New("owned Git workspace selection does not match"))
		}
	} else if !os.IsNotExist(err) {
		return fail(errors.New("owned Git workspace marker could not be read"))
	} else {
		if _, err := os.Lstat(a.worktree); !os.IsNotExist(err) {
			return fail(errors.New("unmarked Git workspace is refused"))
		}
		if err := writeGitOwnedMarker(marker, mustJSON(a.selection())); err != nil {
			return fail(err)
		}
	}
	if err := makeGitOwnedDirectory(a.worktree); err != nil {
		return fail(err)
	}
	git := gitSyncRunner{root: a.worktree}
	if _, err := os.Lstat(filepath.Join(a.worktree, ".git")); os.IsNotExist(err) {
		if _, err := git.run(ctx, gitSyncCommandTimeout, "init", "--quiet"); err != nil {
			return fail(errors.New("owned Git workspace could not be initialized"))
		}
	} else if err != nil || refuseDirectorySymlink(filepath.Join(a.worktree, ".git")) != nil {
		return fail(errors.New("owned Git workspace metadata is invalid"))
	}
	configuration, err := git.run(ctx, gitSyncCommandTimeout, "config", "--list", "--name-only")
	if err != nil {
		return fail(errors.New("owned Git configuration could not be inspected"))
	}
	for _, key := range strings.Split(string(configuration), "\n") {
		if strings.HasPrefix(key, "filter.") && (strings.HasSuffix(key, ".clean") || strings.HasSuffix(key, ".smudge") || strings.HasSuffix(key, ".process")) {
			git.overrides = append(git.overrides, "-c", key+"=", "-c", key[:strings.LastIndex(key, ".")]+".required=false")
		}
		if gitURLRewriteKey(key) {
			return fail(errors.New("Git URL rewrite configuration is unsupported by exact reviewed delivery"))
		}
	}
	// Never copy an ambient personal author/email into a newly committed artifact.
	for _, setting := range [][2]string{{"user.name", "Commandem Sync"}, {"user.email", "commandem-sync@users.noreply.github.com"}} {
		if _, err := git.run(ctx, gitSyncCommandTimeout, "config", "--local", setting[0], setting[1]); err != nil {
			return fail(errors.New("owned Git commit identity could not be configured"))
		}
	}
	return git, release, nil
}

func gitURLRewriteKey(key string) bool {
	key = strings.ToLower(key)
	return strings.HasPrefix(key, "url.") && (strings.HasSuffix(key, ".insteadof") || strings.HasSuffix(key, ".pushinsteadof"))
}

// A remote tree can contain symlink directory entries. Refuse each existing
// managed ancestor after checkout, before any filesystem read or atomic write.
// Checks are point-in-time; hostile concurrent inode replacement is not claimed.
func (a *GitAdapter) checkOwnedPath(relative string) error {
	if relative != gitSyncIndexName && !a.gitArtifactPathValid(relative) {
		return errors.New("Git managed path is invalid")
	}
	if refuseDirectorySymlink(a.worktree) != nil {
		return errors.New("Git owned tree is not a real directory")
	}
	parts := strings.Split(filepath.ToSlash(filepath.Join(a.namespace, filepath.Dir(relative))), "/")
	current := a.worktree
	for _, part := range parts {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("Git managed namespace ancestors must be real directories")
		}
	}
	if refuseSymlink(a.namespacePath(relative)) != nil {
		return errors.New("Git managed file must be regular or absent")
	}
	return nil
}

func makeGitOwnedDirectory(path string) error {
	parent := filepath.Dir(path)
	if _, err := os.Lstat(parent); os.IsNotExist(err) {
		if err := makeGitOwnedDirectory(parent); err != nil {
			return err
		}
	} else if err != nil || refuseDirectorySymlink(parent) != nil {
		return errors.New("owned Git workspace parent is not a real directory")
	}
	if err := os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
		return errors.New("owned Git workspace directory could not be created")
	}
	if refuseDirectorySymlink(path) != nil {
		return errors.New("owned Git workspace is not a real directory")
	}
	return nil
}

func gitOwnedLock(base string) (func(), error) {
	if err := refuseSymlink(filepath.Join(base, "sync.lck")); err != nil {
		return nil, errors.New("owned Git workspace lock is invalid")
	}
	return basestore.Lock(filepath.Join(base, "sync"))
}

func writeGitOwnedMarker(path string, raw []byte) error {
	if err := refuseSymlink(path); err != nil {
		return errors.New("owned Git workspace marker is invalid")
	}
	return basestore.WriteAtomic(path, append(raw, '\n'), 0o600)
}

func gitSyncEnvironment() []string {
	environment := []string{}
	for _, variable := range os.Environ() {
		key := strings.SplitN(variable, "=", 2)[0]
		if strings.HasPrefix(key, "GIT_") && key != "GIT_SSH" && key != "GIT_SSH_COMMAND" && key != "GIT_ASKPASS" && key != "GIT_CONFIG_GLOBAL" && key != "GIT_CONFIG_NOSYSTEM" {
			continue
		}
		environment = append(environment, variable)
	}
	return append(environment, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "LC_ALL=C")
}
