package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestReadTranscriptMessages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	// User text + assistant text/activity + a correlated tool result, plus a
	// system line and torn line that remain skipped.
	lines := `{"type":"system","message":{"role":"system","content":"init"}}
{"type":"user","timestamp":"2026-07-08T10:00:00Z","message":{"role":"user","content":"hello there"}}
{"type":"assistant","timestamp":"2026-07-08T10:00:05Z","effort":"high","message":{"role":"assistant","model":"claude-sonnet-5","content":[{"type":"thinking","thinking":"Checking the path."},{"type":"text","text":"hi"},{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"go test ./..."}},{"type":"text","text":"back"}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"ok"}]}}
{not json
`
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := readClaudeTranscriptSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	msgs := snapshot.Messages
	if snapshot.Model != "claude-sonnet-5" || snapshot.Effort != "high" {
		t.Fatalf("selection = %q/%q", snapshot.Model, snapshot.Effort)
	}
	// System and torn lines stay skipped; tool_result attaches to the assistant
	// activity instead of becoming a fake user bubble.
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[0].Text != "hello there" {
		t.Errorf("user msg = %+v", msgs[0])
	}
	// Assistant text stays concise while provider-exposed activity is retained.
	if msgs[1].Role != "assistant" || msgs[1].Text != "hi\nback" {
		t.Errorf("assistant msg = %+v", msgs[1])
	}
	if details := msgs[1].Details; len(details) != 2 ||
		details[0].Kind != "thinking" || details[0].Text != "Checking the path." ||
		details[1].Kind != "tool" || details[1].CorrelationID != "tu1" ||
		details[1].Output != "ok" {
		t.Errorf("assistant activity = %+v", details)
	}
	if msgs[1].TS.IsZero() {
		t.Errorf("timestamp not parsed: %+v", msgs[1])
	}
}

func TestReadTranscriptHidesLeadingRecoveredContextSeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seeded.jsonl")
	seed := reseed.Compose("- keep the hard floor", "", "")
	var lines []string
	for _, text := range []string{seed + "Both", seed} {
		line, err := json.Marshal(map[string]any{
			"type":    "user",
			"message": map[string]any{"role": "user", "content": text},
		})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(line))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := readClaudeTranscriptSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Messages) != 1 || snapshot.Messages[0].Text != "Both" {
		t.Fatalf("visible history = %+v, want only the actual user remainder", snapshot.Messages)
	}
}

func TestBoundWebChatMessagesPrefersThinkingAndRecentTools(t *testing.T) {
	var messages []webChatMessage
	for i := 0; i < webTranscriptRows+5; i++ {
		messages = append(messages, webChatMessage{Role: "user", Text: fmt.Sprintf("turn-%d", i)})
	}
	details := []webChatDetail{{Kind: "tool", Title: "old-tool"}}
	for i := 0; i < webActivityPerTurn; i++ {
		details = append(details, webChatDetail{Kind: "tool", Title: fmt.Sprintf("tool-%d", i)})
	}
	details = append(details, webChatDetail{Kind: "thinking", Title: "Thinking", Text: "visible summary"})
	messages[len(messages)-1].Role = "assistant"
	messages[len(messages)-1].Text = strings.Repeat("x", webMessageRunes+1)
	messages[len(messages)-1].Details = details

	got := boundWebChatMessages(messages)
	if len(got) != webTranscriptRows || got[0].Text != "turn-5" {
		t.Fatalf("message bound = %d, first=%q", len(got), got[0].Text)
	}
	last := got[len(got)-1]
	if len([]rune(last.Text)) <= webMessageRunes ||
		!strings.HasSuffix(last.Text, "[Message truncated for mobile display]") {
		t.Fatalf("message text was not visibly bounded: %d runes", len([]rune(last.Text)))
	}
	if len(last.Details) != webActivityPerTurn {
		t.Fatalf("details = %d, want %d", len(last.Details), webActivityPerTurn)
	}
	if !slices.ContainsFunc(last.Details, func(detail webChatDetail) bool {
		return detail.Kind == "thinking" && detail.Text == "visible summary"
	}) {
		t.Fatal("thinking summary was displaced by the tool budget")
	}
	if slices.ContainsFunc(last.Details, func(detail webChatDetail) bool { return detail.Title == "old-tool" }) {
		t.Fatal("oldest tool survived ahead of recent activity")
	}
}

func TestWebChatGatedByDispatch(t *testing.T) {
	// With AllowDispatch off, /api/chat must refuse (it spends quota).
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"x","message":"hi"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("chat without dispatch = %d, want 403", w.Code)
	}
}

func TestWebChatValidatesMessage(t *testing.T) {
	// Dispatch on, but an empty message is a 400 before any claude spawn.
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"x","message":"  "}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty message = %d, want 400", w.Code)
	}
}

func TestWebChatRejectsUnsupportedProviderAndEffortBeforeDispatch(t *testing.T) {
	s := newTestWebServer(t)
	if w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"x","agent":"bogus","message":"hi"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider = %d, want 400; %s", w.Code, w.Body.String())
	}
	if w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"x","agent":"gemini","effort":"high","message":"hi"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("unsupported effort = %d, want 400; %s", w.Code, w.Body.String())
	}
}

