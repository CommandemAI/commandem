package agents

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// floorProbe runs commands under a Claude chat floor profile. Seatbelt cannot
// nest: inside an already confined session (a Commandem chat running the
// test) sandbox_apply fails, so a write probe falls back to a structural check
// of the floor's own lists and says so in the log. A command probe (git) has
// no structural form and is skipped there with the reason.
type floorProbe struct {
	t      *testing.T
	p      claudeChatSandbox
	nested bool
}

func newFloorProbe(t *testing.T, p claudeChatSandbox) floorProbe {
	t.Helper()
	nested := exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", "/usr/bin/true").Run() != nil
	if nested {
		t.Log("Seatbelt cannot nest here; checking the floor structurally, not under a real profile")
	}
	return floorProbe{t: t, p: p, nested: nested}
}

// run executes name+args under the real floor profile in dir.
func (f floorProbe) run(dir string, name string, args ...string) error {
	f.t.Helper()
	wrapped, argv, err := sandbox.WrapWithApprovedSockets(name, args,
		nil, f.p.roots, f.p.files, f.p.protected, f.p.entries, f.p.patterns, nil, f.p.allows, false, f.p.readDenials...)
	if err != nil {
		f.t.Fatalf("wrap: %v", err)
	}
	cmd := exec.Command(wrapped, argv...)
	cmd.Dir = dir
	// The product gives the Claude child TMPDIR=profile.temp; /usr/bin/git is
	// an xcrun shim that writes its cache there.
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "TMPDIR="+f.p.temp)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

// write creates path under the floor (or checks it structurally).
func (f floorProbe) write(path string) error {
	f.t.Helper()
	if f.nested {
		return floorCovers(f.p, path)
	}
	return f.run("/", "/bin/sh", "-c", floorWriteProbe, "sh", path)
}

// floorWriteProbe checks that path is creatable (parent directories
// included, as `git worktree add` and the object store need) without leaving
// anything behind: an earlier version wrote "x" into packed-refs, so the real
// git commands that ran after it died on a corrupt file.
const floorWriteProbe = `p="$1"; d=$(dirname "$p"); made=0; rc=0
if [ ! -d "$d" ]; then mkdir -p "$d" || exit 1; made=1; fi
if [ -e "$p" ]; then : >> "$p" || rc=1; else : > "$p" && rm -f "$p" || rc=1; fi
if [ "$made" = 1 ]; then rmdir "$d" 2>/dev/null; fi
exit $rc`

func floorUnder(root, path string) bool {
	return path == root || len(path) > len(root) && path[:len(root)+1] == root+"/"
}

// floorCovers mirrors the profile's rule order: roots, exact files and regex
// allows grant; protected paths, patterns and immutable entries deny after.
func floorCovers(p claudeChatSandbox, path string) error {
	for _, deny := range p.protected {
		if floorUnder(deny, path) {
			return fmt.Errorf("protected by %s", deny)
		}
	}
	for _, pattern := range p.patterns {
		if regexp.MustCompile(pattern).MatchString(path) {
			return fmt.Errorf("protected by pattern %s", pattern)
		}
	}
	for _, entry := range p.entries {
		if entry == path {
			return fmt.Errorf("immutable entry %s", entry)
		}
	}
	for _, root := range p.roots {
		if floorUnder(root, path) {
			return nil
		}
	}
	for _, file := range p.files {
		if file == path {
			return nil
		}
	}
	for _, allow := range p.allows {
		if regexp.MustCompile(allow).MatchString(path) {
			return nil
		}
	}
	return fmt.Errorf("nothing in the floor grants %s", path)
}

// floorTestEnv points HOME, the support folder, TMPDIR and the Claude task
// output base at private temp dirs and returns (home, support).
func floorTestEnv(t *testing.T) (string, string) {
	t.Helper()
	resolve := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	home, support, tmpBase := resolve(t.TempDir()), resolve(t.TempDir()), resolve(t.TempDir())
	t.Setenv("TMPDIR", resolve(t.TempDir()))
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GOCACHE", "")
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOBIN", "")
	t.Setenv("GOPATH", "")
	old := claudeScratchTmp
	claudeScratchTmp = tmpBase
	t.Cleanup(func() { claudeScratchTmp = old })
	return home, support
}

func prepareFloor(t *testing.T, opts ChatOpts) claudeChatSandbox {
	t.Helper()
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (off darwin there is no sandbox context to read back)")
	ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), opts)
	if err != nil {
		t.Fatalf("prepare floor: %v", err)
	}
	t.Cleanup(cleanup)
	return ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
}
