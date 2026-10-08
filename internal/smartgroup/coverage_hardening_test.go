package smartgroup

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

func isolateSmartgroup(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", dir)
	return dir
}

// The baseline left predicates and the entire config store untested. Exercise
// membership against explicit contrasting snapshots rather than counting calls.
func TestCoveragePredicateBranches(t *testing.T) {
	isolateSmartgroup(t)
	cases := []struct {
		names string
		set   func(*project.Project, *Facts)
	}{
		{"dirty", func(p *project.Project, _ *Facts) { p.Git = &project.GitStatus{Dirty: true} }},
		{"clean", func(p *project.Project, _ *Facts) { p.Git = &project.GitStatus{} }},
		{"ahead", func(p *project.Project, _ *Facts) { p.Git = &project.GitStatus{Ahead: 1} }},
		{"behind", func(p *project.Project, _ *Facts) { p.Git = &project.GitStatus{Behind: 1} }},
		{"error errored", func(p *project.Project, _ *Facts) { p.Error = " fetch failed " }},
		{"running", func(p *project.Project, _ *Facts) { p.RunningPID = i(42) }},
		{"attention", func(_ *project.Project, f *Facts) { f.Bucket = "attention" }},
		{"active", func(_ *project.Project, f *Facts) { f.Bucket = "active" }},
		{"idle quiet", func(_ *project.Project, f *Facts) { f.Bucket = "quiet" }},
		{"has-open-prs open-prs prs", func(p *project.Project, _ *Facts) { p.GH = &project.GHStatus{OpenPRs: 1} }},
		{"my-prs", func(p *project.Project, _ *Facts) { p.GH = &project.GHStatus{MyOpenPRs: 1} }},
		{"review awaiting-review", func(p *project.Project, _ *Facts) { p.GH = &project.GHStatus{AwaitingMyReview: 1} }},
		{"approvals", func(p *project.Project, _ *Facts) { p.PendingApprovals = 1 }},
		{"failing-checks failing", func(p *project.Project, _ *Facts) { p.CheckOK = b(false) }},
		{"passing-checks passing", func(p *project.Project, _ *Facts) { p.CheckOK = b(true) }},
		{"dir-missing missing", func(p *project.Project, _ *Facts) { p.DirMissing = true }},
		{"tag:CLIENT", func(p *project.Project, _ *Facts) { p.Tags = []string{"other", "Client"} }},
	}
	for _, reason := range []string{"stalled", "monitor-down", "links", "agent-plan", "killed", "finished-run"} {
		cases = append(cases, struct {
			names string
			set   func(*project.Project, *Facts)
		}{reason, func(_ *project.Project, f *Facts) { f.Reason = reason }})
	}
	for _, tc := range cases {
		for _, name := range strings.Fields(tc.names) {
			t.Run(name, func(t *testing.T) {
				for _, want := range []bool{false, true} {
					p, f := project.Project{Error: " \t "}, Facts{}
					if want {
						tc.set(&p, &f)
					}
					got, err := Eval(strings.ToUpper(name), &p, f)
					if err != nil || got != want {
						t.Fatalf("Eval(%q) = %v, %v; want %v", name, got, err, want)
					}
				}
			})
		}
	}
}

func TestCoverageNumericFields(t *testing.T) {
	isolateSmartgroup(t)
	p := &project.Project{
		Git:              &project.GitStatus{Ahead: 3, Behind: 3, DirtyFileCount: 3},
		GH:               &project.GHStatus{OpenPRs: 3, MyOpenPRs: 3, AwaitingMyReview: 3},
		PendingApprovals: 3,
	}
	for _, field := range []string{"ahead", "behind", "dirty-files", "dirty-file-count", "open-prs", "prs", "my-prs", "review", "awaiting-review", "approvals"} {
		t.Run(field, func(t *testing.T) {
			for _, snapshot := range []*project.Project{p, {}} {
				want := snapshot == p
				for _, op := range []string{">2", ">=3", "<4", "<=3", "=3", "==3"} {
					// A zero snapshot satisfies upper bounds but not lower bounds/equality.
					expected := want || strings.HasPrefix(op, "<")
					got, err := Eval(field+op, snapshot, Facts{})
					if err != nil || got != expected {
						t.Fatalf("%s%s = %v, %v; want %v", field, op, got, err, expected)
					}
				}
			}
			for _, op := range []string{">3", ">=4", "<3", "<=2", "=4", "==4"} {
				if got, err := Eval(field+op, p, Facts{}); err != nil || got {
					t.Fatalf("%s%s = %v, %v; want false", field, op, got, err)
				}
			}
		})
	}
}

