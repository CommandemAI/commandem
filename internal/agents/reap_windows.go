//go:build windows

package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errWindowsJobStarterRequired = errors.New("agent process session and process-group cancellation: direct Start is not supported on Windows yet; use the Job Object launcher")

var getProcessIDOfThread = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIdOfThread")

func reapProcessGroup(cmd *exec.Cmd) {
	// Preserve any earlier command construction failure. The sentinel also
	// makes an unconverted call site fail closed instead of running unowned.
	if cmd.Err == nil {
		cmd.Err = errWindowsJobStarterRequired
	}
	cmd.Cancel = func() error { return errWindowsJobStarterRequired }
}

// startReapedProcess starts the agent suspended, puts it in a private job,
// then resumes its primary thread. The job controls process lifetime only.
func startReapedProcess(ctx context.Context, cmd *exec.Cmd) error {
	if cmd.Err != errWindowsJobStarterRequired {
		if cmd.Err != nil {
			return cmd.Err
		}
		return errWindowsJobStarterRequired
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create agent job: %w", err)
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("set agent job limits: %w", err)
	}

	var mu sync.Mutex
	closeJob := func() error {
		mu.Lock()
		defer mu.Unlock()
		if job == 0 {
			return os.ErrProcessDone
		}
		err := windows.CloseHandle(job)
		if err == nil {
			job = 0
		}
		return err
	}

	var attrs syscall.SysProcAttr
	if cmd.SysProcAttr != nil {
		attrs = *cmd.SysProcAttr
	}
	attrs.CreationFlags |= windows.CREATE_SUSPENDED
	cmd.SysProcAttr = &attrs
	cmd.Err = nil
	cmd.Cancel = closeJob
	cmd.WaitDelay = 5 * time.Second

	// CommandContext may call Cancel immediately after Start. Serialize
	// cancellation with the attach/resume sequence, including its cleanup.
	mu.Lock()
	if err := cmd.Start(); err != nil {
		mu.Unlock()
		_ = closeJob()
		return err
	}
	var handle windows.Handle
	self := windows.CurrentProcess()
	var attachErr error
	handleErr := cmd.Process.WithHandle(func(process uintptr) {
		attachErr = windows.AssignProcessToJobObject(job, windows.Handle(process))
		if attachErr == nil {
			attachErr = windows.DuplicateHandle(self, windows.Handle(process), self, &handle,
				windows.SYNCHRONIZE, false, 0)
		}
	})
	if handleErr == nil && attachErr == nil {
		attachErr = resumeAgentThread(ctx, uint32(cmd.Process.Pid))
	}
	mu.Unlock()
	if err := errors.Join(handleErr, attachErr); err != nil {
		_ = cmd.Process.Kill()
		_ = closeJob()
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		_ = cmd.Wait()
		return fmt.Errorf("attach and resume agent job: %w", err)
	}
	go func() {
		// Close the job on natural exit as well, including when a
		// grandchild still holds one of the agent's output pipes.
		_, _ = windows.WaitForSingleObject(handle, windows.INFINITE)
		_ = windows.CloseHandle(handle)
		_ = closeJob()
	}()
	return nil
}

func resumeAgentThread(ctx context.Context, pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	var threadID uint32
	for err := windows.Thread32First(snapshot, &entry); ; err = windows.Thread32Next(snapshot, &entry) {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			break
		}
		if err != nil {
			return err
		}
		if entry.OwnerProcessID == pid {
			if threadID != 0 {
				return errors.New("suspended agent has more than one thread")
			}
			threadID = entry.ThreadID
		}
	}
	if threadID == 0 {
		return errors.New("suspended agent primary thread not found")
	}
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME|windows.THREAD_QUERY_LIMITED_INFORMATION, false, threadID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(thread)
	owner, _, err := getProcessIDOfThread.Call(uintptr(thread))
	if owner == 0 {
		return fmt.Errorf("read suspended agent thread owner: %w", err)
	}
	if uint32(owner) != pid {
		return errors.New("suspended agent thread no longer belongs to the agent")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	count, err := windows.ResumeThread(thread)
	if count == ^uint32(0) {
		return err
	}
	if count != 1 {
		return fmt.Errorf("unexpected agent primary-thread suspend count %d", count)
	}
	return nil
}
