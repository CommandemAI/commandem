package claude

import "testing"

// A Lookout wake and an Admiral-posted owner step land in the Admiral chat as
// ordinary user-role text (the app sends them like a typed turn), so answer
// detection must not read them as the owner's reply.
func TestIsInjectedUserTextCoversAdmiralWakesAndStepPosts(t *testing.T) {
	cases := []struct {
		name, text string
		want       bool
	}{
		{"wake raw", "@Admiral Lookout wake #7: 2 open escalations. Propose an action.", true},
		{"wake delegated", "Use the admiral subagent to handle this request:\n\nLookout wake #7: 2 open escalations.", true},
		{"wake delegated no escalations", "Use the admiral subagent to handle this request:\n\nLookout wake #8: no escalations are listed", true},
		{"step raw", "@Admiral [commandem owner step t-1a2b3c4d] Approve the plan", true},
		{"step delegated", "Use the admiral subagent to handle this request:\n\n[commandem owner step t-1a2b3c4d] Approve the plan", true},
		{"step with automatic prefix", "⟳ commandem automatic v1: operator_note\n[commandem owner step t-1] x", true},
		{"peer lane note", "[note from @admiral] (From another agent lane, not the owner.)\n\nx", true},
		{"owner types a bare note marker", "[note] remember the milk", false},
		{"owner typed answer", "Yes, approve it", false},
		{"owner typed delegated", "Use the admiral subagent to handle this request:\n\nyes approve", false},
		{"owner mentions wake later", "I saw the Lookout wake #7 earlier, approve it", false},
		{"owner mentions step later", "about [commandem owner step t-1] approve", false},
	}
	for _, c := range cases {
		if got := IsInjectedUserText(c.text); got != c.want {
			t.Errorf("%s: IsInjectedUserText(%q) = %v, want %v", c.name, c.text, got, c.want)
		}
	}
}
