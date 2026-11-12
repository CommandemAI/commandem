package simulation_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/simulation"
)

func hexDigest(data []byte) string { v := sha256.Sum256(data); return hex.EncodeToString(v[:]) }
func fixture(t *testing.T) (string, map[string]string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("private macOS/Unix fixture ownership")
	}
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(root, 0700); e != nil {
		t.Fatal(e)
	}
	paths := map[string]string{}
	b := simulation.Binding{SchemaVersion: 1, Simulators: map[string]simulation.Artifact{}}
	for _, dir := range []string{"application", "simulators"} {
		if e = os.Mkdir(filepath.Join(root, dir), 0700); e != nil {
			t.Fatal(e)
		}
	}
	for _, name := range []string{"app", "claude", "codex", "gemini"} {
		relative := "simulators/" + name
		if name == "app" {
			relative = "application/demo"
		}
		data := []byte("#!/bin/sh\n# owned never-executed " + name + "\nexit 0\n")
		path := filepath.Join(root, relative)
		if e = os.WriteFile(path, data, 0700); e != nil {
			t.Fatal(e)
		}
		a := simulation.Artifact{Path: relative, SHA256: hexDigest(data)}
		paths[name] = path
		if name == "app" {
			b.App = a
		} else {
			b.Simulators[name] = a
			t.Setenv("COMMANDEM_"+map[string]string{"claude": "CLAUDE", "codex": "CODEX", "gemini": "GEMINI"}[name]+"_BIN", path)
		}
	}
	data, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "SIMULATION.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("COMMANDEM_SEEDED_DEMO_SIMULATION", "1")
	t.Setenv("COMMANDEM_SEEDED_DEMO_ROOT", root)
	t.Setenv("COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256", hexDigest(data))
	return root, paths
}

var resolvers = map[string]func() string{"claude": claudebin.Path, "codex": codexbin.Path, "gemini": geminibin.Path}

func TestAllProviderResolversUseExactHealthyBinding(t *testing.T) {
	_, paths := fixture(t)
	for name, resolve := range resolvers {
		if got := resolve(); got != paths[name] {
			t.Fatalf("healthy %s binding refused", name)
		}
	}
}
func TestInvalidSimulationNeverFallsThroughToAnyProvider(t *testing.T) {
	cases := map[string]func(*testing.T, string, map[string]string){
		"hard_link": func(t *testing.T, r string, p map[string]string) {
			if e := os.Link(p["claude"], filepath.Join(r, "simulators/alias")); e != nil {
				t.Fatal(e)
			}
		},
		"unsafe_root": func(t *testing.T, r string, p map[string]string) {
			if e := os.Chmod(r, 0755); e != nil {
				t.Fatal(e)
			}
		},

		"missing": func(t *testing.T, r string, p map[string]string) {
			if e := os.Remove(p["claude"]); e != nil {
				t.Fatal(e)
			}
		},
		"different_override": func(t *testing.T, r string, p map[string]string) { t.Setenv("COMMANDEM_CLAUDE_BIN", p["gemini"]) },
		"changed": func(t *testing.T, r string, p map[string]string) {
			if e := os.WriteFile(p["codex"], []byte("changed"), 0700); e != nil {
				t.Fatal(e)
			}
		},
		"not_executable": func(t *testing.T, r string, p map[string]string) {
			if e := os.Chmod(p["gemini"], 0600); e != nil {
				t.Fatal(e)
			}
		},
		"symlink": func(t *testing.T, r string, p map[string]string) {
			if e := os.Remove(p["claude"]); e != nil {
				t.Fatal(e)
			}
			if e := os.Symlink(p["codex"], p["claude"]); e != nil {
				t.Fatal(e)
			}
		},
		"manifest_missing": func(t *testing.T, r string, p map[string]string) {
			if e := os.Remove(filepath.Join(r, "SIMULATION.json")); e != nil {
				t.Fatal(e)
			}
		},
		"bad_pin": func(t *testing.T, r string, p map[string]string) {
			t.Setenv("COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256", "not-a-pin")
		},
		"changed_app": func(t *testing.T, r string, p map[string]string) {
			if e := os.WriteFile(p["app"], []byte("changed app"), 0700); e != nil {
				t.Fatal(e)
			}
		},
		"invalid_mode": func(t *testing.T, r string, p map[string]string) { t.Setenv("COMMANDEM_SEEDED_DEMO_SIMULATION", "0") },
		"mode_missing_pin_present": func(t *testing.T, r string, p map[string]string) {
			if e := os.Unsetenv("COMMANDEM_SEEDED_DEMO_SIMULATION"); e != nil {
				t.Fatal(e)
			}
		},
		"override_missing": func(t *testing.T, r string, p map[string]string) {
			if e := os.Unsetenv("COMMANDEM_GEMINI_BIN"); e != nil {
				t.Fatal(e)
			}
		},
		"unsafe_manifest_mode": func(t *testing.T, r string, p map[string]string) {
			if e := os.Chmod(filepath.Join(r, "SIMULATION.json"), 0644); e != nil {
				t.Fatal(e)
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			root, paths := fixture(t)
			change(t, root, paths)
			if _, enabled, err := simulation.Resolve("claude"); !enabled || err == nil {
				t.Fatal("invalid binding not explicitly refused")
			}
			for agent, resolve := range resolvers {
				if resolve() != "" {
					t.Fatalf("%s fell through invalid simulation binding", agent)
				}
			}
		})
	}
}
func TestOrdinaryExplicitOverridesRemainUnchanged(t *testing.T) {
	_, paths := fixture(t)
	if e := os.Unsetenv("COMMANDEM_SEEDED_DEMO_SIMULATION"); e != nil {
		t.Fatal(e)
	}
	if e := os.Unsetenv("COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256"); e != nil {
		t.Fatal(e)
	}
	if _, enabled, err := simulation.Resolve("claude"); enabled || err != nil {
		t.Fatal("ordinary mode tried simulation admission")
	}
	for name, resolve := range resolvers {
		if resolve() != paths[name] {
			t.Fatalf("ordinary %s explicit override changed", name)
		}
	}
}
