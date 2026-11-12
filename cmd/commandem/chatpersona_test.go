package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveChatPersonaBuiltinTemplate(t *testing.T) {
	p, err := resolveChatPersona(t.TempDir(), "reviewer")
	if err != nil || p == nil {
		t.Fatalf("reviewer template: %v %v", p, err)
	}
	if p.Role != "reviewer" || strings.TrimSpace(p.System) == "" {
		t.Fatalf("want role+instructions, got %+v", p)
	}
}

func TestResolveChatPersonaProjectShadowsTemplate(t *testing.T) {
	dir := t.TempDir()
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"Mine\"\nslug = \"reviewer\"\nsystem = \"PROJECT-OWNED\"\n[persona]\nrole = \"tester\"\n"
	ad := filepath.Join(dir, ".commandem", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ad, "reviewer.toml"), []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := resolveChatPersona(dir, "reviewer")
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	if p.System != "PROJECT-OWNED" || p.Role != "tester" {
		t.Fatalf("project definition must shadow the template: %+v", p)
	}
}

func TestResolveChatPersonaRefusals(t *testing.T) {
	if p, err := resolveChatPersona(t.TempDir(), ""); p != nil || err != nil {
		t.Fatal("empty = no persona, no error")
	}
	if _, err := resolveChatPersona(t.TempDir(), "../etc/passwd"); err == nil {
		t.Fatal("a path-shaped slug must be refused")
	}
	if _, err := resolveChatPersona(t.TempDir(), "no-such-persona"); err == nil {
		t.Fatal("unknown slug must error")
	}
}
