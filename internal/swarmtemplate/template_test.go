package swarmtemplate

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/swarm"
)

const sample = `name = "dep-audit"
description = "Dependency audit"
[params]
group = { required = true }
budget = { default = "8" }
[caps]
max_turns = 30
max_budget_usd = "{{budget}}"
fanout = 4
verify = "go build ./..."
[targets]
group = "{{group}}"
[task]
recipe = "audit-deps"
[routing]
role = "worker"
agent = "claude"
model = "sonnet"
effort = "medium"
account = "work"
loadout = "High Throughput"
`

func parsed(t *testing.T, data string) *Template {
	t.Helper()
	v, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTemplateParse(t *testing.T) {
	v := parsed(t, sample)
	if v.Name != "dep-audit" || v.Task.Recipe != "audit-deps" || v.Routing.Account != "work" || !v.Params["group"].Required {
		t.Fatalf("incorrect parse: %+v", v)
	}
	bad := []string{
		strings.Replace(sample, "dep-audit", "../escape", 1),
		"schedule = 'daily'\n" + sample,
		sample + "typo = true\n",
		strings.Replace(sample, "required = true", "required = true, typo = 1", 1),
		sample + "\n[[worker]]\nproject = 'a'\ntask = 'b'\n",
		strings.Replace(sample, "recipe = \"audit-deps\"", "recipe = 'audit-deps'\ntext = 'also'", 1),
		strings.Replace(sample, "recipe = \"audit-deps\"", "decompose = false", 1),
		strings.Replace(sample, "group = { required", "project = { required", 1),
		sample + strings.Repeat("#", 64<<10),
		"name='a'\n[[worker]]\nproject='p'\ntask='" + strings.Repeat("x", swarm.MaxTaskBytes+1) + "'",
		"name='a'\n" + strings.Repeat("[[worker]]\nproject='p'\ntask='t'\n", swarm.MaxWorkers+1),
	}
	for i, data := range bad {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			_, err := Parse([]byte(data))
			if err == nil {
				t.Fatal("accepted invalid template")
			}
			if i == 1 && !strings.Contains(err.Error(), "cannot self-start") {
				t.Fatal(err)
			}
		})
	}
}

