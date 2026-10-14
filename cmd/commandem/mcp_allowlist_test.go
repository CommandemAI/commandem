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
	"github.com/CommandemAI/commandem/internal/localchat"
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

// seedStalledLocalSession seeds a `chat --agent local` session
// (internal/localchat) that reads as genuinely idle to the REAL wall clock,
// cheaply -- no live model server, no claude transcript. mcpToolStalled calls
// time.Now() internally (it has no injectable clock), so collectStalledLocal
// can't be handed a synthetic "now" the way the internal/localchat unit
// tests do; backdating the file on disk is the only way to make a session
// idle to a REAL now without a sleep. localchat.Append always stamps "now"
// (both the message's TS field and the file's mtime), so this creates the
// file via Append for the right path/format, then overwrites its content with
// an old TS and os.Chtimes's the file to match -- LastActivity
// (internal/localchat) is the max of mtime and every message TS, so both
// must be backdated or the real mtime wins.
func seedStalledLocalSession(t *testing.T, workingDir, id string, age time.Duration) {
	t.Helper()
	if err := localchat.Append(workingDir, id, "user", "please continue"); err != nil {
		t.Fatalf("seed local session: %v", err)
	}
	sessions, err := localchat.ListSessionInfo(workingDir)
	if err != nil || len(sessions) == 0 {
		t.Fatalf("seeded session not listed: sessions=%+v err=%v", sessions, err)
	}
	var path string
	for _, s := range sessions {
		if s.ID == id {
			path = s.Path
		}
	}
	if path == "" {
		t.Fatalf("seeded session %q not found among %+v", id, sessions)
	}
	old := time.Now().Add(-age)
	line, err := json.Marshal(localchat.Msg{Role: "user", Text: "please continue", TS: old.UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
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
// helper. mcpToolStalled wires the SAME helper (StalledSession.Project) one
// line differently -- see TestMCPAllowlistStalledClamp below for its own
// fixture (a local-chat session, not a claude transcript -- see
// seedStalledLocalSession for why claude's own format wasn't used).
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

// TestMCPAllowlistStalledClamp is the fixture-backed test the coordinator
// asked for (2026-10-13): commandem_stalled's clamp (mcpClampByProjectField
// over StalledSession.Project, wired in mcpToolStalled) proven against a
// REAL stalled session, not just code review. A local-chat session
// (internal/localchat, backdated via seedStalledLocalSession) is the cheap
// fixture -- it needs no live model server and no claude transcript encoding,
// unlike collectStalled's claude path.
func TestMCPAllowlistStalledClamp(t *testing.T) {
	home := mcpHermetic(t)
	t.Setenv("COMMANDEM_STALL_WINDOW", "1m") // the parser's floor (d >= time.Minute)
	alphaDir := filepath.Join(home, "alpha")
	betaDir := filepath.Join(home, "beta")
	for _, d := range []string{alphaDir, betaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "alpha", WorkingDir: alphaDir}); err != nil {
		t.Fatalf("register alpha: %v", err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "beta", WorkingDir: betaDir}); err != nil {
		t.Fatalf("register beta: %v", err)
	}
	seedStalledLocalSession(t, alphaDir, "stalled-alpha", 2*time.Hour)
	seedStalledLocalSession(t, betaDir, "stalled-beta", 2*time.Hour)

	// Unclamped sanity: both show up (proves the fixture itself is real
	// before trusting the clamped assertion below).
	withMCPAllowlist(t, nil)
	text := mcpCallText(t, "commandem_stalled", `{}`)
	var unclamped struct {
		Stalled []StalledSession `json:"stalled"`
	}
	if err := json.Unmarshal([]byte(text), &unclamped); err != nil {
		t.Fatalf("stalled JSON: %v", err)
	}
	projects := map[string]bool{}
	for _, s := range unclamped.Stalled {
		projects[s.Project] = true
	}
	if !projects["alpha"] || !projects["beta"] {
		t.Fatalf("fixture did not produce stalled rows for both projects: %+v", unclamped.Stalled)
	}

	withMCPAllowlist(t, mcpAllowlistFromFlags("", "alpha"))
	text = mcpCallText(t, "commandem_stalled", `{}`)
	if strings.Contains(text, `"beta"`) {
		t.Errorf("commandem_stalled leaked an excluded project's stalled session: %s", text)
	}
	if !strings.Contains(text, `"alpha"`) {
		t.Errorf("commandem_stalled dropped the allowed project's stalled session: %s", text)
	}
}

// TestMCPAllowlistInboxClamp pins the coordinator's follow-up (2026-10-13):
// commandem_inbox is cheap to clamp properly (every inboxItem already
// carries its own Project), so it was moved from "fail closed" into
// mcpProjectClampAwareTools, filtered the same way as queue. A failed
// AgentRun is the cheapest fixture that surfaces as a "run"-kind inbox item
// (inboxRuns, cmd/commandem/inbox.go) without needing a live approvals
// socket or a claude transcript.
func TestMCPAllowlistInboxClamp(t *testing.T) {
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
		RunID: "inbox-alpha", Project: "alpha", Task: "alpha inbox work", Phase: agents.Failed,
		Err: "x", EnqueuedAt: time.Now(), EndedAt: time.Now(),
	}))
	must(store.PutRun(&agents.AgentRun{
		RunID: "inbox-beta", Project: "beta", Task: "beta inbox work", Phase: agents.Failed,
		Err: "x", EnqueuedAt: time.Now(), EndedAt: time.Now(),
	}))

	withMCPAllowlist(t, mcpAllowlistFromFlags("inbox", "alpha"))
	text := mcpCallText(t, "commandem_inbox", `{"no_prs":true}`)
	if strings.Contains(text, "inbox-beta") || strings.Contains(text, "beta inbox work") {
		t.Errorf("commandem_inbox leaked an excluded project's item: %s", text)
	}
	if !strings.Contains(text, "inbox-alpha") {
		t.Errorf("commandem_inbox dropped the allowed project's item: %s", text)
	}
	var got struct {
		Total  int            `json:"total"`
		ByKind map[string]int `json:"by_kind"`
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("inbox JSON: %v", err)
	}
	if got.Total != 1 {
		t.Errorf("total must reflect the CLAMPED count, got %d", got.Total)
	}
	if got.ByKind["run"] != 1 {
		t.Errorf("by_kind must be recomputed from the clamped items, got %+v", got.ByKind)
	}
}

