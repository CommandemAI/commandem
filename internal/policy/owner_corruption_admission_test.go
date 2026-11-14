package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidOwnerPolicyNeverFallsThroughAllow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	UnpinGlobal()
	t.Cleanup(UnpinGlobal)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("allow = [\"unterminated\n")
	if err := os.WriteFile(GlobalPath(), bad, 0600); err != nil {
		t.Fatal(err)
	}
	for name, eff := range map[string]Effective{"EffectiveFor": EffectiveFor(root), "EffectiveMerge": EffectiveMerge(LoadGlobal(), LoadProject(root))} {
		t.Run(name, func(t *testing.T) {
			err := eff.ReadError()
			if err == nil || !strings.Contains(err.Error(), GlobalPath()) || !strings.Contains(err.Error(), "invalid TOML") || !strings.Contains(err.Error(), "repair") {
				t.Fatalf("INSTRUMENT_INVALID: corrupt owner cause not delivered: %v", err)
			}
			if verdict, _ := eff.Test("printf harmless"); verdict == "allow" {
				t.Error("INVALID_OWNER_DEFAULT_ALLOW: corrupt owner policy authorized unmatched command")
			}
			if verdict, _ := eff.Test("ssh fixture-host"); verdict != "deny" {
				t.Errorf("corruption erased shipped floor: %q", verdict)
			}
		})
	}
	after, err := os.ReadFile(GlobalPath())
	if err != nil || string(after) != string(bad) {
		t.Fatalf("corrupt owner document changed: %v", err)
	}
}