// TestWebChatAcceptsClaudeXhighAndMaxEffort pins the TestFlight-report fix:
// Opus 5.5 / Fable 5.1 / Sonnet 5.5 / Haiku 5.5 already ship xhigh/max
// effort tiers, so a desktop session GET /api/session correctly reports as
// its model/effort (readClaudeTranscriptSnapshot) must not then be refused
// by POST /api/chat when the phone tries to CONTINUE it on that same tier.
// Uses a project with no actual claude binary reachable -- resolveProject
// failing (404) still proves the effort gate itself did not reject first.
func TestWebChatAcceptsClaudeXhighAndMaxEffort(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no real ~/.claude model-catalog cache: exercises the static floor
	s := newTestWebServer(t)
	for _, effort := range []string{"xhigh", "max"} {
		body := fmt.Sprintf(`{"project":"definitely-not-a-project","agent":"claude","effort":%q,"message":"hi"}`, effort)
		w := webReq(t, s, "POST", "/api/chat", "test-web-token", body)
		if w.Code == http.StatusBadRequest && strings.Contains(w.Body.String(), "does not support that effort") {
			t.Fatalf("claude effort %q rejected by the stale allowlist: %s", effort, w.Body.String())
		}
	}
}

// TestWebChatOptionsPrefersDiscoveredClaudeCatalog proves /api/chat/options
// sources the claude model/effort lists from Claude Code's OWN on-disk
// catalog cache (claude.Models) when one is present, rather than the fixed
// sonnet/opus/haiku + low/medium/high list that went stale in the field
// (missing the Fable model entirely, capped effort at "high").
func TestWebChatOptionsPrefersDiscoveredClaudeCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	catalogDir := filepath.Join(home, "cache", "model-catalog")
	if err := os.MkdirAll(catalogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixture := `{"fetchedAt":1,"catalog":{"surface":"cc","config":{"models":[
		{"short_name":"Opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"},{"id":"xhigh"},{"id":"max"}]}},
		{"short_name":"Fable","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"},{"id":"xhigh"},{"id":"max"}]}}
	]}}}`
	if err := os.WriteFile(filepath.Join(catalogDir, "fixture-cc.json"), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/chat/options", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("chat options = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Providers []webChatProviderOption `json:"providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	claudeOpt := body.Providers[0]
	if claudeOpt.ID != "claude" {
		t.Fatalf("providers[0] = %q, want claude", claudeOpt.ID)
	}
	if !slices.Contains(claudeOpt.Models, "fable") {
		t.Fatalf("claude models = %v, want the discovered catalog's fable entry, not the stale static list", claudeOpt.Models)
	}
	if !slices.Contains(claudeOpt.Efforts, "xhigh") && !slices.Contains(claudeOpt.EffortsByModel["opus"], "xhigh") {
		t.Fatalf("claude efforts = %+v, want xhigh from the discovered catalog", claudeOpt)
	}
}

func TestWebChatOptionsExposeProviderQualifiedCatalog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/chat/options", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("chat options = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Providers []webChatProviderOption `json:"providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Providers) < 5 {
		t.Fatalf("providers = %+v", body.Providers)
	}
	if body.Providers[0].ID != "claude" || body.Providers[1].ID != "codex" {
		t.Fatalf("provider order = %+v", body.Providers)
	}
	if got := body.Providers[1].Efforts; len(got) < 2 || got[0] != "default" {
		t.Fatalf("codex efforts = %v", got)
	}
	for _, provider := range body.Providers {
		if provider.DefaultModel == "" || provider.DefaultEffort == "" {
			t.Fatalf("provider defaults must be explicit: %+v", provider)
		}
	}
	defaults := 0
	for _, provider := range body.Providers {
		if provider.IsDefault {
			defaults++
			if provider.ID != "claude" {
				t.Fatalf("built-in default provider = %q, want claude", provider.ID)
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("default provider count = %d, want 1", defaults)
	}
}

// TestFlight "loads too slowly" report: GET /api/session for a real, active
// transcript measured a 637KB uncompressed JSON body even over loopback.
// This pins the gzipAPIResponses fix end to end: a GET /api/* JSON response
// compresses (and decompresses back to the identical bytes) when the client
// advertises gzip, a bodyless 304 stays bodyless and uncompressed, and a
// POST (the streaming /api/chat contract) is never touched even with
// Accept-Encoding: gzip set.
func TestGzipAPIResponsesCompressesGetJSONAndSkipsBodylessAndStreamingResponses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	repo := filepath.Join(home, "gz-proj")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "gz-proj", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}
	// A repetitive, compressible local chat history -- large enough that the
	// compressed body is measurably (not just technically) smaller.
	for i := 0; i < 50; i++ {
		if err := localchat.Append(repo, "gz-session", "assistant", strings.Repeat("word ", 200)); err != nil {
			t.Fatal(err)
		}
	}

	s := newTestWebServer(t)
	h := gzipAPIResponses(s)
	const path = "/api/session?project=gz-proj&id=gz-session&provider=local"

	plain := httptest.NewRequest("GET", path, nil)
	plain.Header.Set("Authorization", "Bearer test-web-token")
	plainW := httptest.NewRecorder()
	h.ServeHTTP(plainW, plain)
	if plainW.Code != http.StatusOK {
		t.Fatalf("baseline (no Accept-Encoding) = %d: %s", plainW.Code, plainW.Body.String())
	}
	if enc := plainW.Header().Get("Content-Encoding"); enc != "" {
		t.Fatalf("no Accept-Encoding sent, want no Content-Encoding, got %q", enc)
	}

	gzReq := httptest.NewRequest("GET", path, nil)
	gzReq.Header.Set("Authorization", "Bearer test-web-token")
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gzW := httptest.NewRecorder()
	h.ServeHTTP(gzW, gzReq)
	if gzW.Code != http.StatusOK {
		t.Fatalf("gzip request = %d: %s", gzW.Code, gzW.Body.String())
	}
	if enc := gzW.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("content-encoding = %q, want gzip", enc)
	}
	reader, err := gzip.NewReader(gzW.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	decompressed, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("gzip decode: %v", err)
	}
	if string(decompressed) != plainW.Body.String() {
		t.Fatalf("decompressed gzip body does not match the uncompressed baseline")
	}
	if compressedLen := gzW.Body.Len(); compressedLen >= len(decompressed) {
		t.Fatalf("compressed body (%d bytes) not smaller than decompressed (%d bytes)", compressedLen, len(decompressed))
	}

	rev, err := webSessionRevision("local", repo, "gz-session")
	if err != nil {
		t.Fatal(err)
	}
	notMod := httptest.NewRequest("GET", path, nil)
	notMod.Header.Set("Authorization", "Bearer test-web-token")
	notMod.Header.Set("Accept-Encoding", "gzip")
	notMod.Header.Set("If-None-Match", rev)
	notModW := httptest.NewRecorder()
	h.ServeHTTP(notModW, notMod)
	if notModW.Code != http.StatusNotModified {
		t.Fatalf("revision-matched request = %d, want 304", notModW.Code)
	}
	if enc := notModW.Header().Get("Content-Encoding"); enc != "" {
		t.Fatalf("a 304 must never claim Content-Encoding, got %q", enc)
	}
	if notModW.Body.Len() != 0 {
		t.Fatalf("304 body = %d bytes, want 0", notModW.Body.Len())
	}

	post := httptest.NewRequest("POST", "/api/dispatch", strings.NewReader(`{}`))
	post.Header.Set("Authorization", "Bearer test-web-token")
	post.Header.Set("Accept-Encoding", "gzip")
	postW := httptest.NewRecorder()
	h.ServeHTTP(postW, post)
	if enc := postW.Header().Get("Content-Encoding"); enc != "" {
		t.Fatalf("a POST response must never be gzip-wrapped (would defeat /api/chat's per-event flush), got %q", enc)
	}
}

