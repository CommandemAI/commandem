package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Only the direct-binary diagnostic caller promises inherited FD3. Ordinary
// go test does not forward arbitrary descriptors into its test process.
// Keep one borrowed wrapper reachable for the process lifetime: a temporary
// os.NewFile wrapper can be finalized and close the caller's lock descriptor.
var journalSlotOnce sync.Once
var journalSlotFile *os.File

func journalKeepSlot(cmd *exec.Cmd) {
	if os.Getenv("COMMANDEM_JOURNAL_E2E_REQUIRE_SLOT_FD") != "1" {
		return
	}
	if os.Getenv("COMMANDEM_SLOT_HELD") != "1" {
		panic("journal diagnostic has no inherited slot marker")
	}
	journalSlotOnce.Do(func() { journalSlotFile = os.NewFile(3, "inherited-slot") })
	if journalSlotFile == nil {
		panic("journal helper lost slot FD3")
	}
	if _, err := journalSlotFile.Stat(); err != nil {
		panic("journal helper lost slot FD3")
	}
	cmd.ExtraFiles = []*os.File{journalSlotFile}
	cmd.Env = append(cmd.Env, "COMMANDEM_SLOT_HELD=1", "COMMANDEM_JOURNAL_E2E_REQUIRE_SLOT_FD=1")
}

// This dispatcher lives only in the test binary, before TestMain's CLI build.
// The real CLI has no test watchdog flag or environment branch. Each owner is
// independent of the outer test's context, pipes and continued existence.
func init() {
	switch os.Getenv("COMMANDEM_JOURNAL_E2E_HELPER") {
	case "process-owner":
		os.Exit(journalProcessOwnerMain(os.Getenv("COMMANDEM_JOURNAL_E2E_OWNER_CONFIG")))
	case "outer-parent":
		os.Exit(journalOuterParentMain(os.Getenv("COMMANDEM_JOURNAL_E2E_OWNER_CONFIG")))
	case "fake-exit", "fake-block":
		os.Exit(journalOwnedFakeMain())
	}
}

type journalProcessConfig struct {
	Executable string        `json:"executable"`
	Args       []string      `json:"args"`
	Env        []string      `json:"env"`
	Dir        string        `json:"dir"`
	Budget     time.Duration `json:"budget"`
}

type journalProcessResult struct {
	OwnerPID   int    `json:"owner_pid"`
	ChildPID   int    `json:"child_pid"`
	ChildExit  int    `json:"child_exit"`
	TimedOut   bool   `json:"timed_out"`
	WaitReaped bool   `json:"wait_reaped"`
	Error      string `json:"error,omitempty"`
}

