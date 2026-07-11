package main

import (
	"strings"
	"testing"
)

func TestNoisyLine(t *testing.T) {
	present := []string{"api", "web", "cli"}

	if got := noisyLine(nil, present, 5); got != "" {
		t.Errorf("empty flaps should be quiet, got %q", got)
	}
	if got := noisyLine(map[string]int{"api": 3}, present, 5); got != "" {
		t.Errorf("below threshold should be quiet, got %q", got)
	}
	if got := noisyLine(map[string]int{"gone": 9}, present, 5); got != "" {
		t.Errorf("a project not in the snapshot should not be named, got %q", got)
	}

	got := noisyLine(map[string]int{"api": 6, "web": 9, "cli": 2}, present, 5)
	if !strings.Contains(got, "web (9 alerts/24h)") || !strings.Contains(got, "api (6 alerts/24h)") {
		t.Errorf("noisy line missing expected entries: %q", got)
	}
	if strings.Contains(got, "cli") {
		t.Errorf("below-threshold project should not appear: %q", got)
	}
	if strings.Index(got, "web") > strings.Index(got, "api") {
		t.Errorf("should be strongest-first (web before api): %q", got)
	}
	if !strings.Contains(got, "commandem snooze web") {
		t.Errorf("snooze hint should target the noisiest project: %q", got)
	}
}