func TestMissingAndValidOwnerPolicyKeepExistingDefaults(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	UnpinGlobal()
	t.Cleanup(UnpinGlobal)
	root := t.TempDir()
	for _, valid := range []bool{false, true} {
		if valid {
			if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(GlobalPath(), []byte("# valid owner policy\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		eff := EffectiveFor(root)
		if err := eff.ReadError(); err != nil {
			t.Fatal(err)
		}
		if verdict, _ := eff.Test("printf harmless"); verdict != "allow" {
			t.Errorf("missing/valid=%v ordinary default changed: %q", !valid, verdict)
		}
		if verdict, _ := eff.Test("ssh fixture-host"); verdict != "deny" {
			t.Errorf("missing/valid=%v floor changed: %q", !valid, verdict)
		}
	}
}

func TestOwnerReadErrorDoesNotEraseLoadedExplicitDeny(t *testing.T) {
	// Existing public Effective fields model a successfully loaded restriction
	// plus a later source error; this is not a partial-TOML parsing claim.
	eff := Effective{ReadErrors: []string{"owner policy is invalid TOML; repair it"}, Deny: []Rule{
		{Entry: "Bash(make forbidden:*)", Tier: "deny", Source: "global"},
		{Entry: "Bash(ssh:*)", Tier: "deny", Source: "floor"},
	}}
	for _, command := range []string{"make forbidden target", "ssh fixture-host"} {
		if verdict, _ := eff.Test(command); verdict != "deny" {
			t.Errorf("loaded restriction lost for %q: %q", command, verdict)
		}
	}
}

// Characterization instrument only: project treatment requires a separate ruling.
func TestInvalidProjectPolicyNeverFallsThroughAllow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	UnpinGlobal()
	t.Cleanup(UnpinGlobal)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(GlobalPath(), []byte("deny = [\"make owner-blocked\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := EffectiveMerge(LoadGlobal(), Policy{}).ReadError(); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: owner not healthy: %v", err)
	}
	projectPath := filepath.Join(root, "commandem.toml")
	bad := []byte("[policy]\nask = [\"unterminated\n")
	if err := os.WriteFile(projectPath, bad, 0600); err != nil {
		t.Fatal(err)
	}
	for name, eff := range map[string]Effective{"EffectiveFor": EffectiveFor(root), "EffectiveMerge": EffectiveMerge(LoadGlobal(), LoadProject(root))} {
		t.Run(name, func(t *testing.T) {
			err := eff.ReadError()
			if err == nil || !strings.Contains(err.Error(), projectPath) || !strings.Contains(err.Error(), "project policy") || !strings.Contains(err.Error(), "invalid TOML") {
				t.Fatalf("INSTRUMENT_INVALID: project error was not delivered: %v", err)
			}
			if verdict, _ := eff.Test("printf harmless"); verdict == "allow" {
				t.Error("INVALID_PROJECT_DEFAULT_ALLOW: unavailable project policy authorized unmatched command")
			}
			for _, command := range []string{"make owner-blocked target", "ssh fixture-host"} {
				if verdict, _ := eff.Test(command); verdict != "deny" {
					t.Errorf("healthy loaded restriction lost for %q: %q", command, verdict)
				}
			}
		})
	}
	after, err := os.ReadFile(projectPath)
	if err != nil || string(after) != string(bad) {
		t.Fatalf("project bytes changed: %v", err)
	}
	if err := os.WriteFile(projectPath, []byte("[policy]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	eff := EffectiveFor(root)
	if err := eff.ReadError(); err != nil {
		t.Fatalf("repaired project unavailable: %v", err)
	}
	if verdict, _ := eff.Test("printf harmless"); verdict != "allow" {
		t.Errorf("valid project default changed: %q", verdict)
	}
}

// The error belongs to the project whose manifest could not be loaded. It
// must not poison an independent healthy project's evaluation or defaults.
func TestCorruptProjectPolicyDoesNotPoisonHealthyProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	UnpinGlobal()
	t.Cleanup(UnpinGlobal)
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	owner := []byte("deny = [\"make owner-blocked\"]\n")
	if err := os.WriteFile(GlobalPath(), owner, 0600); err != nil {
		t.Fatal(err)
	}
	rootA, rootB := t.TempDir(), t.TempDir()
	pathA, pathB := filepath.Join(rootA, "commandem.toml"), filepath.Join(rootB, "commandem.toml")
	bad := []byte("[policy]\nask = [\"unterminated\n")
	if err := os.WriteFile(pathA, bad, 0600); err != nil {
		t.Fatal(err)
	}
	for _, validB := range []bool{false, true} {
		if validB {
			if err := os.WriteFile(pathB, []byte("[policy]\nask = [\"make project-review\"]\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		for name, effA := range map[string]Effective{"EffectiveFor": EffectiveFor(rootA), "EffectiveMerge": EffectiveMerge(LoadGlobal(), LoadProject(rootA))} {
			err := effA.ReadError()
			if err == nil || !strings.Contains(err.Error(), pathA) || !strings.Contains(err.Error(), "project policy") || !strings.Contains(err.Error(), "invalid TOML") || !strings.Contains(err.Error(), "repair") {
				t.Fatalf("INSTRUMENT_INVALID: A error not source-specific: %v", err)
			}
			if strings.Contains(err.Error(), GlobalPath()) || strings.Contains(err.Error(), pathB) {
				t.Errorf("PROJECT_ERROR_SOURCE_ESCAPED: %s: %v", name, err)
			}
			if verdict, _ := effA.Test("printf harmless"); verdict == "allow" {
				t.Errorf("CORRUPT_PROJECT_A_DEFAULT_ALLOW: %s validB=%v", name, validB)
			}
			for _, command := range []string{"make owner-blocked target", "ssh fixture-host"} {
				if verdict, _ := effA.Test(command); verdict != "deny" {
					t.Errorf("A lost loaded restriction for %q: %q", command, verdict)
				}
			}
		}
		for name, effB := range map[string]Effective{"EffectiveFor": EffectiveFor(rootB), "EffectiveMerge": EffectiveMerge(LoadGlobal(), LoadProject(rootB))} {
			if err := effB.ReadError(); err != nil {
				t.Errorf("PROJECT_A_ERROR_POISONED_B: %s validB=%v err=%v", name, validB, err)
			}
			if verdict, _ := effB.Test("printf harmless"); verdict != "allow" {
				t.Errorf("healthy B missing/valid default changed: %s validB=%v verdict=%q", name, validB, verdict)
			}
			for _, command := range []string{"make owner-blocked target", "ssh fixture-host"} {
				if verdict, _ := effB.Test(command); verdict != "deny" {
					t.Errorf("B lost healthy loaded restriction for %q: %q", command, verdict)
				}
			}
			if validB {
				if verdict, _ := effB.Test("make project-review target"); verdict != "ask" {
					t.Errorf("B valid project rule was not loaded: %s verdict=%q", name, verdict)
				}
			}
		}
	}
	if after, err := os.ReadFile(pathA); err != nil || string(after) != string(bad) {
		t.Errorf("A malformed bytes changed: %v", err)
	}
	if after, err := os.ReadFile(GlobalPath()); err != nil || string(after) != string(owner) {
		t.Errorf("healthy owner bytes changed: %v", err)
	}
}

func TestMalformedOwnerRetainsHealthyProjectDenyAndSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	UnpinGlobal()
	t.Cleanup(UnpinGlobal)
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("allow = [\"unterminated\n")
	if err := os.WriteFile(GlobalPath(), bad, 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	projectPath := filepath.Join(root, "commandem.toml")
	project := []byte("[policy]\ndeny = [\"make project-blocked\"]\n")
	if err := os.WriteFile(projectPath, project, 0600); err != nil {
		t.Fatal(err)
	}
	for name, eff := range map[string]Effective{"EffectiveFor": EffectiveFor(root), "EffectiveMerge": EffectiveMerge(LoadGlobal(), LoadProject(root))} {
		err := eff.ReadError()
		if err == nil || !strings.Contains(err.Error(), GlobalPath()) || !strings.Contains(err.Error(), "global policy") || !strings.Contains(err.Error(), "invalid TOML") || !strings.Contains(err.Error(), "repair") {
			t.Fatalf("INSTRUMENT_INVALID: owner error not source-specific: %v", err)
		}
		if strings.Contains(err.Error(), projectPath) {
			t.Errorf("OWNER_ERROR_RELABELED_PROJECT: %s: %v", name, err)
		}
		if verdict, _ := eff.Test("printf harmless"); verdict == "allow" {
			t.Errorf("MALFORMED_OWNER_DEFAULT_ALLOW_WITH_VALID_PROJECT: %s", name)
		}
		for _, command := range []string{"make project-blocked target", "ssh fixture-host"} {
			if verdict, _ := eff.Test(command); verdict != "deny" {
				t.Errorf("malformed owner erased healthy restriction %q: %q", command, verdict)
			}
		}
	}
	if after, err := os.ReadFile(GlobalPath()); err != nil || string(after) != string(bad) {
		t.Errorf("malformed owner bytes changed: %v", err)
	}
	if after, err := os.ReadFile(projectPath); err != nil || string(after) != string(project) {
		t.Errorf("healthy project bytes changed: %v", err)
	}
}

// A directory at the owned policy path deterministically fails ReadFile on
// supported platforms without relying on chmod or the test user's privileges.
// Diagnostic failures here are separate from the evaluator fallthrough RED.
func TestUnreadablePolicySourceNamesPathCauseAndRepair(t *testing.T) {
	for _, source := range []string{"owner", "project"} {
		t.Run(source, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			UnpinGlobal()
			t.Cleanup(UnpinGlobal)
			root := t.TempDir()
			path, label := GlobalPath(), "global policy"
			if source == "project" {
				if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(GlobalPath(), []byte("# healthy owner\n"), 0600); err != nil {
					t.Fatal(err)
				}
				path, label = filepath.Join(root, "commandem.toml"), "project policy"
			}
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(path, "owned-directory-marker")
			if err := os.WriteFile(marker, []byte("keep\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for name, eff := range map[string]Effective{"EffectiveFor": EffectiveFor(root), "EffectiveMerge": EffectiveMerge(LoadGlobal(), LoadProject(root))} {
				err := eff.ReadError()
				if err == nil {
					t.Fatalf("INSTRUMENT_INVALID: directory did not cause read error: %s", name)
				}
				for _, fragment := range []string{path, label, "cannot be read"} {
					if !strings.Contains(err.Error(), fragment) {
						t.Errorf("SOURCE_READ_DIAGNOSTIC_MISSING: %s lacks %q: %v", name, fragment, err)
					}
				}
				if !strings.Contains(err.Error(), "repair") {
					t.Errorf("SOURCE_READ_REPAIR_HINT_MISSING: %s %s: %v", source, name, err)
				}
			}
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				t.Errorf("unreadable source directory was rewritten: %v", err)
			}
			if after, err := os.ReadFile(marker); err != nil || string(after) != "keep\n" {
				t.Errorf("unreadable source contents changed: %v", err)
			}
		})
	}
}
