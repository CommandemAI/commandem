//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

func TestSlotLaunchdReplayDoesNotRunCommand(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	t.Setenv(buildslot.EnvSlotSupportDir, root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("HOME", root)
	t.Setenv("PATH", root) // The test cannot reach the host's launchctl.
	t.Setenv(slotHeldEnv, "1")
	t.Setenv(slotEnvFileEnv, filepath.Join(root, id+".env"))
	t.Setenv(slotLaunchdEnv, "com.commandem.slotjob."+id)

	marker := filepath.Join(root, "unexpected-child")
	if code := slotRun("fixture", "", []string{"/usr/bin/touch", marker}); code == 0 {
		t.Error("a launchd replay with a consumed handoff returned success")
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a launchd replay reached the build command: stat error %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "slots")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a launchd replay reached slot state: stat error %v", err)
	}
}

// A finished job that launchd respawns lands in the refusal path. It must name
// the file and the cause, and unload its own entry so it never runs again
// (evidence: 243 entries, 241 respawns each, 2026-12-06).
func TestSlotLaunchdRespawnRemovesItsOwnEntryAndNamesTheCause(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "launchctl-calls")
	fake := "#!/bin/sh\necho \"$@\" >> '" + marker + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "launchctl"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(buildslot.EnvSlotSupportDir, root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("HOME", root)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv(slotHeldEnv, "1")
	envFile := filepath.Join(root, id+".env") // consumed by the first launch
	t.Setenv(slotEnvFileEnv, envFile)
	t.Setenv(slotLaunchdEnv, "com.commandem.slotjob."+id)

	// Without the job's own record the label is unproven: no cleanup label.
	if label, err := slotAdoptLaunchdEnv(); err == nil || label != "" {
		t.Fatalf("unproven job returned label %q err %v", label, err)
	}
	if err := os.WriteFile(filepath.Join(root, id+".json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(root, id+".plist")
	if err := os.WriteFile(plist, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	label, err := slotAdoptLaunchdEnv()
	if err == nil || !strings.Contains(err.Error(), envFile) || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("refusal must name the file and cause, got %v", err)
	}
	if label != "com.commandem.slotjob."+id {
		t.Fatalf("refusal must return its own label to unload, got %q", label)
	}
	cmd := slotLaunchdForgetCommand(label)
	if cmd == nil || cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Fatalf("unload must run in its own session, got %+v", cmd)
	}
	if got := strings.Join(cmd.Args[1:], " "); got != "bootout "+slotLaunchdDomain()+"/"+label {
		t.Fatalf("unload args = %q", got)
	}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	slotRemoveAdoptedPlist(label)
	if _, err := os.Stat(plist); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the finished job's one-shot plist must be deleted: %v", err)
	}
	calls, _ := os.ReadFile(marker)
	if strings.TrimSpace(string(calls)) != "bootout "+slotLaunchdDomain()+"/"+label {
		t.Fatalf("launchctl calls = %q", calls)
	}
	// Controls: a foreign label, or a slot label without a valid job id, is never unloaded.
	for _, bad := range []string{"com.apple.something", "com.commandem.slotjob.", "com.commandem.slotjob.../x"} {
		if c := slotLaunchdForgetCommand(bad); c != nil {
			t.Fatalf("%q must not be unloaded", bad)
		}
	}
}

func TestSlotLaunchdPlistIsOneShot(t *testing.T) {
	plist := string(slotLaunchdPlist("com.commandem.slotjob.0123456789abcdef", []string{"/usr/bin/env", "A=<&>", "/x/commandem"}, "/tmp/l.log"))
	for _, want := range []string{"<key>KeepAlive</key><false/>", "<key>LaunchOnlyOnce</key><true/>", "<key>RunAtLoad</key><true/>", "A=&lt;&amp;&gt;"} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist lacks %q:\n%s", want, plist)
		}
	}
	for _, bad := range []string{"<key>KeepAlive</key><true/>", "<key>SuccessfulExit", "<key>StartInterval", "<key>WatchPaths", "<key>ThrottleInterval"} {
		if strings.Contains(plist, bad) {
			t.Fatalf("plist must not relaunch: has %q", bad)
		}
	}
}

// A refused bootstrap neither falls back to launchctl submit nor leaves an
// entry, a plist or an environment file behind.
func TestSlotLaunchdBootstrapFailureRefusesWithoutSubmit(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	var calls []string
	saved := slotLaunchctl
	slotLaunchctl = func(args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
	}
	defer func() { slotLaunchctl = saved }()
	envFile := filepath.Join(root, id+".env")
	label, err := slotLaunchdSubmit(id, "/x/commandem", []string{"slot", "run"}, []string{"A=b"}, root, filepath.Join(root, "l.log"), envFile)
	if err == nil || label != "" {
		t.Fatalf("label %q err %v: want a refusal", label, err)
	}
	for _, want := range []string{"launchctl bootstrap", "Input/output error", "without detaching"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "bootstrap ") {
		t.Fatalf("launchctl calls = %v; want exactly one bootstrap and no submit", calls)
	}
	for _, f := range []string{envFile, filepath.Join(root, id+".plist")} {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s left behind: %v", f, err)
		}
	}
}
