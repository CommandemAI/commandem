package webshot

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Why this file exists (2026-11-30): every launch of the system Google Chrome
// app on macOS copies the app to <cache>/com.google.Chrome.code_sign_clone and
// removes the copy only on a graceful exit. These callers ended Chrome with
// SIGKILL, so 3,123 clones piled up. Two fixes: prefer a browser that makes no
// clone (Playwright's managed chrome-headless-shell, already on the machine),
// and end whatever browser runs with SIGTERM first.

// StopGrace is how long a browser gets to exit after SIGTERM before SIGKILL.
const StopGrace = 5 * time.Second

// Stop ends cmd and reaps it: term (default SIGTERM to the process), a wait of
// grace, then kill (default Process.Kill). It reports whether the browser left
// on its own after term. Pass term and kill to signal a process group.
func Stop(cmd *exec.Cmd, grace time.Duration, term, kill func() error) bool {
	if cmd == nil || cmd.Process == nil {
		return true
	}
	if term == nil {
		term = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	}
	if kill == nil {
		kill = cmd.Process.Kill
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	_ = term()
	select {
	case <-done:
		return true
	case <-time.After(grace):
	}
	_ = kill()
	<-done
	return false
}

// managedShellGlobs are where Playwright keeps chrome-headless-shell. The
// shell is a plain binary, not an app bundle, so it makes no code-sign clone.
func managedShellGlobs(home string) []string {
	return []string{
		filepath.Join(home, "Library/Caches/ms-playwright/chromium_headless_shell-*/chrome-headless-shell-mac-*/chrome-headless-shell"),
		filepath.Join(home, ".cache/ms-playwright/chromium_headless_shell-*/chrome-linux*/headless_shell"),
		filepath.Join(home, ".cache/ms-playwright/chromium_headless_shell-*/chrome-headless-shell-linux*/chrome-headless-shell"),
	}
}

// managedHeadlessShells returns installed shells, newest build first.
func managedHeadlessShells(home string) []string {
	var found []string
	for _, g := range managedShellGlobs(home) {
		m, _ := filepath.Glob(g)
		for _, p := range m {
			if isExec(p) {
				found = append(found, p)
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return buildNumber(found[i]) > buildNumber(found[j]) })
	return found
}

func buildNumber(p string) int {
	for _, part := range strings.Split(p, string(filepath.Separator)) {
		if i := strings.LastIndex(part, "headless_shell-"); i >= 0 {
			n, _ := strconv.Atoi(part[i+len("headless_shell-"):])
			return n
		}
	}
	return 0
}

// IsHeadlessShell reports whether chrome is a chrome-headless-shell build.
func IsHeadlessShell(chrome string) bool {
	b := filepath.Base(chrome)
	return b == "chrome-headless-shell" || b == "headless_shell"
}

// AdaptArgs rewrites --headless=new to --headless for a headless shell, which
// has only the one mode.
func AdaptArgs(chrome string, args []string) []string {
	if !IsHeadlessShell(chrome) {
		return args
	}
	out := make([]string, len(args))
	for i, a := range args {
		if a == "--headless=new" {
			a = "--headless"
		}
		out[i] = a
	}
	return out
}

// MakesCodeSignClone reports whether launching chrome can leave a clone:
// everything except a headless shell.
func MakesCodeSignClone(chrome string) bool { return !IsHeadlessShell(chrome) }

func userHome() string {
	h, _ := os.UserHomeDir()
	return h
}
