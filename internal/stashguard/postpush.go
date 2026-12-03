package stashguard

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// PostPushArg is the hidden first argument the shim uses after a successful
// push: `<bin> --internal-post-push-install <dir> <remote> <ref> <sha>`.
const PostPushArg = "--internal-post-push-install"

// PostPushOffEnv set to 1 skips the post-push install (disclosed).
const PostPushOffEnv = "COMMANDEM_NO_POST_PUSH_INSTALL"

// postPushFacts is everything the decision reads, so tests can supply fakes.
type postPushFacts struct {
	Ref           string // pushed destination branch
	Pushed        string // sha that was pushed
	RemoteMain    string // refs/remotes/<remote>/main after the push
	PrimaryDir    string
	PrimaryBranch string
	PrimaryHead   string
	PrimaryDirty  bool
	CanFastFwd    bool   // primary HEAD is an ancestor of Pushed
	Installed     string // last-installed-go-sha
}

// Post-push actions.
const (
	postPushSkip      = "skip"
	postPushInstall   = "install"
	postPushFFInstall = "fast-forward then install"
)

// decidePostPush is deterministic: install only when the pushed commit is
// origin/main, the primary checkout is a clean main that is the pushed commit
// or can fast-forward to it, and the binary is not already at it.
func decidePostPush(f postPushFacts) (action, reason string) {
	switch {
	case f.Ref != "main":
		return postPushSkip, "pushed ref " + f.Ref + " is not main"
	case f.Pushed == "" || f.Pushed != f.RemoteMain:
		return postPushSkip, "pushed commit is not the remote main tip"
	case f.PrimaryDir == "":
		return postPushSkip, "primary checkout not found"
	case f.PrimaryBranch != "main":
		return postPushSkip, "primary checkout is on " + orDetached(f.PrimaryBranch) + ", not main"
	case f.PrimaryDirty:
		return postPushSkip, "primary checkout has uncommitted changes; left untouched"
	case f.Installed == f.Pushed:
		return postPushSkip, "installed binary is already at the pushed commit"
	case f.PrimaryHead == f.Pushed:
		return postPushInstall, "primary main is at the pushed commit"
	case f.CanFastFwd:
		return postPushFFInstall, "primary main fast-forwards cleanly to the pushed commit"
	}
	return postPushSkip, "primary main cannot fast-forward to the pushed commit"
}

func orDetached(b string) string {
	if b == "" {
		return "a detached HEAD"
	}
	return b
}

func gitOut(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func gatherPostPush(dir, remote, ref, sha string) postPushFacts {
	f := postPushFacts{Ref: ref, Pushed: sha}
	f.RemoteMain, _ = gitOut(dir, "rev-parse", "-q", "--verify", "refs/remotes/"+remote+"/main")
	common, err := gitOut(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || filepath.Base(common) != ".git" {
		return f
	}
	f.PrimaryDir = filepath.Dir(common)
	f.PrimaryBranch, _ = gitOut(f.PrimaryDir, "symbolic-ref", "-q", "--short", "HEAD")
	f.PrimaryHead, _ = gitOut(f.PrimaryDir, "rev-parse", "-q", "--verify", "HEAD")
	st, err := gitOut(f.PrimaryDir, "status", "--porcelain", "--untracked-files=normal")
	f.PrimaryDirty = err != nil || st != ""
	if _, err := gitOut(f.PrimaryDir, "merge-base", "--is-ancestor", f.PrimaryHead, sha); err == nil {
		f.CanFastFwd = true
	}
	if b, err := os.ReadFile(filepath.Join(common, "commandem-hook", "last-installed-go-sha")); err == nil {
		f.Installed = strings.TrimSpace(string(b))
	}
	return f
}

// runPostPush decides, discloses on w, and acts through the injected funcs.
func runPostPush(w io.Writer, f postPushFacts, ff, install func(dir string) error) {
	action, reason := decidePostPush(f)
	if action == postPushSkip {
		fmt.Fprintf(w, "commandem: post-push install: skipped, %s\n", reason)
		return
	}
	fmt.Fprintf(w, "commandem: post-push install: %s (%s) in %s\n", action, reason, f.PrimaryDir)
	if action == postPushFFInstall {
		if err := ff(f.PrimaryDir); err != nil {
			fmt.Fprintf(w, "commandem: post-push install: skipped, fast-forward failed: %v\n", err)
			return
		}
	}
	if err := install(f.PrimaryDir); err != nil {
		fmt.Fprintf(w, "commandem: post-push install: could not start: %v\n", err)
		return
	}
	fmt.Fprintf(w, "commandem: post-push install: started in the background (make install-native)\n")
}

// RunPostPush is the entry point behind PostPushArg. It never fails the push.
func RunPostPush(args []string) int {
	if len(args) != 4 {
		return 0
	}
	if os.Getenv(PostPushOffEnv) == "1" {
		fmt.Fprintf(os.Stderr, "commandem: post-push install: skipped, %s=1\n", PostPushOffEnv)
		return 0
	}
	f := gatherPostPush(args[0], args[1], args[2], args[3])
	runPostPush(os.Stderr, f, func(dir string) error {
		_, err := gitOut(dir, "merge", "--ff-only", f.Pushed)
		return err
	}, func(dir string) error {
		cmd := exec.Command("make", "install-native")
		cmd.Dir = dir
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		log, err := os.OpenFile(filepath.Join(os.TempDir(), "commandem-post-push-install.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		cmd.Stdout, cmd.Stderr = log, log
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }()
		return nil
	})
	return 0
}
