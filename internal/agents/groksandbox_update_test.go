package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Grok tab failed on start (owner screenshot 2026-12-08 ~20:41Z, "Grok Build
// ACP transport or lifecycle failed ... (cause: unclassified)"). The account's
// sandbox.toml still held the commandem-workspace profile written on Dec 6
// with five coordination roots; 75b37e2bc grew the list to seven, and the
// profile writer refused its own older profile as "conflicting". Commandem
// owns its commandem-* profiles: a changed root list updates that table and
// leaves every owner profile byte-identical.
func TestGrokStartsWhenItsOwnProfileHasAnOlderRootList(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "support")
	workspace := filepath.Join(root, "project")
	all := []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches"}
	for _, name := range all {
		if err := os.MkdirAll(filepath.Join(state, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_GROK_BIN", bin)
	home := filepath.Join(root, "provider")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	// The Dec 6 file: an owner profile, then Commandem's five-root profile.
	var old []string
	for _, name := range all[:5] {
		old = append(old, `"`+filepath.Join(state, name)+`"`)
	}
	owner := "# Owner profile\n[profiles.personal]\nextends = \"strict\"\n"
	stale := owner + "\n\n[profiles.commandem-workspace]\n    extends = \"workspace\"\n    read_write = [" + strings.Join(old, ", ") + "]\n"
	path := filepath.Join(home, "sandbox.toml")
	if err := os.WriteFile(path, []byte(stale), 0600); err != nil {
		t.Fatal(err)
	}

	cmd, cleanup, err := grokACPCommand(context.Background(), ChatOpts{AgentHome: home, WorkingDir: workspace})
	if err != nil {
		t.Fatalf("Grok did not start over its own older profile: %v", err)
	}
	defer cleanup()
	if cmd.Args[2] != grokSandboxProfile {
		t.Fatalf("selected %q, want %s", cmd.Args[2], grokSandboxProfile)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), owner) {
		t.Fatalf("the owner profile changed:\n%s", raw)
	}
	for _, name := range all {
		if !strings.Contains(string(raw), filepath.Join(state, name)) {
			t.Fatalf("updated profile lacks %s:\n%s", name, raw)
		}
	}
	if strings.Count(string(raw), "[profiles.commandem-workspace]") != 1 {
		t.Fatalf("the profile must be replaced, not duplicated:\n%s", raw)
	}
	// A second start finds the profile current and writes nothing.
	if _, c2, err := grokACPCommand(context.Background(), ChatOpts{AgentHome: home, WorkingDir: workspace}); err != nil {
		t.Fatalf("second start failed: %v", err)
	} else {
		c2()
	}
	if again, _ := os.ReadFile(path); string(again) != string(raw) {
		t.Fatal("a current profile was rewritten")
	}
}

// An owner profile named like Commandem's is still never rewritten when it is
// not in the shape Commandem writes (an inline table, say): refuse as before.
func TestGrokSandboxRefusesToRewriteAnUnrecognizedOwnProfile(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "sandbox.toml")
	original := []byte("[profiles]\ncommandem-workspace = { extends = \"strict\" }\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareGrokSandbox(home, []string{filepath.Join(home, "x")}); err == nil {
		t.Fatal("rewrote a profile it cannot locate as its own table")
	}
	if after, _ := os.ReadFile(path); string(after) != string(original) {
		t.Fatal("the refusal wrote to the configuration")
	}
}
