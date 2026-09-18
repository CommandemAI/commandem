package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Explicit opt-in: two real provider calls, never part of the normal suite.
func TestSandboxLiveResume(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_LIVE_RESUME") != "1" {
		t.Skip("paid live probe not enabled")
	}
	wt := t.TempDir()
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", wt)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	_, session, cost, err := RunTurn(ctx, wt, "Remember the marker maple-otter-482. Reply READY only. Do not use tools.", "bypassPermissions", "sonnet", "", "", 0, false, nil)
	if err != nil {
		t.Fatalf("first turn: %v", err)
	}
	t.Logf("first turn session=%s cost=%.4f", session, cost)
	if session == "" {
		t.Fatal("missing session")
	}
	dir, err := sandboxTranscriptDir(wt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, session+".jsonl")); err != nil {
		t.Fatalf("transcript missing: %v", err)
	}
	result, resumed, cost, err := RunTurn(ctx, wt, "What marker did I ask you to remember? Reply with the marker only. Do not use tools.", "bypassPermissions", "sonnet", "", session, 0, false, nil)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if resumed != session || !strings.Contains(result, "maple-otter-482") {
		t.Fatalf("resume lost state: session=%s result=%q", resumed, result)
	}
	t.Logf("resume passed; cost=%.4f", cost)
}

func TestSandboxTranscriptPersistenceAndOtherProjectDenial(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("requires seatbelt")
	}
	wt, config := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", wt)
	dir, err := sandboxTranscriptDir(wt)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(config, "projects", "other")
	if err := os.MkdirAll(other, 0700); err != nil {
		t.Fatal(err)
	}
	// Two separate wrapped processes prove that state survives process exit,
	// while the adjacent project and settings remain outside the write grant.
	for _, script := range []string{
		`printf session > "$1/session.jsonl"`,
		`test "$(cat "$1/session.jsonl")" = session && ! (echo escape > "$2/session.jsonl") && ! (echo escape > "$3/settings.json")`,
	} {
		name, args, env, closeFn, err := setupEgressSandbox("/bin/sh", []string{"-c", script, "probe", dir, other, config}, wt)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(name, args...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		closeFn()
		if err != nil {
			t.Fatalf("persistence/confinement: %v: %s", err, out)
		}
	}
}

func TestSandboxTranscriptRejectsSymlink(t *testing.T) {
	wt, config := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	dir, err := sandboxTranscriptDir(wt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := sandboxTranscriptDir(wt); err == nil {
		t.Fatal("symlink accepted")
	}
}

// The write-confined profile must include claude's Bash scratch dir
// (/tmp/claude-<uid>): without it every Bash call dies at its mkdir, which is
// exactly what happened to all 30 cells of the real-repo gates study.
func TestSandboxClaudeScratchDirIsWritable(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("claude's scratch dir layout is pinned on macOS")
	}
	dir, err := sandboxClaudeScratchDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/private/tmp", "claude-"+strconv.Itoa(os.Getuid()))
	if dir != want {
		t.Fatalf("scratch dir = %q, want %q", dir, want)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("scratch dir must exist: %v", err)
	}
	prof := sandbox.WriteConfinedProfile([]string{t.TempDir(), dir})
	if !strings.Contains(prof, `(allow file-write* (subpath "`+dir+`"))`) {
		t.Fatalf("profile lacks the scratch allowance: %s", prof)
	}
}
