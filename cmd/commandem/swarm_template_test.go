package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

type templateCLIFixture struct {
	root, home, support, marker string
	projects                    map[string]string
}

func templateCLISetup(t *testing.T) templateCLIFixture {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	support := filepath.Join(home, "support", "commandem")
	if err := os.MkdirAll(filepath.Join(support, "projects"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
	f := templateCLIFixture{root: root, home: home, support: support, marker: filepath.Join(root, "must-not-launch"), projects: map[string]string{}}
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf 'called\\n' >> '" + f.marker + "'\nexit 93\n"
	for _, name := range []string{"claude", "codex", "gemini", "gh"} {
		path := filepath.Join(bin, name)
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_"+strings.ToUpper(name)+"_BIN", path)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, name := range []string{"Alpha", "Beta"} {
		templateCLIProject(t, &f, name, strings.ToLower(name))
	}
	// Loadouts the app would have exported; templates below reference them.
	writeTestLoadouts(t, support,
		loadout.Loadout{ID: "lo-review", Name: "review-loadout", Agent: "codex", Model: "default", Effort: "high", PermissionMode: "bypassPermissions"},
		loadout.Loadout{ID: "lo-authored", Name: "authored-loadout", Agent: "claude", PermissionMode: "bypassPermissions"})
	return f
}
func templateCLIProject(t *testing.T, f *templateCLIFixture, name, key string) {
	t.Helper()
	dir := filepath.Join(f.root, "projects", key)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.projects[name] = dir
	raw := fmt.Sprintf("name=%q\nworking_dir=%q\ncheck_command=%q\ntags=['review']\n", name, dir, "echo called >> "+f.marker)
	if err := os.WriteFile(filepath.Join(f.support, "projects", key+".toml"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}
func templateCLICommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(append([]string{"swarm"}, args...))
	err := root.Execute()
	code := 0
	var exit *exitErr
	if errors.As(err, &exit) {
		code = exit.code
	} else if err != nil {
		code = 2
		fmt.Fprintln(&errOut, "commandem:", err)
	}
	return code, out.String(), errOut.String()
}
func templateCLIOK(t *testing.T, args ...string) string {
	t.Helper()
	code, out, se := templateCLICommand(t, args...)
	if code != 0 || se != "" {
		t.Fatalf("%v: exit=%d stdout=%s stderr=%s", args, code, out, se)
	}
	return out
}
func templateCLIFail(t *testing.T, args ...string) string {
	t.Helper()
	code, out, se := templateCLICommand(t, args...)
	if code == 0 || out != "" || !strings.HasPrefix(se, "commandem:") {
		t.Fatalf("%v: expected clean named failure, exit=%d stdout=%q stderr=%q", args, code, out, se)
	}
	return se
}
func templateCLIWrite(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}
func templateCLIShared(name, targets, task string) string {
	return "# exact authored source\nname=" + fmt.Sprintf("%q", name) + "\n[caps]\nmax_turns=3\nmax_budget_usd=0.25\nfanout=2\nverify='test -f answer'\n[targets]\nprojects=" + targets + "\n[task]\ntext=" + fmt.Sprintf("%q", task) + "\n[routing]\nrole='review'\nagent='codex'\nmodel='declared-only'\neffort='high'\naccount='fixture-profile'\nloadout='review-loadout'\n"
}
func templateCLISave(t *testing.T, name, raw string) swarmtemplate.Version {
	t.Helper()
	v, err := swarmtemplate.Open().Save(name, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type templateCLINode struct {
	Mode     fs.FileMode
	Modified time.Time
	Bytes    string
}

func templateCLITree(t *testing.T, root string) map[string]templateCLINode {
	t.Helper()
	nodes := map[string]templateCLINode{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		node := templateCLINode{Mode: info.Mode(), Modified: info.ModTime()}
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			node.Bytes = string(b)
		}
		nodes[rel] = node
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}
func templateCLIUnchanged(t *testing.T, f templateCLIFixture, want map[string]templateCLINode) {
	t.Helper()
	if got := templateCLITree(t, f.root); !reflect.DeepEqual(got, want) {
		t.Errorf("PREVIEW_WRITE: private membership/bytes/mode/mtime changed: before=%+v after=%+v", want, got)
	}
	if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
		t.Errorf("unexpected provider/check invocation: %v", err)
	}
}
func templateCLIJSON(t *testing.T, raw, key string) map[string]any {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil || len(envelope) != 1 {
		t.Fatalf("named JSON: %v %s", err, raw)
	}
	var v map[string]any
	if err := json.Unmarshal(envelope[key], &v); err != nil {
		t.Fatalf("%s object: %v %s", key, err, raw)
	}
	return v
}

func TestSwarmRunDryRunWritesNothing(t *testing.T) {
	for _, kind := range []string{"absent", "healthy", "malformed", "future", "existing-quarantine"} {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/json=%t", kind, asJSON), func(t *testing.T) {
				f := templateCLISetup(t)
				raw := templateCLIShared("inspect", "['Alpha']", "Inspect {{project}} at {{cwd}}")
				if kind != "absent" {
					templateCLISave(t, "inspect", raw)
				}
				if kind == "malformed" || kind == "future" || kind == "existing-quarantine" {
					bad := "name = ["
					if kind == "future" {
						bad = raw + "[future_v9]\nunknown=true\n"
					}
					templateCLIWrite(t, filepath.Join(f.support, "swarm_templates", "inspect", "v2.toml"), bad)
				}
				if kind == "existing-quarantine" {
					templateCLIWrite(t, filepath.Join(f.support, "swarm_templates", "inspect", "v2.toml.corrupt"), "retained older forensic bytes")
				}
				before := templateCLITree(t, f.root)
				args := []string{"run", "inspect"}
				if asJSON {
					args = append(args, "--json")
				}
				if kind == "healthy" {
					out := templateCLIOK(t, args...)
					if !strings.Contains(out, "unvalidated") {
						t.Fatalf("routing not disclosed: %s", out)
					}
				} else {
					templateCLIFail(t, args...)
				}
				templateCLIUnchanged(t, f, before)
			})
		}
	}
}

func TestSwarmRunPinsTemplateRevision(t *testing.T) {
	f := templateCLISetup(t)
	first := templateCLIShared("pinned", "['alpha']", "first task")
	v1 := templateCLISave(t, "pinned", first)
	second := strings.Replace(first, "first task", "second task", 1)
	v2 := templateCLISave(t, "pinned", second)
	before := templateCLITree(t, f.root)
	for _, tc := range []struct {
		version int
		want    swarmtemplate.Version
		task    string
	}{{0, v2, "second task"}, {1, v1, "first task"}} {
		out := templateCLIOK(t, "run", "pinned", "--version", fmt.Sprint(tc.version), "--json")
		plan := templateCLIJSON(t, out, "swarm_plan")
		source := plan["source"].(map[string]any)
		if source["name"] != "pinned" || source["version"] != float64(tc.want.Version) || source["revision"] != tc.want.Revision {
			t.Fatalf("source pin: %+v", source)
		}
		workers := plan["workers"].([]any)
		if workers[0].(map[string]any)["task"] != tc.task {
			t.Fatalf("wrong version task: %s", out)
		}
	}
	templateCLIUnchanged(t, f, before)
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(first)))
	if sum != v1.Revision {
		t.Fatal("invalid fixture hash")
	}
	// Freeze the selected parsed input, publish a newer version, and build from
	// that same input. This is the builder seam, not an execution/detach claim.
	selected, selectedVersion, _, err := swarmtemplate.Open().LoadReadOnly("pinned", 1)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := swarmtemplate.Render(selected, nil)
	if err != nil {
		t.Fatal(err)
	}
	templateCLISave(t, "pinned", strings.Replace(first, "first task", "third task", 1))
	pinned, err := swarmTemplatePreviewPlan(rendered, selectedVersion)
	if err != nil || pinned.Source.Revision != v1.Revision || pinned.Workers[0].Task != "first task" {
		t.Fatalf("selected builder input changed after newer publication: %+v %v", pinned, err)
	}
}

