package swarmtemplate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func readOnlyTaskPlan(t *testing.T, kind, key, value, text string) (*Template, *Plan) {
	t.Helper()
	raw := "name='readonly-task'\n[params]\n" + key + "={default=" + fmt.Sprintf("%q", value) + "}\n"
	if kind == "worker" {
		raw += "[[worker]]\nproject='Alpha'\ntask=" + fmt.Sprintf("%q", text) + "\n"
	} else {
		raw += "[targets]\nprojects=['Alpha']\n[task]\n"
		if kind == "recipe" {
			raw += "recipe='local-fixture'\n"
		} else {
			raw += "text=" + fmt.Sprintf("%q", text) + "\n"
		}
	}
	tpl, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tpl, p
}

func readOnlyTaskCall(p *Plan, kind, text string) (string, error) {
	if kind == "worker" {
		return p.WorkerTaskReadOnly(0, "Alpha", "/fixture/alpha")
	}
	return p.TaskForReadOnly("Alpha", "/fixture/alpha", func(string) (recipe.Recipe, error) { return recipe.Recipe{Template: text}, nil })
}

func readOnlyTaskGit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "calls")
	path := filepath.Join(dir, "git")
	data := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> '" + marker + "'\nprintf 'synthetic-git-context\\n'\n"
	if err := os.WriteFile(path, []byte(data), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return marker
}

func TestTemplateReadOnlyTaskOpaqueDelivery(t *testing.T) {
	for _, kind := range []string{"inline", "worker", "recipe"} {
		for _, key := range []string{"review_team", "review-team"} {
			for _, value := range []string{"{{project}}=tail", "{{cwd}}", "{{status}}", "reviewers'\"\n{{ .Values.image }}=tail", ""} {
				t.Run(kind+"/"+key+"/"+fmt.Sprintf("%q", value), func(t *testing.T) {
					marker := readOnlyTaskGit(t)
					text := "prefix {{" + key + "}} then {{project}} at {{cwd}} and {{" + key + "}}"
					_, p := readOnlyTaskPlan(t, kind, key, value, text)
					before, _ := json.Marshal(p)
					got, err := readOnlyTaskCall(p, kind, text)
					want := "prefix " + value + " then Alpha at /fixture/alpha and " + value
					if err != nil || got != want {
						t.Errorf("opaque task delivery got=%q want=%q error=%v", got, want, err)
					}
					if _, err := os.Stat(marker); !os.IsNotExist(err) {
						t.Error("opaque custom value invoked owned fake Git")
					}
					after, _ := json.Marshal(p)
					if string(before) != string(after) {
						t.Error("read-only delivery mutated public plan")
					}
				})
			}
		}
	}
}

func TestTemplateReadOnlyTaskRefusesActiveGitContext(t *testing.T) {
	for _, kind := range []string{"inline", "worker", "recipe"} {
		for _, token := range []string{"diff", "staged", "status", "files"} {
			t.Run(kind+"/"+token, func(t *testing.T) {
				marker := readOnlyTaskGit(t)
				text := "Inspect {{project}} {{" + token + "}}"
				_, p := readOnlyTaskPlan(t, kind, "audience", "reviewers", text)
				got, err := readOnlyTaskCall(p, kind, text)
				if err == nil || !strings.Contains(err.Error(), "Git context") || got != "" {
					t.Errorf("active Git context was admitted: got=%q error=%v", got, err)
				}
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Error("active source invoked owned fake Git")
				}
			})
		}
	}
}

