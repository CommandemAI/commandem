// Package buildhooks hermetically exercises the Makefile targets the git
// hooks depend on (scripts/git-hooks/post-commit, post-merge), without ever
// touching the real Go toolchain, real git state, or ~/go/bin.
//
// Trigger: a 2026-10-20 audit found `make install` (the plain target the
// hooks used to call) always cross-compiles BOTH arm64 and amd64 slices and
// lipo-merges them, even though the only local consumer of the installed
// binary on a committer's own machine is that machine's own menubar app --
// paying the amd64 slice on every Go-touching commit for no local benefit.
// `make install-native` (added alongside this test) builds only the native
// `go env GOARCH` slice for that path; plain `make install` stays universal
// for distribution. This test proves the SPLIT actually happened in the
// Makefile recipe (not just in the hook's own call site): a fake `go` and
// `lipo` on PATH record every invocation, so the test can assert exactly
// one GOARCH is built for `install-native` and exactly two for `install`.
// A fake `git` keeps the run fully hermetic -- real `git describe`/
// `rev-parse` calls (used for the version stamp and the linked-worktree
// guard) never touch this repository's actual .git state, which matters
// because this test deliberately runs FROM a linked worktree (see below)
// and the real last-installed-sha bookkeeping lives under the shared
// git-common-dir every worktree of a repo shares.
package buildhooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// repoRoot resolves the repository root from this test file's own location
// (test/buildhooks/ -> repo root is two directories up), so the test works
// regardless of the caller's working directory and never shells out to the
// real `git` to find it (keeping the "fully hermetic, no real git calls
// outside the fakes" property honest).
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if _, err := os.Stat(filepath.Join(root, "Makefile")); err != nil {
		t.Fatalf("resolved repo root %q has no Makefile: %v", root, err)
	}
	return root
}

// fakeScript writes an executable shell script named `name` into dir.
func fakeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	content := "#!/bin/sh\n" + body
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("writing fake %s: %v", name, err)
	}
}

// fakeGitScript is a records-and-answers stand-in for git. It never reads
// or writes this repository's real .git directory: every call it needs to
// answer is driven entirely by the FAKE_GIT_DIR / FAKE_GIT_COMMON_DIR /
// FAKE_HEAD_SHA environment variables the test sets, and every invocation
// is appended to $FAKE_LOG for inspection.
const fakeGitScript = `: "${FAKE_LOG:?FAKE_LOG not set}"
printf 'git %s\n' "$*" >> "$FAKE_LOG"
case "$*" in
	"describe "*) echo "v0.0.0-faketest"; exit 0 ;;
	*"--git-common-dir"*) echo "${FAKE_GIT_COMMON_DIR:?FAKE_GIT_COMMON_DIR not set}"; exit 0 ;;
	*"--git-dir"*) echo "${FAKE_GIT_DIR:?FAKE_GIT_DIR not set}"; exit 0 ;;
	"rev-parse HEAD") echo "${FAKE_HEAD_SHA:-deadbeefdeadbeefdeadbeefdeadbeefdeadbeef}"; exit 0 ;;
esac
exit 0
`

// fakeGoScript answers `go env GOARCH|GOBIN|GOPATH|GOVERSION` (so the
// Makefile's own parse-time GOBINDIR computation never touches a real Go
// install) and `go build ... -o <out> <pkg>`, which it never actually
// compiles -- it records the GOARCH it was invoked with (a distinctive
// "GOBUILD GOARCH=<arch>" log line the test greps for) and drops a marker
// file at the requested -o path so the recipe's follow-on steps (mv, lipo,
// file) have something to operate on.
const fakeGoScript = `: "${FAKE_LOG:?FAKE_LOG not set}"
printf 'go %s\n' "$*" >> "$FAKE_LOG"
if [ "$1" = "env" ]; then
	case "$2" in
		GOARCH) echo "${FAKE_GOARCH:-arm64}" ;;
		GOBIN) echo "" ;;
		GOPATH) echo "${TMPDIR:-/tmp}" ;;
		GOVERSION) echo "go1.27.0" ;;
		*) echo "" ;;
	esac
	exit 0
fi
if [ "$1" = "build" ]; then
	out=""
	prev=""
	for a in "$@"; do
		if [ "$prev" = "-o" ]; then out="$a"; fi
		prev="$a"
	done
	if [ -n "${GOARCH:-}" ]; then
		printf 'GOBUILD GOARCH=%s\n' "$GOARCH" >> "$FAKE_LOG"
	fi
	if [ -n "$out" ]; then
		printf 'fake-binary-%s' "${GOARCH:-native}" > "$out"
	fi
	exit 0
fi
exit 0
`

// fakeLipoScript records its invocation and drops a marker file at
// `-output`, so `universal`'s follow-on `file`/`rm` steps have something
// to act on without a real lipo merge ever happening.
const fakeLipoScript = `: "${FAKE_LOG:?FAKE_LOG not set}"
printf 'lipo %s\n' "$*" >> "$FAKE_LOG"
out=""
prev=""
for a in "$@"; do
	if [ "$prev" = "-output" ]; then out="$a"; fi
	prev="$a"
done
[ -n "$out" ] && printf 'fake-universal-binary' > "$out"
exit 0
`

