package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/pflag"
)

func TestCreatedRegistrationJSONFlagInventory(t *testing.T) {
	root := newRootCmd()
	add, _, err := root.Find([]string{"add"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	add.Flags().VisitAll(func(f *pflag.Flag) { got[f.Name] = f.Value.Type() + ":" + f.DefValue })
	if add.DisableFlagParsing || !reflect.DeepEqual(got, map[string]string{"yes": "bool:false", "json": "bool:false"}) {
		t.Fatalf("add flags differ: %v", got)
	}
}

func TestCreatedRegistrationJSONBeforePathAndFalsePlain(t *testing.T) {
	_, picked, actual := createdRegistrationFixture(t, "")
	code, out, diagnostic := createdRegistrationRun(t, "add", "--json", picked)
	want := fmt.Sprintf("{\"project\":{\"name\":\"Registered Cedar\",\"working_dir\":%q}}\n", actual)
	if code != 0 || out != want || diagnostic != "" {
		t.Fatalf("JSON before path: exit=%d exact_stdout=%t stderr_empty=%t", code, out == want, diagnostic == "")
	}
	createdRegistrationIdentity(t, actual)
	code, out, diagnostic = createdRegistrationRun(t, "add", picked, "--json=false")
	plain := fmt.Sprintf("commandem: registered %q (observe-only) -> %s\ncommandem: `commandem status` will now include it.\n", "Registered Cedar", filepath.Join(registry.Dir(), "registered-cedar.toml"))
	if code != 0 || out != plain || diagnostic != "" {
		t.Fatal("explicit JSON false changed plain bytes")
	}
}

func TestCreatedRegistrationJSONRefusalsKeepStdoutEmpty(t *testing.T) {
	for _, kind := range []string{"missing", "malformed", "invalid", "registry-write", "missing-argument", "extra-argument", "unknown-flag", "invalid-bool"} {
		t.Run(kind, func(t *testing.T) {
			home, picked, _ := createdRegistrationFixture(t, "")
			args := []string{"add", picked, "--json"}
			switch kind {
			case "missing":
				args[1] = filepath.Join(home, "missing")
			case "malformed":
				if err := os.WriteFile(filepath.Join(picked, "commandem.toml"), []byte("name = ["), 0600); err != nil {
					t.Fatal(err)
				}
			case "invalid":
				if err := os.WriteFile(filepath.Join(picked, "commandem.toml"), []byte("name = \"\"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "registry-write":
				if err := os.MkdirAll(filepath.Dir(registry.Dir()), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(registry.Dir(), []byte("blocked synthetic registry"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing-argument":
				args = []string{"add", "--json"}
			case "extra-argument":
				args = append(args, "extra")
			case "unknown-flag":
				args = append(args, "--created-registration-unknown")
			case "invalid-bool":
				args = []string{"add", picked, "--json=invalid"}
			}
			code, out, diagnostic := createdRegistrationRun(t, args...)
			if code == 0 || out != "" || !strings.Contains(diagnostic, "commandem:") {
				t.Fatalf("refusal %s: exit=%d stdout_empty=%t stderr_present=%t", kind, code, out == "", diagnostic != "")
			}
			if _, err := os.Stat(filepath.Join(registry.Dir(), "registered-cedar.toml")); err == nil {
				t.Fatal("refused add still published registration")
			}
		})
	}
}

func TestCreatedRegistrationJSONCommandDisclosureUsesStderr(t *testing.T) {
	_, picked, actual := createdRegistrationFixture(t, "run_command = \"printf synthetic-command\"\n")
	code, out, diagnostic := createdRegistrationRun(t, "add", picked, "--json", "--yes")
	want := fmt.Sprintf("{\"project\":{\"name\":\"Registered Cedar\",\"working_dir\":%q}}\n", actual)
	disclosure := "commandem: this project's manifest declares commands commandem will RUN on your machine:\n  run_command: printf synthetic-command\ncommandem: they run via `sh -c` (checks on the daemon's schedule, others on dispatch).\ncommandem: review them with `commandem manifest Registered Cedar`; `commandem remove` un-tracks the project.\n"
	if code != 0 || out != want || diagnostic != disclosure {
		t.Fatal("JSON command disclosure disappeared or contaminated stdout")
	}
	createdRegistrationIdentity(t, actual)
}

func TestCreatedRegistrationStaleRootNormalizationOutput(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		t.Run(fmt.Sprint(asJSON), func(t *testing.T) {
			home, picked, _ := createdRegistrationFixture(t, "")
			manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", "Registered Cedar", filepath.Join(home, "gone-root"))
			if err := os.WriteFile(filepath.Join(picked, "commandem.toml"), []byte(manifest), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"add", picked}
			if asJSON {
				args = append(args, "--json")
			}
			code, out, diagnostic := createdRegistrationRun(t, args...)
			notice := "commandem: normalized the in-repo manifest working_dir to \".\" (it pointed at a stale path).\n"
			if code != 0 {
				t.Fatal("stale-root registration failed")
			}
			if asJSON {
				want := fmt.Sprintf("{\"project\":{\"name\":\"Registered Cedar\",\"working_dir\":%q}}\n", picked)
				if out != want || diagnostic != notice {
					t.Fatal("JSON normalization identity/disclosure differs")
				}
			} else {
				want := fmt.Sprintf("commandem: registered %q (observe-only) -> %s\ncommandem: `commandem status` will now include it.\n", "Registered Cedar", filepath.Join(registry.Dir(), "registered-cedar.toml")) + notice
				if out != want || diagnostic != "" {
					t.Fatal("plain normalization bytes differ")
				}
			}
			createdRegistrationIdentity(t, picked)
			got, err := os.ReadFile(filepath.Join(picked, "commandem.toml"))
			if err != nil || !strings.Contains(string(got), `working_dir = "."`) {
				t.Fatal("existing manifest normalization did not happen")
			}
		})
	}
}

func TestCreatedRegistrationJSONReregistrationReturnsCurrentRoot(t *testing.T) {
	home, picked, actual := createdRegistrationFixture(t, "")
	if code, _, _ := createdRegistrationRun(t, "add", picked, "--json"); code != 0 {
		t.Fatal("initial registration failed")
	}
	next := filepath.Join(home, "second-root")
	if err := os.Mkdir(next, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", "Registered Cedar", next)
	if err := os.WriteFile(filepath.Join(picked, "commandem.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diagnostic := createdRegistrationRun(t, "add", picked, "--json")
	var got struct {
		Project struct {
			Name       string `json:"name"`
			WorkingDir string `json:"working_dir"`
		} `json:"project"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got.Project.Name != "Registered Cedar" || got.Project.WorkingDir != next || got.Project.WorkingDir == actual || diagnostic != "" {
		t.Fatal("re-registration returned stale or picked-root identity")
	}
	createdRegistrationIdentity(t, next)
}