// TestWorkbenchLanesFromResolvesLongestBaseAndIgnoresNonLanes is the pure,
// I/O-free correctness case for the registry->lane resolution
// workbenchLanesOf wraps with a cached registry.Load(): the longest-dash-
// prefix rule picks "a-b" over "a" for "a-b-codex", a non-tagged project is
// never treated as a lane, and an orphan lane (base not registered) yields
// nothing for either base.
func TestWorkbenchLanesFromResolvesLongestBaseAndIgnoresNonLanes(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "a", WorkingDir: "/a"},
		{Name: "a-b", WorkingDir: "/a-b"},
		{Name: "a-b-codex", WorkingDir: "/a-b-codex", Tags: []string{workbench.Tag}},
		{Name: "a-gemini", WorkingDir: "/a-gemini", Tags: []string{workbench.Tag}},
		{Name: "orphan-claude", WorkingDir: "/orphan-claude", Tags: []string{workbench.Tag}},
		{Name: "untagged-but-dash-named", WorkingDir: "/untagged"},
	}

	lanesOfAB := workbenchLanesFrom("a-b", configs)
	if len(lanesOfAB) != 1 || lanesOfAB[0].project != "a-b-codex" || lanesOfAB[0].agent != "codex" || lanesOfAB[0].workDir != "/a-b-codex" {
		t.Fatalf("lanes of a-b = %+v, want exactly one (a-b-codex/codex)", lanesOfAB)
	}
	lanesOfA := workbenchLanesFrom("a", configs)
	if len(lanesOfA) != 1 || lanesOfA[0].project != "a-gemini" || lanesOfA[0].agent != "gemini" {
		t.Fatalf("lanes of a = %+v, want exactly one (a-gemini/gemini); a-b-codex must resolve to a-b, not a", lanesOfA)
	}
	if lanes := workbenchLanesFrom("orphan", configs); len(lanes) != 0 {
		t.Fatalf("lanes of unregistered base = %+v, want none", lanes)
	}
	if lanes := workbenchLanesFrom("untagged-but-dash-named", configs); len(lanes) != 0 {
		t.Fatalf("a dash-matching but untagged project must never be treated as someone's lane: %+v", lanes)
	}
}

