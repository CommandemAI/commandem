package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// commandem_open reaches internal/actions, whose Open* print a "commandem:
// opened ..." line with fmt.Printf. Served over stdio, every byte on the
// protocol stream must be a JSON-RPC response; that line belongs on stderr.
// Driven through mcpServeStdio (the real server entry) so the guard is
// exercised exactly as `commandem mcp` runs it.
func TestMCPOpenKeepsStdoutPureJSONRPC(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMUX", "")

	// A harmless fake `code` wins exec.LookPath, so OpenCode succeeds and
	// prints without launching the real VS Code.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	repo := filepath.Join(home, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}

	protoFile, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	savedOut, savedErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = protoFile, errFile
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"commandem_open","arguments":{"project":"acme","target":"code"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"ping"}` + "\n"
	serveErr := mcpServeStdio(context.Background(), strings.NewReader(in))
	os.Stdout, os.Stderr = savedOut, savedErr
	if serveErr != nil {
		t.Fatalf("serve: %v", serveErr)
	}
	if os.Stdout != savedOut {
		t.Fatal("mcpServeStdio did not restore os.Stdout")
	}

	proto, _ := os.ReadFile(protoFile.Name())
	diag, _ := os.ReadFile(errFile.Name())
	lines := strings.Split(strings.TrimSpace(string(proto)), "\n")
	if len(lines) != 2 {
		t.Fatalf("want exactly 2 JSON-RPC lines on stdout, got %d:\n%s", len(lines), proto)
	}
	for _, l := range lines {
		var r struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal([]byte(l), &r); err != nil || r.JSONRPC != "2.0" {
			t.Errorf("non-JSON-RPC line on the protocol stream: %q", l)
		}
	}
	if !strings.Contains(string(proto), "Opened acme in code") {
		t.Errorf("open did not succeed: %s", proto)
	}
	if !strings.Contains(string(diag), "commandem: opened VS Code") {
		t.Errorf("the action's own message should land on stderr; stderr was %q", diag)
	}
}
