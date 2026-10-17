package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setupFixtureCall(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"setup"})
	if err != nil || cmd == root {
		t.Fatal("setup not registered")
	}
	cmd.SetContext(context.Background())
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := cmdSetup(cmd, cmd.Flags().Args())
	read := func(f *os.File) string {
		t.Helper()
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return code, read(out), read(stderr)
}

func TestSetupCLIReadModesAndScope(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake status executable; selector controls remain platform-independent")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	marker := filepath.Join(home, "unexpected")
	bin := filepath.Join(home, "fake-status")
	script := "#!/bin/sh\nprintf '%s' called > '" + marker + "'\nprintf '{\"loggedIn\":true,\"email\":\"private@example.invalid\",\"accessToken\":\"sk-ant-PRIVATE\",\"subscriptionType\":\"pro\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	for _, args := range [][]string{nil, {"--only", "claude"}, {"--json", "--only", "permission"}, {"--json", "extra"}} {
		code, out, stderr := setupFixtureCall(t, args...)
		if code != 2 || out != "" || !strings.Contains(stderr, "commandem:") {
			t.Fatal("unsupported invocation not refused")
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("refused invocation probed")
	}
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "claude")
	if code != 0 || stderr != "" {
		t.Fatalf("healthy read code=%d stderr=%s", code, stderr)
	}
	var report struct {
		SchemaVersion int                          `json:"schema_version"`
		Scope         string                       `json:"inventory_scope"`
		Items         []struct{ ID, State string } `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != 1 || report.Scope != "agents" || len(report.Items) != 1 || report.Items[0].ID != "agent.claude.default" || report.Items[0].State != "ok" {
		t.Fatalf("shape=%+v", report)
	}
	if strings.Contains(out, "private@example.invalid") || strings.Contains(out, "sk-ant-PRIVATE") {
		t.Fatal("native canary leaked")
	}
	if _, err := os.Stat(filepath.Join(home, "support")); !os.IsNotExist(err) {
		t.Fatal("inventory wrote local state")
	}
	code, out, stderr = setupFixtureCall(t, "--json", "--check", "--only", "gemini")
	if code != 1 || stderr != "" || !strings.Contains(out, `"state": "unknown"`) {
		t.Fatalf("unknown should need attention: code=%d", code)
	}
}
func TestSetupIncludesVendor(t *testing.T) {
	for _, tc := range []struct {
		selector, vendor string
		want             bool
	}{{"", "claude", true}, {"agents", "codex", true}, {"claude,gemini", "codex", false}, {"agent.codex.work", "codex", true}, {"agent.codex.work", "claude", false}} {
		if setupIncludesVendor(tc.selector, tc.vendor) != tc.want {
			t.Fatal("vendor scoping mismatch")
		}
	}
}
