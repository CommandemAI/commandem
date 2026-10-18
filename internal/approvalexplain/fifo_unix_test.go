//go:build darwin || linux

// Real private FIFO, bounded own re-exec child, no writer.
package approvalexplain

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func fifoContract(t *testing.T, invoke func(string) string) {
	t.Helper()
	const helper = "COMMANDEM_APPROVALEXPLAIN_FIFO_CHILD"
	const rootKey = "COMMANDEM_APPROVALEXPLAIN_FIFO_ROOT"
	if os.Getenv(helper) == "1" {
		root := os.Getenv(rootKey)
		if root == "" {
			t.Fatal("INVALID: no owned FIFO root")
		}
		fmt.Fprintln(os.Stdout, "DELIVERED_OWNED_FIFO_BEFORE_READ")
		if status := invoke(root); status != "refused" {
			t.Fatal("CONTRACT_RED: nonregular source not categorically refused")
		}
		fmt.Fprintln(os.Stdout, "OWNED_FIFO_RETURNED_AND_CLOSED")
		return
	}
	dir := t.TempDir()
	if err := unix.Mkfifo(filepath.Join(dir, GoJournal.filename()), 0o600); err != nil {
		t.Fatal("INVALID: private FIFO setup failed")
	}
	home := filepath.Join(dir, "child-home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal("INVALID: child isolation setup failed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.count=1")
	replace := map[string]string{helper: "1", rootKey: dir, "HOME": home, "CFFIXED_USER_HOME": home,
		"USERPROFILE": home, "COMMANDEM_HOME": filepath.Join(home, "state"), "POLARIS_HOME": ""}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := replace[key]; !replaced {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	for key, value := range replace {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal("INVALID: owned child did not start")
	}
	err := cmd.Wait() // always join/reap this exact child, including timeout.
	if cmd.ProcessState == nil {
		t.Fatal("INVALID: owned child was not joined")
	}
	delivered := strings.Contains(output.String(), "DELIVERED_OWNED_FIFO_BEFORE_READ")
	if !delivered {
		t.Fatal("INVALID: FIFO read input delivery was not observed")
	}
	t.Logf("FIFO receipt: delivered_writerless_fifo=true child_joined=true deadline_expired=%t exit_code=%d", ctx.Err() != nil, cmd.ProcessState.ExitCode())
	if ctx.Err() != nil {
		t.Fatal("CONTRACT_RED: delivered reader blocked at writerless FIFO; owned child was killed and reaped")
	}
	if err != nil || !strings.Contains(output.String(), "OWNED_FIFO_RETURNED_AND_CLOSED") {
		t.Fatal("CONTRACT_RED: delivered reader failed to return categorical refusal and cleanly close")
	}
}

func TestReadSourceFIFORefusesInBoundedOwnChild(t *testing.T) {
	fifoContract(t, func(root string) string {
		return ReadSource(root, GoJournal, DefaultOptions(fixtureNow)).Coverage.Status
	})
}