// buildHarness bundles the sandbox PATH dir + the fakes' shared log file.
type buildHarness struct {
	t          *testing.T
	root       string
	fakeBin    string
	log        string
	fakeGitDir string
}

func newHarness(t *testing.T) *buildHarness {
	t.Helper()
	fakeBin := t.TempDir()
	fakeScript(t, fakeBin, "git", fakeGitScript)
	fakeScript(t, fakeBin, "go", fakeGoScript)
	fakeScript(t, fakeBin, "lipo", fakeLipoScript)
	logFile := filepath.Join(t.TempDir(), "invocations.log")
	// A dedicated, isolated directory for the fake git's default
	// --git-dir/--git-common-dir answer -- NEVER the real repo root.
	// RECORD_LAST_INSTALLED_GO_SHA's `mkdir -p "$d/commandem-hook"` step
	// physically creates that directory wherever the fake git says the
	// common dir is; pointing it at the real repo (as an earlier version
	// of this harness did) left a stray commandem-hook/ directory in this
	// repository's own working tree after every test run.
	fakeGitDir := filepath.Join(t.TempDir(), "fake-git-common")
	if err := os.MkdirAll(fakeGitDir, 0o755); err != nil {
		t.Fatalf("mkdir fake git common dir: %v", err)
	}
	return &buildHarness{t: t, root: repoRoot(t), fakeBin: fakeBin, log: logFile, fakeGitDir: fakeGitDir}
}

// run invokes `make <target> GOBINDIR=<gobindir>` with the fakes shadowing
// the real go/git/lipo on PATH (prepended, so they win) and the rest of the
// real PATH kept so make/mkdir/mv/file/rm/mktemp/sh resolve normally -- only
// the three toolchain binaries that would otherwise touch real state are
// faked. extraEnv is appended after the harness defaults, so a caller can
// override FAKE_GIT_DIR/FAKE_GIT_COMMON_DIR/COMMANDEM_INSTALL_FROM_WORKTREE
// per scenario.
func (h *buildHarness) run(target, gobindir string, extraEnv ...string) ([]byte, error) {
	h.t.Helper()
	cmd := exec.Command("make", target, "GOBINDIR="+gobindir)
	cmd.Dir = h.root
	env := []string{
		"PATH=" + h.fakeBin + ":" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"FAKE_LOG=" + h.log,
		// Same git-dir == git-common-dir by default (an isolated temp dir,
		// never the real repo root -- see newHarness): not a linked
		// worktree as far as the fake is concerned, so WORKTREE_GUARD
		// passes without needing the override, and RECORD_LAST_INSTALLED_
		// GO_SHA's mkdir/write lands in that temp dir instead of this
		// repository's own tree. Scenarios that want to exercise the guard
		// itself override both.
		"FAKE_GIT_DIR=" + h.fakeGitDir,
		"FAKE_GIT_COMMON_DIR=" + h.fakeGitDir,
	}
	env = append(env, extraEnv...)
	cmd.Env = env
	return cmd.CombinedOutput()
}

// goArchInvocations returns every GOARCH the fake `go build` recorded, in
// call order, by scanning the shared log for the distinctive marker line
// fakeGoScript writes -- a line only `go build` with GOARCH set emits, so
// incidental `go env ...` parse-time calls (the Makefile's own GOBINDIR/
// VERSION computation) never pollute the count.
func (h *buildHarness) goArchInvocations() []string {
	data, err := os.ReadFile(h.log)
	if err != nil {
		return nil
	}
	var archs []string
	for _, line := range strings.Split(string(data), "\n") {
		const marker = "GOBUILD GOARCH="
		if idx := strings.Index(line, marker); idx >= 0 {
			archs = append(archs, line[idx+len(marker):])
		}
	}
	return archs
}

// TestInstallNativeBuildsOnlyOneArch is the RED->GREEN case for change 1:
// before install-native existed, the only way to refresh ~/go/bin/commandem
// from a hook was `make install`, which this same harness proves builds TWO
// architectures (see TestInstallBuildsUniversal). This asserts the new
// target builds exactly the one native arch `go env GOARCH` reports.
func TestInstallNativeBuildsOnlyOneArch(t *testing.T) {
	h := newHarness(t)
	gobindir := t.TempDir()

	out, err := h.run("install-native", gobindir, "FAKE_GOARCH=arm64", "COMMANDEM_INSTALL_FROM_WORKTREE=1")
	if err != nil {
		t.Fatalf("make install-native failed: %v\n%s", err, out)
	}

	archs := h.goArchInvocations()
	if len(archs) != 1 {
		t.Fatalf("install-native: want exactly 1 go-build invocation, got %d (%v)\noutput:\n%s", len(archs), archs, out)
	}
	if archs[0] != "arm64" {
		t.Fatalf("install-native: want GOARCH=arm64 (from `go env GOARCH`), got %q", archs[0])
	}

	installed := filepath.Join(gobindir, "commandem")
	data, err := os.ReadFile(installed)
	if err != nil {
		t.Fatalf("installed binary missing at %s: %v", installed, err)
	}
	if got, want := string(data), "fake-binary-arm64"; got != want {
		t.Fatalf("installed binary content = %q, want %q (a universal/lipo artifact would differ)", got, want)
	}
}