// TestWebSessionsFoldsWorkbenchLaneSessionsUnderBase pins the mobile
// workbench-clutter fix (2026-10-13 owner report: "why are workspaces
// included with chats on the mobile app? they're taking up so much space"):
// a workbench lane is hidden from the iOS Chat project list, so its own chat
// sessions would otherwise become unreachable from the phone. GET
// /api/sessions?project=<base> must fold a lane's sessions in, each stamped
// with SourceProject (the lane's own registered name -- what the phone must
// pass to /api/session|/api/chat to reach it, since the lane's working dir
// differs from the base's) and WorkbenchAgent (the small lane label).
func TestWebSessionsFoldsWorkbenchLaneSessionsUnderBase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)

	baseDir := filepath.Join(home, "base-repo")
	laneDir := filepath.Join(home, "base-repo-codex-lane")
	for _, d := range []string{baseDir, laneDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "base-repo", WorkingDir: baseDir}); err != nil {
		t.Fatalf("register base: %v", err)
	}
	if _, err := registry.Register(registry.ProjectConfig{
		Name: "base-repo-codex", WorkingDir: laneDir, Tags: []string{workbench.Tag},
	}); err != nil {
		t.Fatalf("register lane: %v", err)
	}

	if err := localchat.Append(baseDir, "base-session", "user", "from the base"); err != nil {
		t.Fatal(err)
	}
	if err := localchat.Append(laneDir, "lane-session", "user", "from the lane"); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/sessions?project=base-repo&provider=local", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("sessions = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Sessions []webChatSession `json:"sessions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var base, lane *webChatSession
	for i := range body.Sessions {
		switch body.Sessions[i].ID {
		case "base-session":
			base = &body.Sessions[i]
		case "lane-session":
			lane = &body.Sessions[i]
		}
	}
	if base == nil {
		t.Fatalf("base session missing from %+v", body.Sessions)
	}
	if base.SourceProject != "" || base.WorkbenchAgent != "" {
		t.Fatalf("base session got a lane stamp: %+v", base)
	}
	if lane == nil {
		t.Fatalf("lane session missing (would be unreachable from the phone): %+v", body.Sessions)
	}
	if lane.SourceProject != "base-repo-codex" {
		t.Fatalf("lane SourceProject = %q, want the lane's own registered name", lane.SourceProject)
	}
	if lane.WorkbenchAgent != "codex" {
		t.Fatalf("lane WorkbenchAgent = %q, want %q", lane.WorkbenchAgent, "codex")
	}

	// And the lane session must actually be reachable via its SourceProject
	// (its own working dir), proving this is a real, resumable session
	// rather than a label on data the base project can't serve.
	w2 := webReq(t, s, "GET", "/api/session?project=base-repo-codex&id=lane-session&provider=local", "test-web-token", "")
	if w2.Code != http.StatusOK {
		t.Fatalf("fetching the lane session via its SourceProject = %d: %s", w2.Code, w2.Body.String())
	}
}

func TestWebSessionsUnknownProject(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/sessions?project=definitely-not-a-project", "test-web-token", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown project = %d, want 404", w.Code)
	}
}

func TestMergeWebChatSessionsNewestFirstAcrossProviders(t *testing.T) {
	old := time.Date(2026, 9, 18, 9, 0, 0, 0, time.UTC)
	newer := old.Add(time.Hour)
	got := mergeWebChatSessions(
		[]webChatSession{{ID: "claude-old", Provider: "claude", LastActivity: &old}},
		[]webChatSession{
			{ID: "codex-new", Provider: "codex", LastActivity: &newer},
			{ID: "codex-unknown", Provider: "codex"},
		},
	)
	if len(got) != 3 {
		t.Fatalf("sessions = %d, want 3", len(got))
	}
	if got[0].ID != "codex-new" || got[1].ID != "claude-old" || got[2].ID != "codex-unknown" {
		t.Fatalf("merged order = %+v", got)
	}
}

func TestWebSessionRevisionChangesOnlyWhenTranscriptChanges(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	workingDir := t.TempDir()
	if err := localchat.Append(workingDir, "live-session", "user", "first"); err != nil {
		t.Fatal(err)
	}
	first, err := webSessionRevision("local", workingDir, "live-session")
	if err != nil {
		t.Fatal(err)
	}
	again, err := webSessionRevision("local", workingDir, "live-session")
	if err != nil || again != first {
		t.Fatalf("unchanged revision = %q, %v; want %q", again, err, first)
	}
	if err := localchat.Append(workingDir, "live-session", "assistant", "second"); err != nil {
		t.Fatal(err)
	}
	changed, err := webSessionRevision("local", workingDir, "live-session")
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Fatalf("revision did not change after append: %q", changed)
	}
}

func TestWebHealth(t *testing.T) {
	s := newTestWebServer(t)
	// authenticated: 200 with capabilities
	w := webReq(t, s, "GET", "/api/health", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("health = %d", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, `"allow_dispatch":true`) || !strings.Contains(body, `"app":"commandem"`) {
		t.Errorf("health body missing capabilities: %s", body)
	}
	// bad token: 401 (the client's "token broken" state)
	w = webReq(t, s, "GET", "/api/health", "wrong", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("health bad token = %d, want 401", w.Code)
	}
}

// The full pairing loop: arm a code -> exchange it at /api/pair -> the minted
// device token authenticates -> revocation kills it. Also: single-use codes,
// wrong-code burn, and 3-strike voiding.
func TestPairingLoop(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)

	// nothing armed -> generic 403
	w := webReq(t, s, "POST", "/api/pair", "", `{"code":"123456789"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unarmed pair = %d, want 403", w.Code)
	}

	code, err := armPairing("iPhone", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// wrong code burns an attempt but pairing survives
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"000000000"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("wrong code = %d, want 403", w.Code)
	}
	// right code mints a token
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("pair = %d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Name != "iPhone" || len(resp.Token) != 64 {
		t.Fatalf("minted = %+v", resp)
	}
	// the code is single-use
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code reuse = %d, want 403", w.Code)
	}
	// the device token authenticates against the API
	w = webReq(t, s, "GET", "/api/health", resp.Token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("device-token health = %d, want 200", w.Code)
	}
	// devices.json stores only the hash, never the token
	raw, _ := os.ReadFile(devicesPath())
	if strings.Contains(string(raw), resp.Token) {
		t.Fatal("plaintext token persisted in devices.json")
	}
	// A phone can revoke its own paired-device token; the next request is 401
	// (the device-auth mtime/size cache invalidates).
	w = webReq(t, s, "DELETE", "/api/pair/current", resp.Token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("self revoke = %d body=%s", w.Code, w.Body.String())
	}
	w = webReq(t, s, "GET", "/api/health", resp.Token, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token = %d, want 401", w.Code)
	}
}

