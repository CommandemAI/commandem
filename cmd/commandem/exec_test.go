package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestRunInDirCapturesOutputExitAndStreams(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// stdout + clean exit
	so, se, ec, err := runInDir(ctx, dir, "echo hello")
	if err != nil || ec != 0 || strings.TrimSpace(so) != "hello" || se != "" {
		t.Fatalf("echo: out=%q err=%q exit=%d gerr=%v", so, se, ec, err)
	}

	// non-zero exit is captured as the code, not a Go error
	_, _, ec, err = runInDir(ctx, dir, "exit 3")
	if err != nil || ec != 3 {
		t.Errorf("exit 3: exit=%d err=%v (want exit 3, no gerr)", ec, err)
	}

	// stdout/stderr are separated
	so, se, _, _ = runInDir(ctx, dir, "echo out; echo err 1>&2")
	if strings.TrimSpace(so) != "out" || strings.TrimSpace(se) != "err" {
		t.Errorf("stream split wrong: out=%q err=%q", so, se)
	}

	// cwd is the project dir
	so, _, _, _ = runInDir(ctx, dir, "pwd")
	// macOS /var -> /private/var symlink: compare the resolved tail.
	if !strings.HasSuffix(strings.TrimSpace(so), strings.TrimPrefix(dir, "/private")) &&
		strings.TrimSpace(so) != dir {
		t.Errorf("pwd = %q, want dir %q", strings.TrimSpace(so), dir)
	}
}

func TestRunInDirMissingDirErrors(t *testing.T) {
	_, _, ec, err := runInDir(context.Background(), "/no/such/dir/xyz", "echo hi")
	if err == nil || ec != -1 {
		t.Errorf("missing dir: want start error + exit -1, got exit=%d err=%v", ec, err)
	}
}

func TestRunInDirRedactionAppliesInCaller(t *testing.T) {
	// runInDir returns raw; the caller redacts. Confirm the raw path so the
	// caller's secrets.Apply has something to mask.
	os.Setenv("COMMANDEM_NO_REDACT", "1")
	defer os.Unsetenv("COMMANDEM_NO_REDACT")
	so, _, _, _ := runInDir(context.Background(), t.TempDir(), "echo token")
	if strings.TrimSpace(so) != "token" {
		t.Errorf("raw stdout = %q", so)
	}
}
