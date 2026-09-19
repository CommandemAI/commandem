package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreflightVerifyCommand(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "gate.sh")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	nonExecutable := filepath.Join(dir, "not-executable.sh")
	if err := os.WriteFile(nonExecutable, []byte("exit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spacedDir := filepath.Join(dir, "with space")
	if err := os.Mkdir(spacedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	spacedExecutable := filepath.Join(spacedDir, "gate.sh")
	if err := os.WriteFile(spacedExecutable, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		command string
		want    string
	}{
		{name: "empty"},
		{name: "shell expression stays deferred", command: "go test ./..."},
		{name: "relative project path stays deferred", command: "./scripts/verify.sh"},
		{name: "executable absolute path", command: executable},
		{name: "unquoted executable path with spaces", command: spacedExecutable, want: "shell-quote"},
		{name: "quoted executable path with spaces", command: "'" + spacedExecutable + "'"},
		{name: "missing absolute path", command: filepath.Join(dir, "missing.sh"), want: "unavailable"},
		{name: "directory", command: dir, want: "is a directory"},
		{name: "non executable", command: nonExecutable, want: "not executable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := preflightVerifyCommand(tt.command)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("preflightVerifyCommand(%q): %v", tt.command, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("preflightVerifyCommand(%q) = %v, want error containing %q", tt.command, err, tt.want)
			}
		})
	}
}