func TestPairingPreflightProvesSharedStoreWithoutConsumingCode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	code, proof, err := armPairingWithPreflight("iPhone", time.Minute, deviceScopeDispatch)
	if err != nil {
		t.Fatal(err)
	}

	w := webReq(t, s, "POST", "/api/pair/preflight", "", `{"proof":"wrong"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("wrong preflight proof = %d, want 409", w.Code)
	}
	w = webReq(t, s, "POST", "/api/pair/preflight", "", `{"proof":"`+proof+`"}`)
	if w.Code != http.StatusNoContent {
		t.Fatalf("matching preflight proof = %d, want 204: %s", w.Code, w.Body.String())
	}

	// Preflight proves ownership but does not consume the phone's one-time code.
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("pair after preflight = %d, want 200: %s", w.Code, w.Body.String())
	}
}

func TestPairingThreeStrikesVoids(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	code, err := armPairing("x", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		webReq(t, s, "POST", "/api/pair", "", `{"code":"999999999"}`)
	}
	// the real code is now void
	w := webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code after 3 failures = %d, want 403", w.Code)
	}
}

// A code armed with a TTL already in the past (the web-native magic-link
// flow's realistic failure mode: a phone opens a `commandem pair --web` QR
// well after the 5-minute window, e.g. a stale bookmark or a slow camera
// app) must be rejected exactly like a wrong code -- never silently
// accepted, and never left behind for a later arm to trip over.
func TestPairingExpiredCodeIsRejected(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	code, err := armPairing("x", -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expired code = %d, want 403: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(pairingPath()); !os.IsNotExist(err) {
		t.Fatalf("expired pairing state survived the rejected attempt: %v", err)
	}
}

// The pairing exchange is behind the SAME per-IP rate limiter as every other
// route (web.go's ServeHTTP checks s.allow() before dispatching to
// handlePair) -- this pins that explicitly for /api/pair, since it's the
// one route a brute-forcer would hit hardest and the one unauthenticated
// surface this design doc's negative-control list names by name.
func TestPairRateLimited(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t, func(cfg *webConfig) { cfg.Rate = 2 })
	for i := 0; i < 2; i++ {
		w := webReq(t, s, "POST", "/api/pair", "", `{"code":"000000000"}`)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d unexpectedly rate-limited", i)
		}
	}
	w := webReq(t, s, "POST", "/api/pair", "", `{"code":"000000000"}`)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("after exhausting the per-IP bucket, pair = %d, want 429: %s", w.Code, w.Body.String())
	}
}

func TestValidGitRef(t *testing.T) {
	ok := []string{"commandem/run-abc123", "feature/x", "main", "a_b-c.d"}
	bad := []string{"", "-rf", "--output=/etc/passwd", "a..b", "with space", "a~b", "a:b", "a\\b", "a?b"}
	for _, r := range ok {
		if !validGitRef(r) {
			t.Errorf("valid ref rejected: %q", r)
		}
	}
	for _, r := range bad {
		if validGitRef(r) {
			t.Errorf("dangerous ref accepted: %q", r)
		}
	}
}

func TestGitBranchDiff(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := runGit(dir, args...); err != nil {
			// git init needs the dir to exist; some subcommands via -C
			c := execCommand("git", append([]string{"-C", dir}, args...)...)
			if out, e := c.CombinedOutput(); e != nil {
				t.Fatalf("git %v: %v\n%s", args, e, out)
			}
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	run("checkout", "-q", "-b", "main")
	writeFile(t, dir+"/f.txt", "base\n")
	run("add", "f.txt")
	run("commit", "-q", "-m", "base")
	// branch off, change it
	run("checkout", "-q", "-b", "commandem/run-x")
	writeFile(t, dir+"/f.txt", "base\nAGENT ADDED THIS\n")
	run("add", "f.txt")
	run("commit", "-q", "-m", "agent change")
	// back to main (the branch persists, like a finished worktree run)
	run("checkout", "-q", "main")

	diff, stat, truncated, err := gitBranchDiff(dir, "commandem/run-x")
	if err != nil {
		t.Fatal(err)
	}
	if truncated {
		t.Error("small diff should not truncate")
	}
	if !strings.Contains(diff, "AGENT ADDED THIS") || !strings.Contains(diff, "+AGENT ADDED THIS") {
		t.Errorf("diff missing the agent change:\n%s", diff)
	}
	if !strings.Contains(stat, "insertion") {
		t.Errorf("stat = %q", stat)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func execCommand(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

func TestChatIdempotency(t *testing.T) {
	s := newTestWebServer(t)
	// A non-existent project 404s BEFORE the idem check, so use the guard
	// directly to prove the dedupe contract deterministically (no claude spawn).
	if !s.idem.claim("turn-1") {
		t.Fatal("first claim should succeed")
	}
	if s.idem.claim("turn-1") {
		t.Fatal("duplicate key must be rejected within TTL")
	}
	if !s.idem.claim("turn-2") {
		t.Fatal("a different key is independent")
	}
}

// fakeClaudeScript is a stand-in `claude` for the /api/chat live-turn test: no
// network, no quota. It reads the one stream-json user turn off stdin (so the
// proxy's stdin writer never hits a broken pipe), then emits a scripted turn in
// claude's stream-json wire shape -- session-init (carries the session id), one
// content_block_delta token, the completed assistant message, and a result.
// agents.mapClaudeEvent translates those into the ChatEvents the phone renders.
const fakeClaudeScript = `#!/bin/sh
IFS= read -r turn || true
case "$turn" in
  *'"type":"user"'*) ;;
  *) printf '%s\n' 'expected structured user-turn envelope' >&2; exit 9 ;;
