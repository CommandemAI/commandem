package main

import (
	"strings"
	"testing"
	"unicode"
)

// The diagnostic `setup agents` returns when an npm install fails must be safe
// to show in the app: no terminal control sequences, no credentials, no
// private home paths (any user's), and bounded in length.
func TestScrubSetupNPMErrorStripsEscapesTokensAndHomePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	token := "ghp_" + strings.Repeat("a1B2c3", 6)
	raw := "\x1b[31mnpm ERR!\x1b[0m \x1b]0;title\x07code EACCES\n" +
		"npm ERR! //registry.npmjs.org/:_authToken=" + token + "\n" +
		"npm ERR! log: /Users/someoneelse/.npm/_logs/2026-12-07.log\n" +
		"npm ERR! log: /home/otheruser/.npm/_logs/x.log\n" +
		"npm ERR! path " + home + "/.local/lib\n"
	got := scrubSetupNPMError(raw)
	for _, bad := range []string{"\x1b", "[31m", "[0m", "]0;title", token, "someoneelse", "otheruser", home} {
		if strings.Contains(got, bad) {
			t.Errorf("scrubbed diagnostic still holds %q: %q", bad, got)
		}
	}
	for _, r := range got {
		if unicode.IsControl(r) {
			t.Errorf("control rune %U left in %q", r, got)
		}
	}
	if !strings.Contains(got, "EACCES") {
		t.Errorf("the useful part was lost: %q", got)
	}
	long := scrubSetupNPMError(strings.Repeat("npm ERR! network timeout ", 200))
	if n := len([]rune(long)); n > 400 {
		t.Errorf("diagnostic is %d runes, want at most 400", n)
	}
}
