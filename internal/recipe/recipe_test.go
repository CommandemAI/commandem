package recipe

import (
	"strings"
	"testing"
)

func TestBuiltinsLoad(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no user recipes
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 5 {
		t.Fatalf("got %d builtins, want the bundled set", len(all))
	}
	var sawReview bool
	for i, r := range all {
		if !r.Builtin {
			t.Errorf("%s not marked builtin", r.Name)
		}
		if r.Description == "" {
			t.Errorf("%s has no description", r.Name)
		}
		if i > 0 && all[i-1].Name > r.Name {
			t.Error("recipes not sorted by name")
		}
		if r.Name == "review-diff" {
			sawReview = true
		}
	}
	if !sawReview {
		t.Error("expected the review-diff builtin")
	}
}

func TestRender(t *testing.T) {
	tmpl := "p={{project}} d={{cwd}} i={{input}} c={{custom}} unknown={{nope}}"
	got := Render(tmpl, Vars{
		Project: "Polaris", CWD: "/x", Input: "go deep",
		Custom: map[string]string{"custom": "CV"},
	})
	want := "p=Polaris d=/x i=go deep c=CV unknown="
	if got != want {
		t.Errorf("Render = %q, want %q", got, want)
	}
}

func TestSaveShadowGetRemove(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// A user recipe shadows the builtin of the same name.
	if err := Save("review-diff", "mine", "custom review for {{project}}"); err != nil {
		t.Fatal(err)
	}
	r, err := Get("review-diff")
	if err != nil {
		t.Fatal(err)
	}
	if r.Builtin || r.Description != "mine" || !strings.Contains(r.Template, "custom review") {
		t.Errorf("user recipe didn't shadow builtin: %+v", r)
	}

	// Removing the user copy restores the builtin.
	if err := Remove("review-diff"); err != nil {
		t.Fatal(err)
	}
	r, err = Get("review-diff")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Builtin {
		t.Error("removing the user copy should restore the builtin")
	}

	// A bad name is rejected.
	if err := Save("Bad Name", "", "x"); err == nil {
		t.Error("invalid recipe name should be rejected")
	}
	// Removing a builtin (no user copy) errors.
	if err := Remove("find-bugs"); err == nil {
		t.Error("removing a pure builtin should error")
	}
}