// TestInstallBuildsUniversal is the control: plain `make install` must
// still build BOTH arm64 and amd64 and lipo-merge them, unaffected by
// install-native's addition -- `make verify-install` and distribution both
// depend on this staying universal.
func TestInstallBuildsUniversal(t *testing.T) {
	h := newHarness(t)
	gobindir := t.TempDir()

	out, err := h.run("install", gobindir, "COMMANDEM_INSTALL_FROM_WORKTREE=1")
	if err != nil {
		t.Fatalf("make install failed: %v\n%s", err, out)
	}

	archs := h.goArchInvocations()
	if len(archs) != 2 {
		t.Fatalf("install: want exactly 2 go-build invocations, got %d (%v)\noutput:\n%s", len(archs), archs, out)
	}
	got := map[string]bool{archs[0]: true, archs[1]: true}
	if !got["arm64"] || !got["amd64"] {
		t.Fatalf("install: want {arm64, amd64}, got %v", archs)
	}

	installed := filepath.Join(gobindir, "commandem")
	data, err := os.ReadFile(installed)
	if err != nil {
		t.Fatalf("installed binary missing at %s: %v", installed, err)
	}
	if got, want := string(data), "fake-universal-binary"; got != want {
		t.Fatalf("installed binary content = %q, want %q (expected the lipo-merged marker)", got, want)
	}
}

// TestInstallNativeRefusesFromLinkedWorktree proves install-native kept the
// SAME linked-worktree refusal `universal` already had: with the fake git
// reporting a different --git-dir than --git-common-dir (a linked
// worktree's signature) and no COMMANDEM_INSTALL_FROM_WORKTREE override,
// the recipe must refuse before ever invoking `go build`.
func TestInstallNativeRefusesFromLinkedWorktree(t *testing.T) {
	h := newHarness(t)
	gobindir := t.TempDir()
	linkedGitDir := filepath.Join(t.TempDir(), "worktrees", "agent-x", ".git")

	out, err := h.run("install-native", gobindir,
		"FAKE_GOARCH=arm64",
		"FAKE_GIT_DIR="+linkedGitDir,
		"FAKE_GIT_COMMON_DIR="+h.fakeGitDir,
	)
	if err == nil {
		t.Fatalf("want make install-native to fail from a simulated linked worktree, it succeeded:\n%s", out)
	}
	if !strings.Contains(string(out), "refusing to install from a linked worktree") {
		t.Fatalf("want the refusal message, got:\n%s", out)
	}
	if archs := h.goArchInvocations(); len(archs) != 0 {
		t.Fatalf("want zero go-build invocations when the guard refuses, got %v", archs)
	}
	if _, err := os.Stat(filepath.Join(gobindir, "commandem")); err == nil {
		t.Fatalf("want no binary written when the guard refuses")
	}
}

// TestInstallNativeWorktreeOverride proves the named escape hatch
// (COMMANDEM_INSTALL_FROM_WORKTREE=1) still lets install-native proceed
// from the same simulated linked worktree the previous test refused --
// the override is per-call, not a blanket disable of the guard.
func TestInstallNativeWorktreeOverride(t *testing.T) {
	h := newHarness(t)
	gobindir := t.TempDir()
	linkedGitDir := filepath.Join(t.TempDir(), "worktrees", "agent-x", ".git")

	out, err := h.run("install-native", gobindir,
		"FAKE_GOARCH=arm64",
		"FAKE_GIT_DIR="+linkedGitDir,
		"FAKE_GIT_COMMON_DIR="+h.fakeGitDir,
		"COMMANDEM_INSTALL_FROM_WORKTREE=1",
	)
	if err != nil {
		t.Fatalf("make install-native (with the override) failed: %v\n%s", err, out)
	}
	if archs := h.goArchInvocations(); len(archs) != 1 || archs[0] != "arm64" {
		t.Fatalf("want exactly one arm64 build with the override set, got %v", archs)
	}
}

// TestMain gives a clear failure if `make` itself cannot be found, rather
// than every subtest failing with an opaque exec error.
func TestMain(m *testing.M) {
	if _, err := exec.LookPath("make"); err != nil {
		fmt.Fprintln(os.Stderr, "buildhooks: `make` not found on PATH, skipping (this test shells out to the real make binary against fake go/git/lipo)")
		os.Exit(0)
	}
	os.Exit(m.Run())
}
