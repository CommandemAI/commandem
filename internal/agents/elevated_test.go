package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// ChatDenylist(false) must be the full RiskyToolDenylist (prior behavior, a
// hard wall); ChatDenylist(true) must keep the hard floor and drop the liftable
// remainder so those tools reach the interactive gate.
func TestChatDenylist(t *testing.T) {
	full := ChatDenylist(false)
	if len(full) != len(RiskyToolDenylist) {
		t.Fatalf("ChatDenylist(false) = %d entries, want the full %d", len(full), len(RiskyToolDenylist))
	}

	elevated := ChatDenylist(true)
	set := map[string]bool{}
	for _, e := range elevated {
		set[e] = true
	}
	// The hard floor MUST remain a wall even under elevated approval.
	for hf := range denylistProtectedFloor {
		if !set[hf] {
			t.Errorf("hard-floor entry %q missing from ChatDenylist(true) -- would be un-walled", hf)
		}
	}
	// The liftable remainder MUST be dropped (so it reaches the gate).
	for _, e := range RiskyToolDenylist {
		if denylistProtectedFloor[e] {
			continue
		}
		if set[e] {
			t.Errorf("liftable entry %q still in ChatDenylist(true) -- would stay hard-walled, not gated", e)
		}
	}
	// Concretely: git push / gh / WebFetch drop; ssh / git reset / aws stay.
	if set["Bash(git push:*)"] || set["Bash(gh:*)"] || set["WebFetch"] {
		t.Error("expected git push / gh / WebFetch dropped under elevated")
	}
	if !set["Bash(ssh:*)"] || !set["Bash(git reset:*)"] || !set["Bash(aws:*)"] {
		t.Error("expected ssh / git reset / aws to stay hard-walled under elevated")
	}
}

func TestMatchElevatedTool(t *testing.T) {
	cases := []struct {
		name    string
		tool    string
		command string
		want    string
		ok      bool
	}{
		{"git push exact", "Bash", "git push", "git push", true},
		{"git push with args", "Bash", "git push origin main", "git push", true},
		{"gh", "Bash", "gh pr create --fill", "gh", true},
		{"curl liftable", "Bash", "curl https://x", "curl", true},
		{"webfetch tool", "WebFetch", "", "WebFetch", true},
		// Word-boundary: a command that merely starts with the letters must NOT match.
		{"git pushup is not git push", "Bash", "git pushup", "", false},
		// Hard-floor tools never match (they can't reach the gate anyway).
		{"ssh hard floor", "Bash", "ssh box uptime", "", false},
		{"git reset hard floor", "Bash", "git reset --hard", "", false},
		{"aws hard floor", "Bash", "aws s3 cp x y", "", false},
		// Ordinary allowed commands never match.
		{"ls", "Bash", "ls -la", "", false},
		{"git status", "Bash", "git status", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := MatchElevatedTool(c.tool, c.command)
			if ok != c.ok || got != c.want {
				t.Errorf("MatchElevatedTool(%q, %q) = (%q, %v), want (%q, %v)",
					c.tool, c.command, got, ok, c.want, c.ok)
			}
		})
	}
}

// chatArgs must reflect the elevated flag in --disallowedTools: off keeps the
// full floor (git push denied); on drops the liftable remainder but keeps the
// hard floor (ssh still denied).
func TestChatArgsElevatedDisallowedTools(t *testing.T) {
	// Isolate HOME so policy.EffectiveFor yields the SHIPPED DEFAULT floor
	// rather than the developer's real policy.toml (which may lift floor
	// entries via unsafe_allow). See TestClaudeArgs for the full note.
	t.Setenv("HOME", t.TempDir())
	find := func(a []string) string {
		for i, s := range a {
			if s == "--disallowedTools" && i+1 < len(a) {
				return a[i+1]
			}
		}
		return ""
	}
	off := find(chatArgs(policy.EffectiveFor(""), "default", "", false, "", "", "", false, false, AutonomyStandard))
	on := find(chatArgs(policy.EffectiveFor(""), "default", "", false, "", "", "", true, false, AutonomyStandard))

	if !containsSub(off, "git push") {
		t.Error("elevated OFF: git push should be in --disallowedTools (hard-walled)")
	}
	if containsSub(on, "git push") {
		t.Error("elevated ON: git push should be dropped from --disallowedTools (gated)")
	}
	if !containsSub(on, "ssh") {
		t.Error("elevated ON: ssh (hard floor) must stay in --disallowedTools")
	}
}

func containsSub(hay, needle string) bool {
	return len(hay) >= len(needle) && (indexOf(hay, needle) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