func journalProcessJSON(path string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(b, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(path+".tmp", path)
}

func journalLoadProcessConfig(path string) (journalProcessConfig, error) {
	var c journalProcessConfig
	if !filepath.IsAbs(path) {
		return c, fmt.Errorf("owner config must be an absolute owned path")
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return c, err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 || fi.Size() > 64<<10 {
		return c, fmt.Errorf("unsafe owner config")
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	b, readErr := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil || len(b) > 64<<10 {
		return c, fmt.Errorf("owner config read failed or exceeded bound")
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if !filepath.IsAbs(c.Executable) || !filepath.IsAbs(c.Dir) || c.Budget <= 0 || c.Budget > 25*time.Second {
		return c, fmt.Errorf("invalid owned process configuration")
	}
	return c, nil
}

func journalProcessOwnerMain(path string) int {
	// Bounds the owner too, including setup/result filesystem operations. A
	// kernel-stalled child cannot be promised reaped; a missing result fails closed.
	var child atomic.Pointer[os.Process]
	lastResort := time.AfterFunc(30*time.Second, func() {
		if p := child.Load(); p != nil {
			_ = p.Kill() // exact handle; never a census PID or process group
		}
		os.Exit(125)
	})
	defer lastResort.Stop()
	c, err := journalLoadProcessConfig(path)
	if err != nil {
		return 125
	}
	dir := filepath.Dir(path)
	out, err := os.OpenFile(filepath.Join(dir, "stdout"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 125
	}
	defer out.Close()
	diag, err := os.OpenFile(filepath.Join(dir, "stderr"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 125
	}
	defer diag.Close()
	ctx, cancel := context.WithTimeout(context.Background(), c.Budget)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Executable, c.Args...)
	cmd.Env, cmd.Dir = c.Env, c.Dir
	journalKeepSlot(cmd)
	cmd.Stdout, cmd.Stderr = out, diag // owned regular files, never parent pipes
	cmd.WaitDelay = 2 * time.Second
	r := journalProcessResult{OwnerPID: os.Getpid(), ChildExit: -1}
	if err = cmd.Start(); err != nil {
		r.Error = "owned child start: " + err.Error()
		_ = journalProcessJSON(filepath.Join(dir, "result.json"), r)
		return 125
	}
	child.Store(cmd.Process)
	r.ChildPID = cmd.Process.Pid
	if err = journalProcessJSON(filepath.Join(dir, "started.json"), r); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return 125
	}
	err = cmd.Wait() // the independent owner, not the outer test, reaps the CLI
	r.WaitReaped = cmd.ProcessState != nil
	r.TimedOut = ctx.Err() != nil
	if cmd.ProcessState != nil {
		r.ChildExit = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		if _, ordinaryExit := err.(*exec.ExitError); !ordinaryExit {
			r.Error = "owned child wait: " + err.Error()
		}
	}
	if err = journalProcessJSON(filepath.Join(dir, "result.json"), r); err != nil {
		return 125
	}
	if !r.WaitReaped || r.Error != "" {
		return 125
	}
	if r.TimedOut {
		return 124
	}
	if r.ChildExit < 0 || r.ChildExit > 255 {
		return 125
	}
	return r.ChildExit
}

func journalOwnerCommand(ctx context.Context, configPath, home string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = append(baseEnv(home), "COMMANDEM_JOURNAL_E2E_HELPER=process-owner", "COMMANDEM_JOURNAL_E2E_OWNER_CONFIG="+configPath)
	cmd.Dir = home
	journalKeepSlot(cmd)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func journalProcessFixture(t *testing.T, c journalProcessConfig) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := journalProcessJSON(path, c); err != nil {
		t.Fatal(err)
	}
	return path
}

func journalOwnedOutput(cmd *exec.Cmd) (string, string, journalProcessResult, error) {
	var r journalProcessResult
	path := ""
	for _, e := range cmd.Env {
		const prefix = "COMMANDEM_JOURNAL_E2E_OWNER_CONFIG="
		if len(e) >= len(prefix) && e[:len(prefix)] == prefix {
			path = e[len(prefix):]
		}
	}
	if path == "" {
		return "", "", r, fmt.Errorf("owned command config missing")
	}
	dir := filepath.Dir(path)
	raw, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		return "", "", r, fmt.Errorf("owned result missing: %w", err)
	}
	if err = json.Unmarshal(raw, &r); err != nil || !r.WaitReaped || r.Error != "" || r.TimedOut {
		return "", "", r, fmt.Errorf("owned result not a natural reaped child: %+v decode=%v", r, err)
	}
	read := func(name string) (string, error) {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, (16<<20)+1))
		if err != nil || len(b) > 16<<20 {
			return "", fmt.Errorf("owned output unreadable or over16MiB")
		}
		return string(b), nil
	}
	out, err := read("stdout")
	if err != nil {
		return "", "", r, err
	}
	diag, err := read("stderr")
	return out, diag, r, err
}

func journalOuterParentMain(path string) int {
	// This test-only parent is intentionally killed by the root control. If the
	// control disappears, it ends independently; the owner still has its own timer.
	timer := time.AfterFunc(10*time.Second, func() { os.Exit(28) })
	defer timer.Stop()
	c, err := journalLoadProcessConfig(path)
	if err != nil {
		return 125
	}
	cmd := journalOwnerCommand(context.Background(), path, c.Dir)
	if err = cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode()
		}
		return 125
	}
	return 0
}