// TestMCPAllowlistFailsClosedForUnawareTool pins the coordinator's 2026-10-13
// review: under a REAL --projects scope, a tool NOT in
// mcpProjectClampAwareTools is hidden from tools/list and refused -32601 at
// tools/call, even when --tools explicitly names it. --tools says "this
// agent may call it"; it is not a claim that the tool itself respects
// --projects, and those must not be conflated.
//
// commandem_saturate is the fixture: it is a real, non-hard-excluded,
// non-plugin tool that is deliberately NOT project-clamped (it proposes
// fleet-wide quota-sized work; see mcpProjectUnclampedTools). Fleet-wide
// (--projects unset, or "*") it is unaffected -- the new gate only engages
// once a real project scope is in force.
func TestMCPAllowlistFailsClosedForUnawareTool(t *testing.T) {
	mcpHermetic(t)

	// Fleet-wide: admitted as before (sanity, not the regression under test).
	withMCPAllowlist(t, mcpAllowlistFromFlags("saturate", ""))
	if !mcpToolAllowed(activeMCPAllowlist, "commandem_saturate") {
		t.Fatal("commandem_saturate must be admitted under a fleet-wide (no --projects) allowlist")
	}

	// A real --projects scope: fail closed even though --tools names it.
	withMCPAllowlist(t, mcpAllowlistFromFlags("saturate", "alpha"))
	if mcpToolAllowed(activeMCPAllowlist, "commandem_saturate") {
		t.Fatal("a project-clamp-UNAWARE tool must be refused once a real --projects scope is set, even when named in --tools")
	}

	defs := mcpToolDefinitions()
	for _, d := range defs {
		if d.Name == "commandem_saturate" {
			t.Errorf("commandem_saturate must be absent from tools/list under a real --projects scope: %+v", defs)
		}
	}

	resp := mcpServeLines(t,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"commandem_saturate","arguments":{}}}`,
	)
	if resp[0].Error == nil || resp[0].Error.Code != -32601 {
		t.Errorf("commandem_saturate must be refused -32601 under a real --projects scope, got %+v", resp[0].Error)
	}

	// --projects "*" is the explicit fleet-wide escape hatch: the fail-closed
	// gate must not engage.
	withMCPAllowlist(t, mcpAllowlistFromFlags("saturate", "*"))
	if !mcpToolAllowed(activeMCPAllowlist, "commandem_saturate") {
		t.Error("--projects \"*\" must stay fleet-wide for an unaware tool too, matching D10's fleet-wide escape hatch")
	}
}

// TestMCPEveryToolCategorized is the forward-guard the coordinator asked
// for. mcpToolAllowed's fail-closed gate already means an uncategorized tool
// is SAFE by construction (not in mcpProjectClampAwareTools means refused
// under a real --projects scope, same as mcpProjectUnclampedTools) -- so the
// risk this test guards against is not a silent data leak, it's a silent
// AVAILABILITY regression: a new read-only tool ships, nobody adds it to
// either set, and it quietly stops working the moment an operator sets
// --projects, with no test anywhere saying why. This test forces that
// categorization to be a deliberate, reviewed choice (clamp it and add it to
// the aware set, or document why it stays fleet-wide in the unclamped set)
// rather than a silent default. Every registered BUILTIN tool (excluding the
// hard floor, refused regardless of project scope either way, and plugin_*
// tools, which are per-machine and always hard-excluded) must be in EXACTLY
// ONE of mcpProjectClampAwareTools or mcpProjectUnclampedTools.
func TestMCPEveryToolCategorized(t *testing.T) {
	for _, d := range mcpBuiltinToolDefinitions() {
		if mcpToolHardExcluded(d.Name) {
			continue // always refused under any allowlist; no clamp claim to make
		}
		aware, unclamped := mcpProjectClampAwareTools[d.Name], mcpProjectUnclampedTools[d.Name]
		if aware && unclamped {
			t.Errorf("%s is in BOTH mcpProjectClampAwareTools and mcpProjectUnclampedTools -- must be exactly one", d.Name)
		}
		if !aware && !unclamped {
			t.Errorf("%s is in NEITHER mcpProjectClampAwareTools nor mcpProjectUnclampedTools -- "+
				"a new tool must be deliberately categorized (clamp it and add it to the aware set, "+
				"or document why it stays fleet-wide in the unclamped set)", d.Name)
		}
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