func TestTemplateReadOnlyTaskProvenance(t *testing.T) {
	for _, kind := range []string{"nil", "manual", "json", "params", "task", "workers", "source-ref", "routing", "caps", "targets", "description", "name"} {
		t.Run(kind, func(t *testing.T) {
			_, p := readOnlyTaskPlan(t, "worker", "audience", "reviewers", "Audit {{audience}} in {{project}}")
			ref := swarm.TemplateRef{Name: "readonly-task", Version: 1, Revision: "fixture-revision"}
			// Bind a real source pin before Render, never mutate the admitted plan.
			tpl := parsed(t, "name='readonly-task'\n[params]\naudience={default='reviewers'}\n[[worker]]\nproject='Alpha'\ntask='Audit {{audience}} in {{project}}'\n")
			v := Version{Name: ref.Name, Version: ref.Version, Revision: ref.Revision}
			tpl.source = &v
			p, err := Render(tpl, nil)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "nil":
				p = nil
			case "manual":
				p = &Plan{Task: Task{Text: "manual"}}
			case "json":
				b, _ := json.Marshal(p)
				var decoded Plan
				if err := json.Unmarshal(b, &decoded); err != nil {
					t.Fatal(err)
				}
				p = &decoded
			case "params":
				p.Params["audience"] = "changed"
			case "task":
				p.Task.Text = "changed"
			case "workers":
				p.Workers[0].Task = "changed"
			case "source-ref":
				p.Template.Revision = "changed"
			case "routing":
				p.Routing.Model = "changed"
			case "caps":
				p.Caps.MaxTurns++
			case "targets":
				p.Targets.Projects = []string{"changed"}
			case "description":
				p.Description = "changed"
			case "name":
				p.Name = "changed"
			}
			calls := 0
			if task, err := p.TaskForReadOnly("Alpha", "/fixture", func(string) (recipe.Recipe, error) { calls++; return recipe.Recipe{Template: "must not run"}, nil }); err == nil || task != "" {
				t.Error("unproven plan admitted shared task")
			}
			if task, err := p.WorkerTaskReadOnly(0, "Alpha", "/fixture"); err == nil || task != "" {
				t.Error("unproven plan admitted worker task")
			}
			if calls != 0 {
				t.Error("unproven plan invoked recipe getter")
			}
		})
	}
}

func TestTemplateReadOnlyTaskSnapshotAndLegacyCompatibility(t *testing.T) {
	tpl, p := readOnlyTaskPlan(t, "inline", "audience", "{{project}}", "Audit {{audience}} in {{project}}")
	before, _ := json.Marshal(p)
	if !strings.Contains(string(before), `"text":"Audit {{project}} in {{project}}"`) || strings.Contains(string(before), "readOnly") {
		t.Fatalf("public Plan changed: %s", before)
	}
	tpl.Task.Text = "mutated original template"
	tpl.Params["audience"] = Param{Default: "mutated"}
	copyPlan := *p
	if got, err := copyPlan.TaskForReadOnly("Alpha", "/fixture", nil); err != nil || got != "Audit {{project}} in Alpha" {
		t.Fatalf("source was aliased or copied plan invalid: %q %v", got, err)
	}
	p.Task = Task{Text: "Fix {{project}}"}
	if got, err := p.TaskFor("Gamma", "/fixture", nil); err != nil || got != "Fix Gamma" {
		t.Fatalf("legacy mutable Plan changed: %q %v", got, err)
	}
	if _, err := p.TaskForReadOnly("Gamma", "/fixture", nil); err == nil {
		t.Fatal("read-only API used unsafe legacy fallback")
	}
	for _, kind := range []string{"inline", "worker"} {
		_, p := readOnlyTaskPlan(t, kind, "x", "v", "{{x}}")
		for _, i := range []int{-1, 9} {
			if _, err := p.WorkerTaskReadOnly(i, "A", ""); err == nil {
				t.Fatal("invalid worker index admitted")
			}
		}
	}
	_, p = readOnlyTaskPlan(t, "recipe", "x", "v", "unused")
	if _, err := p.TaskForReadOnly("A", "", nil); err == nil {
		t.Fatal("nil recipe getter admitted")
	}
}

func TestTemplateReadOnlyTaskPreservesPublicShapes(t *testing.T) {
	for _, worker := range []bool{false, true} {
		kind := "inline"
		if worker {
			kind = "worker"
		}
		tpl, p := readOnlyTaskPlan(t, kind, "x", "v", "{{project}}")
		input := map[string]string{"x": "v"}
		original := map[string]string{"x": "v"}
		p, err := Render(tpl, input)
		if err != nil {
			t.Fatal(err)
		}
		input["x"] = "external change"
		if got, err := readOnlyTaskCall(p, kind, ""); err != nil || got != "Alpha" {
			t.Fatalf("params alias: %q %v", got, err)
		}
		if p.Params["x"] != original["x"] {
			t.Fatal("Render retained caller params alias")
		}
		frozen := p.taskSource.rendered
		if (p.Workers == nil) != (frozen.Workers == nil) || (p.Targets.Projects == nil) != (frozen.Targets.Projects == nil) || (p.Params == nil) != (frozen.Params == nil) {
			t.Fatal("snapshot changed nil/empty shape")
		}
		current := *p
		current.taskSource = nil
		if !reflect.DeepEqual(current, frozen) {
			t.Fatal("snapshot public fields differ")
		}
	}
}