esac
printf '%s\n' '{"type":"system","subtype":"init","session_id":"fake-e2e-session","model":"claude-fake","slash_commands":["help"]}'
printf '%s\n' '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello"}}}'
printf '%s\n' '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Hello from the fake claude."}]}}'
printf '%s\n' '{"type":"result","subtype":"success","total_cost_usd":0,"is_error":false,"result":"Hello from the fake claude.","stop_reason":"end_turn","session_id":"fake-e2e-session","usage":{"input_tokens":5,"output_tokens":7}}'
`

func writeFakeClaude(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte(fakeClaudeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func parseNDJSONEvents(t *testing.T, body string) []agents.ChatEvent {
	t.Helper()
	var events []agents.ChatEvent
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e agents.ChatEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("NDJSON line is not a ChatEvent: %v\nline: %s", err, line)
		}
		events = append(events, e)
	}
	return events
}

// TestWebChatLiveTurn drives a full /api/chat turn end to end against a FAKE
// claude pinned via COMMANDEM_CLAUDE_BIN -- so the NDJSON delta/assistant/result
// round-trip AND the idempotency 409 are proven WITHOUT spending real quota.
// This closes the gap TestChatIdempotency called out: a live turn needs a
// registered project (the 404 fires before the idem check), which this sets up,
// so the guard is exercised through the real handler, not just the unit method.
func TestWebChatLiveTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// A registered project with a real working dir: agents.Chat spawns claude
	// with c.Dir = WorkingDir, so the dir must exist.
	repo := filepath.Join(home, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}

	// Pin the fake so the turn never reaches the real, quota-spending claude
	// (claudebin.Path() checks /opt/homebrew/bin first, so a PATH-only fake
	// would be shadowed on a dev machine -- the override is the deterministic
	// seam).
	t.Setenv("COMMANDEM_CLAUDE_BIN", writeFakeClaude(t))

	s := newTestWebServer(t) // AllowDispatch on by default

	const body = `{"project":"acme","message":"hi","idempotency_key":"turn-live-1"}`
	w := webReq(t, s, "POST", "/api/chat", "test-web-token", body)
	if w.Code != http.StatusOK {
		t.Fatalf("chat turn = %d, want 200; body:\n%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("content-type = %q, want application/x-ndjson", ct)
	}

	// The round-trip: a token delta, the completed assistant message, a result.
	var sawDelta, sawAssistant, sawResult bool
	for _, e := range parseNDJSONEvents(t, w.Body.String()) {
		switch e.Event {
		case "delta":
			if e.Text != "" {
				sawDelta = true
			}
		case "message":
			if e.Role == "assistant" && strings.Contains(e.Text, "fake claude") {
				sawAssistant = true
			}
		case "result":
			sawResult = true
		case "error":
			t.Errorf("unexpected error event in the stream: %s", e.Message)
		}
	}
	if !sawDelta || !sawAssistant || !sawResult {
		t.Fatalf("missing round-trip events (delta=%v assistant=%v result=%v):\n%s",
			sawDelta, sawAssistant, sawResult, w.Body.String())
	}

	// Idempotency guard: the SAME key within the TTL is a 409 (the flaky-link
	// retry contract), not a second claude spawn.
	if w2 := webReq(t, s, "POST", "/api/chat", "test-web-token", body); w2.Code != http.StatusConflict {
		t.Fatalf("duplicate idempotency key = %d, want 409", w2.Code)
	}

	// A FRESH key runs another live turn: the guard is per-key, never a global
	// block on the endpoint.
	const body2 = `{"project":"acme","message":"hi again","idempotency_key":"turn-live-2"}`
	if w3 := webReq(t, s, "POST", "/api/chat", "test-web-token", body2); w3.Code != http.StatusOK {
		t.Fatalf("second fresh-key turn = %d, want 200; body:\n%s", w3.Code, w3.Body.String())
	}
}

// An approved phone turn keeps stdin open so a later tool decision can reach
// the live provider. The initial user message must therefore be a structured
// user-turn envelope: classifyInput ignores plain lines, and without a valid
// first turn neither a provider result nor resultCloser's EOF can ever arrive.
func TestWebChatApprovedTurnReachesClaudeAndCloses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "acme-approved")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{
		Name: "acme-approved", WorkingDir: repo,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", writeFakeClaude(t))

	srv := httptest.NewServer(newTestWebServer(t))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/chat",
		strings.NewReader(`{"project":"acme-approved","message":"hi","approve":true,"idempotency_key":"approved-live-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-web-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("approved chat request did not finish: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read approved chat stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approved chat = %d: %s", resp.StatusCode, body)
	}
	var sawMessage, sawResult bool
	for _, event := range parseNDJSONEvents(t, string(body)) {
		sawMessage = sawMessage || event.Event == "message"
		sawResult = sawResult || event.Event == "result"
	}
	if !sawMessage || !sawResult {
		t.Fatalf("approved chat did not carry a complete turn: %s", body)
	}
}