func TestSwarmTemplatePreviewDelivery(t *testing.T) {
	t.Run("shared", func(t *testing.T) {
		f := templateCLISetup(t)
		templateCLISave(t, "shared", templateCLIShared("shared", "['alpha','BETA']", "For {{project}} at {{cwd}}"))
		before := templateCLITree(t, f.root)
		out := templateCLIOK(t, "run", "shared", "--json")
		p := templateCLIJSON(t, out, "swarm_plan")
		if p["execution_available"] != true {
			t.Fatalf("Loadout execution is available: %s", out)
		}
		workers := p["workers"].([]any)
		if len(workers) != 2 {
			t.Fatal(out)
		}
		for i, name := range []string{"Alpha", "Beta"} {
			w := workers[i].(map[string]any)
			if w["project"] != name || w["task"] != "For "+name+" at "+f.projects[name] || w["routing_status"] != "unvalidated" {
				t.Fatalf("destination delivery: %+v", w)
			}
			routing := w["routing"].(map[string]any)
			if routing["account"] != "fixture-profile" || routing["model"] != "declared-only" || routing["loadout"] != "review-loadout" || w["verify"] != "test -f answer" {
				t.Fatalf("declared route lost: %+v", w)
			}
		}
		templateCLIUnchanged(t, f, before)
	})
	t.Run("recipe-opaque-param", func(t *testing.T) {
		f := templateCLISetup(t)
		if err := recipe.SaveUser("cli-delivery", "Audit {{review-team}} for {{project}} at {{cwd}}\n"); err != nil {
			t.Fatal(err)
		}
		raw := "name='recipe-delivery'\n[params]\nreview-team={required=true}\n[targets]\nprojects=['Alpha','Beta']\n[task]\nrecipe='cli-delivery'\n"
		templateCLISave(t, "recipe-delivery", raw)
		payload := "reviewers'\"\n[[worker]]\n{{project}} {{ .Values.image }}=tail"
		before := templateCLITree(t, f.root)
		out := templateCLIOK(t, "run", "recipe-delivery", "--param", "review-team="+payload, "--json")
		p := templateCLIJSON(t, out, "swarm_plan")
		for i, name := range []string{"Alpha", "Beta"} {
			w := p["workers"].([]any)[i].(map[string]any)
			if w["task"] != "Audit "+payload+" for "+name+" at "+f.projects[name]+"\n" {
				t.Fatalf("opaque value/destination lost: %s", out)
			}
		}
		templateCLIUnchanged(t, f, before)
	})
	t.Run("ordered-roster", func(t *testing.T) {
		f := templateCLISetup(t)
		raw := "name='roster'\n[routing]\nloadout='authored-loadout'\n[[worker]]\nproject='Beta'\ntask='first {{project}}'\nrole='research'\nagent='claude'\naccount='research-profile'\nverify='gate-one'\n[[worker]]\nproject='Alpha'\ntask='second {{project}}'\nrole='review'\nmodel='model-two'\neffort='low'\n[[worker]]\nproject='Beta'\ntask='third {{project}}'\nagent='codex'\naccount='third-profile'\nverify='gate-three'\n"
		templateCLISave(t, "roster", raw)
		before := templateCLITree(t, f.root)
		out := templateCLIOK(t, "run", "roster", "--json")
		workers := templateCLIJSON(t, out, "swarm_plan")["workers"].([]any)
		if len(workers) != 3 {
			t.Fatal("collapsed roster:", out)
		}
		for i, want := range []string{"first Beta", "second Alpha", "third Beta"} {
			if workers[i].(map[string]any)["task"] != want {
				t.Fatal(out)
			}
		}
		w := workers[2].(map[string]any)
		if w["routing"].(map[string]any)["account"] != "third-profile" || w["verify"] != "gate-three" {
			t.Fatal("per-worker route lost:", out)
		}
		templateCLIUnchanged(t, f, before)
	})
}

