package webshot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeBrowser writes a launcher that records its own path and the signal it
// is shut down with, drops a PNG at --screenshot, mimics Chrome's per-launch
// code_sign_clone, then idles like a headless Chrome that will not exit by
// itself. It stands in for the real browser: no Chrome is ever started.
func fakeBrowser(t *testing.T, root, cloneDir string, ignoreTerm bool) (path, rec string) {
	t.Helper()
	path = filepath.Join(root, "fake-browser")
	rec = filepath.Join(root, "record.txt")
	term := `trap 'echo TERM >> "` + rec + `"; exit 0' TERM`
	if ignoreTerm {
		term = `trap 'echo TERM-IGNORED >> "` + rec + `"' TERM`
	}
	script := "#!/bin/bash\n" +
		`echo "BIN $0" >> "` + rec + "\"\n" +
		term + "\n" +
		`mkdir -p "` + cloneDir + `/clone-$$"` + "\n" +
		`for a in "$@"; do case "$a" in --screenshot=*) printf 'png' > "${a#--screenshot=}";; esac; done` + "\n" +
		"while true; do sleep 0.05; done\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, rec
}

// Red before the change: Capture killed the browser with SIGKILL, so Chrome
// never ran its shutdown and left a code_sign_clone behind per launch.
func TestCaptureStopsBrowserGracefullyAndRemovesItsClone(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("code_sign_clone is a macOS Chrome artifact")
	}
	root := t.TempDir()
	tmp := filepath.Join(root, "T")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp+"/")
	cloneDir := filepath.Join(root, "X", "com.google.Chrome.code_sign_clone")
	if err := os.MkdirAll(filepath.Join(cloneDir, "older-clone"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin, rec := fakeBrowser(t, root, cloneDir, false)
	t.Setenv("COMMANDEM_CHROME", bin)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := Capture(ctx, "about:blank", filepath.Join(root, "out.png"), Options{}); err != nil {
		t.Fatalf("Capture: %v", err)
	}
	got, _ := os.ReadFile(rec)
	if !strings.Contains(string(got), "BIN "+bin) {
		t.Errorf("launcher path not recorded as %s: %q", bin, got)
	}
	if !strings.Contains(string(got), "TERM\n") {
		t.Errorf("browser was not asked to exit with SIGTERM before any kill: %q", got)
	}
	left, _ := os.ReadDir(cloneDir)
	if len(left) != 1 || left[0].Name() != "older-clone" {
		t.Errorf("clone left by this launch must go, the older one must stay: %v", left)
	}
}

// A browser that ignores SIGTERM is still ended after the grace period.
func TestStopEscalatesToKillAfterGrace(t *testing.T) {
	root := t.TempDir()
	bin, rec := fakeBrowser(t, root, filepath.Join(root, "clones"), true)
	cmd := newCmd(bin)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { b, _ := os.ReadFile(rec); return strings.Contains(string(b), "BIN") })
	graceful := Stop(cmd, 300*time.Millisecond, nil, nil)
	if graceful {
		t.Error("a browser that ignores SIGTERM must report a forced stop")
	}
	if cmd.ProcessState == nil {
		t.Fatal("process not reaped")
	}
}

func TestManagedHeadlessShellPreferredOverSystemChrome(t *testing.T) {
	home := t.TempDir()
	old := filepath.Join(home, "Library/Caches/ms-playwright/chromium_headless_shell-1223/chrome-headless-shell-mac-arm64/chrome-headless-shell")
	newer := filepath.Join(home, "Library/Caches/ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-mac-arm64/chrome-headless-shell")
	for _, p := range []string{old, newer} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeExec(t, p); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_CHROME", "")
	got, ok := ChromePath()
	if !ok || got != newer {
		t.Errorf("ChromePath = %q ok=%v, want the newest managed headless shell %q", got, ok, newer)
	}
}

func TestHeadlessFlagAdaptsToShell(t *testing.T) {
	args := []string{"--headless=new", "--x"}
	if got := AdaptArgs("/p/chrome-headless-shell", args); got[0] != "--headless" {
		t.Errorf("headless shell takes --headless, got %v", got)
	}
	if got := AdaptArgs("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", args); got[0] != "--headless=new" {
		t.Errorf("system Chrome keeps --headless=new, got %v", got)
	}
}

func newCmd(bin string) *exec.Cmd { return exec.Command(bin) }

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}
