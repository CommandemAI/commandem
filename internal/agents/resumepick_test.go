package agents

import "testing"

// The pref decides WHICH conversation @latest reopens, and both settings are
// legitimate -- so the parsing must be exact. A typo silently falling into
// "recent" would reattach the app to a session the user was holding in an IDE,
// which is the failure the default exists to avoid.
func TestResumePickPrefersRecent(t *testing.T) {
	cases := map[string]bool{
		"recent":      true,
		"RECENT":      true,
		"  recent  ":  true,
		"commandem":   false,
		"":            false,
		"newest":      false, // plausible synonym, deliberately NOT accepted
		"recently":    false,
		"most-recent": false,
	}
	for in, want := range cases {
		t.Setenv("COMMANDEM_CHAT_RESUME_PICK", in)
		if got := resumePickPrefersRecent(); got != want {
			t.Errorf("COMMANDEM_CHAT_RESUME_PICK=%q -> %v, want %v", in, got, want)
		}
	}
}

// Unset must behave exactly like the default, not like an error.
func TestResumePickDefaultIsCommandem(t *testing.T) {
	t.Setenv("COMMANDEM_CHAT_RESUME_PICK", "")
	if resumePickPrefersRecent() {
		t.Error("unset pref chose 'recent'; the default must stay commandem-owned")
	}
}
