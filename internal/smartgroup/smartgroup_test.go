package smartgroup

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

func b(v bool) *bool { return &v }
func i(v int) *int   { return &v }

// A representative project the tests mutate per-case.
func proj() *project.Project {
	return &project.Project{
		Name: "acme",
		Tags: []string{"client", "backend"},
		Git:  &project.GitStatus{Dirty: true, Ahead: 3, Behind: 0, DirtyFileCount: 7},
		GH:   &project.GHStatus{OpenPRs: 2, MyOpenPRs: 1, AwaitingMyReview: 1},
	}
}

func TestEvalBooleanAtoms(t *testing.T) {
	p := proj()
	att := Facts{Bucket: "attention", Reason: "stalled"}
	cases := []struct {
		expr string
		want bool
	}{
		{"dirty", true},
		{"clean", false},
		{"ahead", true},
		{"behind", false},
		{"attention", true},
		{"idle", false},
		{"has-open-prs", true},
		{"review", true},
		{"stalled", true},
		{"killed", false},
		{"tag:client", true},
		{"tag:CLIENT", true}, // case-insensitive
		{"tag:nope", false},
	}
	for _, c := range cases {
		got, err := Eval(c.expr, p, att)
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q = %v, want %v", c.expr, got, c.want)
		}
	}
}

func TestEvalAndOrNot(t *testing.T) {
	p := proj()
	f := Facts{Bucket: "attention", Reason: "stalled"}
	cases := []struct {
		expr string
		want bool
	}{
		{"dirty and stalled", true},          // both true
		{"dirty stalled", true},              // adjacency = AND
		{"dirty and clean", false},           // clean false
		{"clean or dirty", true},             // OR short-circuits to true
		{"clean or behind", false},           // both false
		{"not clean", true},                  // negate a false
		{"not dirty", false},                 // negate a true
		{"dirty and not behind", true},       // mixed
		{"tag:client and attention", true},   // the phase's example
		{"tag:client and idle", false},       // bucket mismatch
		{"behind or review or killed", true}, // OR chain, review true
	}
	for _, c := range cases {
		got, err := Eval(c.expr, p, f)
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q = %v, want %v", c.expr, got, c.want)
		}
	}
}

func TestEvalNumericComparisons(t *testing.T) {
	p := proj() // ahead=3, dirty-files=7, open-prs=2, approvals=0
	cases := []struct {
		expr string
		want bool
	}{
		{"ahead>2", true},
		{"ahead>3", false},
		{"ahead>=3", true},
		{"ahead<5", true},
		{"ahead=3", true},
		{"ahead==3", true},
		{"dirty-files>5", true},
		{"dirty-files<=7", true},
		{"open-prs>1", true},
		{"approvals>0", false},
		{"dirty and dirty-files>5", true},
	}
	for _, c := range cases {
		got, err := Eval(c.expr, p, Facts{})
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q = %v, want %v", c.expr, got, c.want)
		}
	}
}

func TestEvalNilSubStructsAreSafe(t *testing.T) {
	// A project mid-fetch may have nil Git/GH; atoms must not panic.
	p := &project.Project{Name: "bare"}
	for _, expr := range []string{"dirty", "ahead", "has-open-prs", "review", "ahead>2", "clean"} {
		if _, err := Eval(expr, p, Facts{}); err != nil {
			t.Errorf("%q on a bare project errored: %v", expr, err)
		}
	}
	// clean is true only when Git exists and is not dirty -- a nil Git is
	// neither dirty nor clean (unknown), so both read false.
	if got, _ := Eval("clean", p, Facts{}); got {
		t.Error("clean must be false when Git is nil (unknown, not clean)")
	}
}

func TestEvalErrorsAndEmpties(t *testing.T) {
	p := proj()
	if _, err := Eval("boguspredicate", p, Facts{}); err == nil {
		t.Error("an unknown predicate must error")
	}
	if got, _ := Eval("", p, Facts{}); got {
		t.Error("an empty expression matches nothing")
	}
	if got, _ := Eval("   ", p, Facts{}); got {
		t.Error("a whitespace expression matches nothing")
	}
	if _, err := Eval("dirty and", p, Facts{}); err == nil {
		t.Error("a dangling 'and' must error (empty clause)")
	}
}

func TestValid(t *testing.T) {
	if err := Valid("dirty and tag:client and ahead>2"); err != nil {
		t.Errorf("valid expr rejected: %v", err)
	}
	if Valid("") == nil {
		t.Error("empty expr must be invalid")
	}
	if Valid("frobnicate") == nil {
		t.Error("unknown predicate must be invalid")
	}
}

func TestCheckPredicates(t *testing.T) {
	pass := proj()
	pass.CheckOK = b(true)
	fail := proj()
	fail.CheckOK = b(false)
	unknown := proj() // CheckOK nil

	if got, _ := Eval("passing-checks", pass, Facts{}); !got {
		t.Error("passing-checks should match a passing project")
	}
	if got, _ := Eval("failing-checks", fail, Facts{}); !got {
		t.Error("failing-checks should match a failing project")
	}
	if got, _ := Eval("failing-checks", unknown, Facts{}); got {
		t.Error("failing-checks must be false when check state is unknown (nil)")
	}
	_ = i // keep the helper referenced if unused elsewhere
}
