package main

import (
	"strings"
	"testing"
)

func TestCleanDraft(t *testing.T) {
	cases := []struct{ in, want string }{
		{"feat: x\n\nbody", "feat: x\n\nbody"},
		{"  feat: x  ", "feat: x"},
		{"```\nfeat: x\n```", "feat: x"},       // bare fence
		{"```commit\nfeat: x\n```", "feat: x"}, // language after fence
		{"```\nfeat: x\nbody\n```\n", "feat: x\nbody"},
	}
	for _, c := range cases {
		if got := cleanDraft(c.in); got != c.want {
			t.Errorf("cleanDraft(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCapDiff(t *testing.T) {
	if got := capDiff("small diff", 100); got != "small diff" {
		t.Errorf("short diff modified: %q", got)
	}
	got := capDiff(strings.Repeat("x", 500), 100)
	if !strings.HasPrefix(got, strings.Repeat("x", 100)) {
		t.Error("capDiff must keep the first max bytes")
	}
	if !strings.Contains(got, "truncated") {
		t.Error("capDiff must mark the truncation")
	}
}
