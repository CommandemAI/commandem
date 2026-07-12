package main

import "testing"

func TestStripControl(t *testing.T) {
	cases := map[string]string{
		"plain text":           "plain text",
		"tab\there":            "tab here",     // tab -> space
		"nl\nhere":             "nlhere",       // newline dropped
		"esc\x1b]0;title\x07x": "esc]0;titlex", // OSC injection neutralized
		"csi\x1b[2Jclear":      "csi[2Jclear",  // CSI escape neutralized
		"":                     "",
	}
	for in, want := range cases {
		if got := stripControl(in); got != want {
			t.Errorf("stripControl(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWebRunIDReAcceptsNamespaced pins the output/input contract: /api/queue
// emits namespaced fleet ids ("<node>:<run_id>"), so /api/dispatch's kill
// validator MUST accept them or the phone/web fleet-kill is dead (a real
// regression the review caught).
func TestWebRunIDReAcceptsNamespaced(t *testing.T) {
	good := []string{
		"1700000000-abcdef",     // local id
		"box:1700000000-abcdef", // namespaced fleet id
		"home-server:1700-a1b2", // node name with a dash
	}
	for _, id := range good {
		if !webRunIDRe.MatchString(id) {
			t.Errorf("webRunIDRe rejected valid id %q", id)
		}
	}
	bad := []string{
		"-danger",        // leading '-' could parse as a flag
		":leading-colon", // leading ':' not allowed
		"has space",      // whitespace
		"semi;colon",     // shell metachar
		"$(inject)",      // command substitution
		"",               // empty
	}
	for _, id := range bad {
		if webRunIDRe.MatchString(id) {
			t.Errorf("webRunIDRe accepted invalid id %q", id)
		}
	}
}