// TestWebChatNonClaudeTurn proves the HTTP endpoint takes the resume-per-turn
// branch, looks up Codex, and streams the shared ChatEvent protocol. A fake
// Codex binary keeps this transport/routing test hermetic and quota-free.
func TestWebChatNonClaudeTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "acme-codex")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{
		Name: "acme-codex", WorkingDir: repo,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}

	bin := filepath.Join(home, "codex-fake")
	const script = `#!/bin/sh
printf '%s\n' '{"type":"thread.started","thread_id":"codex-web-thread"}'
printf '%s\n' '{"type":"item.completed","item":{"type":"reasoning","text":"route checked"}}'
printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"Hello from fake Codex."}}'
printf '%s\n' '{"type":"turn.completed","usage":{"input_tokens":3,"output_tokens":4}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)

	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/chat", "test-web-token",
		`{"project":"acme-codex","agent":"codex","model":"gpt-test","effort":"low","message":"hi","idempotency_key":"codex-web-1"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("codex chat turn = %d, want 200; body:\n%s", w.Code, w.Body.String())
	}

	var sawHello, sawThinking, sawMessage, sawResult bool
	for _, e := range parseNDJSONEvents(t, w.Body.String()) {
		switch e.Event {
		case "hello":
			sawHello = e.Provider == "codex" && e.Mode == "codex"
		case "thinking":
			sawThinking = e.Text == "route checked"
		case "message":
			sawMessage = e.Role == "assistant" && e.Text == "Hello from fake Codex."
		case "result":
			sawResult = e.Session == "codex-web-thread" && e.PromptTokens == 3 && e.OutputTokens == 4
		case "error":
			t.Fatalf("unexpected error event: %s", e.Message)
		}
	}
	if !sawHello || !sawThinking || !sawMessage || !sawResult {
		t.Fatalf("non-Claude endpoint route incomplete (hello=%v thinking=%v message=%v result=%v):\n%s",
			sawHello, sawThinking, sawMessage, sawResult, w.Body.String())
	}
}

const blockingClaudeScript = `#!/bin/sh
printf '%s\n' "$$" > "$COMMANDEM_CANCEL_PID_FILE"
IFS= read -r _ || true
printf '%s\n' '{"type":"system","subtype":"init","session_id":"cancel-e2e-session","model":"claude-fake","slash_commands":[]}'
while :; do sleep 1; done
`

// The iOS Stop path cancels its HTTP task. Prove the other half of that chain:
// a disconnected request cancels r.Context(), which agents.Chat passes to
// exec.CommandContext, and the provider process is reaped. No separate mutable
// cancellation endpoint or unauthenticated run identifier is needed.
func TestWebChatDisconnectCancelsAgent(t *testing.T) {
	for _, steering := range []bool{false, true} {
		t.Run(fmt.Sprintf("steering-%t", steering), func(t *testing.T) { testWebChatDisconnectCancelsAgent(t, steering) })
	}
}