func journalOwnedFakeMain() int {
	// Independent cleanup even if both the test and owner malfunction.
	timer := time.AfterFunc(4*time.Second, func() { os.Exit(29) })
	defer timer.Stop()
	if os.Getenv("COMMANDEM_JOURNAL_E2E_HELPER") == "fake-block" {
		ready := os.Getenv("COMMANDEM_JOURNAL_E2E_FAKE_READY")
		if !filepath.IsAbs(ready) {
			return 125
		}
		if err := os.WriteFile(ready, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			return 125
		}
		select {} // only the bounded owner or this helper's own timer can end it
	}
	code, err := strconv.Atoi(os.Getenv("COMMANDEM_JOURNAL_E2E_FAKE_EXIT"))
	if err != nil || code < 0 || code > 255 {
		return 125
	}
	fmt.Fprint(os.Stdout, "owned natural stdout")
	fmt.Fprint(os.Stderr, "owned natural stderr")
	return code
}

func TestJournalE2ESupervisorNaturalExitAndCode(t *testing.T) {
	for _, code := range []int{0, 7} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			home := t.TempDir()
			env := append(baseEnv(home), "COMMANDEM_JOURNAL_E2E_HELPER=fake-exit", "COMMANDEM_JOURNAL_E2E_FAKE_EXIT="+strconv.Itoa(code))
			path := journalProcessFixture(t, journalProcessConfig{Executable: os.Args[0], Env: env, Dir: home, Budget: 2 * time.Second})
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			cmd := journalOwnerCommand(ctx, path, home)
			err := cmd.Run()
			if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
				t.Fatalf("natural exit passthrough failed: err=%v state=%v ctx=%v", err, cmd.ProcessState, ctx.Err())
			}
			out, diag, result, readErr := journalOwnedOutput(cmd)
			if readErr != nil || result.ChildExit != code || out != "owned natural stdout" || diag != "owned natural stderr" {
				t.Fatalf("owned files/result mismatch: out=%q diag=%q result=%+v err=%v", out, diag, result, readErr)
			}
		})
	}
}

func TestJournalE2ESupervisorReapsBlockedChildAfterOuterParentDeath(t *testing.T) {
	home := t.TempDir()
	ready := filepath.Join(home, "fake-ready")
	env := append(baseEnv(home), "COMMANDEM_JOURNAL_E2E_HELPER=fake-block", "COMMANDEM_JOURNAL_E2E_FAKE_READY="+ready)
	path := journalProcessFixture(t, journalProcessConfig{Executable: os.Args[0], Env: env, Dir: home, Budget: 1500 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	outer := exec.CommandContext(ctx, os.Args[0])
	outer.Env = append(baseEnv(home), "COMMANDEM_JOURNAL_E2E_HELPER=outer-parent", "COMMANDEM_JOURNAL_E2E_OWNER_CONFIG="+path)
	outer.Dir, outer.WaitDelay = home, time.Second
	journalKeepSlot(outer)
	if err := outer.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if outer.ProcessState == nil {
			_ = outer.Process.Kill()
			_ = outer.Wait()
		}
	}()
	waitFile := func(name string) []byte {
		t.Helper()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			if b, err := os.ReadFile(name); err == nil {
				return b
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			select {
			case <-tick.C:
			case <-ctx.Done():
				t.Fatalf("bounded owner control did not reach %s", filepath.Base(name))
			}
		}
	}
	readyPID, readyErr := strconv.Atoi(string(waitFile(ready))) // proves actual blocked-child delivery
	if readyErr != nil || readyPID <= 0 {
		t.Fatalf("owned blocked child did not identify itself: pid=%d err=%v", readyPID, readyErr)
	}
	if err := outer.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := outer.Wait(); err == nil {
		t.Fatal("outer test parent was not killed")
	}
	var r journalProcessResult
	if err := json.Unmarshal(waitFile(filepath.Join(filepath.Dir(path), "result.json")), &r); err != nil {
		t.Fatal(err)
	}
	if !r.TimedOut || !r.WaitReaped || r.ChildPID != readyPID || r.ChildExit >= 0 || r.Error != "" {
		t.Fatalf("independent owner did not deadline-kill and reap blocked child: %+v", r)
	}
}
