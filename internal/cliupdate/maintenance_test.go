package cliupdate

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func maintenanceTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// testing.TempDir's child permissions follow the test process umask; the
	// injected maintenance root has an explicit stricter 0700 contract.
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func requireMaintenancePlatform(t *testing.T) {
	t.Helper()
	if !maintenancePlatformSupported() {
		t.Skip("maintenance flock unsupported on this platform")
	}
}

func closeMaintenance(t *testing.T, lease *MaintenanceLease) {
	t.Helper()
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMaintenanceSharedLaunchAndExclusiveUpdateOpposites(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	one, err := AcquireLaunch(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = one.Close() })
	two, err := AcquireLaunch(root, "grok")
	if err != nil {
		t.Fatal("cooperating shared launch refused")
	}
	t.Cleanup(func() { _ = two.Close() })
	if lease, err := AcquireUpdate(root, "grok"); !errors.Is(err, ErrMaintenanceBusy) || lease != nil {
		t.Fatal("active launch admitted updater")
	}
	closeMaintenance(t, one)
	if lease, err := AcquireUpdate(root, "grok"); !errors.Is(err, ErrMaintenanceBusy) || lease != nil {
		t.Fatal("remaining shared launch was not retained")
	}
	closeMaintenance(t, two)
	update, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = update.Close() })
	if lease, err := AcquireLaunch(root, "grok"); !errors.Is(err, ErrMaintenanceBusy) || lease != nil {
		t.Fatal("updater admitted matching launch")
	}
	other, err := AcquireLaunch(root, "codex")
	if err != nil {
		t.Fatal("updater unnecessarily blocked a different agent launch")
	}
	closeMaintenance(t, other)
	closeMaintenance(t, update)
}

func TestMaintenanceGlobalUpdaterSerialization(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	first, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	if lease, err := AcquireUpdate(root, "copilot"); !errors.Is(err, ErrMaintenanceBusy) || lease != nil {
		t.Fatal("two agents acquired global updater lock")
	}
	closeMaintenance(t, first)
	second, err := AcquireUpdate(root, "copilot")
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, second)
}

func TestMaintenanceFilesPersistAcrossCloseAndReacquire(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	lease, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(root, "updater.lock"), filepath.Join(root, "agent-grok.lock")}
	before := make([]os.FileInfo, len(paths))
	for i, path := range paths {
		before[i], err = os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	closeMaintenance(t, lease)
	closeMaintenance(t, lease)
	lease, err = AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, lease)
	for i, path := range paths {
		after, err := os.Lstat(path)
		if err != nil || !os.SameFile(before[i], after) || after.Size() != 0 || after.Mode().Perm() != 0600 {
			t.Fatal("permanent lock inode removed, replaced or written")
		}
	}
}

func maintenanceHelperCommand(t *testing.T, mode, marker string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestMaintenanceOwnedHelperProcess$")
	cmd.Env = append(os.Environ(), "COMMANDEM_MAINTENANCE_HELPER="+mode, "COMMANDEM_MAINTENANCE_MARKER="+marker)
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd
}

func TestMaintenanceOwnedHelperProcess(t *testing.T) {
	mode := os.Getenv("COMMANDEM_MAINTENANCE_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "marker":
		if os.WriteFile(os.Getenv("COMMANDEM_MAINTENANCE_MARKER"), []byte("started"), 0600) != nil {
			os.Exit(8)
		}
	case "barrier":
		fmt.Fprintln(os.Stdout, "READY")
		if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
			os.Exit(9)
		}
	case "output":
		fmt.Fprint(os.Stdout, "fixture-out")
		fmt.Fprint(os.Stderr, "fixture-err")
	case "nonzero":
		fmt.Fprint(os.Stderr, "fixture-err")
		os.Exit(7)
	default:
		os.Exit(7)
	}
	os.Exit(0)
}

