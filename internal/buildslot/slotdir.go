package buildslot

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// Where the slot state lives (2026-11-30 owner decision). Trigger: builders
// exported COMMANDEM_SUPPORT_DIR/HOME to private temp dirs before `commandem
// slot run`, so the runner wrote its receipts (runs.jsonl, scale.json, locks,
// queue mutex) into the temp dir, once into a worktree-relative slots/ dir;
// the done-receipt check then found no receipt (false Lookout flags).
// Mechanism: the runner resolved its dir from the caller's env, which was
// meant for the child. Change: the slot dir comes from COMMANDEM_SLOT_SUPPORT_DIR
// (explicit, for tests) or else from the REAL support dir derived from the
// user database, never from HOME or COMMANDEM_*_DIR. Private dirs go after
// `--`, on the child's side of `env`.
const EnvSlotSupportDir = "COMMANDEM_SLOT_SUPPORT_DIR"

// EnvTest marks a process started by a test (COMMANDEM_TEST=1). Only then is a
// private temp support dir honored for slot state, so a test run (a built
// binary under e2e, which testing.Testing() cannot see) never touches the real
// slots folder. A builder that exports a temp support dir before `slot run`
// sets no such flag and keeps the real slots dir, so it cannot escape the
// machine-wide slot cap with a private slot dir (the 2026-11-30 guard).
const EnvTest = "COMMANDEM_TEST"

func slotDir() string {
	d, _ := resolveSlotDirReason(testing.Testing())
	return d
}

func resolveSlotDir(inTest bool) string {
	d, _ := resolveSlotDirReason(inTest)
	return d
}

// SlotDirFallback says why the slot dir is the account default instead of the
// caller's COMMANDEM_HOME / COMMANDEM_SUPPORT_DIR ("" when it was not a fallback).
func SlotDirFallback() string {
	_, r := resolveSlotDirReason(testing.Testing())
	return r
}

// resolveSlotDirReason: COMMANDEM_SLOT_SUPPORT_DIR wins. Else a configured
// COMMANDEM_SUPPORT_DIR / COMMANDEM_HOME is followed (an Outpost node keeps its
// own state), unless it is relative, inside a git worktree, or under the OS
// temp dir (a private test dir): then the account default support dir is used
// and the reason is returned for the receipt.
func resolveSlotDirReason(inTest bool) (dir, fallback string) {
	if v := strings.TrimSpace(os.Getenv(EnvSlotSupportDir)); v != "" {
		return filepath.Join(expandHome(v), "slots"), ""
	}
	if inTest {
		// Inside a Go test binary use the guarded, test-isolated support dir
		// so an unaware test cannot reach the real state.
		return filepath.Join(support.Dir(), "slots"), ""
	}
	for _, k := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"} {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			continue
		}
		v = expandHome(v)
		if r := unsuitableReason(v, os.Getenv(EnvTest) == "1"); r != "" {
			return filepath.Join(RealSupportDir(), "slots"), fmt.Sprintf("%s=%s is %s", k, v, r)
		}
		return filepath.Join(v, "slots"), ""
	}
	return filepath.Join(RealSupportDir(), "slots"), ""
}

// unsuitableReason is why a configured support dir must not hold slot state.
func unsuitableReason(p string, allowTemp bool) string {
	if !filepath.IsAbs(p) {
		return "relative"
	}
	p = filepath.Clean(p)
	if root := worktreeRoot(p); root != "" {
		return "inside a git worktree"
	}
	if !allowTemp && underTemp(p) {
		return "under the OS temp dir"
	}
	return ""
}

func worktreeRoot(p string) string {
	for ; ; p = filepath.Dir(p) {
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			return p
		}
		if filepath.Dir(p) == p {
			return ""
		}
	}
}

func underTemp(p string) bool {
	roots := []string{os.TempDir(), os.Getenv("TMPDIR"), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
	cands := []string{p}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		cands = append(cands, r)
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		rs := []string{filepath.Clean(root)}
		if r, err := filepath.EvalSymlinks(root); err == nil {
			rs = append(rs, r)
		}
		for _, r := range rs {
			for _, c := range cands {
				if c == r || strings.HasPrefix(c, r+string(filepath.Separator)) {
					return true
				}
			}
		}
	}
	return false
}

func expandHome(v string) string {
	if v == "~" || strings.HasPrefix(v, "~/") {
		if h := realHome(); h != "" {
			return filepath.Join(h, strings.TrimPrefix(v, "~"))
		}
	}
	return v
}

// realHome is the account's home from the user database, unaffected by the
// caller's HOME. Falls back to HOME only if the lookup fails.
func realHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	h, _ := os.UserHomeDir()
	return h
}

// RealSupportDir is the real Commandem support dir for this account.
func RealSupportDir() string {
	home := realHome()
	if home == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "commandem")
	}
	return filepath.Join(home, ".local", "share", "commandem")
}

// CheckDir refuses a slot dir that is relative, empty, or inside a git
// worktree (a stray slots/ dir there ends up in commits and splits receipts).
func CheckDir() error {
	d := Dir()
	if d == "" || d == "slots" {
		return fmt.Errorf("slot support dir could not be resolved")
	}
	if !filepath.IsAbs(d) {
		return fmt.Errorf("slot support dir %q is relative; set %s to an absolute path", d, EnvSlotSupportDir)
	}
	for p := filepath.Clean(d); ; p = filepath.Dir(p) {
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			return fmt.Errorf("slot support dir %q is inside a git worktree (%s); receipts must not live in a repository", d, p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

// ensureDir validates the slot dir (CheckDir) and creates it. Every library
// write goes through it, so a caller other than `slot run` cannot create slot
// state in a relative dir or inside a repository.
func ensureDir() error {
	if err := CheckDir(); err != nil {
		return fmt.Errorf("commandem: slot: %w (%s)", err, callerContext())
	}
	return os.MkdirAll(Dir(), 0o755)
}

// callerContext names who is asking: executable basename, parent pid and
// process name (best effort; never argv, which can carry tokens), cwd, resolved slot dir and the env var that pointed there.
func callerContext() string {
	wd, _ := os.Getwd()
	ppid := os.Getppid()
	parent := ""
	if out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(ppid)).Output(); err == nil {
		parent = strings.TrimSpace(string(out))
	}
	via := "none (account default)"
	for _, k := range []string{EnvSlotSupportDir, "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME", "HOME"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			via = k + "=" + v
			break
		}
	}
	return fmt.Sprintf("caller: command=%s ppid=%d parent=%q cwd=%s slot_dir=%s via=%s",
		filepath.Base(os.Args[0]), ppid, parent, wd, Dir(), via)
}
