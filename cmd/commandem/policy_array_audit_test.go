package main

import (
	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"strings"
	"testing"
)

func TestAuditPolicyArrayEditsPreserveValidCustomRules(t *testing.T) {
	for _, project := range []bool{false, true} {
		for _, add := range []bool{false, true} {
			t.Run(map[bool]string{false: "global", true: "project"}[project]+map[bool]string{false: "_rm", true: "_add"}[add], func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("COMMANDEM_HOME", t.TempDir())
				raw := "deny = [\n  \"first\", # keep rule\n  \"second\",\n]\nask = [\"custom ask\"]\nunmodeled = \"keep\"\n"
				path := policy.GlobalPath()
				dir := ""
				if project {
					dir = roleFixture(t, "[policy]\n"+raw)
					path = registry.ManifestPath(dir)
				} else {
					if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
						t.Fatal(err)
					}
				}
				pattern := "first"
				if add {
					pattern = "third"
				}
				code := 0
				if project {
					code = policyEditProject("deny", pattern, dir, "role-fixture", add)
				} else {
					code = policyEditGlobal("deny", pattern, add)
				}
				if code != 0 {
					t.Fatalf("valid array edit refused: %d", code)
				}
				after, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var parsed map[string]any
				if err := toml.Unmarshal(after, &parsed); err != nil {
					t.Fatalf("policy edit corrupted TOML: %v\n%s", err, after)
				}
				current := policy.LoadGlobal()
				if project {
					current = policy.LoadProject(dir)
				}
				if len(current.Ask) != 1 || !strings.Contains(string(after), `unmodeled = "keep"`) {
					t.Fatal("unrelated custom policy lost")
				}
				want := 1
				if add {
					want = 3
				}
				if len(current.Deny) != want {
					t.Fatalf("custom denies lost: %+v", current)
				}
			})
		}
	}
}

func TestAuditPolicyRefusesExistingCorruptionAndRemovesWholeLiftArray(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := policy.GlobalPath()
	bad := []byte("deny = [\n")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if code := policyEditGlobal("deny", "new-rule", true); code == 0 {
		t.Fatal("invalid policy was overwritten as success")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(bad) {
		t.Fatal("invalid owner bytes changed")
	}
	valid := []byte("unsafe_allow = [\n \"gh\",\n \"curl\",\n]\nask = [\"custom ask\"]\n")
	if err := os.WriteFile(path, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if code := policyFloorGlobal(false); code != 0 {
		t.Fatalf("restore floor exit=%d", code)
	}
	after, _ = os.ReadFile(path)
	var parsed map[string]any
	if err := toml.Unmarshal(after, &parsed); err != nil {
		t.Fatalf("remove-all left array residue: %v", err)
	}
	current := policy.LoadGlobal()
	if len(current.UnsafeAllow) != 0 || len(current.Ask) != 1 {
		t.Fatalf("restore lost custom policy: %+v", current)
	}
}
