package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/mcp"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

// withMCPAllowlist sets the package-level activeMCPAllowlist for the
// duration of one test and restores the previous value afterward, so a test
// in this file can never leak policy into an unrelated test sharing the same
// binary (every mcp_test.go/mcpsanitize_test.go case relies on the nil
// default).
func withMCPAllowlist(t *testing.T, al *mcpAllowlist) {
	t.Helper()
	prev := activeMCPAllowlist
	activeMCPAllowlist = al
	t.Cleanup(func() { activeMCPAllowlist = prev })
}

// mcpServeLines drives mcpHandlers() through the REAL protocol loop
// (mcp.Serve), so a refusal is asserted at the JSON-RPC wire boundary --
// exactly what a real MCP client sees -- not just a Go-level function call.
func mcpServeLines(t *testing.T, lines ...string) []mcp.Response {
	t.Helper()
	var out bytes.Buffer
	in := strings.NewReader(strings.Join(lines, "\n"))
	if err := mcp.Serve(context.Background(), in, &out, mcpHandlers()); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var got []mcp.Response
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var r mcp.Response
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("bad response line %q: %v", line, err)
		}
		got = append(got, r)
	}
	return got
}

// registerMCPProject registers one project under home with a git repo whose
// tracked file contains a unique marker string, so a search/grep-based test
// can tell which project's content actually surfaced.
func registerMCPProject(t *testing.T, home, name, marker string) string {
	t.Helper()
	dir := filepath.Join(home, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}} {
		if out, err := mcpTestGit(t, dir, args...); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	body := "package " + name + "\n\nconst marker = \"" + marker + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, name+".go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-qm", "init"}} {
		if out, err := mcpTestGit(t, dir, args...); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	return dir
}

// TestMCPAllowlistNoFlagsUnrestricted pins "with no flags, behavior is
// byte-identical to today": a nil activeMCPAllowlist (what every server has
// without --tools/--projects, the ONLY shape every pre-T4 config uses) must
// list and allow EVERY tool -- including the hard-excluded ones -- exactly
// as before this unit existed.
func TestMCPAllowlistNoFlagsUnrestricted(t *testing.T) {
	mcpHermetic(t)
	withMCPAllowlist(t, nil)

	defs := mcpToolDefinitions()
	names := map[string]bool{}
	for _, d := range defs {
		names[d.Name] = true
	}
	for _, want := range []string{
		"commandem_open", "commandem_monitor", "commandem_approvals",
		"commandem_board_post", "commandem_status", "commandem_search",
	} {
		if !names[want] {
			t.Errorf("with no allowlist flags, %s must still be listed (today's unrestricted default)", want)
		}
	}

	resp := mcpServeLines(t,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"commandem_monitor","arguments":{}}}`,
	)
	if resp[0].Error != nil {
		t.Errorf("with no allowlist, commandem_monitor must not be refused at the protocol level, got %+v", resp[0].Error)
	}

	// Resources and prompts are equally unrestricted.
	rdefs := mcpResourceDefinitions()
	if len(rdefs) == 0 {
		t.Fatal("resources/list must not be empty with no allowlist")
	}
	if name, cwd := resolveForPrompt("acme"); name != "acme" || cwd != "" {
		// "acme" is not registered here; this just pins that an unflagged
		// server's resolveForPrompt behaves exactly as it did before T4
		// (unregistered name -> literal name, no cwd).
		t.Errorf("resolveForPrompt(unregistered) = (%q,%q), want (acme,\"\")", name, cwd)
	}
}

// TestMCPAllowlistListsOnly: tools/list returns ONLY the allowlisted names
// once --tools is set (section 8's named acceptance test).
func TestMCPAllowlistListsOnly(t *testing.T) {
	mcpHermetic(t)
	withMCPAllowlist(t, mcpAllowlistFromFlags("status,search", ""))

	defs := mcpToolDefinitions()
	if len(defs) != 2 {
		t.Fatalf("got %d tools, want 2: %+v", len(defs), defs)
	}
	names := map[string]bool{}
	for _, d := range defs {
		names[d.Name] = true
	}
	if !names["commandem_status"] || !names["commandem_search"] {
		t.Errorf("allowlisted tools missing from tools/list: %+v", defs)
	}
	if names["commandem_roadmap"] || names["commandem_board"] {
		t.Errorf("an unlisted tool must be absent from tools/list: %+v", defs)
	}

	// The short-name form (no "commandem_" prefix) is what the design doc's
	// example uses; prove the full-name form works identically.
	withMCPAllowlist(t, mcpAllowlistFromFlags("commandem_status", ""))
	defs = mcpToolDefinitions()
	if len(defs) != 1 || defs[0].Name != "commandem_status" {
		t.Errorf("full-name --tools form did not normalize the same as the short form: %+v", defs)
	}
}

// TestMCPAllowlistRefusesCall: a tools/call for a name NOT in --tools comes
// back as a JSON-RPC -32601 and never reaches the tool body (section 8's
// named acceptance test).
func TestMCPAllowlistRefusesCall(t *testing.T) {
	mcpHermetic(t)
	withMCPAllowlist(t, mcpAllowlistFromFlags("status", ""))

	resp := mcpServeLines(t,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"commandem_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"commandem_roadmap","arguments":{}}}`,
	)
	if len(resp) != 2 {
		t.Fatalf("got %d responses, want 2", len(resp))
	}
	if resp[0].Error != nil {
		t.Errorf("an allowlisted tool must succeed, got %+v", resp[0].Error)
	}
	if resp[1].Error == nil || resp[1].Error.Code != -32601 {
		t.Errorf("an unlisted tool call must return -32601, got %+v", resp[1].Error)
	}
}

