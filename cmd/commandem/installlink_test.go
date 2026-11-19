package main

import (
	"strings"
	"testing"
)

func TestInstallLinkURLAcceptAndReject(t *testing.T) {
	good := []struct{ kind, slug, project, want string }{
		{"plugin", "watermark-remover", "", "commandem://install?kind=plugin&slug=watermark-remover"},
		{"recipe", "review_diff", "Commandem", "commandem://install?kind=recipe&slug=review_diff&project=Commandem"},
		{"skill", "a1", "", "commandem://install?kind=skill&slug=a1"},
		{"mcp", "playwright", "my.proj-2", "commandem://install?kind=mcp&slug=playwright&project=my.proj-2"},
	}
	for _, g := range good {
		got, err := installLinkURL(g.kind, g.slug, g.project)
		if err != nil || got != g.want {
			t.Errorf("%v: got %q, %v; want %q", g, got, err, g.want)
		}
	}
	bad := []struct{ kind, slug, project string }{
		{"theme", "x", ""},
		{"", "x", ""},
		{"plugin", "", ""},
		{"plugin", "../etc", ""},
		{"plugin", "a/b", ""},
		{"plugin", `a\b`, ""},
		{"plugin", "A", ""},
		{"plugin", "a b", ""},
		{"plugin", "a&kind=mcp", ""},
		{"plugin", "-lead", ""},
		{"plugin", strings.Repeat("a", 65), ""},
		{"plugin", "ok", "../x"},
		{"plugin", "ok", "a/b"},
		{"plugin", "ok", "a..b"},
	}
	for _, b := range bad {
		if got, err := installLinkURL(b.kind, b.slug, b.project); err == nil {
			t.Errorf("%v: accepted as %q, want refusal", b, got)
		}
	}
}

func TestInstallLinkVerbsPrintLinkAndRefuseBadInput(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"plugins", "link", "watermark-remover"}, "commandem://install?kind=plugin&slug=watermark-remover"},
		{[]string{"recipe", "link", "review-diff"}, "commandem://install?kind=recipe&slug=review-diff"},
		{[]string{"skills", "link", "my-skill"}, "commandem://install?kind=skill&slug=my-skill"},
		{[]string{"mcp", "link", "playwright"}, "commandem://install?kind=mcp&slug=playwright"},
	} {
		code, out := execVerb(t, tc.args...)
		if code != 0 || strings.TrimSpace(out) != tc.want {
			t.Errorf("%v: code %d out %q, want %q", tc.args, code, out, tc.want)
		}
	}
	if code, _ := execVerb(t, "plugins", "link", "../x"); code == 0 {
		t.Error("path-shaped slug accepted")
	}
	if code, _ := execVerb(t, "mcp", "link", "no-such-preset"); code == 0 {
		t.Error("unknown mcp preset accepted")
	}
}
