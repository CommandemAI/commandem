package actions

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/simple/path", "'/simple/path'"},
		{"/has space/dir", "'/has space/dir'"},
		{"/it's/here", `'/it'\''s/here'`},
	}
	for _, tc := range tests {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// cloudLaunchCommand stages a long/quote-heavy task through a temp file
// rather than embedding it in the AppleScript literal that dispatches it --
// verified 2026-09-23 that a real ~1.4KB task, and separately a quote-free
// 1289-char filler string, both hung with no `claude` process ever spawned
// when embedded directly (an undocumented `do script` length limit, not a
// quoting bug). This proves the round trip end to end via a fake `claude`
// that echoes its argument, without any AppleScript/Terminal.app or real
// claude CLI involved.
func TestCloudLaunchCommand(t *testing.T) {
	longTask := `line with "quotes" and 'apostrophes' and ` + strings.Repeat("word ", 400) + "end"
	cmdStr, err := cloudLaunchCommand(longTask)
	if err != nil {
		t.Fatalf("cloudLaunchCommand: %v", err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nshift\nprintf '%s' \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", cmdStr)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running generated command: %v\n%s", err, out)
	}
	if string(out) != longTask {
		t.Errorf("round-tripped task = %q, want %q", out, longTask)
	}
	if leftover, _ := filepath.Glob(filepath.Join(os.TempDir(), "commandem-cloud-task-*.txt")); len(leftover) != 0 {
		t.Errorf("temp task file(s) left behind: %v", leftover)
	}
}

// codePath must not depend on the inherited PATH. The menubar is a GUI
// process with launchd's PATH (/usr/bin:/bin:/usr/sbin:/sbin), so `code` --
// which installs to /usr/local/bin or /opt/homebrew/bin -- is invisible to a
// bare exec.LookPath. That is the field report "open project in VS Code from
// the tray did nothing", and the same class as the claudebin resolver.
func TestCodePathFoundWithoutPATH(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin") // launchd's PATH
	if _, err := exec.LookPath("code"); err == nil {
		t.Skip("code is on the launchd PATH here; nothing to prove")
	}
	real := "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"
	if _, err := os.Stat(real); err != nil {
		t.Skip("VS Code not installed on this machine")
	}
	if got := codePath(); got == "" {
		t.Error("codePath() empty with VS Code installed but not on PATH -- the tray menu would silently do nothing")
	}
}
