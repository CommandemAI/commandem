package grokbin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvAtLooseStateDirNamesTheFix(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "state")
	if err := os.Mkdir(state, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(state, 0755); err != nil {
		t.Fatal(err)
	}
	_, err := EnvAt(bin, state)
	if err == nil || !strings.Contains(err.Error(), "chmod 700 "+state) {
		t.Fatalf("error must name `chmod 700 %s`, got %v", state, err)
	}
}
