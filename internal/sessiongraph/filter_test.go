package sessiongraph

import "testing"

func TestIsProbe(t *testing.T) {
	probes := []string{
		"reply PONG", "reply with exactly OK", "reply PONG only",
		"In one short sentence, what model are you", "what model are you?",
		"hi", "ping", "quota", "credits", "usage-credits", "OK",
	}
	for _, p := range probes {
		if !IsProbe(p) {
			t.Errorf("IsProbe(%q) = false, want true", p)
		}
	}
	real := []string{
		"Comprehensive code review of the commandem codebase",
		"fix the retry race in the agent lock",
		"Add a commandem.toml manifest and register the project",
		"Plan a one-line change: add a code comment to main.go",
		"", // empty is not a probe
	}
	for _, r := range real {
		if IsProbe(r) {
			t.Errorf("IsProbe(%q) = true, want false (real work)", r)
		}
	}
}

func TestMeaningfulPrompt(t *testing.T) {
	cases := map[string]string{
		"<ide_opened_file>/x/y.go</ide_opened_file>\n\nfix the bug":                             "fix the bug",
		"<session_context>\nThis is the Gemini CLI</session_context> design the parser":         "design the parser",
		"<system-reminder>be careful</system-reminder><command-message>go</command-message> hi": "hi",
		"just a normal prompt":       "just a normal prompt",
		"<thinking> review the diff": "review the diff", // opener with no close: dropped
	}
	for in, want := range cases {
		if got := MeaningfulPrompt(in); got != want {
			t.Errorf("MeaningfulPrompt(%q) = %q, want %q", in, got, want)
		}
	}
}