// TestMCPAllowlistNeverAdmitsExcluded: the hard floor (open/board_post/
// monitor/approvals/plugin_*) is refused -- absent from tools/list AND
// refused at tools/call with -32601 -- even when --tools explicitly names
// it (section 8's named acceptance test).
func TestMCPAllowlistNeverAdmitsExcluded(t *testing.T) {
	mcpHermetic(t)
	withMCPAllowlist(t, mcpAllowlistFromFlags(
		"open,board_post,monitor,approvals,plugin_demo,status", ""))

	defs := mcpToolDefinitions()
	for _, d := range defs {
		switch d.Name {
		case "commandem_open", "commandem_board_post", "commandem_monitor", "commandem_approvals":
			t.Errorf("hard-excluded tool %s must never be listed even when named in --tools", d.Name)
		}
		if strings.HasPrefix(d.Name, mcpPluginToolPrefix) {
			t.Errorf("a plugin tool must never be listed even when named in --tools: %s", d.Name)
		}
	}

	resp := mcpServeLines(t,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"commandem_open","arguments":{"project":"alpha"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"commandem_board_post","arguments":{"to":"all","body":"hi"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"commandem_monitor","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"commandem_approvals","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"plugin_demo","arguments":{}}}`,
	)
	names := []string{"commandem_open", "commandem_board_post", "commandem_monitor", "commandem_approvals", "plugin_demo"}
	for i, name := range names {
		if resp[i].Error == nil || resp[i].Error.Code != -32601 {
			t.Errorf("%s must be refused at -32601 even when explicitly named in --tools, got %+v", name, resp[i].Error)
		}
	}
}

// TestMCPProjectClamp: commandem_search has NO "project" argument (it
// already iterates every registered project) -- the design doc's prose names
// it as project-clamped anyway, so the real enforcement restricts the SET OF
// PROJECTS iterated. With --projects alpha, beta's content must never
// surface, no matter what is searched for (section 8's named acceptance
// test, adapted to the real tool shape -- see the file-header design note).
func TestMCPProjectClamp(t *testing.T) {
	home := mcpHermetic(t)
	alphaMarker := "alpha-only-marker-9f3c"
	betaMarker := "beta-only-marker-7e21"
	registerMCPProject(t, home, "alpha", alphaMarker)
	registerMCPProject(t, home, "beta", betaMarker)

	// Unclamped: both projects' content is visible.
	withMCPAllowlist(t, nil)
	text := mcpCallText(t, "commandem_search", `{"query":"marker"}`)
	if !strings.Contains(text, alphaMarker) || !strings.Contains(text, betaMarker) {
		t.Fatalf("unclamped search must see both projects' content:\n%s", text)
	}

	// Clamped to alpha: beta's content must be refused (never appear), not
	// silently widened, no matter how broadly queried.
	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))
	text = mcpCallText(t, "commandem_search", `{"query":"marker"}`)
	if !strings.Contains(text, alphaMarker) {
		t.Errorf("alpha's own content must still be visible when alpha is allowed:\n%s", text)
	}
	if strings.Contains(text, betaMarker) {
		t.Fatalf("beta's content leaked through a project-clamped search:\n%s", text)
	}
	var got struct {
		Results []struct {
			Project string `json:"project"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("search JSON: %v", err)
	}
	for _, r := range got.Results {
		if r.Project != "alpha" {
			t.Errorf("a clamped search result named project %q, want only alpha", r.Project)
		}
	}
}

