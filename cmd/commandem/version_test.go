package main

import (
	"strings"
	"testing"
)

func TestIsNewer(t *testing.T) {
	tests := []struct {
		latest, cur string
		want        bool
	}{
		{"v0.5.0", "v0.4.0", true},
		{"v0.4.0", "v0.5.0", false},
		{"v0.5.0", "v0.5.0", false},
		{"v0.10.0", "v0.9.0", true}, // numeric, not lexical
		{"v1.0.0", "v0.99.99", true},
		{"v0.5.1", "v0.5.0", true},
		{"v0.5.0", "v0.5.0-3-gabc123 (dirty)", false}, // decorated cur, same base
		{"v0.5.0", "dev", true},                       // dev current => anything newer
		{"v0.5.0", "dev+abc1234", true},
		{"not-a-tag", "v0.4.0", false}, // unparseable latest => not newer
	}
	for _, tc := range tests {
		if got := isNewer(tc.latest, tc.cur); got != tc.want {
			t.Errorf("isNewer(%q,%q)=%v want %v", tc.latest, tc.cur, got, tc.want)
		}
	}
}

func TestBaseSemver(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"v0.5.0", "v0.5.0"},
		{"v0.5.0-3-gabc1234", "v0.5.0"},
		{"0.5.0", "v0.5.0"},
		{"dev+abc", "dev+abc"},
	} {
		if got := baseSemver(tc.in); got != tc.want {
			t.Errorf("baseSemver(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestBestSemverTag(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want string
	}{
		{[]string{"v0.4.0", "v0.5.0", "v0.4.1"}, "v0.5.0"},
		{[]string{"v0.9.0", "v0.10.0"}, "v0.10.0"}, // numeric, not lexical
		{[]string{"nightly", "latest", "v0.2.0"}, "v0.2.0"},
		{[]string{"nightly", "latest"}, ""}, // no semver tags
		{nil, ""},
	} {
		if got := bestSemverTag(tc.in); got != tc.want {
			t.Errorf("bestSemverTag(%v)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestDecodeTagNames(t *testing.T) {
	js := `[{"name":"v0.5.0"},{"name":"v0.4.0"},{"name":"nightly"}]`
	got, err := decodeTagNames(strings.NewReader(js))
	if err != nil {
		t.Fatalf("decodeTagNames: %v", err)
	}
	want := []string{"v0.5.0", "v0.4.0", "nightly"}
	if len(got) != len(want) {
		t.Fatalf("decodeTagNames len=%d want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("decodeTagNames[%d]=%q want %q", i, got[i], want[i])
		}
	}
	if _, err := decodeTagNames(strings.NewReader("not json")); err == nil {
		t.Error("decodeTagNames should error on non-JSON")
	}
}

func TestResolveVersionLdflags(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "v0.5.0-test"
	if got := resolveVersion(); got != "v0.5.0-test" {
		t.Errorf("ldflags version should win: got %q", got)
	}
	// Empty falls back to build info — non-empty, never panics.
	version = ""
	if resolveVersion() == "" {
		t.Error("resolveVersion() must never be empty")
	}
}
