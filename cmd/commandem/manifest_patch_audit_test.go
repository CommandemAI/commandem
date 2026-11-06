package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"testing"
)

func TestAuditManifestPinnedLinkPatchPreservesOtherFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := roleFixture(t, `check_command = "go test ./..."
run_command = "serve"
tags = ["keep"]
[privacy]
classification = "confidential"
restricted_paths = ["private/**"]
[memory]
share = false
[limits]
on_exhausted = "queue"
`)
	input, err := os.CreateTemp(t.TempDir(), "patch")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	input.WriteString(`{"pinned_links":["https://example.com"]}`)
	input.Seek(0, 0)
	old := os.Stdin
	os.Stdin = input
	defer func() { os.Stdin = old }()
	code, _, diag := roleVerb(t, "manifest", "role-fixture", "--write", "--json")
	if code != 0 {
		t.Fatalf("patch exit=%d: %s", code, diag)
	}
	got, err := registry.ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.CheckCommand != "go test ./..." || got.RunCommand != "serve" || len(got.Tags) != 1 || got.Privacy.Classification != "confidential" || len(got.Privacy.RestrictedPaths) != 1 || got.Memory.Share == nil || *got.Memory.Share || got.Limits.OnExhausted != "queue" {
		t.Fatalf("partial patch wiped unrelated fields: %+v", got)
	}
	if len(got.PinnedLinks) != 1 {
		t.Fatal("patch was not delivered")
	}
	input.Truncate(0)
	input.Seek(0, 0)
	input.WriteString(`{"run_command":"","pinned_links":[]}`)
	input.Seek(0, 0)
	code, _, diag = roleVerb(t, "manifest", "role-fixture", "--write")
	if code != 0 {
		t.Fatalf("clear exit=%d: %s", code, diag)
	}
	got, err = registry.ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunCommand != "" || len(got.PinnedLinks) != 0 || got.CheckCommand == "" {
		t.Fatalf("explicit clear failed: %+v", got)
	}
}