// TestMCPProjectClampResolveRefusesExcluded covers the explicit-argument
// half of the clamp (commandem_health/context/activity/.../board, each of
// which DOES take a "project" field): naming an out-of-allowlist project
// must be refused, never silently resolved. It also pins the adversarial
// case the unit's instructions called out directly: a pattern that is a
// SUBSTRING of an excluded project's name (but not of any allowed one) must
// not resolve to the excluded project via prefix/substring matching, because
// mcpAllowlistConfigs removes the excluded project from the candidate set
// BEFORE any matching runs -- there is no "resolve against everything, then
// check membership" step for a substring to slip through.
func TestMCPProjectClampResolveRefusesExcluded(t *testing.T) {
	home := mcpHermetic(t)
	registerMCPProject(t, home, "foo", "foo-marker")
	registerMCPProject(t, home, "foobar", "foobar-marker")

	withMCPAllowlist(t, mcpAllowlistFromFlags("", "foo"))

	// Exact name of the excluded project: refused.
	res := mcpDispatchTool(context.Background(), "commandem_context", []byte(`{"project":"foobar","query":"marker"}`))
	if !res.IsError {
		t.Errorf("commandem_context for an excluded project must be refused, got %+v", res.Content)
	}

	// A pattern that is a substring ONLY of the excluded project's name
	// ("oobar" is in "foobar" but not in "foo") must not resolve to it --
	// it must come back NotFound, not a silent match against the wrong repo.
	res = mcpDispatchTool(context.Background(), "commandem_context", []byte(`{"project":"oobar","query":"marker"}`))
	if !res.IsError {
		t.Errorf("a substring pattern of an EXCLUDED project must never resolve through the clamp, got %+v", res.Content)
	}

	// The allowed project still resolves normally.
	res = mcpDispatchTool(context.Background(), "commandem_context", []byte(`{"project":"foo","query":"marker"}`))
	if res.IsError {
		t.Errorf("the allowed project must still resolve, got %+v", res.Content)
	}

	// commandem_health's hand-rolled substring filter (not checks.MatchConfig)
	// is a separate code path; prove it is pre-clamped too.
	text := mcpCallText(t, "commandem_health", `{}`)
	if strings.Contains(text, "foobar") {
		t.Errorf("commandem_health with no project filter leaked the excluded project: %s", text)
	}
	if !strings.Contains(text, `"name":"foo"`) && !strings.Contains(text, "\"foo\"") {
		t.Errorf("commandem_health dropped the allowed project too: %s", text)
	}
}

