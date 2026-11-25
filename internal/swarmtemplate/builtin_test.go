package swarmtemplate

import (
	"strings"
	"testing"
)

var wantBuiltins = []string{"bug-squad", "business-team", "dev-team", "docs-and-release", "research", "review-panel", "test-writers"}

func TestBuiltinsShipSevenTemplates(t *testing.T) {
	b, err := Builtins()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range b {
		got = append(got, x.Template.Name)
	}
	if strings.Join(got, ",") != strings.Join(wantBuiltins, ",") {
		t.Fatalf("built-ins = %v", got)
	}
}

func TestBuiltinsHaveExactlyOneLeaderFirst(t *testing.T) {
	b, _ := Builtins()
	for _, x := range b {
		n := 0
		for i, w := range x.Template.Workers {
			if !w.Leader {
				continue
			}
			n++
			if i != 0 {
				t.Errorf("%s: leader is worker %d, want first", x.Template.Name, i+1)
			}
			if w.Role != "super" || !strings.Contains(w.Task, "read-only") || !strings.Contains(w.Task, "swarm steer") || !strings.Contains(w.Task, "one summary") {
				t.Errorf("%s: leader role/task incomplete: %+v", x.Template.Name, w)
			}
		}
		if n != 1 {
			t.Errorf("%s: %d leaders, want exactly 1", x.Template.Name, n)
		}
	}
}

func TestTwoLeadersRefused(t *testing.T) {
	_, err := Parse([]byte("name='x'\n[[worker]]\nproject='a'\ntask='t'\nleader=true\n[[worker]]\nproject='a'\ntask='t'\nleader=true\n"))
	if err == nil || !strings.Contains(err.Error(), "squad leaders") {
		t.Fatalf("err=%v", err)
	}
}

func TestListWithBuiltinsAndShadow(t *testing.T) {
	s := OpenAt(t.TempDir() + "/templates")
	rows, err := s.ListReadOnlyWithBuiltins()
	if err != nil || len(rows) != 7 {
		t.Fatalf("%v %d", err, len(rows))
	}
	for _, r := range rows {
		if !r.Builtin || r.ShadowsBuiltin || r.Latest.Version != 1 || r.Latest.Revision == "" {
			t.Fatalf("%+v", r)
		}
	}
	mine := "name='dev-team'\ndescription='mine'\n[[worker]]\nproject='a'\ntask='t'\n"
	if _, err := s.Save("dev-team", []byte(mine)); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.ListReadOnlyWithBuiltins()
	if len(rows) != 7 {
		t.Fatalf("shadow must not add a row: %d", len(rows))
	}
	for _, r := range rows {
		if r.Name == "dev-team" && (r.Builtin || !r.ShadowsBuiltin || r.Description != "mine") {
			t.Fatalf("%+v", r)
		}
		if r.Name != "dev-team" && !r.Builtin {
			t.Fatalf("%+v", r)
		}
	}
	tpl, _, _, err := s.LoadReadOnlyOrBuiltin("dev-team", 0)
	if err != nil || tpl.Description != "mine" {
		t.Fatalf("user template must win: %v %+v", err, tpl)
	}
	if err := s.Remove("dev-team"); err != nil {
		t.Fatal(err)
	}
	tpl, _, _, err = s.LoadReadOnlyOrBuiltin("dev-team", 0)
	if err != nil || tpl.Description == "mine" {
		t.Fatalf("built-in must reappear: %v", err)
	}
}
