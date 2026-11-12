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

// Switching persona mid-chat restarts claude on the SAME session: the argv the
// restart builds keeps --resume <id> (history) AND carries the new persona,
// and switching to a different persona changes only the persona flags.
func TestPersonaSwitchKeepsTheResumedSession(t *testing.T) {
	build := func(p *ChatPersona) []string {
		a := chatArgs(policy.EffectiveFor(""), "default", "sess-42", false, "", "", "", false, false, AutonomyStandard)
		return append(a, personaArgs(p)...)
	}
	before := build(&ChatPersona{System: "You are the Developer."})
	after := build(&ChatPersona{System: "You are the Reviewer.", Tools: []string{"Read"}})
	for _, argv := range [][]string{before, after} {
		i := argIndex(argv, "--resume")
		if i < 0 || argv[i+1] != "sess-42" {
			t.Fatalf("same session id must be resumed: %v", argv)
		}
		if contains(argv, "--fork-session") {
			t.Fatalf("a persona switch must not fork the session: %v", argv)
		}
	}
	if !contains(after, "You are the Reviewer.") || contains(after, "You are the Developer.") {
		t.Fatalf("new persona must replace the old: %v", after)
	}
}

func argIndex(a []string, s string) int {
	for i, v := range a {
		if v == s {
			return i
		}
	}
	return -1
}
