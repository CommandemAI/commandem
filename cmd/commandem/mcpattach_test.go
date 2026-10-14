package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPSpecFor(t *testing.T) {
	// A lone http(s) target is a REMOTE server.
	if s := mcpSpecFor([]string{"https://api.anthropic.com/v1/design/mcp"}, nil, nil); s["type"] != "http" ||
		s["url"] != "https://api.anthropic.com/v1/design/mcp" {
		t.Errorf("remote spec = %+v", s)
	}
	// Anything else is a stdio command + args.
	s := mcpSpecFor([]string{"npx", "-y", "@scope/pkg", "/data"}, nil, nil)
	if s["command"] != "npx" {
		t.Fatalf("stdio command = %v", s["command"])
	}
	args, _ := s["args"].([]any)
	if len(args) != 3 || args[0] != "-y" || args[2] != "/data" {
		t.Errorf("stdio args = %+v", args)
	}
	// A bare command with no args carries no args key.
	if s := mcpSpecFor([]string{"my-server"}, nil, nil); s["command"] != "my-server" || s["args"] != nil {
		t.Errorf("bare command spec = %+v", s)
	}
}

func TestEnsureMCPServerAdditiveAndSafe(t *testing.T) {
	dir := t.TempDir()
	// Pre-existing config with the user's OWN server + an unrelated top-level key:
	// both must survive (additive merge, never clobber).
	seed := `{"mcpServers":{"mine":{"command":"keepme"}},"otherKey":"preserve"}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if wrote, err := ensureMCPServer(dir, "figma", map[string]any{"type": "http", "url": "https://x/mcp"}, false); err != nil || !wrote {
		t.Fatalf("add: (%v,%v)", wrote, err)
	}
	_, servers, err := readMCP(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := servers["mine"]; !ok {
		t.Error("clobbered the user's existing server")
	}
	if _, ok := servers["figma"]; !ok {
		t.Error("new server not added")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	var root map[string]any
	_ = json.Unmarshal(raw, &root)
	if root["otherKey"] != "preserve" {
		t.Error("dropped an unrelated top-level key")
	}

	// Re-add without --force is a no-op (never silently replace).
	if wrote, err := ensureMCPServer(dir, "figma", map[string]any{"type": "http", "url": "https://CHANGED"}, false); err != nil || wrote {
		t.Errorf("re-add without force wrote = %v (want false)", wrote)
	}
	// --force replaces.
	if wrote, _ := ensureMCPServer(dir, "figma", map[string]any{"type": "http", "url": "https://CHANGED"}, true); !wrote {
		t.Error("--force did not replace")
	}
	_, servers, _ = readMCP(dir)
	if m, _ := servers["figma"].(map[string]any); m["url"] != "https://CHANGED" {
		t.Errorf("force replace failed: %+v", servers["figma"])
	}
}

// A corrupt .mcp.json must be REFUSED, never overwritten -- the user's config is
// theirs, and silently clobbering unparseable JSON would destroy their servers.
func TestEnsureMCPServerRefusesCorrupt(t *testing.T) {
	dir := t.TempDir()
	corrupt := []byte(`{"mcpServers": {NOT JSON`)
	p := filepath.Join(dir, ".mcp.json")
	if err := os.WriteFile(p, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureMCPServer(dir, "x", map[string]any{"command": "y"}, true); err == nil {
		t.Fatal("expected an error on corrupt .mcp.json, got nil")
	}
	after, _ := os.ReadFile(p)
	if string(after) != string(corrupt) {
		t.Error("corrupt .mcp.json was modified; it must be left untouched")
	}
}

func TestMcpSpecForRemoteHeaders(t *testing.T) {
	s := mcpSpecFor([]string{"https://aiplatform.googleapis.com/mcp"},
		map[string]string{"Authorization": "Bearer tok123"}, nil)
	if s["type"] != "http" || s["url"] != "https://aiplatform.googleapis.com/mcp" {
		t.Fatalf("bad remote spec: %+v", s)
	}
	h, ok := s["headers"].(map[string]any)
	if !ok || h["Authorization"] != "Bearer tok123" {
		t.Fatalf("headers not written: %+v", s["headers"])
	}
	// stdio spec never carries headers
	st := mcpSpecFor([]string{"npx", "-y", "@x/y"}, map[string]string{"K": "V"}, nil)
	if _, has := st["headers"]; has {
		t.Fatalf("stdio spec should not carry headers: %+v", st)
	}
}

// A stdio spec carries an env map (--env NAME references only); a remote/http
// spec never does, even if one is accidentally supplied.
func TestMcpSpecForStdioEnv(t *testing.T) {
	s := mcpSpecFor([]string{"npx", "-y", "@zencoderai/slack-mcp-server"}, nil,
		map[string]string{"SLACK_BOT_TOKEN": "${SLACK_BOT_TOKEN}", "SLACK_TEAM_ID": "${SLACK_TEAM_ID}"})
	env, ok := s["env"].(map[string]any)
	if !ok {
		t.Fatalf("no env in stdio spec: %+v", s)
	}
	if env["SLACK_BOT_TOKEN"] != "${SLACK_BOT_TOKEN}" || env["SLACK_TEAM_ID"] != "${SLACK_TEAM_ID}" {
		t.Errorf("env refs wrong: %+v", env)
	}
	remote := mcpSpecFor([]string{"https://mcp.example.com"}, nil, map[string]string{"K": "V"})
	if _, has := remote["env"]; has {
		t.Fatalf("remote spec should never carry env: %+v", remote)
	}
}
