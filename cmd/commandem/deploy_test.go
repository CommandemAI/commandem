package main

import (
	"strings"
	"testing"
)

func TestGateReady(t *testing.T) {
	tests := []struct {
		name  string
		items []gateItem
		want  bool
	}{
		{"empty is ready", nil, true},
		{"blocking fail blocks", []gateItem{{Status: "fail", Blocking: true}}, false},
		{"advisory fail does not block", []gateItem{{Status: "fail", Blocking: false}}, true},
		{"blocking pass + advisory warn is ready",
			[]gateItem{{Status: "pass", Blocking: true}, {Status: "warn", Blocking: false}}, true},
		{"skip is not a fail", []gateItem{{Status: "skip", Blocking: true}}, true},
		{"one blocking fail among passes blocks",
			[]gateItem{{Status: "pass", Blocking: true}, {Status: "fail", Blocking: true}}, false},
	}
	for _, tt := range tests {
		if got := gateReady(tt.items); got != tt.want {
			t.Errorf("%s: gateReady = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestIsTrunkBranch(t *testing.T) {
	for _, b := range []string{"main", "master", "trunk", ""} {
		if !isTrunkBranch(b) {
			t.Errorf("%q should be a trunk branch", b)
		}
	}
	for _, b := range []string{"feature/x", "dev", "release-1.0"} {
		if isTrunkBranch(b) {
			t.Errorf("%q should not be a trunk branch", b)
		}
	}
}

func TestGateFirstLine(t *testing.T) {
	if got := gateFirstLine(""); got != "(no output)" {
		t.Errorf("empty => %q", got)
	}
	if got := gateFirstLine("  line1\nline2\n"); got != "line1" {
		t.Errorf("multiline => %q, want line1", got)
	}
	if got := gateFirstLine(strings.Repeat("x", 300)); len([]rune(got)) > 200 {
		t.Errorf("long line not capped: %d runes", len([]rune(got)))
	}
}
