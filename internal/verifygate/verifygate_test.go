package verifygate

import (
	"strings"
	"testing"
)

func TestSuggestMinesTheDeliverableNoun(t *testing.T) {
	cases := []struct {
		task, want string
	}{
		{"Add a `steer` verb that messages a running run", "commandem steer --help"},
		{"add a --timeline flag to queue", "grep -q -- '--timeline'"},
		{"Implement the Add function so it builds", "(func|type|struct|class|def) Add"},
		{"create receipt.go with the grade field", "test -f receipt.go"},
	}
	for _, c := range cases {
		got := Suggest(c.task)
		joined := strings.Join(got, " || ")
		if !strings.Contains(joined, c.want) {
			t.Errorf("Suggest(%q) = %v; want a gate containing %q", c.task, got, c.want)
		}
	}
}

func TestSuggestEmptyFallsBackToGeneric(t *testing.T) {
	// A task with no minable noun yields nothing task-specific...
	if g := Suggest("make things better and nicer overall"); len(g) != 0 {
		t.Errorf("expected no task-specific gate, got %v", g)
	}
	// ...and Generic always offers the three archetypes.
	if len(Generic()) != 3 {
		t.Errorf("Generic() must offer 3 archetypes")
	}
}

func TestHintStatesTheTrap(t *testing.T) {
	h := Hint([]string{"add a `foo` command"})
	if !strings.Contains(h, "PASSES ON THE") || !strings.Contains(h, "commandem foo --help") {
		t.Errorf("hint missing the trap statement or the mined gate:\n%s", h)
	}
	// A no-noun task set still prints the generic archetypes, never nothing.
	if h2 := Hint([]string{"tidy up"}); !strings.Contains(h2, "<newverb>") {
		t.Errorf("hint for a no-noun task must fall back to generic:\n%s", h2)
	}
}
