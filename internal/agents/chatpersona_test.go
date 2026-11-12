package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestPersonaArgsNilIsExactPriorArgv(t *testing.T) {
	if a := personaArgs(nil); a != nil {
		t.Fatalf("no persona must add nothing, got %v", a)
	}
	if a := personaArgs(&ChatPersona{Slug: "x"}); len(a) != 0 {
		t.Fatalf("an empty persona must add nothing, got %v", a)
	}
}

func TestPersonaArgsAppendsPromptAndToolLimit(t *testing.T) {
	a := personaArgs(&ChatPersona{System: "  You are the Reviewer.  ", Tools: []string{"Read", "Grep"}})
	want := []string{"--append-system-prompt", "You are the Reviewer.", "--tools", "Read,Grep"}
	if strings.Join(a, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %q want %q", a, want)
	}
}

func TestPersonaPromptIsBounded(t *testing.T) {
	a := personaArgs(&ChatPersona{System: strings.Repeat("x", personaMaxSystemBytes*2)})
	if len(a) != 2 || len(a[1]) != personaMaxSystemBytes {
		t.Fatalf("prompt not clamped: %d", len(a[1]))
	}
}

// The persona must never widen the policy wall: chatArgs (the wall) is built
// independently and personaArgs appends only prompt + tool-set flags.
func TestPersonaNeverTouchesTheDenyWall(t *testing.T) {
	base := chatArgs(policy.EffectiveFor(""), "default", "sess-1", false, "", "", "", false, false, AutonomyStandard)
	for _, f := range personaArgs(&ChatPersona{System: "s", Tools: []string{"Bash"}}) {
		if f == "--disallowedTools" || f == "--allowedTools" || f == "--resume" {
			t.Fatalf("persona emitted wall/session flag %s", f)
		}
	}
	if !contains(base, "--resume") {
		t.Fatal("same-session resume flag must remain from chatArgs")
	}
}
