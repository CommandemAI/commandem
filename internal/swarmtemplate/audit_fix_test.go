package swarmtemplate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/recipe"
)

func TestTemplateListSurvivesFutureVersion(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	st := Open()
	for _, name := range []string{"dep-audit", "healthy", "future-only"} {
		if _, err := st.Save(name, []byte(strings.Replace(sample, "dep-audit", name, 1))); err != nil {
			t.Fatal(err)
		}
	}
	future := "new_key = true\n" + sample
	path := filepath.Join(st.Dir(), "dep-audit", "v2.toml")
	if err := os.WriteFile(path, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Dir(), "future-only", "v1.toml"), []byte(strings.Replace(future, "dep-audit", "future-only", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := st.List()
	if err != nil || len(list) != 3 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list[0].Latest.Version != 1 || len(list[0].Problems) != 1 || list[0].Problems[0].Version != 2 || list[0].Problems[0].Error == "" {
		t.Fatalf("missing future-version warning: %+v", list[0])
	}
	if list[1].Latest.Version != 0 || len(list[1].Problems) != 1 || list[2].Latest.Version != 1 {
		t.Fatalf("list annotations: %+v", list)
	}
	history, problems, err := st.History("dep-audit")
	if err != nil || len(history) != 1 || len(problems) != 1 || problems[0].Version != 2 {
		t.Fatalf("history: %+v %+v %v", history, problems, err)
	}
	if _, _, _, err := st.Load("dep-audit", 0); err == nil {
		t.Fatal("latest load silently fell back")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != future {
		t.Fatalf("future version changed: %v", err)
	}
}

func TestTemplateEmptyVersionIsCorrupt(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, data := range []string{"", "# interrupted\n", "name = ''\n"} {
		st := OpenAt(t.TempDir())
		if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(st.Dir(), "dep-audit", "v1.toml")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := st.Load("dep-audit", 1); err == nil || strings.Contains(err.Error(), "not supported") {
			t.Fatalf("empty version classification: %v", err)
		}
		got, err := os.ReadFile(path + ".corrupt")
		if err != nil || string(got) != data {
			t.Fatalf("quarantine: %q %v", got, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("original still present: %v", err)
		}
	}
}

func TestTemplateSaveIsAtomic(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	st := Open()
	first, err := st.Save("dep-audit", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(st.Dir(), "dep-audit")
	// Model a crash during staging: even a valid but incomplete roster is unpublished.
	partial := "name='dep-audit'\n[[worker]]\nproject='alpha'\ntask='first'\n"
	if err := os.WriteFile(filepath.Join(dir, ".template-partial.tmp"), []byte(partial), 0600); err != nil {
		t.Fatal(err)
	}
	history, problems, err := st.History("dep-audit")
	if err != nil || len(history) != 1 || len(problems) != 0 {
		t.Fatalf("staging leaked into history: %+v %+v %v", history, problems, err)
	}
	list, err := st.List()
	if err != nil || len(list) != 1 || list[0].Latest != first {
		t.Fatalf("staging leaked into list: %+v %v", list, err)
	}
	if _, _, _, err := st.Load("dep-audit", 2); err == nil {
		t.Fatal("loaded unpublished version")
	}
	if _, v, data, err := st.Load("dep-audit", 0); err != nil || v != first || string(data) != sample {
		t.Fatalf("latest changed: %+v %v", v, err)
	}
	second, err := st.Save("dep-audit", []byte(sample+"# complete\n"))
	if err != nil || second.Version != 2 {
		t.Fatalf("save: %+v %v", second, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 3 {
		t.Fatalf("save left staging files: %+v %v", entries, err)
	}
	info, err := os.Stat(filepath.Join(dir, "v2.toml"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v", err)
	}
}

func TestTemplateTaskForCustomParam(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	tmpl := parsed(t, strings.Replace(sample, "[params]", "[params]\naudience = { default = 'maintainers' }", 1))
	for _, params := range []map[string]string{{"group": "g"}, {"group": "g", "audience": "reviewers"}} {
		p, err := Render(tmpl, params)
		if err != nil {
			t.Fatal(err)
		}
		want := params["audience"]
		if want == "" {
			want = "maintainers"
		}
		got, err := p.TaskFor("alpha", "/tmp/alpha", func(string) (recipe.Recipe, error) {
			return recipe.Recipe{Template: "Audit {{project}} for {{ audience }}"}, nil
		})
		if err != nil || got != "Audit alpha for "+want {
			t.Fatalf("custom param: %q %v", got, err)
		}
		if _, err := p.TaskFor("alpha", "", func(string) (recipe.Recipe, error) { return recipe.Recipe{Template: "{{undeclared}}"}, nil }); err == nil {
			t.Fatal("accepted undeclared recipe param")
		}
	}
}

func TestTemplateWorkerTaskRendersProject(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	p, err := Render(parsed(t, "name='roster'\n[params]\naudience={default='reviewers'}\n[[worker]]\nproject='alpha'\ntask='Audit {{project}} in {{cwd}} for {{audience}}'\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.WorkerTask(0, "alpha", "/tmp/alpha")
	if err != nil || got != "Audit alpha in /tmp/alpha for reviewers" {
		t.Fatalf("worker task: %q %v", got, err)
	}
	for _, index := range []int{-1, 1} {
		if _, err := p.WorkerTask(index, "alpha", ""); err == nil {
			t.Fatal("accepted invalid worker index")
		}
	}
	p.Workers[0].Task = "{{undeclared}}"
	if _, err := p.WorkerTask(0, "alpha", ""); err == nil {
		t.Fatal("accepted unresolved worker placeholder")
	}
}