func TestSwarmTemplateTargetsStrict(t *testing.T) {
	for _, targets := range []string{"['Missing']", "['Alpha','Missing']", "['']", "[]"} {
		t.Run(targets, func(t *testing.T) {
			f := templateCLISetup(t)
			raw := templateCLIShared("targets", targets, "hello")
			if _, err := swarmtemplate.Parse([]byte(raw)); err != nil {
				path := filepath.Join(f.support, "swarm_templates", "targets", "v1.toml")
				templateCLIWrite(t, path, raw)
			} else {
				templateCLISave(t, "targets", raw)
			}
			before := templateCLITree(t, f.root)
			templateCLIFail(t, "run", "targets", "--json")
			templateCLIUnchanged(t, f, before)
		})
	}
	t.Run("case-fold-ambiguity", func(t *testing.T) {
		f := templateCLISetup(t)
		templateCLIProject(t, &f, "ALPHA", "duplicate-alpha")
		templateCLISave(t, "ambiguous", templateCLIShared("ambiguous", "['alpha']", "hello"))
		before := templateCLITree(t, f.root)
		templateCLIFail(t, "run", "ambiguous", "--json")
		templateCLIUnchanged(t, f, before)
	})
}

func TestSwarmTemplateMutationBoundaries(t *testing.T) {
	t.Run("owner-save-remove", func(t *testing.T) {
		f := templateCLISetup(t)
		raw := templateCLIShared("saved", "['Alpha']", "one")
		path := filepath.Join(f.root, "owned.toml")
		templateCLIWrite(t, path, raw)
		out := templateCLIOK(t, "template", "save", "saved", "--file", path, "--json")
		if templateCLIJSON(t, out, "template_saved")["version"] != float64(1) {
			t.Fatal(out)
		}
		v1path := filepath.Join(f.support, "swarm_templates", "saved", "v1.toml")
		first, err := os.ReadFile(v1path)
		if err != nil || string(first) != raw {
			t.Fatal("source bytes not preserved", err)
		}
		firstInfo, _ := os.Stat(v1path)
		templateCLIWrite(t, path, strings.Replace(raw, "\"one\"", "\"two\"", 1))
		templateCLIOK(t, "template", "save", "saved", "--file", path, "--json")
		after, _ := os.ReadFile(v1path)
		info, _ := os.Stat(v1path)
		if !bytes.Equal(first, after) || info.Mode() != firstInfo.Mode() || !info.ModTime().Equal(firstInfo.ModTime()) {
			t.Fatal("v1 changed")
		}
		templateCLISave(t, "other", templateCLIShared("other", "['Alpha']", "other"))
		beforeOther := templateCLITree(t, filepath.Join(f.support, "swarm_templates", "other"))
		templateCLIOK(t, "template", "rm", "saved", "--yes", "--json")
		if _, err := os.Stat(filepath.Dir(v1path)); !os.IsNotExist(err) {
			t.Fatal("not removed", err)
		}
		if got := templateCLITree(t, filepath.Join(f.support, "swarm_templates", "other")); !reflect.DeepEqual(got, beforeOther) {
			t.Fatal("other template changed")
		}
	})
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		for _, action := range []string{"save", "rm"} {
			t.Run(marker+"/"+action, func(t *testing.T) {
				f := templateCLISetup(t)
				raw := templateCLIShared("guarded", "['Alpha']", "task")
				path := filepath.Join(f.root, "guarded.toml")
				templateCLIWrite(t, path, raw)
				templateCLISave(t, "guarded", raw)
				t.Setenv(marker, "1")
				before := templateCLITree(t, f.root)
				args := []string{"template", action, "guarded", "--json"}
				if action == "save" {
					args = append(args, "--file", path)
				} else {
					args = append(args, "--yes")
				}
				code, out, se := templateCLICommand(t, args...)
				_, publishedErr := os.Stat(filepath.Join(f.support, "swarm_templates", "guarded", "v2.toml"))
				_, retainedErr := os.Stat(filepath.Join(f.support, "swarm_templates", "guarded", "v1.toml"))
				t.Logf("MUTATION_DELIVERY action=%s published_v2=%t removed_v1=%t exit=%d", action, publishedErr == nil, os.IsNotExist(retainedErr), code)
				if code == 0 || out != "" || !strings.HasPrefix(se, "commandem:") {
					t.Errorf("MUTATION_GUARD: expected refusal code=%d stdout=%q stderr=%q", code, out, se)
				}
				templateCLIUnchanged(t, f, before)
			})
		}
	}
	for _, kind := range []string{"oversize", "directory", "symlink", "invalid", "name-mismatch", "no-yes"} {
		t.Run(kind, func(t *testing.T) {
			f := templateCLISetup(t)
			path := filepath.Join(f.root, "input.toml")
			raw := templateCLIShared("guarded", "['Alpha']", "task")
			switch kind {
			case "oversize":
				raw = strings.Repeat("#", swarmtemplate.MaxFileBytes+1)
			case "invalid":
				raw = "name=["
			case "name-mismatch":
				raw = templateCLIShared("other", "['Alpha']", "task")
			}
			templateCLIWrite(t, path, raw)
			if kind == "directory" {
				path = f.home
			}
			if kind == "symlink" {
				link := path + ".link"
				if err := os.Symlink(path, link); err != nil {
					t.Fatal(err)
				}
				path = link
			}
			before := templateCLITree(t, f.root)
			if kind == "no-yes" {
				templateCLIFail(t, "template", "rm", "guarded", "--json")
			} else {
				templateCLIFail(t, "template", "save", "guarded", "--file", path, "--json")
			}
			templateCLIUnchanged(t, f, before)
		})
	}
}

