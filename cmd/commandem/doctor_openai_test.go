package main

import (
	"strings"
	"testing"
)

// The openai dep check covers TWO different capabilities behind one name: the
// codex CLI AGENT path (subscription auth via `codex login`) and the openai
// HTTP provider used by eval/route (API key only). It used to collapse them and
// report "codex CLI installed but no OPENAI_API_KEY -> set OPENAI_API_KEY",
// which flagged a fully working agent as needing attention. A preflight that
// cries wolf is one the owner stops reading, so each state is pinned.
func TestOpenAIDepDecision(t *testing.T) {
	cases := []struct {
		name                  string
		hasKey, cli, loggedIn bool
		wantStatus            string
	}{
		{"key covers both paths", true, true, false, depOK},
		{"key without the CLI still enables eval/route", true, false, false, depOK},
		// THE REGRESSION GUARD: a subscription login is not a half-configured
		// key. R13b drove 60 codex trials with zero empty responses and no
		// OPENAI_API_KEY set, so warning here contradicts observed behaviour.
		{"codex logged in is OK, not a warning", false, true, true, depOK},
		// Genuinely half-configured: the CLI is present but neither auth works.
		{"codex present but no auth at all warns", false, true, false, depWarn},
		{"nothing installed is a quiet skip", false, false, false, depSkip},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := openaiDepDecision(c.hasKey, c.cli, c.loggedIn)
			if got.Status != c.wantStatus {
				t.Errorf("status = %q, want %q (detail: %s)", got.Status, c.wantStatus, got.Detail)
			}
			if got.OK != (c.wantStatus == depOK) {
				t.Errorf("OK = %v but status is %q -- the two must agree", got.OK, got.Status)
			}
			// A logged-in-but-keyless state must still DISCLOSE what is missing,
			// or "ok" would overstate: eval/route genuinely has no openai backend.
			if c.wantStatus == depOK && !c.hasKey && c.loggedIn {
				if !strings.Contains(got.Detail, "OPENAI_API_KEY") {
					t.Errorf("ok state hides the missing HTTP provider: %q", got.Detail)
				}
			}
		})
	}
}