func TestCoverageExpressionGrammar(t *testing.T) {
	isolateSmartgroup(t)
	p := &project.Project{Git: &project.GitStatus{Dirty: true}}
	for _, tc := range []struct {
		expr string
		want bool
	}{
		{"dirty or clean and behind", true},
		{"clean and behind or dirty", true},
		{"clean or dirty and behind", false},
		{"not not dirty", true},
		{"! dirty", false},
		{"! ! dirty", true},
		{" NOT clean AND dirty ", true},
		{"dirty clean", false},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := Eval(tc.expr, p, Facts{})
			if err != nil || got != tc.want {
				t.Fatalf("Eval = %v, %v; want %v", got, err, tc.want)
			}
			if err := Valid(tc.expr); err != nil {
				t.Fatalf("Valid: %v", err)
			}
		})
	}
	// Parentheses are deliberately unsupported in the v1 grammar.
	for _, tc := range []struct{ expr, message string }{
		{"or dirty", "empty clause"},
		{"clean or", "empty clause"},
		{"and dirty", "no left-hand predicate"},
		{"not", "no predicate"},
		{"!", "no predicate"},
		{"dirty not", "dangling"},
		{"dirty and", "dangling"},
		{"(dirty)", "unknown predicate"},
		{"( dirty or clean )", "unknown predicate"},
		{"ahead>oops", "unknown predicate"},
		{"ahead>=", "unknown predicate"},
		{"unknown>1", "unknown numeric field"},
		{"clean and unknown", "unknown predicate"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := Eval(tc.expr, p, Facts{})
			if got || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Eval = %v, %v; want error containing %q", got, err, tc.message)
			}
			if err := Valid(tc.expr); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Valid = %v; want error containing %q", err, tc.message)
			}
		})
	}
}

func TestCoverageConfigRoundTrip(t *testing.T) {
	dir := isolateSmartgroup(t)
	if got := configPath(); got != filepath.Join(dir, "smartgroups.json") {
		t.Fatalf("configPath = %q", got)
	}
	c, err := Load()
	if err != nil || c.SchemaVersion != currentSchemaVersion || len(c.Rules) != 0 {
		t.Fatalf("missing config = %+v, %v", c, err)
	}
	for _, rule := range []Rule{{" Zebra ", "dirty"}, {"alpha", "clean"}, {"ZEBRA", "ahead>1"}} {
		if err := c.Add(rule.Name, rule.Expr); err != nil {
			t.Fatal(err)
		}
	}
	want := Config{SchemaVersion: 1, Rules: []Rule{{"alpha", "clean"}, {"Zebra", "ahead>1"}}}
	if err := Save(c); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}
	before, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []Rule{{" ", "dirty"}, {"invalid", "unknown"}} {
		if err := got.Add(rule.Name, rule.Expr); err == nil {
			t.Fatalf("Add(%+v) should fail", rule)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid Add mutated config: %+v", got)
	}
	if err := Save(Config{SchemaVersion: 2}); err == nil || !strings.Contains(err.Error(), "not overwriting") {
		t.Fatalf("future schema Save = %v", err)
	}
	if err := Save(got); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(configPath())
	if err != nil || string(after) != string(before) {
		t.Fatalf("repeat Save changed disk: %v", err)
	}
	if !got.Remove("ALPHA") || got.Remove("missing") || !got.Remove("zebra") || len(got.Rules) != 0 {
		t.Fatalf("Remove did not preserve expected membership: %+v", got)
	}
}

func TestCoverageConfigCorruptionAndIOErrors(t *testing.T) {
	t.Run("corruption", func(t *testing.T) {
		dir := isolateSmartgroup(t)
		bad := []byte("{broken")
		if err := os.WriteFile(configPath(), bad, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if err != nil || got.SchemaVersion != 1 || len(got.Rules) != 0 {
			t.Fatalf("corrupt config = %+v, %v", got, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() == "smartgroups.json" {
			t.Fatalf("quarantine entries = %v, %v", entries, err)
		}
		contents, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
		if err != nil || string(contents) != string(bad) {
			t.Fatalf("quarantine did not preserve original: %q, %v", contents, err)
		}
	})
	t.Run("read directory", func(t *testing.T) {
		isolateSmartgroup(t)
		if err := os.Mkdir(configPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatal("Load must report reading a directory")
		}
	})
	t.Run("blocked parent", func(t *testing.T) {
		dir := isolateSmartgroup(t)
		blocker := filepath.Join(dir, "file")
		if err := os.WriteFile(blocker, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_HOME", blocker)
		if err := Save(Config{}); err == nil {
			t.Fatal("Save must report a non-directory parent")
		}
		contents, err := os.ReadFile(blocker)
		if err != nil || string(contents) != "keep" {
			t.Fatalf("failed Save changed parent: %q, %v", contents, err)
		}
	})
}
