package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// Model the documented Grok profile using the native Seatbelt kernel boundary.
// The fake Grok does not contact the provider.
func TestGrokSandboxProfileWritesLockFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	state := filepath.Join(root, "Commandem Support")
	mailbox := filepath.Join(state, "announce_named")
	coordination := []string{
		filepath.Join(state, "announce"),
		filepath.Join(state, "announce_acks"),
		mailbox,
		filepath.Join(state, "squadrons"),
		filepath.Join(state, "slots"),
		filepath.Join(state, "workbench-reservations"),
		filepath.Join(state, "workbenches"),
	}
	benches := filepath.Join(root, "Code", "worktrees")
	for _, dir := range append(coordination, benches) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	bin := filepath.Join(root, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", bin)
	home := filepath.Join(root, "provider")
	opts := ChatOpts{AgentHome: home, WorkingDir: root}
	unchanged, cleanupDefault, err := grokACPCommand(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupDefault()
	// Live lanes now select the coordination profile (the real-binary write
	// effect was proven offline on 2026-12-06), so the default spawn writes
	// the named profile instead of staying on "workspace".
	if got := unchanged.Args[2]; got != grokSandboxProfile {
		t.Fatalf("default profile = %q, want %s", got, grokSandboxProfile)
	}
	if _, err := os.Stat(filepath.Join(home, "sandbox.toml")); err != nil {
		t.Fatalf("default spawn did not write the named profile: %v", err)
	}
	// A separate provider home: one home keeps one profile definition.
	home = filepath.Join(root, "provider-explicit")
	opts.AgentHome = home
	cmd, cleanup, err := grokACPCommandWithProfile(context.Background(), opts, append(coordination, benches))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	var config struct {
		Profiles map[string]struct {
			ReadWrite []string `toml:"read_write"`
		}
	}
	profile := cmd.Args[2]
	if notice := grokWorkspaceNotice(cmd.Args); !strings.Contains(notice, "Additional writable roots") || !strings.Contains(notice, mailbox) {
		t.Errorf("named profile disclosure missing write scope: %s", notice)
	}
	if profile != "workspace" {
		if _, err := toml.DecodeFile(filepath.Join(home, "sandbox.toml"), &config); err != nil {
			t.Fatal(err)
		}
	}
	execute := func(roots []string, name string, args ...string) error {
		var rules strings.Builder
		rules.WriteString("(version 1)(allow default)(deny file-write*)")
		for _, dir := range roots {
			rules.WriteString("(allow file-write* (subpath " + strconv.Quote(dir) + "))")
		}
		output, err := exec.Command("/usr/bin/sandbox-exec", append([]string{"-p", rules.String(), name}, args...)...).CombinedOutput()
		if err != nil {
			t.Logf("%s: %s", filepath.Base(name), output)
		}
		return err
	}
	touch := func(roots []string, path string) error {
		return execute(roots, "/usr/bin/touch", path)
	}
	if err := touch(nil, filepath.Join(mailbox, ".without-profile.lck")); err == nil {
		t.Fatal("workspace alone allowed a support lock write")
	}
	roots := config.Profiles[profile].ReadWrite
	for _, dir := range append(coordination, benches) {
		if err := touch(roots, filepath.Join(dir, ".mailbox.lck")); err != nil {
			t.Errorf("profile %q denied a required lock write: %v", profile, err)
		}
	}
	policy := filepath.Join(state, "policy.toml")
	if err := os.WriteFile(policy, []byte("# owner policy"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{policy, filepath.Join(state, "settings.toml"), filepath.Join(state, ".unrelated")} {
		if err := touch(roots, file); err == nil {
			t.Fatalf("profile allowed writing protected path %s", filepath.Base(file))
		}
	}
	if err := execute(roots, "/bin/mv", state, state+".moved"); err == nil {
		t.Fatal("profile allowed moving the support directory")
	}
	if err := touch(roots, filepath.Join(root, ".outside.lck")); err == nil {
		t.Fatal("profile allowed an unrelated write")
	}
}