func TestTemplateReadOnlyTaskInputAndBounds(t *testing.T) {
	tpl := parsed(t, "name='input'\n[params]\nx={default='{{status}}'}\n[targets]\nprojects=['Alpha']\n[task]\nrecipe='fixture'\ninput='brief {{x}}'\n")
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	marker := readOnlyTaskGit(t)
	got, err := p.TaskForReadOnly("Alpha", "/fixture", func(string) (recipe.Recipe, error) { return recipe.Recipe{Template: "In {{project}}: {{input}}"}, nil })
	if err != nil || got != "In Alpha: brief {{status}}" {
		t.Fatalf("input not opaque: %q %v", got, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("opaque input invoked Git")
	}
	_, p = readOnlyTaskPlan(t, "recipe", "x", "v", "unused")
	if _, err := p.TaskForReadOnly("A", "", func(string) (recipe.Recipe, error) {
		return recipe.Recipe{Template: strings.Repeat("x", swarm.MaxTaskBytes+1)}, nil
	}); err == nil {
		t.Fatal("oversized final task admitted")
	}
	if _, err := p.TaskForReadOnly("A", "", func(string) (recipe.Recipe, error) { return recipe.Recipe{Template: "{{undeclared}}"}, nil }); err == nil {
		t.Fatal("undeclared recipe token admitted")
	}
	decompose := parsed(t, "name='decompose'\n[targets]\nprojects=['Alpha']\n[task]\ndecompose=true\n")
	p, err = Render(decompose, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.TaskForReadOnly("A", "", nil); err == nil {
		t.Fatal("decompose source admitted")
	}
}

func TestTemplateReadOnlyTaskGetterMutation(t *testing.T) {
	for _, kind := range []string{"params", "input", "healthy", "getter-error"} {
		t.Run(kind, func(t *testing.T) {
			_, p := readOnlyTaskPlan(t, "recipe", "audience", "reviewers", "unused")
			marker := readOnlyTaskGit(t)
			calls := 0
			sentinel := errors.New("owned recipe getter failure")
			got, err := p.TaskForReadOnly("Alpha", "/fixture", func(string) (recipe.Recipe, error) {
				calls++
				if kind == "params" || kind == "getter-error" {
					p.Params["audience"] = "getter-mutated-value"
				}
				if kind == "input" {
					p.Task.Input = "getter-mutated-value"
					return recipe.Recipe{Template: "Audit {{input}}"}, nil
				}
				if kind == "getter-error" {
					return recipe.Recipe{}, sentinel
				}
				return recipe.Recipe{Template: "Audit {{audience}}"}, nil
			})
			if calls != 1 {
				t.Fatal("INVALID_GETTER_DELIVERY: getter was not called exactly once")
			}
			switch kind {
			case "params", "input":
				mutated := p.Params["audience"] == "getter-mutated-value" || p.Task.Input == "getter-mutated-value"
				if !mutated {
					t.Fatal("INVALID_GETTER_DELIVERY: requested mutation did not reach the Plan")
				}
				t.Logf("GETTER_DELIVERY calls=1 kind=%s mutation_observed=true returned_task=%q refused=%t", kind, got, err != nil)
				if err == nil || got != "" || !strings.Contains(err.Error(), "changed after Render") {
					t.Errorf("getter-mutated Plan falsely admitted: task=%q error=%v", got, err)
				}
			case "healthy":
				if err != nil || got != "Audit reviewers" {
					t.Fatalf("healthy getter changed: %q %v", got, err)
				}
			case "getter-error":
				if !errors.Is(err, sentinel) || got != "" {
					t.Fatalf("getter error was not preserved: %q %v", got, err)
				}
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("getter control invoked fake Git")
			}
		})
	}
}
