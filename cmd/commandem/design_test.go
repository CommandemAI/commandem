package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyDesignRef(t *testing.T) {
	cases := []struct {
		ref  string
		kind string
		err  bool
	}{
		{"https://www.figma.com/design/abc123/My-App?node-id=1-2", designFigma, false},
		{"https://figma.com/file/abc123/My-App", designFigma, false},
		{"https://claude.ai/public/artifacts/8f3d2c1a", designArtifactURL, false},
		{"mockup.html", designHTML, false},
		{"/tmp/shot.PNG", designImage, false},
		{"screen.webp", designImage, false},
		{"https://example.com/design.png", "", true}, // arbitrary URLs refused
		{"notes.txt", "", true},
		{"https://claude.ai/chat/xyz", "", true}, // a chat link is not a published artifact
	}
	for _, c := range cases {
		kind, msg := classifyDesignRef(c.ref)
		if c.err && msg == "" {
			t.Errorf("%s: want error, got kind %q", c.ref, kind)
		}
		if !c.err && (msg != "" || kind != c.kind) {
			t.Errorf("%s: kind=%q err=%q, want %q", c.ref, kind, msg, c.kind)
		}
	}
}

func TestEnsureFigmaMCP(t *testing.T) {
	dir := t.TempDir()

	// Fresh repo: creates .mcp.json with the figma server.
	changed, err := ensureFigmaMCP(dir, false)
	if err != nil || !changed {
		t.Fatalf("fresh: changed=%v err=%v", changed, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	var root map[string]any
	if json.Unmarshal(b, &root) != nil {
		t.Fatal("wrote invalid JSON")
	}
	figma := root["mcpServers"].(map[string]any)["figma"].(map[string]any)
	if figma["url"] != figmaMCPURL || figma["type"] != "http" {
		t.Errorf("figma entry = %v", figma)
	}

	// Idempotent: second call is a no-op.
	if changed, _ := ensureFigmaMCP(dir, false); changed {
		t.Error("second call should not rewrite")
	}

	// Additive: existing servers survive the merge.
	seed := []byte(`{"mcpServers":{"custom":{"type":"stdio","command":"x"}}}`)
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, ".mcp.json"), seed, 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := ensureFigmaMCP(dir2, false); err != nil || !changed {
		t.Fatalf("merge: changed=%v err=%v", changed, err)
	}
	b2, _ := os.ReadFile(filepath.Join(dir2, ".mcp.json"))
	var root2 map[string]any
	_ = json.Unmarshal(b2, &root2)
	servers := root2["mcpServers"].(map[string]any)
	if servers["custom"] == nil || servers["figma"] == nil {
		t.Errorf("merge lost a server: %v", servers)
	}

	// Corrupt config: refused, never clobbered.
	dir3 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir3, ".mcp.json"), []byte("{not json"), 0o644)
	if _, err := ensureFigmaMCP(dir3, false); err == nil {
		t.Error("corrupt .mcp.json must be refused")
	}
	if b3, _ := os.ReadFile(filepath.Join(dir3, ".mcp.json")); string(b3) != "{not json" {
		t.Error("corrupt file was modified")
	}
}

func TestDesignTaskComposition(t *testing.T) {
	figma := designTask(designFigma, "https://figma.com/design/x", "", "match dark mode")
	for _, want := range []string{"figma.com/design/x", "Figma MCP", "design tokens", "match dark mode"} {
		if !strings.Contains(figma, want) {
			t.Errorf("figma task missing %q:\n%s", want, figma)
		}
	}
	img := designTask(designImage, "shot.png", "design/shot.png", "")
	if !strings.Contains(img, "design/shot.png") || !strings.Contains(img, "source of truth") {
		t.Errorf("image task wrong:\n%s", img)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || (len(s) > 0 && indexOf(s, sub) >= 0))
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// TestDesignVerifyPrompt pins the two-image verify instruction: both image
// paths present, the structured verdict/gaps format, intent-not-pixels
// judging, and the user's extra constraints.
func TestDesignVerifyPrompt(t *testing.T) {
	p := designVerifyPrompt("/tmp/mock.png", "/tmp/impl.png", "ignore the footer")
	for _, want := range []string{
		"/tmp/mock.png", "/tmp/impl.png",
		"MATCHES / CLOSE / DIVERGES",
		"[high|medium|low]",
		"not gaps",
		"ignore the footer",
		"Do not modify any files.",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("verify prompt missing %q", want)
		}
	}
	if strings.Contains(designVerifyPrompt("m", "i", ""), "Additional constraints") {
		t.Error("no extra constraints section when none were given")
	}
}