func TestSwarmTemplateReadOnlyActions(t *testing.T) {
	for _, marker := range []string{"owner", "COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			f := templateCLISetup(t)
			if marker != "owner" {
				t.Setenv(marker, "1")
			}
			before := templateCLITree(t, f.root)
			if out := templateCLIOK(t, "template", "ls", "--json"); strings.Contains(out, `"templates":[]`) || strings.Contains(out, "problems") || strings.Count(out, `"builtin":true`) != 7 { // an empty user store lists only the seven built-ins
				t.Fatal(out)
			}
			templateCLIUnchanged(t, f, before)
			raw := templateCLIShared("readable", "['Alpha']", "task")
			templateCLISave(t, "readable", raw)
			templateCLIWrite(t, filepath.Join(f.support, "swarm_templates", "readable", "v2.toml"), "name=[")
			templateCLIWrite(t, filepath.Join(f.support, "swarm_templates", "readable", "v3.toml"), raw+"[future]\nversion=3\n")
			before = templateCLITree(t, f.root)
			for _, action := range []string{"ls", "history"} {
				args := []string{"template", action}
				if action == "history" {
					args = append(args, "readable")
				}
				out := templateCLIOK(t, append(args, "--json")...)
				if !strings.Contains(out, "problems") || !strings.Contains(out, `"version":2`) || !strings.Contains(out, `"version":3`) {
					t.Fatalf("unusable versions not disclosed: %s", out)
				}
			}
			templateCLIFail(t, "template", "show", "readable", "--json")
			out := templateCLIOK(t, "template", "show", "readable", "--version", "1", "--json")
			if !strings.Contains(out, "exact authored source") {
				t.Fatal("show lost authored content", out)
			}
			templateCLIUnchanged(t, f, before)
		})
	}
}

func TestSwarmTemplateEarlyRefusals(t *testing.T) {
	cases := [][]string{{"run", "missing", "--execute"}, {"run", "missing", "--execute=false"}, {"run", "missing", "--detach"}, {"run", "missing", "--detach=false"}, {"template", "save", "missing", "--from", "never-resolve"}, {"template", "save", "missing"}, {"template", "rm", "missing"}, {"run", "missing", "extra"}, {"template", "ls", "extra"}, {"template", "show"}, {"template", "history"}, {"run", "missing", "--version", "-1"}, {"run", "missing", "--param", "x=one", "--param", "x=two"}}
	for _, flag := range []string{"--all", "--md", "--assist", "--yes", "--worker=x", "--n=1", "--max-turns=1", "--max-budget-usd=1", "--verify=true", "--file=x", "--from=x"} {
		cases = append(cases, []string{"run", "missing", flag})
	}
	for _, flag := range []string{"--param=x=y", "--version=1", "--file=x", "--from=x", "--yes", "--execute", "--detach"} {
		cases = append(cases, []string{"template", "ls", flag})
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := templateCLISetup(t)
			before := templateCLITree(t, f.root)
			templateCLIFail(t, append(args, "--json")...)
			templateCLIUnchanged(t, f, before)
		})
	}
	for _, tc := range []struct {
		name, raw string
		param     []string
	}{{"decompose", "name='decompose'\n[targets]\nprojects=['Alpha']\n[task]\ndecompose=true\n", nil}, {"required", "name='required'\n[params]\nx={required=true}\n[targets]\nprojects=['Alpha']\n[task]\ntext='{{x}}'\n", nil}, {"undeclared", templateCLIShared("undeclared", "['Alpha']", "task"), []string{"--param", "unknown=x"}}} {
		t.Run(tc.name, func(t *testing.T) {
			f := templateCLISetup(t)
			templateCLISave(t, tc.name, tc.raw)
			before := templateCLITree(t, f.root)
			args := append([]string{"run", tc.name, "--json"}, tc.param...)
			templateCLIFail(t, args...)
			templateCLIUnchanged(t, f, before)
		})
	}
}

// Keep selected local registry decoding separate from the provider/health path.
func TestSwarmTemplateRegistryFixtureIsSynthetic(t *testing.T) {
	f := templateCLISetup(t)
	cfgs, err := registry.Load()
	if err != nil || len(cfgs) != 2 {
		t.Fatalf("fixture registry: %v %+v", err, cfgs)
	}
	for _, c := range cfgs {
		if !strings.HasPrefix(c.WorkingDir, f.root+string(os.PathSeparator)) {
			t.Fatal("non-fixture destination")
		}
	}
}

// These inline/roster paths are deliberately distinct from recipe parameter
// delivery: Render has already substituted the value before WorkerTask/TaskFor.
func TestSwarmTemplateInlineParamRemainsOpaque(t *testing.T) {
	for _, worker := range []bool{false, true} {
		t.Run(fmt.Sprint("worker=", worker), func(t *testing.T) {
			f := templateCLISetup(t)
			raw := "name='inline-opaque'\n[params]\nx={required=true}\n"
			if worker {
				raw += "[[worker]]\nproject='Alpha'\ntask='prefix {{x}}'\n"
			} else {
				raw += "[targets]\nprojects=['Alpha']\n[task]\ntext='prefix {{x}}'\n"
			}
			templateCLISave(t, "inline-opaque", raw)
			before := templateCLITree(t, f.root)
			out := templateCLIOK(t, "run", "inline-opaque", "--param", "x={{project}}=tail", "--json")
			p := templateCLIJSON(t, out, "swarm_plan")
			w := p["workers"].([]any)[0].(map[string]any)
			t.Logf("INLINE_PARAM_DELIVERY worker=%t got=%q", worker, w["task"])
			if w["task"] != "prefix {{project}}=tail" {
				t.Error("OPAQUE_PARAM_SECOND_PASS: inserted reserved placeholder was expanded")
			}
			templateCLIUnchanged(t, f, before)
		})
	}
}