// TestMCPAllowlistResourcesAndPromptsClamp is the required "resources/prompts
// clamp test": commandem://roadmap/<p> is listed and readable only for an
// allowed project (an excluded one reads identically to an unknown URI, per
// mcpResourceAllowed's doc comment), and resolveForPrompt (the prompts/get
// project clamp) withholds cwd/git context for an excluded project exactly
// as it already does for an unregistered one.
func TestMCPAllowlistResourcesAndPromptsClamp(t *testing.T) {
	home := mcpHermetic(t)
	alphaDir := registerMCPProject(t, home, "alpha", "alpha-marker")
	registerMCPProject(t, home, "beta", "beta-marker")

	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))

	// resources/list: only alpha's roadmap resource is advertised.
	defs := mcpResourceDefinitions()
	var sawAlpha, sawBeta bool
	for _, d := range defs {
		if d.URI == mcpURIRoadmapPre+"alpha" {
			sawAlpha = true
		}
		if d.URI == mcpURIRoadmapPre+"beta" {
			sawBeta = true
		}
	}
	if !sawAlpha {
		t.Error("commandem://roadmap/alpha must be listed (alpha is allowed)")
	}
	if sawBeta {
		t.Error("commandem://roadmap/beta must NOT be listed (beta is excluded)")
	}

	// resources/read: alpha resolves, beta reads identically to an unknown
	// resource (same error code as a bogus URI -- no "exists but forbidden"
	// oracle).
	if _, rerr := mcpReadResource(mcpURIRoadmapPre + "alpha"); rerr != nil {
		t.Errorf("reading the allowed project's roadmap resource must succeed, got %+v", rerr)
	}
	_, betaErr := mcpReadResource(mcpURIRoadmapPre + "beta")
	_, bogusErr := mcpReadResource(mcpURIRoadmapPre + "does-not-exist")
	if betaErr == nil {
		t.Fatal("reading the excluded project's roadmap resource must be refused")
	}
	if bogusErr == nil || betaErr.Code != bogusErr.Code {
		t.Errorf("an excluded resource must read identically to an unknown one, got beta=%+v bogus=%+v", betaErr, bogusErr)
	}

	// Through the real protocol loop too.
	resp := mcpServeLines(t,
		`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"`+mcpURIRoadmapPre+`beta"}}`,
	)
	if resp[0].Error == nil {
		t.Error("resources/read for an excluded project must error over the wire")
	}

	// prompts/get project clamp: resolveForPrompt withholds cwd for the
	// excluded project, exactly like an unregistered name.
	if name, cwd := resolveForPrompt("alpha"); name != "alpha" || cwd != alphaDir {
		t.Errorf("resolveForPrompt(allowed) = (%q,%q), want (alpha,%q)", name, cwd, alphaDir)
	}
	if name, cwd := resolveForPrompt("beta"); name != "beta" || cwd != "" {
		t.Errorf("resolveForPrompt(excluded) = (%q,%q), want (beta,\"\") -- no cwd/git context leak", name, cwd)
	}
}

// TestMCPAllowlistRecallAndMemoryClampD10 pins D10: recall (and its sibling
// commandem://memory resource, which could otherwise bypass the same clamp)
// default to the allowlist's own project(s) plus untagged lessons, fleet-wide
// only when the allowlist says "*".
func TestMCPAllowlistRecallAndMemoryClampD10(t *testing.T) {
	home := mcpHermetic(t)
	t.Setenv("HOME", home) // mcpHermetic already does this; explicit for memory.Record below
	add := func(e memory.Entry) {
		t.Helper()
		if _, err := memory.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	add(memory.Entry{Project: "alpha", Text: "alpha lesson about retries"})
	add(memory.Entry{Project: "beta", Text: "beta lesson about retries"})
	add(memory.Entry{Project: "", Text: "untagged lesson about retries"})

	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))

	text := mcpCallText(t, "commandem_recall", `{"query":"retries lesson","limit":10}`)
	if strings.Contains(text, "beta lesson") {
		t.Errorf("recall must not surface another project's lesson under a project-scoped allowlist: %s", text)
	}
	if !strings.Contains(text, "alpha lesson") {
		t.Errorf("recall must still surface the allowed project's own lesson: %s", text)
	}
	if !strings.Contains(text, "untagged lesson") {
		t.Errorf("recall must still surface untagged lessons (D10): %s", text)
	}

	mem := mcpMemoryResource()
	b, _ := json.Marshal(mem)
	if strings.Contains(string(b), "beta lesson") {
		t.Errorf("commandem://memory must not bypass recall's D10 clamp: %s", b)
	}

	// Fleet-wide escape hatch.
	withMCPAllowlist(t, mcpAllowlistFromFlags("", "*"))
	text = mcpCallText(t, "commandem_recall", `{"query":"retries lesson","limit":10}`)
	if !strings.Contains(text, "beta lesson") {
		t.Errorf("--projects '*' must stay fleet-wide for recall: %s", text)
	}
}

