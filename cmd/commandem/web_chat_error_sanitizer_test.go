package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestWebChatErrorSanitizerRewritesOnlyLeakyErrorMessages(t *testing.T) {
	var out bytes.Buffer
	s := &webChatErrorSanitizer{w: &out}
	lines := []string{
		`{"event":"delta","text":"open /Users/someone/x is a path the model may print"}`,
		`{"event":"error","message":"Your usage limit is reached; try again later.","error_class":"quota"}`,
		`{"event":"error","message":"open /Users/someone/.claude/x: permission denied","error_class":"agent"}`,
		`{"event":"sidecar_error","message":"exit status 1"}`,
	}
	// Write in awkward chunks: a split must not change the result.
	all := strings.Join(lines, "\n") + "\n"
	for i := 0; i < len(all); i += 7 {
		end := min(i+7, len(all))
		if _, err := s.Write([]byte(all[i:end])); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(got) != 4 {
		t.Fatalf("lines = %d: %q", len(got), out.String())
	}
	if got[0] != lines[0] || got[1] != lines[1] {
		t.Errorf("clean lines must pass byte for byte:\n%s\n%s", got[0], got[1])
	}
	for _, i := range []int{2, 3} {
		if strings.Contains(got[i], "/Users/") || strings.Contains(got[i], "exit status") || !strings.Contains(got[i], `"event"`) {
			t.Errorf("line %d not sanitized: %s", i, got[i])
		}
	}
	if !strings.Contains(got[2], `"error_class":"agent"`) {
		t.Errorf("other fields must survive: %s", got[2])
	}
}
