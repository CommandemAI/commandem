package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestChatsearchSessionHonorsCancelledCommand(t *testing.T) {
	_, workingDir := seedChatsearchSessionScope(t)
	writeReplayClaudeSession(t, workingDir, "cancelled", "matching needle")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, stdout, stderr := executeChatsearchContext(t, ctx, "chatsearch", "--session", "cancelled", "--json", "needle")
	if code == 0 || stdout != "" || !strings.Contains(stderr, "context canceled") {
		t.Fatalf("cancelled actual command code=%d stdout_bytes=%d stderr=%s", code, len(stdout), stderr)
	}
}

func executeChatsearchContext(t *testing.T, ctx context.Context, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outDone, errDone := make(chan string, 1), make(chan string, 1)
	go func() { b, _ := io.ReadAll(outR); outDone <- string(b) }()
	go func() { b, _ := io.ReadAll(errR); errDone <- string(b) }()
	os.Stdout, os.Stderr = outW, errW
	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.ExecuteContext(ctx)
	outW.Close()
	errW.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	stdout, stderr := <-outDone, <-errDone
	outR.Close()
	errR.Close()
	var exit *exitErr
	if errors.As(runErr, &exit) {
		return exit.code, stdout, stderr
	}
	if runErr != nil {
		return 1, stdout, stderr
	}
	return 0, stdout, stderr
}
