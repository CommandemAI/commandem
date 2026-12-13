package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Claude Code writes each shell task's output under
// /tmp/claude-<uid>/<encoded cwd>/<session>/tasks/, ignoring TMPDIR. A floor
// that left that folder out made every Bash call in a confined chat fail with
// EPERM (Mission m-f3cedb8a). A real child under the real floor profile must
// be able to write there and to the Claude home, while the Claude settings
// file and another project's task output stay refused.
func TestClaudeChatFloorAllowsTaskOutput(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	resolve := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	home, support, work, tmpBase := resolve(t.TempDir()), resolve(t.TempDir()), resolve(t.TempDir()), resolve(t.TempDir())
	t.Setenv("TMPDIR", resolve(t.TempDir())) // the app TMPDIR stand-in, separate from HOME
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GOCACHE", "")
	t.Setenv("GOMODCACHE", "")
	old := claudeScratchTmp
	claudeScratchTmp = tmpBase
	t.Cleanup(func() { claudeScratchTmp = old })

	ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default"})
	if err != nil {
		t.Fatalf("prepare floor: %v", err)
	}
	defer cleanup()
	p := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)

	uidBase := filepath.Join(tmpBase, fmt.Sprintf("claude-%d", os.Getuid()))
	ownTasks := filepath.Join(uidBase, claude.EncodePath(work), "session", "tasks")
	otherTasks := filepath.Join(uidBase, "-some-other-project", "session", "tasks")
	claudeHome := filepath.Join(home, ".claude")
	for _, d := range []string{ownTasks, otherTasks, filepath.Join(claudeHome, "projects")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	write := newFloorProbe(t, p).write
	for _, path := range []string{
		filepath.Join(ownTasks, "1.output"),
		filepath.Join(claudeHome, "projects", "s.jsonl"),
		filepath.Join(support, "board", "note.json"),
		filepath.Join(os.TempDir(), fmt.Sprintf("floor-%d.tmp", os.Getpid())),
	} {
		if err := write(path); err != nil {
			t.Errorf("floor refused a write Claude needs, %s: %v", path, err)
		}
	}
	for _, path := range []string{
		filepath.Join(claudeHome, "settings.json"),
		filepath.Join(otherTasks, "1.output"),
		filepath.Join(support, "policy.toml"),
		// The support root is not writable (sandbox review 2026-12-09).
		filepath.Join(support, "new-store.json"),
	} {
		if err := write(path); err == nil {
			t.Errorf("floor allowed a write it must refuse: %s", path)
		}
	}
}