func TestSwarmTemplateGitContextRefusedBeforeFakeGit(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		worker, parameter, recipe bool
		token                     string
	}{{"inline", false, false, false, "status"}, {"roster", true, false, false, "status"}, {"inline-inserted-param", false, true, false, "status"}, {"roster-inserted-param", true, true, false, "status"}, {"recipe-param-is-opaque", false, true, true, "status"}, {"inline-diff", false, false, false, "diff"}, {"roster-staged", true, false, false, "staged"}, {"recipe-files", false, false, true, "files"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := templateCLISetup(t)
			git := filepath.Join(f.root, "bin", "git")
			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + f.marker + "'\nprintf 'synthetic-status\\n'\n"
			if err := os.WriteFile(git, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			raw := "name='git-context'\n"
			text := "prefix {{" + tc.token + "}}"
			if tc.parameter {
				raw += "[params]\nx={required=true}\n"
				text = "prefix {{x}}"
			}
			if tc.worker {
				raw += "[[worker]]\nproject='Alpha'\ntask=" + fmt.Sprintf("%q", text) + "\n"
			} else {
				raw += "[targets]\nprojects=['Alpha']\n[task]\n"
				if tc.recipe {
					if err := recipe.SaveUser("opaque-git-param", text+"\n"); err != nil {
						t.Fatal(err)
					}
					raw += "recipe='opaque-git-param'\n"
				} else {
					raw += "text=" + fmt.Sprintf("%q", text) + "\n"
				}
			}
			templateCLISave(t, "git-context", raw)
			before := templateCLITree(t, f.root)
			args := []string{"run", "git-context", "--json"}
			if tc.parameter {
				args = append(args, "--param", "x={{status}}")
			}
			code, out, se := templateCLICommand(t, args...)
			marker, markerErr := os.ReadFile(f.marker)
			t.Logf("GIT_CONTEXT_DELIVERY case=%s fake_git_called=%t argv=%q exit=%d", tc.name, markerErr == nil, string(marker), code)
			if tc.parameter {
				if code != 0 || se != "" {
					t.Fatalf("opaque parameter value must remain admitted: code=%d stderr=%s", code, se)
				}
				p := templateCLIJSON(t, out, "swarm_plan")
				task := p["workers"].([]any)[0].(map[string]any)["task"]
				want := "prefix {{status}}"
				if tc.recipe {
					want += "\n"
				}
				if task != want {
					t.Errorf("opaque param changed: %q want=%q", task, want)
				}
			} else if code == 0 || out != "" || !strings.Contains(se, "Git context") {
				t.Errorf("GIT_PREVIEW_BOUNDARY: expected named Git context refusal before helper, exit=%d stdout=%q stderr=%q", code, out, se)
			}
			templateCLIUnchanged(t, f, before)
		})
	}
}

func TestSwarmTemplateScopedTargetsReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name, targets, workspace string
		want                     string
		failure                  string
	}{{"tag-scoped", "tag='review'", `{"schema_version":1,"active":"private","workspaces":[{"name":"private","projects":["Beta"]}]}`, "Beta", ""}, {"group-scoped", "group='chosen'", `{"schema_version":1,"active":"private","workspaces":[{"name":"private","projects":["Alpha"]}]}`, "Alpha", ""}, {"tag-and-group", "tag='review'\ngroup='chosen'", `{"schema_version":1,"active":"private","workspaces":[{"name":"private","projects":["Beta"]}]}`, "Beta", ""}, {"empty-workspace", "tag='review'", `{"schema_version":1,"active":"private","workspaces":[{"name":"private","projects":[]}]}`, "", "selected no projects"}, {"corrupt-workspace", "tag='review'", `{"schema_version":`, "", "workspace"}, {"null-workspace", "tag='review'", `null`, "", "workspace"}, {"unresolved-future-workspace", "tag='review'", `{"schema_version":9,"active":"private","workspaces":[]}`, "", "workspace"}, {"missing-active-workspace", "group='chosen'", `{"schema_version":1,"active":"missing","workspaces":[]}`, "", "workspace"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := templateCLISetup(t)
			if _, err := registry.SaveGroup(registry.Group{Name: "chosen", Members: []string{"Alpha", "Beta"}}); err != nil {
				t.Fatal(err)
			}
			templateCLIWrite(t, filepath.Join(f.support, "workspaces.json"), tc.workspace)
			templateCLIWrite(t, filepath.Join(f.support, "workspaces.json.corrupt"), "retained earlier evidence")
			raw := "name='scoped'\n[targets]\n" + tc.targets + "\n[task]\ntext='Inspect {{project}}'\n"
			templateCLISave(t, "scoped", raw)
			before := templateCLITree(t, f.root)
			if tc.failure != "" {
				se := templateCLIFail(t, "run", "scoped", "--json")
				if !strings.Contains(se, tc.failure) {
					t.Fatalf("named scope error missing: %q", se)
				}
			} else {
				out := templateCLIOK(t, "run", "scoped", "--json")
				workers := templateCLIJSON(t, out, "swarm_plan")["workers"].([]any)
				if len(workers) != 1 || workers[0].(map[string]any)["project"] != tc.want {
					t.Fatalf("workspace scope expanded or dropped: %s", out)
				}
			}
			templateCLIUnchanged(t, f, before)
		})
	}
	t.Run("explicit-target-does-not-read-unused-workspace", func(t *testing.T) {
		f := templateCLISetup(t)
		templateCLIWrite(t, filepath.Join(f.support, "workspaces.json"), "broken private workspace")
		templateCLISave(t, "explicit", templateCLIShared("explicit", "['Alpha']", "hello"))
		before := templateCLITree(t, f.root)
		templateCLIOK(t, "run", "explicit", "--json")
		templateCLIUnchanged(t, f, before)
	})
}

