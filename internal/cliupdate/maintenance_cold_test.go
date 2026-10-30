package cliupdate

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Concurrent first use must share one permanent lock inode rather than refuse
// one launcher while another creates the same file.
func TestMaintenanceColdSharedLaunchAcrossProcesses(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	type child struct {
		cmd    *exec.Cmd
		input  io.WriteCloser
		output *bufio.Reader
		waited bool
	}
	var children []*child
	t.Cleanup(func() {
		for _, c := range children {
			_ = c.input.Close()
		}
		for _, c := range children {
			if !c.waited {
				_ = c.cmd.Process.Kill()
				_ = c.cmd.Wait()
				c.waited = true
			}
		}
	})
	for i := 0; i < 4; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, executable, "-test.run=^TestMaintenanceColdSharedLaunchHelper$")
		cmd.Env = append(os.Environ(), "COMMANDEM_MAINTENANCE_COLD_ROOT="+root)
		cmd.WaitDelay = 100 * time.Millisecond
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			_ = input.Close()
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			_ = input.Close()
			t.Fatal(err)
		}
		c := &child{cmd: cmd, input: input, output: bufio.NewReader(output)}
		children = append(children, c)
		line, err := c.output.ReadString('\n')
		if err != nil || line != "READY\n" {
			t.Fatal("private helper did not reach barrier")
		}
	}
	for _, c := range children {
		if _, err := c.input.Write([]byte{1}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range children {
		line, err := c.output.ReadString('\n')
		if err != nil || line != "ACQUIRED\n" {
			t.Errorf("cold shared launch refused: %s", strings.TrimSpace(line))
		}
	}
	for _, c := range children {
		_ = c.input.Close()
	}
	for _, c := range children {
		err := c.cmd.Wait()
		c.waited = true
		if err != nil {
			t.Error("private shared-launch helper failed")
		}
	}
	lease, err := AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatal("all private child leases were not released")
	}
	closeMaintenance(t, lease)
}

func TestMaintenanceColdSharedLaunchHelper(t *testing.T) {
	root := os.Getenv("COMMANDEM_MAINTENANCE_COLD_ROOT")
	if root == "" {
		return
	}
	fmt.Fprintln(os.Stdout, "READY")
	if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
		os.Exit(8)
	}
	lease, err := AcquireLaunch(root, "codex")
	if err != nil {
		fmt.Fprintln(os.Stdout, "REFUSED")
		os.Exit(9)
	}
	fmt.Fprintln(os.Stdout, "ACQUIRED")
	_, _ = io.Copy(io.Discard, os.Stdin)
	if lease.Close() != nil {
		os.Exit(10)
	}
	os.Exit(0)
}
