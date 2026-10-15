package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