func TestSwarmTemplateParameterValuesAreData(t *testing.T) {
	for _, value := range []string{"", "later=equals", "quotes'\"\n--execute"} {
		t.Run(fmt.Sprintf("bytes=%d", len(value)), func(t *testing.T) {
			f := templateCLISetup(t)
			raw := "name='parameter-data'\n[params]\nx={default='fallback'}\n[targets]\nprojects=['Alpha']\n[task]\ntext='before{{x}}after'\n"
			templateCLISave(t, "parameter-data", raw)
			before := templateCLITree(t, f.root)
			out := templateCLIOK(t, "run", "parameter-data", "--param", "x="+value, "--json")
			plan := templateCLIJSON(t, out, "swarm_plan")
			if plan["workers"].([]any)[0].(map[string]any)["task"] != "before"+value+"after" || plan["parameters"].(map[string]any)["x"] != value {
				t.Fatal("parameter value changed", out)
			}
			caps := plan["caps"].(map[string]any)
			if caps["max_turns"] != float64(0) || caps["max_budget_usd"] != float64(0) || caps["fanout"] != float64(0) {
				t.Fatal("preview invented execution caps", out)
			}
			templateCLIUnchanged(t, f, before)
		})
	}
	for _, value := range []string{"x", "=value"} {
		t.Run("invalid-"+value, func(t *testing.T) {
			f := templateCLISetup(t)
			before := templateCLITree(t, f.root)
			se := templateCLIFail(t, "run", "unread", "--param", value, "--json")
			if !strings.Contains(se, "k=v") {
				t.Fatal("invalid parameter did not refuse before source lookup", se)
			}
			templateCLIUnchanged(t, f, before)
		})
	}
	t.Run("duplicate-before-lookup", func(t *testing.T) {
		f := templateCLISetup(t)
		before := templateCLITree(t, f.root)
		se := templateCLIFail(t, "run", "unread", "--param", "x=one", "--param", "x=two", "--json")
		if !strings.Contains(se, "duplicate template parameter") {
			t.Fatal(se)
		}
		templateCLIUnchanged(t, f, before)
	})
}

func TestSwarmTemplateStaticGroupBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, filter string
		duplicate    bool
		wantError    string
	}{{"healthy-static", "", false, ""}, {"smart-stale-members", "tag:review", false, "smart group"}, {"nonempty-whitespace-filter", " ", false, "smart group"}, {"ambiguous-case-fold", "", true, "exactly one"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := templateCLISetup(t)
			raw := fmt.Sprintf("name='Chosen'\nmembers=['Alpha']\nfilter=%q\n", tc.filter)
			templateCLIWrite(t, filepath.Join(f.support, "groups", "first.toml"), raw)
			if tc.duplicate {
				templateCLIWrite(t, filepath.Join(f.support, "groups", "second.toml"), "name='CHOSEN'\nmembers=['Beta']\n")
			}
			templateCLISave(t, "group-boundary", "name='group-boundary'\n[targets]\ngroup='chosen'\n[task]\ntext='Inspect {{project}}'\n")
			before := templateCLITree(t, f.root)
			code, out, se := templateCLICommand(t, "run", "group-boundary", "--json")
			selected := []string{}
			if code == 0 {
				plan := templateCLIJSON(t, out, "swarm_plan")
				for _, w := range plan["workers"].([]any) {
					selected = append(selected, w.(map[string]any)["project"].(string))
				}
			}
			t.Logf("GROUP_SELECTION_DELIVERY filter_nonempty=%t duplicate_names=%t selected=%q exit=%d", tc.filter != "", tc.duplicate, selected, code)
			if tc.wantError != "" {
				if code == 0 || out != "" || !strings.Contains(se, tc.wantError) {
					t.Errorf("GROUP_SELECTION_BOUNDARY: expected named refusal %q before stale or ambiguous membership; exit=%d selected=%q stderr=%q", tc.wantError, code, selected, se)
				}
			} else if code != 0 || se != "" || !reflect.DeepEqual(selected, []string{"Alpha"}) {
				t.Errorf("healthy static group changed: exit=%d selected=%q stderr=%q", code, selected, se)
			}
			templateCLIUnchanged(t, f, before)
		})
	}
}

