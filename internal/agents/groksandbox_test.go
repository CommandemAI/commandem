package agents

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrokSandboxPreservesExistingProfiles(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "sandbox.toml")
	original := []byte("# Owner profile\n[profiles]\n[profiles.personal]\nextends = \"strict\"\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	roots := []string{filepath.Join(home, "Commandem Support")}
	if err := prepareGrokSandbox(home, roots); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(config, original) {
		t.Fatalf("owner profile was changed, read error: %v", err)
	}
	if err := prepareGrokSandbox(home, roots); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(config, after) {
		t.Fatalf("a retry wrote to the configuration, read error: %v", err)
	}
	// A changed root list updates Commandem's own table (2026-12-08: refusing
	// it stopped every Grok start after 75b37e2bc); the owner's stays as is.
	if err := prepareGrokSandbox(home, []string{home}); err != nil {
		t.Fatalf("Commandem's own profile was not updated: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(after, original) || !bytes.Contains(after, []byte(home)) {
		t.Fatalf("the update changed the owner profile or missed the new root, read error: %v", err)
	}
}

func TestGrokSandboxRefusesUnapprovedSupportSubpaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "support")
	workspace := filepath.Join(root, "project")
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches", "unrelated"} {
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
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches", "unrelated"} {
		t.Run(name, func(t *testing.T) {
			opts := ChatOpts{AgentHome: filepath.Join(root, "provider-"+name), WorkingDir: workspace}
			cmd, cleanup, err := grokACPCommandWithProfile(context.Background(), opts, []string{filepath.Join(state, name)})
			defer cleanup()
			if name == "unrelated" {
				if err == nil {
					t.Fatal("named profile accepted an unrelated support subpath")
				}
				return
			}
			if err != nil || cmd.Args[2] != grokSandboxProfile {
				t.Fatalf("approved coordination path did not select the named profile: %v", err)
			}
		})
	}
}

// Live lanes select the named coordination profile (2026-12-06): Grok must
// write its announce, ack, named-note, squadron and slot lock files, and
// nothing else under the support directory. Before this, live lanes used
// the plain workspace profile and every coordination write failed with
// "operation not permitted".
func TestGrokLiveLaneSelectsTheCoordinationProfile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "support")
	workspace := filepath.Join(root, "project")
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches", "posture"} {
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
	cmd, cleanup, err := grokACPCommand(context.Background(), ChatOpts{AgentHome: home, WorkingDir: workspace})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if cmd.Args[1] != "--sandbox" || cmd.Args[2] != grokSandboxProfile {
		t.Fatalf("a live lane must select %s, got %v", grokSandboxProfile, cmd.Args)
	}
	raw, err := os.ReadFile(filepath.Join(home, "sandbox.toml"))
	if err != nil {
		t.Fatalf("the named profile was not written: %v", err)
	}
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches"} {
		if !strings.Contains(string(raw), filepath.Join(state, name)) {
			t.Fatalf("profile lacks coordination root %s:\n%s", name, raw)
		}
	}
	if strings.Contains(string(raw), filepath.Join(state, "posture")) || strings.Contains(string(raw), "\""+state+"\"") {
		t.Fatalf("profile grants posture or the whole support dir:\n%s", raw)
	}
}

// A Grok lane takes and lands its own workbench. `workbench take` locks and
// writes workbench-reservations/<project>.json and slot leases under
// workbenches; without those grants the take failed with "operation not
// permitted" on commandem.json.lck (Grok trial check 6, 2026-12-08). The
// registry (projects), workbench-env.json and policy must stay read-only.
func TestGrokLiveLaneProfileCoversWorkbenchTakeAndLand(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "support")
	workspace := filepath.Join(root, "project")
	for _, name := range []string{"announce", "projects"} {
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
	_, cleanup, err := grokACPCommand(context.Background(), ChatOpts{AgentHome: home, WorkingDir: workspace})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	raw, err := os.ReadFile(filepath.Join(home, "sandbox.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"workbench-reservations", "workbenches"} {
		if !strings.Contains(string(raw), "\""+filepath.Join(state, name)+"\"") {
			t.Errorf("profile lacks %s, so workbench take/land cannot write it:\n%s", name, raw)
		}
	}
	for _, name := range []string{"projects", "workbench-env.json", "policy.toml"} {
		if strings.Contains(string(raw), filepath.Join(state, name)) {
			t.Errorf("profile grants %s, which take/land do not need:\n%s", name, raw)
		}
	}
}
