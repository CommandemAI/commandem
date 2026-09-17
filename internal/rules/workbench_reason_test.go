package rules

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

// A project with an unlanded agent workbench surfaces on the base project as
// attention -- the ONE workbench state worth showing (owner, 2026-09-17: no
// sidebar badges; use the attention channel).
func TestWorkbenchNeedsLandRaisesAttention(t *testing.T) {
	clean := project.Project{Name: "Commandem"}
	if Bucket(clean) == BucketAttention {
		t.Fatal("a project with no workbench state must not be attention on this axis")
	}

	p := project.Project{Name: "Commandem", UnlandedWorkbenches: []string{"codex"}}
	if Bucket(p) != BucketAttention {
		t.Fatalf("an unlanded workbench must raise attention; got %q", Bucket(p))
	}
	if r := AttentionReason(p); r != ReasonWorkbench {
		t.Fatalf("reason = %q, want %q", r, ReasonWorkbench)
	}
	if u := Urgency(p); u != 40 {
		t.Fatalf("urgency = %d, want 40 (below finished-run 45, above custom 30)", u)
	}
	sg := Suggest(p)
	if !strings.Contains(sg, "workbench land") || !strings.Contains(sg, "codex") {
		t.Fatalf("suggest = %q, want the land command naming the agent", sg)
	}
}

// A REAL attention reason still outranks the workbench axis: a project that is
// both erroring and has an unlanded workbench headlines the error.
func TestWorkbenchYieldsToHigherReason(t *testing.T) {
	p := project.Project{Name: "Commandem", Error: "boom", UnlandedWorkbenches: []string{"codex"}}
	if r := AttentionReason(p); r != ReasonError {
		t.Fatalf("reason = %q, want %q (error outranks workbench)", r, ReasonError)
	}
}