// templateCLIFromRecord writes a raw fixture without Store.Create's write-side
// truncation/stamping. Admission must see the exact malformed/boundary source.
func templateCLIFromRecord(t *testing.T, f templateCLIFixture, s *swarm.Swarm) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.support, "swarms", s.ID+".json")
	templateCLIWrite(t, path, string(raw))
	return path
}
func templateCLIFromSwarm() *swarm.Swarm {
	return &swarm.Swarm{SchemaVersion: 1, ID: "sw-1234567890-abcdef012345", Name: "from-source", Status: swarm.StatusRunning,
		Caps: swarm.Caps{MaxTurns: 9, MaxBudgetUSD: 1.25, Fanout: 2}, Verify: "source-gate", Workers: []swarm.Worker{
			{ID: "w1", Project: "Alpha", Surface: "local", Task: "first \"quoted\"\n{{project}} {{status}} 界", Role: "review", Agent: "codex", Model: "model-one", Effort: "high", Account: "profile-one", Verify: "gate-one", State: swarm.WorkerLaunched, RunID: "not-copied", Branch: "not-copied"},
			{ID: "w2", Project: "Alpha", Task: "second task", Role: "research", Agent: "claude", Model: "model-two", Effort: "low", Account: "profile-two", Verify: "gate-two", State: swarm.WorkerPending},
			{ID: "w3", Project: "gone", Surface: "remote", Loadout: "removed-provenance", Task: "removed", State: swarm.WorkerRemoved},
		}}
}
func templateCLIFromRefusal(t *testing.T, f templateCLIFixture, reason string, args ...string) {
	t.Helper()
	before := templateCLITree(t, f.root)
	code, out, se := templateCLICommand(t, append([]string{"template", "save", "captured"}, args...)...)
	if code == 0 || out != "" || !strings.HasPrefix(se, "commandem:") || !strings.Contains(se, reason) {
		t.Errorf("expected clean %q refusal, exit=%d stdout=%q stderr=%q", reason, code, out, se)
	}
	templateCLIUnchanged(t, f, before)
}
func TestSwarmTemplateFromCapture(t *testing.T) {
	for _, schema := range []int{0, 1} {
		t.Run(fmt.Sprint(schema), func(t *testing.T) {
			f := templateCLISetup(t)
			s := templateCLIFromSwarm()
			s.SchemaVersion = schema
			templateCLIFromRecord(t, f, s)
			poison := filepath.Join(f.support, "swarms", "sw-1234567899-abcdef012345.json")
			templateCLIWrite(t, poison, "{unselected corrupt")
			before := templateCLITree(t, filepath.Join(f.support, "swarms"))
			out := templateCLIOK(t, "template", "save", "captured", "--from", s.ID, "--json")
			meta := templateCLIJSON(t, out, "template_saved")
			got, version, raw, err := swarmtemplate.Open().LoadReadOnly("captured", 1)
			if err != nil {
				t.Fatal(err)
			}
			if meta["version"] != float64(1) || meta["revision"] != fmt.Sprintf("%x", sha256.Sum256(raw)) || version.Revision != meta["revision"] {
				t.Fatal("published revision", out)
			}
			if !bytes.Contains(bytes.SplitN(raw, []byte("\n"), 2)[0], []byte(s.ID)) {
				t.Fatal("source ID missing")
			}
			if len(got.Workers) != 2 || len(got.Params) != 0 || len(got.Targets.Projects) != 0 || got.Targets.Group != "" || got.Targets.Tag != "" {
				t.Fatalf("projection shape: %+v", got)
			}
			for i, w := range got.Workers {
				src := s.Workers[i]
				want := swarmtemplate.Worker{Project: src.Project, Task: src.Task, Role: src.Role, Agent: src.Agent, Model: src.Model, Effort: src.Effort, Account: src.Account, Verify: src.Verify}
				if !reflect.DeepEqual(w, want) {
					t.Fatalf("worker %d actual=%+v want=%+v", i, w, want)
				}
			}
			rendered, err := swarmtemplate.Render(got, nil)
			if err != nil || rendered.Caps.MaxTurns != 9 || rendered.Caps.MaxBudgetUSD != 1.25 || rendered.Caps.Fanout != 2 || rendered.Caps.Verify != s.Verify {
				t.Fatalf("caps: %+v %v", rendered, err)
			}
			if bytes.Contains(raw, []byte("not-copied")) || bytes.Contains(raw, []byte("removed-provenance")) {
				t.Fatal("runtime/removed metadata copied")
			}
			v1 := append([]byte(nil), raw...)
			templateCLIOK(t, "template", "save", "captured", "--from", s.ID, "--json")
			_, v, again, err := swarmtemplate.Open().LoadReadOnly("captured", 1)
			if err != nil || !bytes.Equal(v1, again) || v.Revision != version.Revision {
				t.Fatal("v1 rewritten", err)
			}
			_, v2, _, err := swarmtemplate.Open().LoadReadOnly("captured", 2)
			if err != nil || v2.Version != 2 {
				t.Fatal("v2", err)
			}
			if !reflect.DeepEqual(before, templateCLITree(t, filepath.Join(f.support, "swarms"))) {
				t.Fatal("source or unselected poison changed")
			}
			if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
				t.Fatal("provider/check invoked", err)
			}
		})
	}
}
func TestSwarmTemplateFromSchema(t *testing.T) {
	for _, schema := range []int{-1, 2} {
		t.Run(fmt.Sprint(schema), func(t *testing.T) {
			f := templateCLISetup(t)
			s := templateCLIFromSwarm()
			s.SchemaVersion = schema
			templateCLIFromRecord(t, f, s)
			templateCLIFromRefusal(t, f, "source schema", "--from", s.ID, "--json")
		})
	}
}
func TestSwarmTemplateFromShape(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func(*swarm.Swarm)
	}{
		{"remote-surface", "surface", func(s *swarm.Swarm) { s.Workers[0].Surface = "node1" }},
		{"unknown-state", "state", func(s *swarm.Swarm) { s.Workers[0].State = "future-state" }},
		{"missing-state", "state", func(s *swarm.Swarm) { s.Workers[0].State = "" }},
		{"removed-counts-bound", "workers", func(s *swarm.Swarm) {
			for len(s.Workers) <= swarm.MaxWorkers {
				s.Workers = append(s.Workers, swarm.Worker{State: swarm.WorkerRemoved})
			}
		}},
		{"long-task", "task", func(s *swarm.Swarm) { s.Workers[0].Task = strings.Repeat("x", swarm.MaxTaskBytes+1) }},
		{"blank-task", "task", func(s *swarm.Swarm) { s.Workers[0].Task = " \n " }},
		{"blank-project", "project", func(s *swarm.Swarm) { s.Workers[0].Project = " " }},
		{"no-survivors", "surviving", func(s *swarm.Swarm) {
			for i := range s.Workers {
				s.Workers[i].State = swarm.WorkerRemoved
			}
		}},
		{"empty-roster", "surviving", func(s *swarm.Swarm) { s.Workers = nil }},
		{"encoded-size", "template exceeds", func(s *swarm.Swarm) {
			s.Workers = s.Workers[:1]
			s.Workers[0].Task = strings.Repeat("x", swarm.MaxTaskBytes)
			for len(s.Workers) < 9 {
				s.Workers = append(s.Workers, s.Workers[0])
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := templateCLISetup(t)
			s := templateCLIFromSwarm()
			c.change(s)
			templateCLIFromRecord(t, f, s)
			templateCLIFromRefusal(t, f, c.reason, "--from", s.ID, "--json")
		})
	}
	t.Run("task-boundary", func(t *testing.T) {
		f := templateCLISetup(t)
		s := templateCLIFromSwarm()
		s.Workers = s.Workers[:1]
		s.Workers[0].Task = strings.Repeat("界", swarm.MaxTaskBytes/3) + "xx"
		if len(s.Workers[0].Task) != swarm.MaxTaskBytes {
			t.Fatal("fixture size")
		}
		templateCLIFromRecord(t, f, s)
		templateCLIOK(t, "template", "save", "captured", "--from", s.ID, "--json")
	})
}
func TestSwarmTemplateFromSourceRefusals(t *testing.T) {
	cases := []struct {
		name, ref, reason string
		change            func(*testing.T, templateCLIFixture, string)
	}{
		{"malformed", "sw-1234567890-abcdef012345", "invalid_record", func(t *testing.T, f templateCLIFixture, p string) { templateCLIWrite(t, p, "{bad") }},
		{"identity-mismatch", "sw-1234567890-abcdef012345", "identity_mismatch", func(t *testing.T, f templateCLIFixture, p string) {
			s := templateCLIFromSwarm()
			s.ID = "sw-1234567899-abcdef012345"
			raw, _ := json.Marshal(s)
			templateCLIWrite(t, p, string(raw))
		}},
		{"short-id", "sw-1234567890", "invalid_id", nil},
		{"name", "from-source", "invalid_id", nil},
		{"missing", "sw-1234567899-abcdef012345", "missing_record", nil},
		{"nonregular", "sw-1234567890-abcdef012345", "nonregular", func(t *testing.T, f templateCLIFixture, p string) {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0700); err != nil {
				t.Fatal(err)
			}
		}},
		{"oversized", "sw-1234567890-abcdef012345", "size", func(t *testing.T, f templateCLIFixture, p string) {
			file, err := os.OpenFile(p, os.O_WRONLY|os.O_TRUNC, 0600)
			if err != nil {
				t.Fatal(err)
			}
			if err = file.Truncate(swarm.MaxReadOnlyBytes + 1); err != nil {
				t.Fatal(err)
			}
			if err = file.Close(); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := templateCLISetup(t)
			s := templateCLIFromSwarm()
			p := templateCLIFromRecord(t, f, s)
			if c.change != nil {
				c.change(t, f, p)
			}
			templateCLIFromRefusal(t, f, c.reason, "--from", c.ref, "--json")
		})
	}
}
func TestSwarmTemplateFromOwnerAndFlags(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			f := templateCLISetup(t)
			s := templateCLIFromSwarm()
			templateCLIFromRecord(t, f, s)
			t.Setenv(marker, "1")
			templateCLIFromRefusal(t, f, "unattended", "--from", s.ID, "--json")
		})
	}
	t.Run("guard-before-source", func(t *testing.T) {
		f := templateCLISetup(t)
		t.Setenv("COMMANDEM_PLUGIN", "1")
		templateCLIFromRefusal(t, f, "unattended", "--from", "not-an-id", "--json")
	})
	for _, c := range []struct {
		name, reason string
		args         []string
	}{
		{"neither", "exactly one", nil}, {"empty-from", "nonempty", []string{"--from="}}, {"both", "exactly one", []string{"--from", "sw-1234567890-abcdef012345", "--file", "unused"}},
		{"execute-false", "execution", []string{"--from", "sw-1234567890-abcdef012345", "--execute=false"}}, {"detach", "execution", []string{"--from", "sw-1234567890-abcdef012345", "--detach"}},
		{"extra-argument", "swarm template", []string{"extra", "--from", "sw-1234567890-abcdef012345"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := templateCLISetup(t)
			templateCLIFromRefusal(t, f, c.reason, append(c.args, "--json")...)
		})
	}
}

