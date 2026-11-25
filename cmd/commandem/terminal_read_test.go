package main

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
)

// The owner path of `terminal share` and its refusal from inside a chat
// proxy's process tree, with a fake process table.
func TestTerminalShareVerb(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS screen holders")
	}
	mcpHermetic(t)
	home, _ := os.UserHomeDir()
	alpha := registerMCPProject(t, home, "alpha", "m")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := terminals.Default().Create(ctx, "alpha", alpha, "/bin/sh", []string{"-c", "sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	defer terminals.Default().Close(context.Background(), "alpha", alpha, s.ID)

	old := termshare.ProcTable
	t.Cleanup(func() { termshare.ProcTable = old })
	me := os.Getppid()
	termshare.ProcTable = func() ([]termshare.Proc, error) {
		return []termshare.Proc{{PID: me, PPID: 1, Command: "go test"}}, nil
	}
	if code, out := execVerb(t, "terminal", "share", "alpha", "--tab", s.ID, "--on"); code != 0 {
		t.Fatalf("owner share: %d %s", code, out)
	}
	f, _ := termshare.LoadShare()
	if !termshare.EffectiveShared(f, s.ID, "owner") || f.Tabs[s.ID].ChangedBy != "cli" {
		t.Fatalf("not shared: %+v", f)
	}
	if code, out := execVerb(t, "terminal", "share", "alpha", "--tab", s.ID); code != 2 {
		t.Fatalf("neither --on nor --off: %d %s", code, out)
	}
	if code, out := execVerb(t, "terminal", "share", "alpha", "--tab", "cccccccccccccccccccccccc", "--off"); code != 1 {
		t.Fatalf("unknown tab: %d %s", code, out)
	}

	termshare.ProcTable = func() ([]termshare.Proc, error) {
		return []termshare.Proc{
			{PID: 7, PPID: 1, Command: "/x/commandem chat --agent claude App"},
			{PID: me, PPID: 7, Command: "claude"},
		}, nil
	}
	code, out := execVerb(t, "terminal", "share", "alpha", "--tab", s.ID, "--off")
	if code != 1 || !strings.Contains(out, "descends from an agent chat session") {
		t.Fatalf("share from a chat descendant: %d %s", code, out)
	}
	f, _ = termshare.LoadShare()
	if !f.Tabs[s.ID].Shared {
		t.Fatal("a refused share changed the file")
	}
}
