package main

import (
	"strings"
	"testing"
)

func TestScreenshotsOffWatchExitsCleanly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if code, out := execVerb(t, "prefs", "screenshot_sources", "off"); code != 0 {
		t.Fatalf("set pref: %d %s", code, out)
	}
	code, out := execVerb(t, "screenshots", "--watch")
	if code != 0 || !strings.Contains(out, "screenshot_sources") || !strings.Contains(out, "folder+spotlight") || strings.Contains(out, "watching") {
		t.Fatalf("off --watch must return at once naming the pref: code=%d %q", code, out)
	}
}

func TestScreenshotsOffListingSaysOff(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	execVerb(t, "prefs", "screenshot_sources", "off")
	code, out := execVerb(t, "screenshots")
	if code != 0 || !strings.Contains(out, "detection is off") {
		t.Fatalf("listing must say off: %d %q", code, out)
	}
}