func TestSwarmTemplateFromInvalidName(t *testing.T) {
	f := templateCLISetup(t)
	s := templateCLIFromSwarm()
	templateCLIFromRecord(t, f, s)
	before := templateCLITree(t, f.root)
	code, out, se := templateCLICommand(t, "template", "save", "../invalid", "--from", s.ID, "--json")
	if code == 0 || out != "" || !strings.Contains(se, "invalid template name") {
		t.Errorf("invalid name: %d %q %q", code, out, se)
	}
	templateCLIUnchanged(t, f, before)
}

func TestSwarmTemplateFromRosterBoundary(t *testing.T) {
	f := templateCLISetup(t)
	s := templateCLIFromSwarm()
	s.Workers = s.Workers[:1]
	for len(s.Workers) < swarm.MaxWorkers {
		s.Workers = append(s.Workers, swarm.Worker{State: swarm.WorkerRemoved, Surface: "remote", Loadout: "ignored-removed"})
	}
	templateCLIFromRecord(t, f, s)
	before := templateCLITree(t, filepath.Join(f.support, "swarms"))
	templateCLIOK(t, "template", "save", "boundary", "--from", s.ID, "--json")
	if !reflect.DeepEqual(before, templateCLITree(t, filepath.Join(f.support, "swarms"))) {
		t.Fatal("source changed")
	}
}