func testWebChatDisconnectCancelsAgent(t *testing.T, steering bool) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "acme-cancel")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{
		Name: "acme-cancel", WorkingDir: repo,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}

	bin := filepath.Join(home, "claude-blocking")
	if err := os.WriteFile(bin, []byte(blockingClaudeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(home, "provider.pid")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	t.Setenv("COMMANDEM_CANCEL_PID_FILE", pidFile)

	srv := httptest.NewServer(newTestWebServer(t))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/chat",
		strings.NewReader(fmt.Sprintf(`{"project":"acme-cancel","message":"wait","idempotency_key":"cancel-live-1","approve":%t,"steering":%t}`, steering, steering)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-web-token")
	req.Header.Set("Content-Type", "application/json")
	done := make(chan error, 1)
	go func() {
		resp, reqErr := http.DefaultClient.Do(req)
		if resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		done <- reqErr
	}()

	var pid int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if raw, readErr := os.ReadFile(pidFile); readErr == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			if pid > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		cancel()
		t.Fatal("fake provider never started")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP request did not end after cancellation")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if pidGone(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("provider pid %d survived request cancellation", pid)
}

// The mobile-STEERING decision channel: a phone's Allow/Deny for a running
// approve=true turn must reach that turn's stdin as a proper decisionLine
// (confirm_id + decision), and the error paths must be tight. This exercises
// the HTTP surface + registry directly (the full confirm-flow integration --
// a fake claude tripping the PreToolUse gate -- is a heavier harness, tracked).
func TestWebChatDecisionChannel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	tok := "test-web-token"

	// Simulate a running approve turn: register its pipe under the idem key.
	pr, pw := io.Pipe()
	chatDecisions.register("turn-1", pw)
	defer chatDecisions.unregister("turn-1")

	// io.Pipe write blocks until read, so read concurrently.
	lineCh := make(chan string, 1)
	go func() {
		l, _ := bufio.NewReader(pr).ReadString('\n')
		lineCh <- l
	}()

	w := webReq(t, s, "POST", "/api/chat/decision", tok,
		`{"key":"turn-1","confirm_id":"c1","decision":"allow","scope":"project","pattern":"go test","source":"mobile"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("decision POST = %d: %s", w.Code, w.Body.String())
	}
	select {
	case l := <-lineCh:
		if !strings.Contains(l, `"confirm_id":"c1"`) || !strings.Contains(l, `"decision":"allow"`) ||
			!strings.Contains(l, `"scope":"project"`) || !strings.Contains(l, `"pattern":"go test"`) ||
			!strings.Contains(l, `"source":"mobile"`) {
			t.Fatalf("decisionLine = %q", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no decisionLine reached the turn's stdin")
	}

	// Error paths.
	if w := webReq(t, s, "POST", "/api/chat/decision", tok,
		`{"key":"turn-1","confirm_id":"c9","decision":"maybe"}`); w.Code != http.StatusBadRequest {
		t.Errorf("bad decision = %d, want 400", w.Code)
	}
	if w := webReq(t, s, "POST", "/api/chat/decision", tok,
		`{"key":"turn-1","confirm_id":"c9","decision":"allow","scope":"forever","pattern":"go test"}`); w.Code != http.StatusBadRequest {
		t.Errorf("bad scope = %d, want 400", w.Code)
	}
	if w := webReq(t, s, "POST", "/api/chat/decision", tok,
		`{"key":"turn-1","confirm_id":"c9","decision":"allow","scope":"project"}`); w.Code != http.StatusBadRequest {
		t.Errorf("scope without pattern = %d, want 400", w.Code)
	}
	if w := webReq(t, s, "POST", "/api/chat/decision", tok,
		`{"key":"turn-1","decision":"allow"}`); w.Code != http.StatusBadRequest {
		t.Errorf("missing confirm_id = %d, want 400", w.Code)
	}
	if w := webReq(t, s, "POST", "/api/chat/decision", tok,
		`{"key":"nope","confirm_id":"c1","decision":"allow"}`); w.Code != http.StatusNotFound {
		t.Errorf("unknown key = %d, want 404", w.Code)
	}
}

// approve=true without an idempotency_key is rejected up front (the key IS the
// decision channel; without it the phone could never answer a confirm).
func TestWebChatApproveRequiresIdemKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	// The approve-key 400 fires before the project lookup, so no project needed.
	w := webReq(t, s, "POST", "/api/chat", "test-web-token",
		`{"project":"P","message":"hi","approve":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("approve w/o key = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestWebApprovalsInboxAndStaleDecision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("commandem-web-approval-%d-%d.sock", os.Getpid(), time.Now().UnixNano()))
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close(); _ = os.Remove(sock) }()
	received := make(chan map[string]string, 1)
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadBytes('\n')
		var msg map[string]string
		_ = json.Unmarshal(line, &msg)
		approvals.Remove("mobile-a1") // the real gate removes after resolution
		received <- msg
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	}()

	if err := approvals.Write(approvals.Entry{
		ID: "mobile-a1", Project: "commandem", Tool: "Bash",
		Preview: "go test ./...", Diff: "-old\n+new", Pattern: "go test",
		Kind: "ask", Socket: sock, Nonce: "server-only-nonce",
	}); err != nil {
		t.Fatal(err)
	}
	defer approvals.Remove("mobile-a1")

	w := webReq(t, s, "GET", "/api/approvals", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("approvals GET = %d: %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, `"id":"mobile-a1"`) ||
		strings.Contains(body, sock) || strings.Contains(body, "server-only-nonce") ||
		strings.Contains(body, "owner_pid") {
		t.Fatalf("approval projection leaked or omitted fields: %s", body)
	}

	w = webReq(t, s, "POST", "/api/approvals/decision", "test-web-token",
		`{"id":"mobile-a1","decision":"allow","scope":"global","source":"mobile"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("approval decision = %d: %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, `"decision":"allow"`) {
		t.Fatalf("approval response did not echo accepted decision: %s", body)
	}
	select {
	case msg := <-received:
		if msg["id"] != "mobile-a1" || msg["decision"] != "allow" ||
			msg["nonce"] != "server-only-nonce" || msg["scope"] != "global" ||
			msg["pattern"] != "go test" || msg["source"] != "mobile" {
			t.Fatalf("delivered decision = %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("approval decision did not reach the owning gate")
	}

	// The owning gate removed the entry. A replay is stale and must fail,
	// never report a second successful decision.
	w = webReq(t, s, "POST", "/api/approvals/decision", "test-web-token",
		`{"id":"mobile-a1","decision":"deny"}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("stale approval decision = %d, want 404: %s", w.Code, w.Body.String())
	}
}

func TestValidApprovalScope(t *testing.T) {
	for _, tc := range []struct {
		decision, scope string
		hasPattern      bool
		want            bool
	}{
		{"allow", "", false, true},
		{"deny", "", false, true},
		{"allow", "session", true, true},
		{"allow", "project", true, true},
		{"allow", "global", true, true},
		{"deny", "project", true, false},
		{"allow", "project", false, false},
		{"allow", "forever", true, false},
	} {
		if got := validApprovalScope(tc.decision, tc.scope, tc.hasPattern); got != tc.want {
			t.Errorf("validApprovalScope(%q, %q, %v) = %v, want %v", tc.decision, tc.scope, tc.hasPattern, got, tc.want)
		}
	}
}
