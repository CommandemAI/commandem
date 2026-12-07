//go:build unix

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestNestedSlotVMControlDescriptors(t *testing.T) {
	switch os.Getenv("COMMANDEM_TEST_NESTED_SLOT_CONTROL") {
	case "closed":
		os.Exit(slotRun("nested-control-closed", "", []string{"/bin/sh", "-c", `test -z "$COMMANDEM_SLOT_CONTROL"`}))
	case "forwarded":
		os.Exit(slotRun("nested-control-forwarded", "", []string{"/bin/sh", "-c", `
test "$COMMANDEM_SLOT_CONTROL" = 1 &&
printf 'yield\n' >&4 && IFS= read -r reply <&5 && test "$reply" = ok
`}))
	}

	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv(slotHeldEnv, "1")
	t.Setenv(slotDetachEnv, "")
	t.Setenv(slotDetachedEnv, "")
	t.Setenv("COMMANDEM_SLOT_CONTROL", "1")

	start := func(t *testing.T, state string, files []*os.File) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		args := []string{os.Args[0], "-test.run=^TestNestedSlotVMControlDescriptors$"}
		if files == nil {
			// This test can itself run under a slot. Model an intermediary
			// dropping those inherited descriptors rather than merely omitting ExtraFiles.
			args = append([]string{"/bin/sh", "-c", `exec 3>&- 4>&- 5>&-; exec "$@"`, "close-slot-fds"}, args...)
		}
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Env = append(os.Environ(), "COMMANDEM_TEST_NESTED_SLOT_CONTROL="+state)
		cmd.ExtraFiles = files
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nested slot %s failed: %v, %s", state, err, out)
		}
	}
	t.Run("intermediary closed descriptors", func(t *testing.T) {
		start(t, "closed", nil)
	})
	t.Run("direct child forwards descriptors", func(t *testing.T) {
		lock, err := os.Create(filepath.Join(root, "slot.lock"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lock.Close() })
		requestReader, requestWriter, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { requestReader.Close(); requestWriter.Close() })
		replyReader, replyWriter, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { replyReader.Close(); replyWriter.Close() })
		if _, err := io.WriteString(replyWriter, "ok\n"); err != nil {
			t.Fatal(err)
		}
		start(t, "forwarded", []*os.File{lock, requestWriter, replyReader})
		if err := requestWriter.Close(); err != nil {
			t.Fatal(err)
		}
		if request, err := io.ReadAll(requestReader); err != nil || string(request) != "yield\n" {
			t.Fatalf("control pipe got %q, want yield: %v", request, err)
		}
	})
}
