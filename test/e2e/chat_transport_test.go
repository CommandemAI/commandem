package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
	"github.com/fsnotify/fsnotify"
)

// TestMain builds binPath from the real production main/Cobra/command package.
// These controls reject before any provider execution. The executable trap
// turns an accidental SDK call into an independently witnessed test failure.
type chatTransportCLI struct {
	*cli
	project     string
	directory   string
	marker      string
	environment []string
}

func newChatTransportCLI(t *testing.T) *chatTransportCLI {
	t.Helper()
	c := newCLI(t)
	if err := os.Chmod(c.home, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(c.home, "transport-fixture")
	project := filepath.Join(root, "project")
	directory := filepath.Join(root, "session")
	support := filepath.Join(root, "support", "commandem")
	temporary := filepath.Join(root, "tmp")
	for _, path := range []string{project, directory, support, temporary} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Registry setup uses the built CLI add path; a Git repository/provider
	// invocation is unnecessary for these chat argument-validation branches.
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte("name = \"transport-smoke\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "unexpected-sdk-call")
	trap := filepath.Join(root, "claude-trap")
	script := "#!/bin/sh\nprintf 'unexpected sdk call\\n' >> \"$CHAT_TRANSPORT_LAUNCH_MARK\"\nexit 97\n"
	if err := os.WriteFile(trap, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	f := &chatTransportCLI{cli: c, project: project, directory: directory, marker: marker,
		environment: []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"),
			"COMMANDEM_HOME=" + support, "COMMANDEM_SUPPORT_DIR=" + support, "TMPDIR=" + temporary,
			"COMMANDEM_NO_DOTENV=1", "COMMANDEM_CLAUDE_BIN=" + trap, "CHAT_TRANSPORT_LAUNCH_MARK=" + marker,
			"CLAUDE_CONFIG_DIR=" + filepath.Join(root, "claude-home"), "COMMANDEM_CHAT_RECONNECT_PROBE=0",
			"COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS=1"}}
	_, stderr, code := f.run(nil, "add", project)
	if code != 0 {
		t.Fatalf("actual isolated project registration failed: exit=%d stderr=%s", code, stderr)
	}
	f.assertNoProviderOrPublication()
	return f
}

func (f *chatTransportCLI) run(extra []string, args ...string) (string, string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binPath, args...)
	command.Dir = f.project
	// Replace only selected fixture variables. A duplicate HOME/support value
	// cannot quietly select a different account namespace.
	environment := append([]string(nil), f.environment...)
	for _, value := range extra {
		name, _, found := strings.Cut(value, "=")
		if !found {
			f.t.Fatal("invalid private test environment")
		}
		for i := len(environment) - 1; i >= 0; i-- {
			if strings.HasPrefix(environment[i], name+"=") {
				environment = append(environment[:i], environment[i+1:]...)
			}
		}
		environment = append(environment, value)
	}
	command.Env = environment
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run() // owned direct child is always waited; no provider quota
	if ctx.Err() != nil {
		f.t.Fatalf("bounded real-CLI transport smoke expired: %v", ctx.Err())
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			f.t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

func (f *chatTransportCLI) assertNoProviderOrPublication() {
	f.t.Helper()
	if _, err := os.Lstat(f.marker); !errors.Is(err, os.ErrNotExist) {
		f.t.Fatalf("unexpected SDK invocation or unresolved marker lookup: %v", err)
	}
	files, err := os.ReadDir(f.directory)
	if err != nil || len(files) != 0 {
		f.t.Fatalf("validation published session endpoint/metadata: files=%d err=%v", len(files), err)
	}
}

func TestChatTransportBuiltCLIHelpDeclaresOptInAndNoDesktopAdoption(t *testing.T) {
	t.Parallel()
	f := newChatTransportCLI(t)
	stdout, stderr, code := f.run(nil, "chat", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("actual chat help failed: exit=%d stderr=%s", code, stderr)
	}
	for _, text := range []string{"--transport ", "--transport-dir ", "--transport-tab ", "stdio or unix-v1", "desktop adoption is not enabled", "default \"stdio\""} {
		if !strings.Contains(stdout, text) {
			t.Fatalf("built chat leaf omits transport contract %q: %s", text, stdout)
		}
	}
	f.assertNoProviderOrPublication()
}

func TestChatTransportBuiltCLIRejectsBeforeSDKAndPublication(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		flags       func(string) []string
		environment []string
		message     string
	}{
		{name: "invalid-mode", flags: func(string) []string { return []string{"--transport=invalid"} }, message: "--transport must be stdio or unix-v1"},
		{name: "stdio-directory", flags: func(dir string) []string { return []string{"--transport=stdio", "--transport-dir=" + dir} }, message: "require --transport unix-v1"},
		{name: "stdio-tab", flags: func(string) []string { return []string{"--transport=stdio", "--transport-tab=fixture-tab"} }, message: "require --transport unix-v1"},
		{name: "relative-directory", flags: func(string) []string {
			return []string{"--transport=unix-v1", "--transport-dir=relative", "--transport-tab=fixture-tab"}
		}, message: "unix-v1 requires an absolute --transport-dir"},
		{name: "missing-tab", flags: func(dir string) []string { return []string{"--transport=unix-v1", "--transport-dir=" + dir} }, message: "unix-v1 requires an absolute --transport-dir"},
		{name: "incognito", flags: func(dir string) []string {
			return []string{"--transport=unix-v1", "--transport-dir=" + dir, "--transport-tab=fixture-tab"}
		}, environment: []string{"COMMANDEM_PRIVACY_MODE=incognito"}, message: "unix-v1 currently requires standard Privacy"},
		{name: "strict", flags: func(dir string) []string {
			return []string{"--transport=unix-v1", "--transport-dir=" + dir, "--transport-tab=fixture-tab"}
		}, environment: []string{"COMMANDEM_PRIVACY_MODE=strict"}, message: "unix-v1 currently requires standard Privacy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newChatTransportCLI(t) // each helper owns the current subtest's T/state
			args := append([]string{"chat", "--agent=claude", "--mode=plan", "--no-seed", "--account=default"}, test.flags(f.directory)...)
			args = append(args, "transport-smoke")
			stdout, stderr, code := f.run(test.environment, args...)
			if code == 0 || !strings.Contains(stderr, test.message) {
				t.Fatalf("intended real transport validation branch not delivered: exit=%d stderr=%s stdout=%s", code, stderr, stdout)
			}
			f.assertNoProviderOrPublication()
		})
	}
}

// An erroneously admitted private session waits up to two minutes for Attach.
// Observe its actual publication instead of treating a short test timeout as
// proof of a privacy bug. The standard control must publish through the same
// instrument. No peer attaches, so none of these children may invoke the SDK.
func TestChatTransportBuiltCLIPrivateFlagsRefuseBeforePublication(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("positive endpoint control requires the kernel's Darwin identity implementation")
	}
	for _, test := range []struct {
		name        string
		flags       []string
		environment []string
		private     bool
	}{
		{name: "standard-control", environment: []string{"COMMANDEM_PRIVACY_MODE=standard"}},
		{name: "standard-with-incognito-flag", flags: []string{"--incognito"}, environment: []string{"COMMANDEM_PRIVACY_MODE=standard"}, private: true},
		{name: "standard-with-incognito-environment", environment: []string{"COMMANDEM_PRIVACY_MODE=standard", "COMMANDEM_CHAT_INCOGNITO=1"}, private: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newChatTransportCLI(t)
			// A short real path avoids Darwin's sockaddr_un path ceiling. It is
			// still an empty private directory owned by this one subtest.
			directory, err := os.MkdirTemp("/tmp", "ct-privacy-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.RemoveAll(directory); err != nil {
					t.Error(err)
				}
			})
			f.directory, err = filepath.EvalSymlinks(directory)
			if err != nil {
				t.Fatal(err)
			}
			watcher, err := fsnotify.NewWatcher()
			if err != nil {
				t.Fatal("publication instrument unavailable: ", err)
			}
			defer watcher.Close()
			if err := watcher.Add(f.directory); err != nil {
				t.Fatal("publication instrument unavailable: ", err)
			}
			// Remove while the watcher is live: the pinned Darwin backend can
			// retain child descriptors if Close marks it closed before Remove.
			defer func() {
				if err := watcher.Remove(f.directory); err != nil {
					t.Error("owned publication watch removal failed: ", err)
				}
			}()
			args := append([]string{"chat", "--agent=claude", "--mode=plan", "--no-seed", "--account=default",
				"--transport=unix-v1", "--transport-dir=" + f.directory, "--transport-tab=fixture-tab"}, test.flags...)
			args = append(args, "transport-smoke")
			command := exec.Command(binPath, args...)
			command.Dir = f.project
			command.Env = append(append([]string(nil), f.environment...), test.environment...)
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			if err := command.Start(); err != nil {
				t.Fatal("actual CLI launch unavailable: ", err)
			}
			done := make(chan error, 1)
			go func() { done <- command.Wait() }()
			reaped := false
			// All outcomes, including watcher failure and the observation limit,
			// explicitly kill and wait for the direct child before fixture cleanup.
			defer func() {
				if !reaped {
					if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
						t.Error("owned CLI kill failed: ", err)
					}
					<-done
				}
			}()
			published := func() bool {
				data, err := os.ReadFile(filepath.Join(f.directory, "descriptor.json"))
				if errors.Is(err, os.ErrNotExist) {
					return false
				}
				if err != nil {
					t.Fatal("publication observation unresolved: ", err)
				}
				var envelope struct {
					ProtocolVersion int                      `json:"protocol_version"`
					Transport       string                   `json:"transport"`
					Descriptor      chattransport.Descriptor `json:"descriptor"`
				}
				if err := json.Unmarshal(data, &envelope); err != nil || envelope.ProtocolVersion != chattransport.Version || envelope.Transport != "unix-v1" ||
					envelope.Descriptor.Proxy.PID != command.Process.Pid || envelope.Descriptor.Scope.Privacy != "standard" {
					t.Fatal("publication observation does not identify this child's complete standard transport descriptor")
				}
				socket, socketErr := os.Lstat(envelope.Descriptor.SocketPath)
				credential, credentialErr := os.Lstat(envelope.Descriptor.CredentialPath)
				if socketErr != nil || credentialErr != nil || socket.Mode()&os.ModeSocket == 0 || !credential.Mode().IsRegular() || credential.Mode().Perm() != 0600 {
					t.Fatal("descriptor observed without its live socket and private credential artifacts")
				}
				return true
			}
			deadline := time.NewTimer(10 * time.Second)
			defer deadline.Stop()
			for {
				select {
				case _, ok := <-watcher.Events:
					if !ok {
						t.Fatal("publication instrument closed; privacy result is inconclusive")
					}
					if !published() {
						continue
					}
					if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
						t.Fatal("owned published CLI kill failed: ", err)
					}
					<-done
					reaped = true
					if _, err := os.Lstat(f.marker); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("unexpected SDK invocation or unresolved marker lookup: %v", err)
					}
					if test.private {
						t.Fatal("private invocation published a standard transport endpoint before any SDK invocation (owned child killed and waited)")
					}
					t.Log("standard control published its own complete endpoint; owned child killed and waited without SDK invocation")
					return
				case err := <-done:
					reaped = true
					if !test.private {
						t.Fatalf("standard control exited without the required live endpoint witness: err=%v stderr=%s", err, stderr.String())
					}
					var exit *exec.ExitError
					if !errors.As(err, &exit) || !strings.Contains(stderr.String(), "unix-v1 currently requires standard Privacy") {
						t.Fatalf("private refusal not witnessed: err=%v stderr=%s stdout=%s", err, stderr.String(), stdout.String())
					}
					f.assertNoProviderOrPublication()
					return
				case err, ok := <-watcher.Errors:
					if !ok {
						t.Fatal("publication instrument error channel closed; privacy result is inconclusive")
					}
					t.Fatal("publication instrument failed; privacy result is inconclusive: ", err)
				case <-deadline.C:
					t.Fatal("neither refusal nor endpoint publication observed within the instrument bound; privacy result is inconclusive")
				}
			}
		})
	}
}