// TestMCPAllowlistStatusClamp: commandem_status (and its commandem://status
// resource sibling) is the one DEFAULT-set tool with no "project" argument
// AND not marked "(clamped)" in section 4.2's table -- but it is also the
// single richest-detail fleet-wide view (git/check/PR state for every
// project). Leaving it open would make the whole allowlist pointless for an
// agent that just reads status instead of calling a scoped tool, so this
// unit clamps it beyond the letter of the table (see the file header).
func TestMCPAllowlistStatusClamp(t *testing.T) {
	home := mcpHermetic(t)
	registerMCPProject(t, home, "alpha", "alpha-marker")
	registerMCPProject(t, home, "beta", "beta-marker")

	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))

	text := mcpCallText(t, "commandem_status", `{}`)
	if strings.Contains(text, `"beta"`) {
		t.Errorf("commandem_status leaked an excluded project: %s", text)
	}
	if !strings.Contains(text, `"alpha"`) {
		t.Errorf("commandem_status dropped the allowed project: %s", text)
	}

	b, _ := json.Marshal(mcpStatusResource())
	if strings.Contains(string(b), `"beta"`) {
		t.Errorf("commandem://status leaked an excluded project: %s", b)
	}
}

// TestMCPAllowlistQueueClamp: commandem_queue has no "project" argument
// either (fleet-wide by design); the clamp restricts the OUTPUT to runs
// belonging to an allowed project via the generic mcpClampByProjectField
// helper. mcpToolStalled wires the SAME helper (StalledSession.Project)
// one line differently; it is not given its own fixture-heavy test here
// (a real stalled session needs a claude transcript on disk), but the
// generic filter itself is exercised by this test and by code review.
func TestMCPAllowlistQueueClamp(t *testing.T) {
	mcpHermetic(t)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(store.PutRun(&agents.AgentRun{
		RunID: "run-alpha", Project: "alpha", Task: "alpha work", Phase: agents.Failed,
		Err: "x", EnqueuedAt: time.Now(),
	}))
	must(store.PutRun(&agents.AgentRun{
		RunID: "run-beta", Project: "beta", Task: "beta work", Phase: agents.Failed,
		Err: "x", EnqueuedAt: time.Now(),
	}))

	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))
	text := mcpCallText(t, "commandem_queue", `{}`)
	if strings.Contains(text, "run-beta") || strings.Contains(text, "beta work") {
		t.Errorf("commandem_queue leaked an excluded project's run: %s", text)
	}
	if !strings.Contains(text, "run-alpha") {
		t.Errorf("commandem_queue dropped the allowed project's run: %s", text)
	}
}

// TestMCPAllowlistFromFlags is a focused unit test of the flag parser: short
// vs. full tool names, the "*" fleet-wide sentinel, whitespace/case
// tolerance, and the nil-on-both-empty contract every other test here relies
// on.
func TestMCPAllowlistFromFlags(t *testing.T) {
	if al := mcpAllowlistFromFlags("", ""); al != nil {
		t.Fatalf("both flags empty must return nil, got %+v", al)
	}
	al := mcpAllowlistFromFlags(" Status, commandem_Search ,, ", "")
	if al == nil || al.allTools {
		t.Fatalf("a non-empty --tools must not set allTools: %+v", al)
	}
	if !al.tools["commandem_status"] || !al.tools["commandem_search"] {
		t.Errorf("short and full tool-name forms must both normalize to commandem_xxx: %+v", al.tools)
	}
	if !al.allProjects {
		t.Errorf("an empty --projects must mean fleet-wide (allProjects), got %+v", al)
	}

	al = mcpAllowlistFromFlags("", " Alpha, Beta ")
	if al == nil || al.allProjects {
		t.Fatalf("a non-empty --projects must not set allProjects: %+v", al)
	}
	if !al.projects["alpha"] || !al.projects["beta"] {
		t.Errorf("project names must be lowercased: %+v", al.projects)
	}
	if !al.allTools {
		t.Errorf("an empty --tools must mean every non-excluded tool, got %+v", al)
	}

	al = mcpAllowlistFromFlags("", "alpha,*")
	if al == nil || !al.allProjects {
		t.Errorf("a literal \"*\" anywhere in --projects must arm fleet-wide scope: %+v", al)
	}
}
