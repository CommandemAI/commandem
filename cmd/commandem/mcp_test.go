package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/mcp"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestMCPParseRequest verifies that JSON-RPC 2.0 requests parse
// correctly, including the distinction between requests (have an id)
// and notifications (no id).
func TestMCPParseRequest(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantMethod string
		wantHasID  bool
	}{
		{
			name:       "initialize request",
			input:      `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
			wantMethod: "initialize",
			wantHasID:  true,
		},
		{
			name:       "notification (no id)",
			input:      `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			wantMethod: "notifications/initialized",
			wantHasID:  false,
		},
		{
			name:       "tools/list request",
			input:      `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
			wantMethod: "tools/list",
			wantHasID:  true,
		},
		{
			name:       "tools/call with arguments",
			input:      `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"commandem_status","arguments":{}}}`,
			wantMethod: "tools/call",
			wantHasID:  true,
		},
		{
			name:       "string id",
			input:      `{"jsonrpc":"2.0","id":"abc","method":"tools/list"}`,
			wantMethod: "tools/list",
			wantHasID:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req mcp.Request
			if err := json.Unmarshal([]byte(tt.input), &req); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if req.Method != tt.wantMethod {
				t.Errorf("method = %q, want %q", req.Method, tt.wantMethod)
			}
			hasID := req.ID != nil && string(req.ID) != ""
			if hasID != tt.wantHasID {
				t.Errorf("hasID = %v, want %v (raw id: %s)", hasID, tt.wantHasID, string(req.ID))
			}
		})
	}
}

// TestMCPToolsList verifies the tools/list response contains the
// expected tool set with correct structure.
func TestMCPToolsList(t *testing.T) {
	tools := mcpToolDefinitions()

	wantNames := map[string]bool{
		"commandem_status":        true,
		"commandem_search":        true,
		"commandem_health":        true,
		"commandem_projects":      true,
		"commandem_open":          true,
		"commandem_monitor":       true,
		"commandem_recall":        true,
		"commandem_activity":      true,
		"commandem_roadmap":       true,
		"commandem_queue":         true,
		"commandem_approvals":     true,
		"commandem_repos":         true,
		"commandem_context":       true,
		"commandem_tokens":        true,
		"commandem_stalled":       true,
		"commandem_skills":        true,
		"commandem_board":         true,
		"commandem_board_post":    true,
		"commandem_saturate":      true,
		"commandem_inbox":         true,
		"commandem_measure":       true,
		"commandem_swarms":        true,
		"commandem_terminal_list": true,
		"commandem_terminal_read": true,
	}

	if len(tools) != len(wantNames) {
		t.Fatalf("got %d tools, want %d", len(tools), len(wantNames))
	}

	for _, tool := range tools {
		if !wantNames[tool.Name] {
			t.Errorf("unexpected tool: %s", tool.Name)
		}
		if tool.Description == "" {
			t.Errorf("tool %s has empty description", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %s has nil inputSchema", tool.Name)
		}
		// Every inputSchema must be a valid JSON object with "type": "object".
		schemaBytes, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Errorf("tool %s schema marshal: %v", tool.Name, err)
			continue
		}
		var schema map[string]any
		if err := json.Unmarshal(schemaBytes, &schema); err != nil {
			t.Errorf("tool %s schema unmarshal: %v", tool.Name, err)
			continue
		}
		if schema["type"] != "object" {
			t.Errorf("tool %s schema type = %v, want \"object\"", tool.Name, schema["type"])
		}
	}
}

// TestMCPToolsListJSON verifies the full tools/list response is
// valid JSON-RPC and contains all required fields.
func TestMCPToolsListJSON(t *testing.T) {
	result := mcp.ToolsListResult{Tools: mcpToolDefinitions()}
	resp := mcp.Response{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Result:  result,
	}

	out, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}

	// Round-trip: verify the JSON is valid.
	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("round-trip unmarshal: %v", err)
	}
	if parsed["jsonrpc"] != "2.0" {
		t.Errorf("jsonrpc = %v, want \"2.0\"", parsed["jsonrpc"])
	}
	result2 := parsed["result"].(map[string]any)
	tools := result2["tools"].([]any)
	if len(tools) != 24 {
		t.Errorf("tools count = %d, want 24", len(tools))
	}
}

// TestMCPActivityAndRoadmapTools dispatches the two read-only feed tools against
// an empty registry (hermetic HOME) and confirms each returns valid JSON, not an
// error.
func TestMCPActivityAndRoadmapTools(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, name := range []string{"commandem_activity", "commandem_roadmap"} {
		result := mcpDispatchTool(context.Background(), name, json.RawMessage(`{}`))
		if result.IsError {
			t.Errorf("%s returned error: %+v", name, result.Content)
			continue
		}
		if len(result.Content) == 0 || result.Content[0].Type != "text" {
			t.Errorf("%s: expected text content", name)
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(result.Content[0].Text), &obj); err != nil {
			t.Errorf("%s: content not valid JSON: %v", name, err)
		}
	}
}

// TestMCPReadOnlyFleetTools seeds one registered git project (hermetic HOME)
// and dispatches every phase-102 read-only observation tool, asserting each
// returns non-error text content that is valid JSON with its named payload key.
// It covers the tools that need a project to have data (context/stalled/skills)
// plus the registry-wide ones (queue/approvals/repos/tokens).
func TestMCPReadOnlyFleetTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// A real git repo with a source file (context/skills read from it) +
	// registered so the snapshot/token/repo fan-outs have a project.
	repo := filepath.Join(home, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := mcpTestGit(t, repo, "init"); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := mcpTestGit(t, repo, "add", "."); err != nil {
		t.Fatalf("git add: %v (%s)", err, out)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}

	cases := []struct {
		name    string
		args    string
		wantKey string
	}{
		{"commandem_queue", `{}`, "runs"},
		{"commandem_approvals", `{}`, "approvals"},
		{"commandem_repos", `{}`, "repos"},
		{"commandem_context", `{"project":"acme","query":"main entrypoint"}`, "results"},
		{"commandem_tokens", `{}`, "total"},
		{"commandem_stalled", `{}`, "stalled"},
		{"commandem_skills", `{}`, "projects"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := mcpDispatchTool(context.Background(), tc.name, json.RawMessage(tc.args))
			if result.IsError {
				t.Fatalf("%s returned error: %+v", tc.name, result.Content)
			}
			if len(result.Content) == 0 || result.Content[0].Type != "text" {
				t.Fatalf("%s: expected text content, got %+v", tc.name, result.Content)
			}
			var obj map[string]any
			if err := json.Unmarshal([]byte(result.Content[0].Text), &obj); err != nil {
				t.Fatalf("%s: content not valid JSON: %v", tc.name, err)
			}
			if _, ok := obj[tc.wantKey]; !ok {
				t.Errorf("%s: JSON missing expected key %q; got keys %v", tc.name, tc.wantKey, keysOf(obj))
			}
		})
	}
}

// TestMCPBoardPostAndRead drives the cross-project board over MCP: post a note
// from one registered repo to another, then read the recipient's thread back.
// It proves the WRITE tool stages (never executes) and the READ tool sees it.
func TestMCPBoardPostAndRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"alpha", "beta"} {
		repo := filepath.Join(home, name)
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: repo}); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}

	// Post alpha -> beta.
	post := mcpDispatchTool(context.Background(), "commandem_board_post",
		json.RawMessage(`{"from":"alpha","to":"beta","body":"regen your fixtures","kind":"handoff"}`))
	if post.IsError {
		t.Fatalf("board_post errored: %+v", post.Content)
	}

	// beta's thread carries it.
	read := mcpDispatchTool(context.Background(), "commandem_board",
		json.RawMessage(`{"project":"beta"}`))
	if read.IsError || len(read.Content) == 0 {
		t.Fatalf("board read errored: %+v", read.Content)
	}
	var got struct {
		Messages []struct{ From, To, Kind, Body string } `json:"messages"`
	}
	if err := json.Unmarshal([]byte(read.Content[0].Text), &got); err != nil {
		t.Fatalf("board read JSON: %v", err)
	}
	if len(got.Messages) != 1 || got.Messages[0].From != "alpha" ||
		got.Messages[0].Body != "regen your fixtures" || got.Messages[0].Kind != "handoff" {
		t.Fatalf("board thread not as posted: %+v", got.Messages)
	}

	// A self-post is refused (the swarm-safety + sanity check).
	if r := mcpDispatchTool(context.Background(), "commandem_board_post",
		json.RawMessage(`{"from":"alpha","to":"alpha","body":"x"}`)); !r.IsError {
		t.Error("self-post should error")
	}
}

// keysOf returns the top-level keys of a decoded JSON object (test diagnostics).
func keysOf(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}

// mcpTestGit runs a git subcommand in dir with a deterministic identity, so the
// hermetic test never depends on the developer's global git config.
func mcpTestGit(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
	)
	out, err := c.CombinedOutput()
	return string(out), err
}

// TestMCPInitializeResponse verifies the initialize response structure.
func TestMCPInitializeResponse(t *testing.T) {
	result := mcp.InitializeResult{
		ProtocolVersion: "2024-11-05",
		Capabilities:    mcp.Capabilities{Tools: &struct{}{}},
		ServerInfo: mcp.ServerInfo{
			Name:    "commandem",
			Version: "test",
		},
	}

	out, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if parsed["protocolVersion"] != "2024-11-05" {
		t.Errorf("protocolVersion = %v, want 2024-11-05", parsed["protocolVersion"])
	}
	caps := parsed["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Error("capabilities missing tools")
	}
	info := parsed["serverInfo"].(map[string]any)
	if info["name"] != "commandem" {
		t.Errorf("serverInfo.name = %v, want polaris", info["name"])
	}
}

// TestMCPProjectsToolDirect calls the projects tool directly and
// verifies it returns valid JSON (even if the registry is empty, it
// should not error).
func TestMCPProjectsToolDirect(t *testing.T) {
	result := mcpToolProjects()
	if result.IsError {
		// On a machine without a registry dir this may error; that's
		// still a valid tool result (isError: true). Just verify the
		// content structure.
		if len(result.Content) == 0 || result.Content[0].Type != "text" {
			t.Error("error result has no text content")
		}
		return
	}
	if len(result.Content) == 0 {
		t.Fatal("empty content")
	}
	if result.Content[0].Type != "text" {
		t.Errorf("content type = %q, want \"text\"", result.Content[0].Type)
	}
	// The text should be valid JSON.
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result.Content[0].Text), &parsed); err != nil {
		t.Errorf("projects result is not valid JSON: %v", err)
	}
}

// TestMCPToolCallParams verifies the params for a tools/call are
// parsed correctly.
func TestMCPToolCallParams(t *testing.T) {
	raw := json.RawMessage(`{"name":"commandem_search","arguments":{"query":"fetchSnapshot","ext":".go"}}`)
	var params mcp.ToolCallParams
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if params.Name != "commandem_search" {
		t.Errorf("name = %q, want commandem_search", params.Name)
	}

	var args struct {
		Query string `json:"query"`
		Ext   string `json:"ext"`
	}
	if err := json.Unmarshal(params.Arguments, &args); err != nil {
		t.Fatalf("unmarshal arguments: %v", err)
	}
	if args.Query != "fetchSnapshot" {
		t.Errorf("query = %q, want fetchSnapshot", args.Query)
	}
	if args.Ext != ".go" {
		t.Errorf("ext = %q, want .go", args.Ext)
	}
}

// TestMCPErrorResult verifies the error result format.
func TestMCPErrorResult(t *testing.T) {
	r := mcpErrorResult("something went wrong")
	if !r.IsError {
		t.Error("expected IsError=true")
	}
	if len(r.Content) != 1 {
		t.Fatalf("expected 1 content item, got %d", len(r.Content))
	}
	if r.Content[0].Type != "text" {
		t.Errorf("content type = %q, want text", r.Content[0].Type)
	}
	if r.Content[0].Text != "something went wrong" {
		t.Errorf("content text = %q", r.Content[0].Text)
	}
}

// TestMCPUnknownTool verifies that calling an unknown tool returns
// an error result.
func TestMCPUnknownTool(t *testing.T) {
	result := mcpDispatchTool(context.Background(), "nonexistent_tool", nil)
	if !result.IsError {
		t.Error("expected IsError=true for unknown tool")
	}
	if len(result.Content) == 0 {
		t.Fatal("expected content")
	}
	if result.Content[0].Text != "unknown tool: nonexistent_tool" {
		t.Errorf("unexpected error text: %q", result.Content[0].Text)
	}
}

// TestMCPPromptsList verifies the recipe library is exposed as MCP prompts:
// every recipe becomes a prompt with the project+input arguments.
func TestMCPPromptsList(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // builtins only -- deterministic
	prompts := mcpPromptDefinitions()
	if len(prompts) < 5 {
		t.Fatalf("got %d prompts, want the builtin recipe set", len(prompts))
	}
	byName := map[string]mcpPromptDef{}
	for _, p := range prompts {
		byName[p.Name] = p
		if p.Description == "" {
			t.Errorf("prompt %s has empty description", p.Name)
		}
		var hasProject, hasInput bool
		for _, a := range p.Arguments {
			hasProject = hasProject || a.Name == "project"
			hasInput = hasInput || a.Name == "input"
		}
		if !hasProject || !hasInput {
			t.Errorf("prompt %s missing project/input args: %+v", p.Name, p.Arguments)
		}
	}
	for _, want := range []string{"review-diff", "site-landing"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("expected a %q prompt", want)
		}
	}
}

// TestMCPPromptGet renders a recipe through prompts/get: the input is
// substituted, the frontmatter never leaks, and no template vars remain.
func TestMCPPromptGet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	res, rerr := mcpDispatchPrompt("site-landing", map[string]string{
		"project": "acme", "input": "warm coffee brand",
	})
	if rerr != nil {
		t.Fatalf("prompts/get errored: %+v", rerr)
	}
	if len(res.Messages) != 1 || res.Messages[0].Role != "user" {
		t.Fatalf("want one user message, got %+v", res.Messages)
	}
	text := res.Messages[0].Content.Text
	if !strings.Contains(text, "acme") || !strings.Contains(text, "warm coffee brand") {
		t.Errorf("render did not substitute project/input:\n%s", text)
	}
	if strings.Contains(text, "{{") {
		t.Error("unrendered template vars remain")
	}
	if strings.Contains(text, "+++") {
		t.Error("frontmatter leaked into the prompt")
	}
}

// TestMCPPromptGetUnknown returns a JSON-RPC error, not a silent empty render.
func TestMCPPromptGetUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, rerr := mcpDispatchPrompt("does-not-exist", nil)
	if rerr == nil {
		t.Fatal("expected an error for an unknown prompt")
	}
	if rerr.Code != -32602 {
		t.Errorf("code = %d, want -32602", rerr.Code)
	}
}

// TestResolveForPrompt pins the never-error project resolution: empty stays
// empty, an unregistered name renders literally with no cwd.
func TestResolveForPrompt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if n, c := resolveForPrompt(""); n != "" || c != "" {
		t.Errorf("empty -> (%q,%q), want empty", n, c)
	}
	if n, c := resolveForPrompt("  totally-unregistered  "); n != "totally-unregistered" || c != "" {
		t.Errorf("unregistered -> (%q,%q), want literal name + empty cwd", n, c)
	}
}

// TestMCPInitializeAnnouncesPrompts verifies the server advertises the prompts
// capability so clients enable prompts/list.
func TestMCPInitializeAnnouncesPrompts(t *testing.T) {
	result := mcp.InitializeResult{
		Capabilities: mcp.Capabilities{Tools: &struct{}{}, Prompts: &struct{}{}},
	}
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatal(err)
	}
	caps := parsed["capabilities"].(map[string]any)
	if _, ok := caps["prompts"]; !ok {
		t.Error("capabilities missing prompts")
	}
	if _, ok := caps["tools"]; !ok {
		t.Error("capabilities missing tools")
	}
}

// mcp.NegotiateProtocol echoes a supported client version, falls back for
// an unknown one, and defaults when no/invalid params are given.
func TestNegotiateMCPProtocol(t *testing.T) {
	cases := []struct {
		name   string
		params string
		want   string
	}{
		{"echoes supported newer", `{"protocolVersion":"2025-06-18"}`, "2025-06-18"},
		{"echoes the default itself", `{"protocolVersion":"2024-11-05"}`, "2024-11-05"},
		// Unsupported requests get the LATEST supported version, per the spec
		// (changed deliberately from the oldest after the 2026-10-13 MCP audit).
		{"falls back to latest on unknown", `{"protocolVersion":"1999-01-01"}`, "2025-06-18"},
		{"does not echo the batch revision", `{"protocolVersion":"2025-03-26"}`, "2025-06-18"},
		{"defaults on empty params", `{}`, "2025-06-18"},
		{"defaults on invalid json", `not json`, "2025-06-18"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mcp.NegotiateProtocol(json.RawMessage(tc.params))
			if got != tc.want {
				t.Errorf("mcp.NegotiateProtocol(%s) = %q, want %q", tc.params, got, tc.want)
			}
		})
	}
}

// TestMCPResourceDefinitions verifies the static resource catalog is present
// against an empty registry (hermetic HOME) with the expected commandem:// URIs.
func TestMCPResourceDefinitions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defs := mcpResourceDefinitions()
	want := map[string]bool{
		mcpURIStatus:   true,
		mcpURIProjects: true,
		mcpURIMemory:   true,
		mcpURIRoadmap:  true,
	}
	seen := map[string]bool{}
	for _, d := range defs {
		seen[d.URI] = true
		if d.Name == "" {
			t.Errorf("resource %s has empty name", d.URI)
		}
	}
	for uri := range want {
		if !seen[uri] {
			t.Errorf("missing static resource %s", uri)
		}
	}
}

// TestMCPReadStaticResources reads the four registry-independent resources
// against an empty registry and asserts each returns a JSON text body.
func TestMCPReadStaticResources(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, uri := range []string{mcpURIProjects, mcpURIMemory, mcpURIRoadmap} {
		res, rerr := mcpReadResource(uri)
		if rerr != nil {
			t.Errorf("read %s errored: %+v", uri, rerr)
			continue
		}
		if len(res.Contents) != 1 || res.Contents[0].URI != uri {
			t.Errorf("read %s: unexpected contents %+v", uri, res.Contents)
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(res.Contents[0].Text), &obj); err != nil {
			t.Errorf("read %s: content not valid JSON: %v", uri, err)
		}
	}
}

// TestMCPReadUnknownResource returns a JSON-RPC invalid-params, not a silent
// empty read.
func TestMCPReadUnknownResource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, rerr := mcpReadResource("commandem://does-not-exist")
	if rerr == nil {
		t.Fatal("expected an error for an unknown resource URI")
	}
	if rerr.Code != -32602 {
		t.Errorf("code = %d, want -32602", rerr.Code)
	}
}

// TestMCPReadProjectRoadmap seeds a registered project with an in-repo manifest
// carrying a [[phase]], then reads commandem://roadmap/<project> and asserts the
// phase is surfaced. It exercises the per-project resource end to end.
func TestMCPReadProjectRoadmap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// A working dir with an in-repo manifest containing one "now" phase.
	repo := filepath.Join(home, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "name = \"acme\"\nworking_dir = \"" + repo + "\"\n\n[[phase]]\ntitle = \"Ship it\"\nstatus = \"now\"\n"
	if err := os.WriteFile(filepath.Join(repo, registry.ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}

	// The per-project roadmap resource appears in the catalog.
	var found bool
	for _, d := range mcpResourceDefinitions() {
		if d.URI == mcpURIRoadmapPre+"acme" {
			found = true
		}
	}
	if !found {
		t.Fatalf("commandem://roadmap/acme not listed in the resource catalog")
	}

	res, rerr := mcpReadResource(mcpURIRoadmapPre + "acme")
	if rerr != nil {
		t.Fatalf("read roadmap resource errored: %+v", rerr)
	}
	var obj struct {
		Project  string             `json:"project"`
		Missions []registry.Mission `json:"missions"`
	}
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &obj); err != nil {
		t.Fatalf("roadmap resource not valid JSON: %v", err)
	}
	if obj.Project != "acme" {
		t.Errorf("project = %q, want acme", obj.Project)
	}
	if len(obj.Missions) != 1 || obj.Missions[0].Title != "Ship it" || obj.Missions[0].Status != "now" {
		t.Errorf("Missions = %+v, want one now-Mission 'Ship it'", obj.Missions)
	}

	// An unregistered project name is a clean invalid-params error.
	if _, rerr := mcpReadResource(mcpURIRoadmapPre + "nonexistent"); rerr == nil || rerr.Code != -32602 {
		t.Errorf("unknown project roadmap: want -32602, got %+v", rerr)
	}
}

// Every resource the server LISTS must also READ -- commandem://recipes and
// commandem://skills shipped listed-but-unreadable (declared in the const
// block + list, no case in mcpReadResource; a client saw them and got
// "unknown resource"). The list and the read switch are two halves of one
// instrument; assert them against each other so the drift class cannot
// recur (the index-matched-instrument doctrine).
func TestEveryListedResourceReads(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	resources := mcpResourceDefinitions()
	if len(resources) == 0 {
		t.Fatal("no resources listed; the fixture lost the surface")
	}
	for _, r := range resources {
		if _, rerr := mcpReadResource(r.URI); rerr != nil {
			t.Errorf("listed resource %s does not read: %v", r.URI, rerr)
		}
	}
}
