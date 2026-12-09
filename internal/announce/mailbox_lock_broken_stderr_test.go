//go:build darwin || linux

package announce

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const brokenStderrAdmitted = "BROKEN_STDERR_PRIVATE_ADMITTED"
const brokenStderrReturned = "BROKEN_STDERR_SET_NAME_RETURNED"

func TestMailboxLockBrokenStderrChild(t *testing.T) {
	if os.Getenv("COMMANDEM_MAILBOX_BROKEN_STDERR_CHILD") != "1" {
		t.Skip("subprocess helper")
	}
	root := os.Getenv("COMMANDEM_HOME")
	stamp, err := time.Parse(time.RFC3339Nano, os.Getenv("COMMANDEM_MAILBOX_BROKEN_STDERR_CREATED_AT"))
	if err != nil || root == "" || NamedDir() != filepath.Join(root, "announce_named") {
		t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_PRIVATE_ROOT_OR_CLOCK")
	}
	info, err := os.Stderr.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_STDERR_NOT_PIPE")
	}
	if _, err := fmt.Fprintln(os.Stdout, brokenStderrAdmitted); err != nil {
		t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_ADMISSION_OUTPUT")
	}
	expected := NameBinding{Name: "sinkprobe", Project: "Fixture", PreferenceKey: "Fixture\x01tab:0", CreatedAt: stamp}
	actual, err := SetName(expected)
	if err != nil || actual.Name != expected.Name || actual.Project != expected.Project || actual.PreferenceKey != expected.PreferenceKey || !actual.CreatedAt.Equal(stamp) {
		t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_SET_NAME")
	}
	if _, err := fmt.Fprintln(os.Stdout, brokenStderrReturned); err != nil {
		t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_SUCCESS_OUTPUT")
	}
}

func TestMailboxLockBrokenStderrPreservesStoredBindingAndReturn(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_EXECUTABLE")
	}
	for _, enabled := range []string{"0", "1"} {
		t.Run("trace_"+enabled, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Chmod(root, 0o700); err != nil {
				t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_PRIVATE_MODE")
			}
			stamp := time.Now().UTC()
			readEnd, writeEnd, err := os.Pipe()
			if err != nil {
				t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_PIPE")
			}
			if err := readEnd.Close(); err != nil {
				writeEnd.Close()
				t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_PIPE_CLOSE")
			}
			// No descriptor for the read end exists when the child starts.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable, "-test.run=^TestMailboxLockBrokenStderrChild$", "-test.count=1")
			overrides := map[string]string{
				"COMMANDEM_MAILBOX_BROKEN_STDERR_CHILD":      "1",
				"COMMANDEM_MAILBOX_BROKEN_STDERR_CREATED_AT": stamp.Format(time.RFC3339Nano),
				"COMMANDEM_TRACE_MAILBOX_LOCKS":              enabled,
				"COMMANDEM_HOME":                             root,
				"COMMANDEM_SUPPORT_DIR":                      root,
				"POLARIS_HOME":                               "",
				"POLARIS_SUPPORT_DIR":                        "",
			}
			for _, item := range os.Environ() {
				key, _, _ := strings.Cut(item, "=")
				if _, replaced := overrides[key]; !replaced {
					command.Env = append(command.Env, item)
				}
			}
			for key, value := range overrides {
				command.Env = append(command.Env, key+"="+value)
			}
			var stdout bytes.Buffer
			command.Stdout, command.Stderr = &stdout, writeEnd
			if err := command.Start(); err != nil {
				writeEnd.Close()
				t.Fatal("BROKEN_STDERR_FIXTURE_INVALID_START")
			}
			closeErr := writeEnd.Close() // child retains fd2; parent owns no writer afterwards
			runErr := command.Wait()
			exitCode, signalNumber := command.ProcessState.ExitCode(), 0
			if status, ok := command.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				signalNumber = int(status.Signal())
			}
			admitted := strings.Count(stdout.String(), brokenStderrAdmitted) == 1
			returned := strings.Count(stdout.String(), brokenStderrReturned) == 1
			bindings, readErr := readNames(filepath.Join(root, "announce_names.json"))
			persisted := readErr == nil && len(bindings) == 1 && bindings[0].Name == "sinkprobe" && bindings[0].Project == "Fixture" && bindings[0].PreferenceKey == "Fixture\x01tab:0" && bindings[0].CreatedAt.Equal(stamp)
			t.Logf("BROKEN_STDERR_FACTS trace=%s exit=%d signal=%d admitted=%t returned=%t persisted_exact=%t deadline=%t", enabled, exitCode, signalNumber, admitted, returned, persisted, errors.Is(ctx.Err(), context.DeadlineExceeded))
			if closeErr != nil || ctx.Err() != nil || !admitted || !persisted {
				t.Fatal("BROKEN_STDERR_FIXTURE_INVALID: child admission, private durable write or process bound failed")
			}
			if enabled == "1" && signalNumber == int(syscall.SIGPIPE) && !returned {
				t.Fatal("MAILBOX_TRACE_BROKEN_STDERR_SIGPIPE: optional trace killed actual SetName after its exact private binding was durable")
			}
			if runErr != nil || exitCode != 0 || signalNumber != 0 || !returned {
				t.Fatal("BROKEN_STDERR_FIXTURE_INVALID: child did not return normally, without the preregistered enabled-only SIGPIPE mechanism")
			}
		})
	}
}