func TestTemplateSaveNeverOverwrites(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	st := Open()
	first, err := st.Save("dep-audit", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.Save("dep-audit", []byte(sample+"# second\n"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || second.Version != 2 || first.Revision == second.Revision || first.Revision != fmt.Sprintf("%x", sha256.Sum256([]byte(sample))) {
		t.Fatalf("versions: %+v %+v", first, second)
	}
	_, v, data, err := st.Load("dep-audit", 1)
	if err != nil || !bytes.Equal(data, []byte(sample)) || v.Ref().Revision != first.Revision {
		t.Fatalf("v1 changed: %v", err)
	}
	loaded, v, _, err := st.Load("dep-audit", 0)
	if err != nil || v.Version != 2 {
		t.Fatalf("latest: %+v %v", v, err)
	}
	plan, err := Render(loaded, map[string]string{"group": "g"})
	if err != nil || plan.Template == nil || *plan.Template != second.Ref() {
		t.Fatalf("unpinned plan: %+v %v", plan, err)
	}
	// A pre-existing version, even with a gap, must never be replaced.
	path := filepath.Join(st.Dir(), "dep-audit", "v9.toml")
	if err := os.WriteFile(path, []byte(sample+"# manual\n"), 0600); err != nil {
		t.Fatal(err)
	}
	third, err := st.Save("dep-audit", []byte(sample))
	if err != nil || third.Version != 10 {
		t.Fatalf("gap: %+v %v", third, err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != sample+"# manual\n" {
		t.Fatal("clobbered existing version")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	history, _, err := st.History("dep-audit")
	if err != nil || len(history) != 12 {
		t.Fatalf("history: %d %v", len(history), err)
	}
	for _, version := range history {
		info, err := os.Stat(filepath.Join(st.Dir(), "dep-audit", fmt.Sprintf("v%d.toml", version.Version)))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("file permissions: %v", err)
		}
	}
	info, err := os.Stat(filepath.Join(st.Dir(), "dep-audit"))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("dir permissions: %v", err)
	}
	if _, err := st.Save("dep-audit", []byte("garbage")); err == nil {
		t.Fatal("stored invalid template")
	}
	if _, err := st.Save("other", []byte(sample)); err == nil {
		t.Fatal("accepted mismatched name")
	}
	for _, name := range []string{"../escape", "A", "", strings.Repeat("a", 65)} {
		if _, err := st.Save(name, []byte(sample)); err == nil {
			t.Fatal("unsafe save")
		}
		if _, _, _, err := st.Load(name, 0); err == nil {
			t.Fatal("unsafe load")
		}
		if err := st.Remove(name); err == nil {
			t.Fatal("unsafe remove")
		}
	}
	list, err := st.List()
	if err != nil || len(list) != 1 || list[0].Name != "dep-audit" {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := st.Remove("dep-audit"); err != nil {
		t.Fatal(err)
	}
	list, err = st.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("remove: %+v %v", list, err)
	}
}

func TestTemplateRenderParams(t *testing.T) {
	v := parsed(t, sample)
	injection := "g\"\n[task]\ndecompose = true\n#"
	p, err := Render(v, map[string]string{"group": injection})
	if err != nil {
		t.Fatal(err)
	}
	if p.Targets.Group != injection || p.Task.Decompose || p.Task.Recipe != "audit-deps" || p.Caps.MaxBudgetUSD != 8 || p.Caps.MaxTurns != 30 || p.Caps.Fanout != 4 {
		t.Fatalf("render: %+v", p)
	}
	if v.Targets.Group != "{{group}}" {
		t.Fatal("render mutated template")
	}
	for _, params := range []map[string]string{nil, {"group": "g", "extra": "x"}, {"group": "g", "budget": "NaN"}, {"group": "g", "budget": "-1"}, {"group": "g", "budget": "oops"}} {
		if _, err := Render(v, params); err == nil {
			t.Fatalf("accepted %+v", params)
		}
	}
	for _, cap := range []string{"max_turns = '1.5'", "fanout = -1", "max_budget_usd = inf", "max_turns = true"} {
		_, err := Parse([]byte("name='a'\n[caps]\n" + cap + "\n[targets]\nprojects=['p']\n[task]\ntext='t'"))
		if err == nil {
			t.Fatalf("accepted %s", cap)
		}
	}
}

func TestTemplateRejectsUnresolvedPlaceholder(t *testing.T) {
	for _, text := range []string{"{{unknown}}", "{{missing-name}}", "{{ unknown }}"} {
		v := parsed(t, "name='a'\n[targets]\nprojects=['p']\n[task]\ntext='"+text+"'")
		if _, err := Render(v, nil); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(strings.Trim(text, "{}"))) {
			t.Fatalf("unresolved: %v", err)
		}
	}
	v := parsed(t, strings.Replace(sample, "recipe = \"audit-deps\"", "text = '{{project}} {{cwd}} {{input}} {{diff}} {{staged}} {{status}} {{files}}'", 1))
	p, err := Render(v, map[string]string{"group": "g"})
	if err != nil || !strings.Contains(p.Task.Text, "{{project}}") {
		t.Fatalf("reserved: %v", err)
	}
	if _, err := Render(parsed(t, sample), map[string]string{"group": "{{unknown}}"}); err == nil {
		t.Fatal("unresolved parameter value accepted")
	}
}

func TestTemplateRecipeRendersPerProject(t *testing.T) {
	p, err := Render(parsed(t, sample), map[string]string{"group": "g"})
	if err != nil {
		t.Fatal(err)
	}
	getter := func(name string) (recipe.Recipe, error) {
		if name != "audit-deps" {
			t.Fatalf("recipe: %s", name)
		}
		return recipe.Recipe{Template: "Audit {{project}} in {{cwd}}"}, nil
	}
	for _, project := range []string{"alpha", "beta"} {
		got, err := p.TaskFor(project, "/tmp/"+project, getter)
		if err != nil || got != "Audit "+project+" in /tmp/"+project {
			t.Fatalf("task: %q %v", got, err)
		}
	}
	p.Task = Task{Text: "Fix {{project}}"}
	got, err := p.TaskFor("gamma", "/tmp/gamma", nil)
	if err != nil || got != "Fix gamma" {
		t.Fatalf("text: %q %v", got, err)
	}
	p.Task = Task{Decompose: true}
	if _, err := p.TaskFor("p", "/tmp/p", nil); err == nil || !strings.Contains(err.Error(), "planned by conduct") {
		t.Fatalf("decompose: %v", err)
	}
}

func TestTemplateSaveFromSwarm(t *testing.T) {
	s := &swarm.Swarm{ID: "sw-1234567890-abcdef012345", Caps: swarm.Caps{MaxTurns: 12, MaxBudgetUSD: 3.5, Fanout: 2}, Verify: "go build ./...", Workers: []swarm.Worker{
		{Project: "alpha", Task: "Fix \"quotes\"\nand newlines", Role: "worker", Agent: "codex", Model: "model", Effort: "high", Account: "work", Verify: "test alpha", State: swarm.WorkerLaunched},
		{Project: "beta", Task: "Audit beta", State: swarm.WorkerPending},
		{Project: "gone", Task: "Removed", State: swarm.WorkerRemoved},
	}}
	data, err := FromSwarm(s, "saved")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("#")) || !bytes.Contains(bytes.SplitN(data, []byte("\n"), 2)[0], []byte(s.ID)) {
		t.Fatalf("missing provenance: %s", data)
	}
	v := parsed(t, string(data))
	if len(v.Workers) != 2 || len(v.Params) != 0 {
		t.Fatalf("roster: %+v", v)
	}
	w := v.Workers[0]
	orig := s.Workers[0]
	if w.Project != orig.Project || w.Task != orig.Task || w.Role != orig.Role || w.Agent != orig.Agent || w.Model != orig.Model || w.Effort != orig.Effort || w.Account != orig.Account || w.Verify != orig.Verify {
		t.Fatalf("worker: %+v", w)
	}
	p, err := Render(v, nil)
	if err != nil || p.Caps.MaxTurns != 12 || p.Caps.MaxBudgetUSD != 3.5 || p.Caps.Fanout != 2 || p.Caps.Verify != s.Verify {
		t.Fatalf("caps: %+v %v", p, err)
	}
	st := OpenAt(t.TempDir())
	if _, err := st.Save("saved", data); err != nil {
		t.Fatal(err)
	}
}
