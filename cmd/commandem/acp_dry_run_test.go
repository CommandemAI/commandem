package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission 1284: the serve-only flag must never silently save an add profile.
// Exercise the real Cobra parser, including explicit false and preset adds.
func TestAcpAddDryRunRefusesWithoutProfileMutation(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, preset := range []bool{false, true} {
			for _, flag := range []string{"--dry-run", "--dry-run=true", "--dry-run=false"} {
				name := "fresh/manual/" + flag
				if existing {
					name = "existing/manual/" + flag
				}
				if preset {
					name = strings.Replace(name, "manual", "preset", 1)
				}
				t.Run(name, func(t *testing.T) {
					root := t.TempDir()
					state := filepath.Join(root, "support")
					bin := filepath.Join(root, "bin")
					if err := os.Mkdir(bin, 0700); err != nil {
						t.Fatal(err)
					}
					t.Setenv("HOME", root)
					t.Setenv("COMMANDEM_HOME", state)
					t.Setenv("COMMANDEM_SUPPORT_DIR", state)
					t.Setenv("COMMANDEM_AGENT_RUN", "")
					t.Setenv("COMMANDEM_PLUGIN", "")
					t.Setenv("PATH", bin)
					t.Setenv("COMMANDEM_STANDARD_BIN_DIRS", "")
					marker := filepath.Join(root, "invoked")
					t.Setenv("ACP_DRY_RUN_TRAP", marker)
					command := filepath.Join(bin, "cursor-agent")
					if err := os.WriteFile(command, []byte("#!/bin/sh\nprintf invoked > \"$ACP_DRY_RUN_TRAP\"\nexit 91\n"), 0700); err != nil {
						t.Fatal(err)
					}
					registry := filepath.Join(state, "acp_agents.toml")
					var before []byte
					if existing {
						// Ordinary add is the positive write control, with no provider launch.
						if code, out := execVerb(t, "acp", "add", "probe", "--command", command, "--sandbox", "none", "--label", "Original"); code != 0 {
							t.Fatalf("ordinary add control: exit=%d output=%s", code, out)
						}
						var err error
						before, err = os.ReadFile(registry)
						if err != nil {
							t.Fatal(err)
						}
					}
					args := []string{"acp", "add", "probe", "--sandbox", "none", "--label", "Replacement", "--json", flag}
					if preset {
						args = append(args, "--preset", "cursor")
					} else {
						args = append(args, "--command", command)
					}
					code, out := execVerb(t, args...)
					after, err := os.ReadFile(registry)
					if existing && (err != nil || !bytes.Equal(before, after)) || !existing && !os.IsNotExist(err) {
						t.Error("ACP_DRY_RUN_PROFILE_MUTATED: add changed the registry")
					}
					if code == 0 || !strings.Contains(out, "--dry-run applies only to acp serve") {
						t.Errorf("expected serve-only flag refusal: exit=%d output=%s", code, out)
					}
					if _, err := os.Stat(marker); !os.IsNotExist(err) {
						t.Error("ACP_DRY_RUN_PROVIDER_INVOKED: registration executed the trap")
					}
				})
			}
		}
	}
}