func TestMaintenanceUpdaterBlocksActualStartWithZeroSideEffects(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	update, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = update.Close() })
	marker := filepath.Join(root, "started")
	cmd := maintenanceHelperCommand(t, "marker", marker)
	lease, err := Start(root, "grok", cmd)
	if !errors.Is(err, ErrMaintenanceBusy) || lease != nil || cmd.Process != nil {
		t.Fatal("updater-held command was started")
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("blocked helper left a side effect")
	}
	closeMaintenance(t, update)
	cmd = maintenanceHelperCommand(t, "marker", marker)
	if err := Run(root, "grok", cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("healthy opposite did not actually execute")
	}
}

func TestMaintenanceStartRetainsLeaseThroughActualChildWait(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	cmd := maintenanceHelperCommand(t, "barrier", "")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	lease, err := Start(root, "grok", cmd)
	if err != nil {
		t.Fatal(err)
	}
	waited := false
	t.Cleanup(func() {
		_ = input.Close()
		if !waited {
			_ = cmd.Wait()
		}
		_ = lease.Close()
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || line != "READY\n" {
		t.Fatal("owned child never delivered readiness barrier")
	}
	if update, err := AcquireUpdate(root, "grok"); !errors.Is(err, ErrMaintenanceBusy) || update != nil {
		t.Fatal("running owned child lost its maintenance fence")
	}
	if _, err := input.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	_ = input.Close()
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, lease)
	update, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, update)
}

func TestMaintenanceRunRetainsLeaseThroughActualChildWait(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	cmd := maintenanceHelperCommand(t, "barrier", "")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Run(root, "grok", cmd) }()
	type readyResult struct {
		line string
		err  error
	}
	ready := make(chan readyResult, 1)
	go func() { line, err := bufio.NewReader(output).ReadString('\n'); ready <- readyResult{line, err} }()
	joined := false
	readyJoined := false
	t.Cleanup(func() {
		_ = input.Close()
		_ = output.Close()
		if !readyJoined {
			<-ready
		}
		if !joined {
			<-done
		}
	})
	select {
	case result := <-ready:
		readyJoined = true
		if result.err != nil || result.line != "READY\n" {
			t.Fatal("owned Run child did not deliver barrier")
		}
	case <-done:
		joined = true
		t.Fatal("Run returned before child readiness")
	}
	if update, err := AcquireUpdate(root, "grok"); !errors.Is(err, ErrMaintenanceBusy) || update != nil {
		t.Fatal("Run released shared fence before child completion")
	}
	if _, err := input.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	_ = input.Close()
	err = <-done
	joined = true
	if err != nil {
		t.Fatal(err)
	}
	update, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, update)
}

func TestMaintenanceOutputWrappersAndStartFailureRelease(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	out, err := Output(root, "grok", maintenanceHelperCommand(t, "output", ""))
	if err != nil || string(out) != "fixture-out" {
		t.Fatal("Output contract changed")
	}
	out, err = CombinedOutput(root, "grok", maintenanceHelperCommand(t, "output", ""))
	if err != nil || string(out) != "fixture-outfixture-err" {
		t.Fatal("CombinedOutput contract changed")
	}
	_, err = Output(root, "grok", maintenanceHelperCommand(t, "nonzero", ""))
	nativeError, ok := err.(*exec.ExitError)
	if !ok || nativeError.ExitCode() != 7 || string(nativeError.Stderr) != "fixture-err" {
		t.Fatal("Output lost native ExitError identity, exit code or stderr")
	}
	cmd := exec.Command(filepath.Join(root, "nonexistent"))
	if lease, err := Start(root, "grok", cmd); err == nil || lease != nil {
		t.Fatal("missing executable reported started")
	}
	update, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal("failed Start leaked shared fence")
	}
	closeMaintenance(t, update)
}

func TestMaintenanceInvalidIDsAndNilCommandRefuse(t *testing.T) {
	root := maintenanceTestRoot(t)
	for _, agent := range []string{"", "local", "acp:fixture", "Grok", "grok/other", "grok\x00"} {
		if lease, err := AcquireLaunch(root, agent); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
			t.Fatal("invalid ID admitted")
		}
		if lease, err := AcquireUpdate(root, agent); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
			t.Fatal("invalid updater ID admitted")
		}
	}
	if lease, err := Start(root, "grok", nil); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
		t.Fatal("nil command admitted")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("invalid request changed lock root")
	}
}
