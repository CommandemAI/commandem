//go:build windows

package agents

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsAgentRefusesSpawnWithoutProcessTreeCleanup(t *testing.T) {
	cmd := exec.CommandContext(context.Background(), "cmd.exe", "/c", "exit 0")
	reapProcessGroup(cmd)
	err := cmd.Start()
	if err == nil || !strings.Contains(err.Error(), "not supported on Windows yet") {
		t.Fatalf("Start = %v, want explicit unsupported error", err)
	}
	if cmd.Process != nil {
		t.Fatal("unsafe agent process was spawned")
	}
	if err := cmd.Cancel(); err == nil {
		t.Fatal("process-group kill reported success")
	}
}

func TestWindowsJobReapsGrandchildren(t *testing.T) {
	for _, mode := range []string{"cancel", "natural-exit"} {
		t.Run(mode, func(t *testing.T) { checkWindowsGrandchildReap(t, mode) })
	}
}

func checkWindowsGrandchildReap(t *testing.T, mode string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsJobFixture$")
	cmd.Env = append(os.Environ(), "COMMANDEM_WINDOWS_JOB_FIXTURE="+mode)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	reapProcessGroup(cmd)
	if err := startReapedProcess(ctx, cmd); err != nil {
		t.Fatalf("start confined fixture: %v", err)
	}
	defer cmd.Wait()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("fixture never announced its grandchild: %v", err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
	if err != nil || pid == 0 {
		t.Fatalf("invalid grandchild identity: %v", err)
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatalf("open running fixture grandchild: %v", err)
	}
	defer windows.CloseHandle(handle)
	if status, err := windows.WaitForSingleObject(handle, 0); err != nil || status != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("grandchild was not running before cancel: status=%d err=%v", status, err)
	}

	if mode == "cancel" {
		cancel()
	} else if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	if status, err := windows.WaitForSingleObject(handle, 5000); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("grandchild survived %s: status=%d err=%v", mode, status, err)
	}
}

func TestWindowsJobFixture(t *testing.T) {
	switch os.Getenv("COMMANDEM_WINDOWS_JOB_FIXTURE") {
	case "cancel", "natural-exit":
		cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsJobFixture$")
		cmd.Env = append(os.Environ(), "COMMANDEM_WINDOWS_JOB_FIXTURE=child")
		cmd.Stdout = os.Stdout // Keep the parent's output pipe inherited.
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Println(cmd.Process.Pid)
		if os.Getenv("COMMANDEM_WINDOWS_JOB_FIXTURE") == "natural-exit" {
			_, _ = io.Copy(io.Discard, os.Stdin)
			return
		}
		_ = cmd.Wait()
	case "child":
		time.Sleep(30 * time.Second)
	}
}
