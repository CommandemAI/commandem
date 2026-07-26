package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// TestPickResumableSkipsHugeSessions is the regression test for the phantom
// "an agent is already running": @latest used to resume the newest on-disk
// session unconditionally, and a 68MB / 12k-turn transcript wedged the
// single-flight lock for minutes while claude reloaded it. pickResumable now
// skips anything over maxResumableBytes and walks to the next smaller session.
func TestPickResumableSkipsHugeSessions(t *testing.T) {
	sessions := []claude.Session{ // newest-first
		{ID: "newest-huge", Path: "huge"},
		{ID: "mid-ok", Path: "ok"},
		{ID: "old-ok", Path: "old"},
	}
	sizes := map[string]int64{
		"huge": 68 << 20, // 68MB -> skipped
		"ok":   100 << 10,
		"old":  5 << 20,
	}
	sizeOf := func(p string) int64 { return sizes[p] }

	if got := pickResumable(sessions, sizeOf); got != "mid-ok" {
		t.Errorf("huge newest should be skipped: got %q, want mid-ok", got)
	}
	// All over the cap -> "" so the caller opens a fresh session (never hangs).
	if got := pickResumable(sessions, func(string) int64 { return 99 << 20 }); got != "" {
		t.Errorf("all-too-large should yield empty, got %q", got)
	}
	// Newest already within the cap -> resumed directly.
	if got := pickResumable(sessions, func(string) int64 { return 1 << 10 }); got != "newest-huge" {
		t.Errorf("small newest should resume directly, got %q", got)
	}
	// Exactly at the cap is allowed (boundary).
	atCap := func(p string) int64 {
		if p == "huge" {
			return maxResumableBytes
		}
		return 1 << 10
	}
	if got := pickResumable(sessions, atCap); got != "newest-huge" {
		t.Errorf("at-cap should be allowed, got %q", got)
	}
	// Empty list -> "".
	if got := pickResumable(nil, sizeOf); got != "" {
		t.Errorf("empty list -> empty, got %q", got)
	}
}

// TestResumableLastChatGate covers the @latest step-1 gate: the RECORDED
// last-chat is your explicit last session, so it resumes up to the high
// maxLastChatResumeBytes ceiling (a normal long session that exceeded the low
// 25MB guess cap now resumes -- the "won't resume my last session" fix). Only a
// genuinely pathological transcript past 150MB is skipped, falling through to
// the gated on-disk pick.
func TestResumableLastChatGate(t *testing.T) {
	const id = "sess-1"
	cases := []struct {
		name   string
		id     string
		exists bool
		size   int64
		want   string
	}{
		{"small resumes", id, true, 5 << 20, id},
		// A 106MB last session -- over the 25MB GUESS cap but the user's real
		// last session -- now RESUMES (it used to be skipped for an older one).
		{"over-25MB-guess-cap still resumes (explicit last chat)", id, true, 106 << 20, id},
		{"at last-chat ceiling resumes (boundary)", id, true, maxLastChatResumeBytes, id},
		{"past 150MB ceiling skipped", id, true, 200 << 20, ""},
		{"missing file skipped", id, false, 1 << 10, ""},
		{"empty id skipped", "", true, 1 << 10, ""},
	}
	for _, c := range cases {
		if got := resumableLastChat(c.id, c.exists, c.size, maxLastChatResumeBytes); got != c.want {
			t.Errorf("%s: resumableLastChat(%q,%v,%d)=%q want %q",
				c.name, c.id, c.exists, c.size, got, c.want)
		}
	}
}

// TestLargeSessionNotice: an over-cap resumed session (an explicit pick,
// which the gate can't refuse) surfaces a warning; a within-cap one is
// silent (the normal case, including every @latest pick).
func TestLargeSessionNotice(t *testing.T) {
	if got := largeSessionNotice(5 << 20); got != "" {
		t.Errorf("within-cap should be silent, got %q", got)
	}
	if got := largeSessionNotice(maxResumableBytes); got != "" {
		t.Errorf("at-cap should be silent, got %q", got)
	}
	note := largeSessionNotice(106 << 20)
	if note == "" {
		t.Fatal("over-cap should warn")
	}
	if !strings.Contains(note, "106 MB") {
		t.Errorf("notice should report the size in MB, got %q", note)
	}
}

// TestResumeCeilingBytes pins the escape hatch: default 150MB, env-overridable,
// floored at 1MB so a typo can't make every session "too large".
func TestResumeCeilingBytes(t *testing.T) {
	t.Setenv("COMMANDEM_CHAT_RESUME_MAX_MB", "")
	if got := resumeCeilingBytes(); got != maxLastChatResumeBytes {
		t.Errorf("default = %d, want %d", got, maxLastChatResumeBytes)
	}
	t.Setenv("COMMANDEM_CHAT_RESUME_MAX_MB", "500")
	if got := resumeCeilingBytes(); got != 500<<20 {
		t.Errorf("override = %d, want 500MB", got)
	}
	t.Setenv("COMMANDEM_CHAT_RESUME_MAX_MB", "0")
	if got := resumeCeilingBytes(); got != maxLastChatResumeBytes {
		t.Errorf("sub-floor value must keep the default, got %d", got)
	}
	t.Setenv("COMMANDEM_CHAT_RESUME_MAX_MB", "banana")
	if got := resumeCeilingBytes(); got != maxLastChatResumeBytes {
		t.Errorf("garbage must keep the default, got %d", got)
	}
}
