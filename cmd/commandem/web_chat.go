package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/appprefs"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/safeerr"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	codexsrc "github.com/CommandemAI/commandem/internal/sources/codex"
	geminisrc "github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// The remote chat surface: retrieve + resume provider-qualified chats over the same
// bearer-auth'd, Tailscale-frontable HTTP server as the rest of /api. Every
// session stays ON THIS MACHINE (~/.claude transcripts); these endpoints only
// read them and stream a resumed turn -- nothing syncs to a cloud, so the
// local-first / data-sovereignty contract is intact. Transport-agnostic: the
// handlers don't know or care whether the reader reached them over Tailscale,
// a Cloudflare Tunnel, WireGuard, or the LAN.
//
//   GET  /api/sessions?project=X            list a project's chat sessions
//   GET  /api/session?project=X&id=Y        one session's messages (transcript)
//   POST /api/chat  {project,resume,message} resume + send a turn, stream NDJSON
//
// /api/chat is MUTATING (it spawns claude and spends your subscription quota),
// so it rides the same AllowDispatch gate + >=32-char token as /api/dispatch.

// --- GET /api/sessions: list a project's chat sessions (read-only) ---

func (s *webServer) handleSessions(w http.ResponseWriter, r *http.Request) {
	p, code := resolveProject(r.URL.Query().Get("project"))
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	provider := normalizedWebChatProvider(r.URL.Query().Get("provider"))
	sessions, err := cachedWebSessionsFor(provider, p.WorkingDir)
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "list chat sessions", err)
		return
	}
	// Fold each of this project's workbench LANES' own sessions in too,
	// stamped with where they actually live (mobile workbench-clutter fix,
	// 2026-10-13): the Chat project list hides a lane as its own row (it is
	// not a project you'd pick to start a NEW chat in), so without this a
	// lane's chat history would become unreachable from the phone entirely.
	// Best-effort per lane -- one unreadable lane must not break the base's
	// own session list.
	groups := [][]webChatSession{sessions}
	for _, lane := range workbenchLanesOf(p.Name) {
		laneSessions, laneErr := cachedWebSessionsFor(provider, lane.workDir)
		if laneErr != nil {
			continue
		}
		for i := range laneSessions {
			laneSessions[i].SourceProject = lane.project
			laneSessions[i].WorkbenchAgent = lane.agent
		}
		groups = append(groups, laneSessions)
	}
	if len(groups) > 1 {
		sessions = mergeWebChatSessions(groups...)
	}
	writeJSON(w, map[string]any{"project": p.Name, "provider": provider, "sessions": sessions})
}

// webChatSession is contract.ChatSession: a true relocation (not a mirror
// -- the type is pure data with no dependency contract wouldn't already
// have), see internal/contract/chat_rest.go's doc comment. Field docs live
// there now.
type webChatSession = contract.ChatSession

// workbenchLaneRef names one registered workbench lane folded under base.
type workbenchLaneRef struct {
	project string // the lane's own registered project name
	agent   string // the dash-suffix after base, e.g. "codex"
	workDir string
}

// workbenchRegistryCacheTTL bounds how often workbenchLanesOf re-reads the
// FULL registry (every *.toml under the support dir's projects/ -- up to
// hundreds of entries on a machine with many `commandem workbench` lanes;
// see mergeWorkbenchState's doc comment for the measured 281-workbench-
// project scale finding). Short-TTL'd for the same reason
// webSessionsListCacheTTL exists: /api/sessions is polled, and a registry
// re-read on every request (and every lane within it) would reintroduce
// exactly the per-request fan-out cost that prior fix bounded. Shares
// webNowFn (the existing test seam) with that cache.
const workbenchRegistryCacheTTL = 3 * time.Second

type workbenchRegistryCacheEntry struct {
	expires time.Time
	configs []registry.ProjectConfig
}

// Keyed by registry.Dir() (the resolved support-dir projects/ path), like
// webSessionsListCache keys by workingDir -- NOT a single flat cache. A test
// that repoints HOME/COMMANDEM_HOME therefore never sees another test's (or
// the real installation's) stale registry snapshot; in production there is
// exactly one key for the process lifetime.
var workbenchRegistryCache = struct {
	mu    sync.Mutex
	byKey map[string]workbenchRegistryCacheEntry
}{byKey: map[string]workbenchRegistryCacheEntry{}}

func cachedRegistryConfigs() ([]registry.ProjectConfig, error) {
	key := registry.Dir()
	now := webNowFn()
	workbenchRegistryCache.mu.Lock()
	if entry, ok := workbenchRegistryCache.byKey[key]; ok && now.Before(entry.expires) {
		configs := entry.configs
		workbenchRegistryCache.mu.Unlock()
		return configs, nil
	}
	workbenchRegistryCache.mu.Unlock()

	configs, err := registry.Load()
	if err != nil {
		return nil, err
	}
	workbenchRegistryCache.mu.Lock()
	workbenchRegistryCache.byKey[key] = workbenchRegistryCacheEntry{expires: now.Add(workbenchRegistryCacheTTL), configs: configs}
	workbenchRegistryCache.mu.Unlock()
	return configs, nil
}

// workbenchLanesOf resolves every registered workbench lane whose base
// (workbench.BaseOf's longest-dash-prefix rule, the one Go-side source of
// this relationship) is `base`, from the (TTL-cached) registry -- cheap,
// local TOML, no git/gh -- rather than a full snapshot.Fetch: listing a
// project's chat sessions must not pay the status fan-out's cost just to
// find its lanes. Best-effort: a registry read error yields no lanes, never
// a 500 for the base project's own (still-valid) session list.
func workbenchLanesOf(base string) []workbenchLaneRef {
	configs, err := cachedRegistryConfigs()
	if err != nil {
		return nil
	}
	return workbenchLanesFrom(base, configs)
}

// workbenchLanesFrom is the pure computation (no I/O, no cache), split out
// so it's directly testable against a fixture config list.
func workbenchLanesFrom(base string, configs []registry.ProjectConfig) []workbenchLaneRef {
	baseNames := make([]string, 0, len(configs))
	for _, c := range configs {
		if !workbench.IsTagged(c.Tags) {
			baseNames = append(baseNames, c.Name)
		}
	}
	var lanes []workbenchLaneRef
	for _, c := range configs {
		if !workbench.IsTagged(c.Tags) || c.WorkingDir == "" {
			continue
		}
		if workbench.BaseOf(c.Name, c.Tags, baseNames) != base {
			continue
		}
		lanes = append(lanes, workbenchLaneRef{
			project: c.Name,
			agent:   strings.TrimPrefix(c.Name, base+"-"),
			workDir: c.WorkingDir,
		})
	}
	return lanes
}

func normalizedWebChatProvider(raw string) string {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		return "claude"
	}
	return p
}

func webSessionsFor(provider, workingDir string) ([]webChatSession, error) {
	out := []webChatSession{}
	switch provider {
	case "all":
		groups := make([][]webChatSession, 0, 4)
		for _, source := range []string{"claude", "codex", "gemini", "local"} {
			rows, err := webSessionsFor(source, workingDir)
			if err != nil {
				return nil, fmt.Errorf("%s sessions: %w", source, err)
			}
			groups = append(groups, rows)
		}
		return mergeWebChatSessions(groups...), nil
	case "claude":
		rows, err := claude.Sessions(workingDir)
		for _, row := range rows {
			t := row.LastActivity
			out = append(out, webChatSession{ID: row.ID, Provider: provider, Title: row.Title, LastActivity: &t, Messages: row.Messages})
		}
		return out, err
	case "codex":
		rows, err := codexsrc.ListSessions(workingDir)
		for _, row := range rows {
			t := row.LastActivity
			out = append(out, webChatSession{ID: row.ID, Provider: provider, Title: row.Title, LastActivity: &t, Messages: row.Messages})
		}
		return out, err
	case "gemini":
		rows, err := geminisrc.ListSessions(workingDir)
		for _, row := range rows {
			var activity *time.Time
			if t, parseErr := time.Parse(time.RFC3339, row.LastActivity); parseErr == nil {
				activity = &t
			}
			out = append(out, webChatSession{ID: row.ID, Provider: provider, Title: row.Title, LastActivity: activity, Messages: row.Messages})
		}
		return out, err
	case "local":
		rows, err := localchat.ListSessionInfo(workingDir)
		for _, row := range rows {
			t := row.LastActivity
			out = append(out, webChatSession{ID: row.ID, Provider: provider, Title: row.Title, LastActivity: &t, Messages: row.Messages})
		}
		return out, err
	case "antigravity":
		// The vendor exposes resume IDs but no verified local session index.
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported chat provider %q", provider)
	}
}

// webSessionsListCacheTTL bounds how long a /api/sessions listing is served
// from memory before webSessionsFor runs again. Measured trigger (phase
// mobile-session-timeout, 2026-10-13): the coordinator's own evidence showed
// GET /api/sessions taking 6.1s over the tailnet against a project with 68
// transcripts (some 300MB+ on disk) while the Mac was under load (~20/16
// cores). The claude provider already amortizes its OWN per-file cost via
// claude.SessionsAt's disk-backed sidecar (summarizeCached, internal/sources/
// claude/diskcache.go) -- confirmed by direct profiling to run in low-single-
// digit milliseconds on a warm cache and an idle machine. codex/gemini/local
// have no such cache (codex's ListSessions walks the ENTIRE ~/.codex/sessions
// tree on every call). This short, signature-free TTL cache sits ABOVE all
// four providers uniformly: it protects every one of them from a retry storm
// (a phone that timed out and immediately retries) and from concurrent
// requests piling up work during a load spike, which is exactly the failure
// mode the evidence describes -- without needing a per-provider notion of
// "the directory to watch" (codex has none; it scans a global root filtered
// by cwd per file). webNowFn is a seam so tests can advance time without
// sleeping.
const webSessionsListCacheTTL = 3 * time.Second

var webNowFn = time.Now

type webSessionsListEntry struct {
	expires  time.Time
	sessions []webChatSession
}

var webSessionsListCache = struct {
	mu    sync.Mutex
	byKey map[string]webSessionsListEntry
}{byKey: map[string]webSessionsListEntry{}}

// webSessionsListCalls counts actual (uncached) invocations of
// webSessionsFor. Test-only instrumentation: it is how
// TestCachedWebSessionsForDoesNotRereadWithinTTL proves the cache, not the
// provider, served a repeat request.
var webSessionsListCalls atomic.Int64

func cachedWebSessionsFor(provider, workingDir string) ([]webChatSession, error) {
	key := provider + "\x00" + workingDir
	now := webNowFn()
	webSessionsListCache.mu.Lock()
	if entry, ok := webSessionsListCache.byKey[key]; ok && now.Before(entry.expires) {
		sessions := entry.sessions
		webSessionsListCache.mu.Unlock()
		return sessions, nil
	}
	webSessionsListCache.mu.Unlock()

	webSessionsListCalls.Add(1)
	sessions, err := webSessionsFor(provider, workingDir)
	if err != nil {
		return nil, err
	}
	webSessionsListCache.mu.Lock()
	webSessionsListCache.byKey[key] = webSessionsListEntry{expires: now.Add(webSessionsListCacheTTL), sessions: sessions}
	webSessionsListCache.mu.Unlock()
	return sessions, nil
}

// mergeWebChatSessions makes provider-qualified history read like one project
// history. Unknown activity sorts last; deterministic provider/id ties keep the
// list stable between refreshes instead of making rows jump around.
func mergeWebChatSessions(groups ...[]webChatSession) []webChatSession {
	out := []webChatSession{}
	for _, group := range groups {
		out = append(out, group...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.LastActivity == nil && b.LastActivity != nil {
			return false
		}
		if a.LastActivity != nil && b.LastActivity == nil {
			return true
		}
		if a.LastActivity != nil && b.LastActivity != nil && !a.LastActivity.Equal(*b.LastActivity) {
			return a.LastActivity.After(*b.LastActivity)
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.ID < b.ID
	})
	return out
}

// --- GET /api/session: one session's messages (read-only transcript) ---

// webChatMessage/webChatDetail are contract.ChatMessage/contract.ChatDetail
// -- true relocations (see internal/contract/chat_rest.go). The MarshalJSON
// override that omits a zero TS now lives on contract.ChatMessage itself
// (Go forbids defining a new method on an alias to an external type).
type webChatMessage = contract.ChatMessage
type webChatDetail = contract.ChatDetail

type webChatSnapshot struct {
	Messages []webChatMessage
	Model    string
	Effort   string
	// Truncated is true when the underlying transcript held more history
	// than the server was willing to scan for one request (the claude tail
	// cap below) -- i.e. there is earlier history that paging cannot reach
	// yet. Codex also sets it when its byte/message/detail display tail
	// omits source activity; EarlierSteps explains per-message detail loss.
	Truncated bool
}

func visibleWebHistoryText(role, text string) (string, bool) {
	if strings.EqualFold(role, "user") {
		text = reseed.StripLeadingGeneratedSeed(text)
		if strings.TrimSpace(text) == "" {
			return "", false
		}
	}
	return text, true
}

// webSessionMessagesResponse is the /api/session wire shape. The original
// six fields (project/provider/id/model/effort/messages) are preserved
// byte-for-byte for an old client that sends no paging params; has_more/
// next_before/truncated are additive (contract resilience: an old iOS build
// ignores unknown keys, a new one decodes them as optional).
type webSessionMessagesResponse = contract.SessionMessagesResponse

func (s *webServer) handleSessionMessages(w http.ResponseWriter, r *http.Request) {
	p, code := resolveProject(r.URL.Query().Get("project"))
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, `{"error":"missing id"}`, http.StatusBadRequest)
		return
	}
	provider := normalizedWebChatProvider(r.URL.Query().Get("provider"))
	before, limit, perr := parseWebSessionPaging(r.URL.Query())
	if perr != nil {
		http.Error(w, `{"error":"invalid session paging; check before and limit"}`, http.StatusBadRequest)
		return
	}
	revision, revErr := webSessionRevision(provider, p.WorkingDir, id)
	if revErr == nil {
		w.Header().Set("ETag", revision)
		if r.Header.Get("If-None-Match") == revision {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	snapshot, err := cachedWebSnapshotFor(provider, p.WorkingDir, id, revision)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		} else {
			webReadFailure(w, http.StatusNotFound, "read chat session", err)
		}
		return
	}
	page, hasMore, nextBefore := pageWebChatMessages(snapshot.Messages, before, limit)
	displayTruncated := snapshot.Truncated
	if provider == "codex" || provider == "gemini" || provider == "local" {
		var detailTruncated bool
		page, detailTruncated = foldCodexWebChatMessages(page)
		displayTruncated = displayTruncated || detailTruncated
	} else {
		page = foldWebChatMessages(page)
	}
	writeJSON(w, webSessionMessagesResponse{
		Project: p.Name, Provider: provider, ID: id,
		Model: snapshot.Model, Effort: snapshot.Effort,
		Messages:   page,
		HasMore:    hasMore || (before == nil && snapshot.Truncated),
		NextBefore: nextBefore,
		Truncated:  displayTruncated,
	})
}

// parseWebSessionPaging reads the additive before/limit query params. Both
// are optional -- an old client that sends neither gets limit=webTranscriptRows
// and before=nil (the newest page), matching the previous unconditional
// behavior byte-for-byte. before is a 0-based index into the oldest-first
// message list for this (provider, workingDir, id); it stays valid across
// appends because transcripts are append-only and indices are only ever
// measured from the oldest end.
func parseWebSessionPaging(q url.Values) (before *int, limit int, err error) {
	limit = webTranscriptRows
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, perr := strconv.Atoi(raw)
		if perr != nil || n <= 0 {
			return nil, 0, errors.New("invalid limit")
		}
		if n > webSessionPageMax {
			n = webSessionPageMax
		}
		limit = n
	}
	if raw := strings.TrimSpace(q.Get("before")); raw != "" {
		n, perr := strconv.Atoi(raw)
		if perr != nil || n < 0 {
			return nil, 0, errors.New("invalid before")
		}
		before = &n
	}
	return before, limit, nil
}

// webSnapshotCacheEntry caches one provider session's FULL (unpaged,
// unfolded) parsed message list, valid only while the underlying
// transcript's revision (webSessionRevision: mtime+size) is unchanged.
type webSnapshotCacheEntry struct {
	revision string
	snapshot webChatSnapshot
}

var webSnapshotCache = struct {
	mu    sync.Mutex
	byKey map[string]webSnapshotCacheEntry
}{byKey: map[string]webSnapshotCacheEntry{}}

// webSnapshotCacheMax bounds the cache's memory: a long-running `commandem
// web` process can be asked about many distinct sessions over its lifetime,
// and each entry can hold a session's full in-memory history. Map iteration
// order is randomized by Go on purpose, which is an adequate crude eviction
// policy for an internal, best-effort cache (never a correctness dependency).
const webSnapshotCacheMax = 32

// webSnapshotParses counts actual (uncached) parses -- i.e. cache misses.
// Test-only instrumentation, the /api/session analog of
// webSessionsListCalls: proves a repeat request for an UNCHANGED transcript
// is served from memory instead of re-reading + re-redacting the file.
var webSnapshotParses atomic.Int64

// cachedWebSnapshotFor is webSnapshotFor behind a revision-gated cache. The
// measured problem (profiled against the real ~/.claude data, 2026-10-13):
// webSnapshotFor had NO caching at all -- claudeTranscriptContent decodes
// every content block and redacts every thinking/tool_use/tool_result text,
// and that full cost was paid again on every single /api/session request
// for the SAME unchanged session (e.g. a phone reopening a chat it already
// fetched, or the client's own background poll). Profiled at ~335ms of real
// work for one 50MB/9000-message session on an otherwise idle machine; the
// coordinator's evidence (4.9s over the tailnet under machine load) is that
// same uncached cost paid repeatedly and amplified by contention. revision
// is the caller's already-computed webSessionRevision (empty when it
// could not be determined, in which case caching is skipped and the
// snapshot is always freshly parsed -- correctness over speed when the
// revision can't be trusted).
func cachedWebSnapshotFor(provider, workingDir, id, revision string) (webChatSnapshot, error) {
	key := provider + "\x00" + workingDir + "\x00" + id
	if revision != "" {
		webSnapshotCache.mu.Lock()
		if entry, ok := webSnapshotCache.byKey[key]; ok && entry.revision == revision {
			webSnapshotCache.mu.Unlock()
			return entry.snapshot, nil
		}
		webSnapshotCache.mu.Unlock()
	}
	webSnapshotParses.Add(1)
	snapshot, err := webSnapshotFor(provider, workingDir, id)
	if err != nil {
		return webChatSnapshot{}, err
	}
	if revision != "" {
		webSnapshotCache.mu.Lock()
		if len(webSnapshotCache.byKey) >= webSnapshotCacheMax {
			for evict := range webSnapshotCache.byKey {
				delete(webSnapshotCache.byKey, evict)
				break
			}
		}
		webSnapshotCache.byKey[key] = webSnapshotCacheEntry{revision: revision, snapshot: snapshot}
		webSnapshotCache.mu.Unlock()
	}
	return snapshot, nil
}

// webSessionRevision is deliberately metadata-only for the common Claude and
// Codex paths. A phone can poll an open transcript without repeatedly parsing
// and transferring a session that may be hundreds of megabytes on disk.
func webSessionRevision(provider, workingDir, id string) (string, error) {
	var path string
	switch provider {
	case "claude":
		var ok bool
		path, ok = claude.SessionPath(workingDir, id)
		if !ok {
			return "", os.ErrNotExist
		}
	case "codex":
		var ok bool
		path, ok = codexsrc.SessionPath(workingDir, id)
		if !ok {
			return "", os.ErrNotExist
		}
	case "gemini":
		rows, err := geminisrc.ListSessions(workingDir)
		if err != nil {
			return "", err
		}
		for _, row := range rows {
			if row.ID == id {
				path = row.Path
				break
			}
		}
	case "local":
		rows, err := localchat.ListSessionInfo(workingDir)
		if err != nil {
			return "", err
		}
		for _, row := range rows {
			if row.ID == id {
				path = row.Path
				break
			}
		}
	default:
		return "", fmt.Errorf("provider %q does not expose readable local transcripts", provider)
	}
	if path == "" {
		return "", os.ErrNotExist
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()), nil
}

func webMessagesFor(provider, workingDir, id string) ([]webChatMessage, error) {
	snapshot, err := webSnapshotFor(provider, workingDir, id)
	return snapshot.Messages, err
}

func webSnapshotFor(provider, workingDir, id string) (webChatSnapshot, error) {
	out := []webChatMessage{}
	switch provider {
	case "claude":
		path, ok := claude.SessionPath(workingDir, id)
		if !ok {
			return webChatSnapshot{}, os.ErrNotExist
		}
		return readClaudeTranscriptSnapshot(path)
	case "codex":
		h, err := codexsrc.ReadHistory(workingDir, id)
		if err != nil {
			return webChatSnapshot{}, err
		}
		for _, m := range h.Messages {
			text, visible := visibleWebHistoryText(m.Role, m.Text)
			if !visible {
				continue
			}
			details := make([]webChatDetail, 0, len(m.Details))
			for _, detail := range m.Details {
				text, _ := secrets.Redact(detail.Text)
				output, _ := secrets.Redact(detail.Output)
				details = append(details, webChatDetail{
					Kind: detail.Kind, CorrelationID: detail.CorrelationID,
					Title: detail.Title, Text: text, Output: output,
					FilePath: detail.FilePath, Failed: detail.Failed, StepCount: detail.StepCount,
				})
			}
			out = append(out, webChatMessage{Role: m.Role, Text: text, Details: details, EarlierSteps: m.EarlierSteps})
		}
		return webChatSnapshot{Messages: out, Model: h.Model, Effort: h.Effort, Truncated: h.Truncated}, nil
	case "gemini":
		h, err := geminisrc.ReadHistory(workingDir, id)
		if err != nil {
			return webChatSnapshot{}, err
		}
		for _, m := range h.Messages {
			if text, visible := visibleWebHistoryText(m.Role, m.Text); visible {
				out = append(out, webChatMessage{Role: m.Role, Text: text, Details: savedWebActivity(m.Details), EarlierSteps: m.EarlierSteps})
			}
		}
		return webChatSnapshot{Messages: out, Truncated: h.Truncated}, nil
	case "local":
		h, err := localchat.ReadHistory(workingDir, id)
		if err != nil {
			return webChatSnapshot{}, err
		}
		var pending sessiongraph.ActivityWindow
		flush := func() {
			if len(pending.Details) > 0 {
				out = append(out, webChatMessage{Role: "assistant", Details: savedWebActivity(pending.Details), EarlierSteps: pending.EarlierSteps})
				h.Truncated = h.Truncated || pending.Truncated
				pending = sessiongraph.ActivityWindow{}
			}
		}
		for _, m := range h.Messages {
			if m.Role == "thinking" {
				pending.Add(sessiongraph.ActivityDetail{Kind: "thinking", Title: "Reasoning", Text: m.Text})
				continue
			}
			text, visible := visibleWebHistoryText(m.Role, m.Text)
			if !visible {
				continue
			}
			var ts time.Time
			if m.TS != "" {
				ts, _ = time.Parse(time.RFC3339, m.TS)
			}
			details, earlier := m.Details, m.EarlierSteps
			if m.Role == "assistant" {
				// New rows retain the true event order; their legacy thinking row
				// remains for older replay clients but must not be counted twice.
				if len(details) == 0 {
					details, earlier = pending.Details, pending.EarlierSteps
				}
				h.Truncated = h.Truncated || pending.Truncated
				pending = sessiongraph.ActivityWindow{}
			} else {
				flush()
			}
			out = append(out, webChatMessage{Role: m.Role, Text: text, TS: ts, Details: savedWebActivity(details), EarlierSteps: earlier})
		}
		flush()
		return webChatSnapshot{Messages: out, Truncated: h.Truncated}, nil
	default:
		return webChatSnapshot{}, fmt.Errorf("provider %q does not expose readable local transcripts", provider)
	}
}

func savedWebActivity(details []sessiongraph.ActivityDetail) []webChatDetail {
	if len(details) == 0 {
		return nil
	}
	out := make([]webChatDetail, 0, len(details))
	for _, detail := range details {
		text, _ := secrets.Redact(detail.Text)
		output, _ := secrets.Redact(detail.Output)
		title, _ := secrets.Redact(detail.Title)
		path, _ := secrets.Redact(detail.FilePath)
		out = append(out, webChatDetail{Kind: detail.Kind, CorrelationID: detail.CorrelationID, Title: title, Text: text, Output: output, FilePath: path, Failed: detail.Failed, StepCount: detail.StepCount})
	}
	return out
}

type webChatProviderOption = contract.ChatProviderOption

func menubarChatDefault(kind, provider string) string {
	key := "commandem.defaultChat" + kind
	if provider != "claude" {
		key += "." + provider
	}
	if value, ok := appprefs.ReadString(key); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return "default"
}

func includeChatDefault(values []string, selected string) []string {
	if selected == "" {
		selected = "default"
	}
	for _, value := range values {
		if value == selected {
			return values
		}
	}
	return append(values, selected)
}

// claudeFallbackModels/claudeFallbackEfforts are the static floor used when
// Claude Code's own on-disk model-catalog cache (claude.Models(), the real
// catalog the installed CLI itself reads to populate its own /model picker)
// is absent or empty -- a fresh install, or a Linux Outpost node that has
// never launched claude. The dynamic catalog is what keeps the phone's
// composer current: a prior hard-coded sonnet/opus/haiku + low/medium/high
// list silently went stale the moment a real session ran the Fable model or
// an xhigh/max effort tier (both already shipped), which is exactly the
// TestFlight "model list doesn't update and isn't accurate" report this
// closes -- continuing a desktop session on ITS OWN effort tier could 400
// against the unrelated static allowlist below.
//
// fable is deliberately NOT in the floor (2026-11-03 review): it is an
// account-level entitlement, and a phone offering it to an account without it
// could 400. claudeModelsForOptions adds it only when the CLI's own
// per-account catalog cache lists the fable alias.
var claudeFallbackModels = []string{"sonnet", "opus", "haiku"}

// xhigh/max are included even in this floor (not just the discovered
// catalog) because they are durable claude effort-tier NAMES, not a
// per-install catalog detail -- the prior low/medium/high-only floor is
// exactly what rejected a real desktop session's own effort when a phone
// (or an Outpost node with no claude model-catalog cache yet) tried to
// continue it.
var claudeFallbackEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// claudeModelsForOptions resolves the claude model/effort lists GET
// /api/chat/options advertises: the real discovered catalog when Claude
// Code has one cached, else the static floor above. effortsByModel is only
// populated from the real catalog (the floor has no reliable per-model
// split), so an empty-catalog phone still gets a sensible flat effort list
// via the `efforts` return value.
func claudeModelsForOptions(catalog claude.ModelCatalog) (models, efforts []string, effortsByModel map[string][]string) {
	if len(catalog.Models) == 0 {
		floor := slices.Clone(claudeFallbackModels)
		for _, e := range catalog.Entries {
			if e.Alias == "fable" {
				floor = append(floor, "fable")
				break
			}
		}
		return floor, claudeFallbackEfforts, nil
	}
	flat := catalog.CommonEfforts()
	if len(flat) == 0 {
		flat = claudeFallbackEfforts
	}
	return catalog.Models, flat, catalog.Efforts
}

// claudeEffortAllowlist is the set POST /api/chat validates an explicit
// effort against (handleChat below). It must stay a SUPERSET of whatever
// /api/chat/options just advertised, or a phone that correctly adopted a
// desktop session's own effort (GET /api/session already returns it, see
// readClaudeTranscriptSnapshot) could get a 400 trying to continue that
// exact session on its own tier. Built from the discovered catalog, unioned
// with the static floor, so a missing/corrupt cache can only ever accept a
// SUBSET of what the catalog would allow, never less than commandem has
// always accepted.
func claudeEffortAllowlist(catalog claude.ModelCatalog) map[string]bool {
	allowed := map[string]bool{}
	for _, e := range claudeFallbackEfforts {
		allowed[e] = true
	}
	for _, effs := range catalog.Efforts {
		for _, e := range effs {
			allowed[e] = true
		}
	}
	return allowed
}

func (s *webServer) handleChatOptions(w http.ResponseWriter, r *http.Request) {
	modeTable, err := contract.ChatAgentModes()
	if err != nil {
		http.Error(w, `{"error":"chat mode catalog unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	codexCatalog, _ := codexsrc.Models()
	claudeCatalog, _ := claude.Models()
	claudeModelNames, claudeEffortNames, claudeEffortsByModel := claudeModelsForOptions(claudeCatalog)
	projectAgent := ""
	if pattern := strings.TrimSpace(r.URL.Query().Get("project")); pattern != "" {
		if match, code := resolveProject(pattern); code == 0 {
			projectAgent = match.AgentCLI
		}
	}
	defaultProvider := agentcli.DefaultAgent
	if resolved, err := agentcli.ResolveWithDefault("", projectAgent, globalDefaultAgent()); err == nil {
		defaultProvider = resolved.Name
	}
	localModels := []string{}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if base, err := localchat.ResolveServer(ctx); err == nil {
		localModels, _ = llm.ListLocalModels(ctx, base)
	}
	withDefault := func(values []string) []string { return append([]string{"default"}, values...) }
	option := func(id, label string, models, efforts []string, byModel map[string][]string) webChatProviderOption {
		defaultModel := menubarChatDefault("Model", id)
		defaultEffort := menubarChatDefault("Effort", id)
		return webChatProviderOption{
			ID: id, Label: label,
			Models:         includeChatDefault(models, defaultModel),
			Efforts:        includeChatDefault(efforts, defaultEffort),
			EffortsByModel: byModel,
			DefaultModel:   defaultModel, DefaultEffort: defaultEffort,
			IsDefault: id == defaultProvider,
			Modes:     webChatProviderModes(modeTable, id),
		}
	}
	writeJSON(w, contract.ChatOptionsResponse{Providers: []webChatProviderOption{
		option("claude", "Claude", withDefault(claudeModelNames), withDefault(claudeEffortNames), claudeEffortsByModel),
		option("codex", "Codex", withDefault(codexCatalog.Models), []string{"default", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}, codexCatalog.Efforts),
		option("gemini", "Gemini", []string{"default"}, []string{"default"}, nil),
		option("antigravity", "Antigravity", []string{"default"}, []string{"default", "low", "medium", "high"}, nil),
		option("local", "Local", withDefault(localModels), []string{"default"}, nil),
	}})
}

// webApproval is the paired-device projection of the shared approval registry.
// Socket, nonce, owner PID, and process start time remain server-only; the
// phone receives only what it needs to make and explain a decision.
// webApproval is contract.Approval -- a true relocation; see
// internal/contract/approvals.go.
type webApproval = contract.Approval

func (s *webServer) handleApprovals(w http.ResponseWriter, _ *http.Request) {
	entries, err := approvals.List()
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "list approvals", err)
		return
	}
	items := make([]webApproval, 0, len(entries))
	for _, e := range entries {
		items = append(items, webApproval{
			ID: e.ID, Project: e.Project, Tool: e.Tool, Preview: e.Preview,
			Diff: e.Diff, Pattern: e.Pattern, Kind: e.Kind, RunID: e.RunID, CreatedAt: e.CreatedAt,
		})
	}
	writeJSON(w, contract.ApprovalsResponse{Approvals: items, Count: len(items)})
}

// handleApprovalDecision answers any live approval in the shared registry,
// including one raised by a desktop chat. A remembered scope is allowed (same
// as the Mac) but bound to the entry's own pattern and recorded with the device
// name (recordDeviceGrant). The server rereads the 0600 entry
// and supplies its nonce and socket; the paired client cannot forge either.
// Missing entries and failed socket delivery are explicit stale decisions.
func (s *webServer) handleApprovalDecision(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		http.Error(w, `{"error":"approvals are disabled; start the server with --allow-dispatch"}`, http.StatusForbidden)
		return
	}
	var d contract.ApprovalDecisionRequest
	body, ok := readBoundedWebBody(w, r, maxWebTurnBodyBytes)
	if !ok {
		return
	}
	if err := json.Unmarshal(body, &d); err != nil {
		http.Error(w, `{"error":"invalid JSON body"}`, http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(d.ID) == "" {
		http.Error(w, `{"error":"missing approval id"}`, http.StatusBadRequest)
		return
	}
	if d.Decision != "allow" && d.Decision != "deny" {
		http.Error(w, `{"error":"decision must be allow or deny"}`, http.StatusBadRequest)
		return
	}
	if !validDeviceApprovalScope(d.Decision, d.Scope) {
		http.Error(w, errInvalidApprovalScope, http.StatusBadRequest)
		return
	}
	e, ok, err := approvals.Get(d.ID)
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read an approval", err)
		return
	}
	if !ok {
		http.Error(w, `{"error":"approval already answered or expired"}`, http.StatusNotFound)
		return
	}
	// The scope is remembered against the pending entry's own pattern. The
	// request has no pattern field to honor: a client never picks the rule.
	scope, pattern := d.Scope, e.Pattern
	if scope != "" && (strings.TrimSpace(pattern) == "" || e.Kind == "cap") {
		http.Error(w, `{"error":"this request supports one-time approval only"}`, http.StatusBadRequest)
		return
	}
	if scope == "" {
		pattern = ""
	}
	timeout := 3 * time.Second
	if e.Kind == "cap" {
		timeout = 90 * time.Second
	}
	source := "web_api"
	if d.Source == "mobile" {
		source = "mobile"
	}
	if err := deliverDecision(e.Socket, e.ID, d.Decision, d.Reason, e.Nonce, scope, pattern, source, timeout); err != nil {
		http.Error(w, `{"error":"approval is no longer accepting decisions"}`, http.StatusConflict)
		return
	}
	if scope != "" {
		s.recordDeviceGrant(r, e, scope, pattern)
	}
	fmt.Fprintf(os.Stderr, "commandem: web approval decision delivered decision=%s\n", d.Decision)
	writeJSON(w, contract.ApprovalDecisionResponse{OK: true, ID: e.ID, Decision: d.Decision})
}

// readTranscriptMessages parses a Claude session .jsonl into user/assistant
// turns plus the provider-exposed activity the live mobile stream already
// renders. Activity is bounded and secret-redacted; private reasoning is never
// inferred. Torn trailing lines are ignored.
func readTranscriptMessages(path string) ([]webChatMessage, error) {
	snapshot, err := readClaudeTranscriptSnapshot(path)
	return snapshot.Messages, err
}

func readClaudeTranscriptSnapshot(path string) (webChatSnapshot, error) {
	f, err := os.Open(path)
	if err != nil {
		return webChatSnapshot{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return webChatSnapshot{}, err
	}
	const transcriptTailBytes = int64(16 * 1024 * 1024)
	start := int64(0)
	if info.Size() > transcriptTailBytes {
		start = info.Size() - transcriptTailBytes
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return webChatSnapshot{}, err
		}
	}
	reader := bufio.NewReader(io.LimitReader(f, transcriptTailBytes))
	if start > 0 {
		_, _ = reader.ReadString('\n')
	}
	var snapshot webChatSnapshot
	var out []webChatMessage
	type detailLocation struct{ message, detail int }
	toolLocations := map[string]detailLocation{}
	appendAssistant := func(text string, details []webChatDetail, ts time.Time) {
		if strings.TrimSpace(text) == "" && len(details) == 0 {
			return
		}
		index := len(out) - 1
		if index < 0 || out[index].Role != "assistant" {
			out = append(out, webChatMessage{Role: "assistant", TS: ts})
			index = len(out) - 1
		}
		if strings.TrimSpace(text) != "" {
			if out[index].Text != "" {
				out[index].Text += "\n"
			}
			out[index].Text += text
		}
		base := len(out[index].Details)
		out[index].Details = append(out[index].Details, details...)
		for offset, detail := range details {
			if detail.Kind == "tool" && detail.CorrelationID != "" {
				toolLocations[detail.CorrelationID] = detailLocation{index, base + offset}
			}
		}
	}
	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var line struct {
			Type    string    `json:"type"`
			Ts      time.Time `json:"timestamp"`
			Effort  string    `json:"effort"`
			Message struct {
				Role    string          `json:"role"`
				Model   string          `json:"model"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			continue // torn / non-JSON line
		}
		if line.Type != "user" && line.Type != "assistant" {
			continue
		}
		role := line.Message.Role
		if role == "" {
			role = line.Type
		}
		text, details, results := claudeTranscriptContent(line.Message.Content)
		for id, result := range results {
			if location, ok := toolLocations[id]; ok && location.message < len(out) &&
				location.detail < len(out[location.message].Details) {
				out[location.message].Details[location.detail].Output = result.output
				out[location.message].Details[location.detail].Failed = result.failed
			}
		}
		switch role {
		case "assistant":
			if line.Message.Model != "" {
				snapshot.Model = line.Message.Model
			}
			if line.Effort != "" {
				snapshot.Effort = line.Effort
			}
			appendAssistant(text, details, line.Ts)
		case "user":
			if text, visible := visibleWebHistoryText(role, text); visible {
				out = append(out, webChatMessage{Role: "user", Text: text, TS: line.Ts})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return webChatSnapshot{}, err
	}
	snapshot.Messages = out
	snapshot.Truncated = start > 0
	return snapshot, nil
}

const (
	// webTranscriptRows is the default /api/session page size. Raised from
	// 120 to 200 (2026-10-13, the mobile-chat-timeout fix) alongside the
	// before/limit paging params: a client that sends neither still gets a
	// single bounded page, now a little deeper, with no other change.
	webTranscriptRows = 200
	// webSessionPageMax caps an explicit ?limit= so a paging client can't
	// turn "bounded by default" back into "the whole file" by asking for a
	// huge page.
	webSessionPageMax  = 500
	webActivityRows    = 160
	webActivityPerTurn = 32
	webMessageRunes    = 16000
)

// pageWebChatMessages selects one bounded window from `all` (oldest-first)
// plus pagination metadata. before == nil asks for the newest page; a
// non-nil before asks for up to `limit` messages immediately preceding that
// 0-based index. Pure and index-stable: because transcripts are append-only
// and indices are measured from the oldest end, a `next_before` handed to an
// older request still names the same message after later turns are
// appended (claude's active session keeps growing under exactly this path).
func pageWebChatMessages(all []webChatMessage, before *int, limit int) (page []webChatMessage, hasMore bool, nextBefore *int) {
	if limit <= 0 {
		limit = webTranscriptRows
	}
	end := len(all)
	if before != nil {
		end = *before
		if end < 0 {
			end = 0
		}
		if end > len(all) {
			end = len(all)
		}
	}
	start := end - limit
	if start < 0 {
		start = 0
	}
	hasMore = start > 0
	if hasMore {
		s := start
		nextBefore = &s
	}
	page = append([]webChatMessage(nil), all[start:end]...)
	return page, hasMore, nextBefore
}

// foldWebChatMessages applies the existing per-message display caps (rune
// limit + a global, newest-first activity-row budget) to exactly the page
// being returned. Split out of the old boundWebChatMessages so paging and
// folding are two separate, composable steps; boundWebChatMessages is kept
// as the "default page, then fold" convenience the existing tests and the
// non-HTTP (string) callers use.
func foldWebChatMessages(messages []webChatMessage) []webChatMessage {
	remaining := webActivityRows
	for index := len(messages) - 1; index >= 0; index-- {
		messages[index].Text = capWebRunes(messages[index].Text, webMessageRunes,
			"\n[Message truncated for mobile display]")
		limit := min(webActivityPerTurn, remaining)
		messages[index].Details = preferredWebDetails(messages[index].Details, limit)
		remaining -= len(messages[index].Details)
	}
	return messages
}

// Codex's reader retains the newest 120 content steps plus a quiet reasoning
// counter. The HTTP physical caps are independently 32 per turn / 160 per
// page. Prefer that one counter, then newest content, and account every logical
// omission exactly once in addition to the reader's existing EarlierSteps.
func foldCodexWebChatMessages(messages []webChatMessage) ([]webChatMessage, bool) {
	remaining := webActivityRows
	truncated := false
	for index := len(messages) - 1; index >= 0; index-- {
		message := &messages[index]
		message.Text = capWebRunes(message.Text, webMessageRunes, "\n[Message truncated for mobile display]")
		limit := min(webActivityPerTurn, remaining)
		normalized := make([]webChatDetail, 0, len(message.Details))
		quietIndex, quietSteps := -1, 0
		for _, detail := range message.Details {
			if detail.Kind == "thinking" && strings.TrimSpace(detail.Text) == "" {
				count := detail.StepCount
				if count <= 0 {
					count = 1
				}
				quietSteps += count
				if quietIndex < 0 {
					quietIndex = len(normalized)
					normalized = append(normalized, detail)
				}
			} else {
				normalized = append(normalized, detail)
			}
		}
		if quietSteps > 1 {
			normalized[quietIndex].StepCount = quietSteps
		}
		selected := make([]bool, len(normalized))
		slots := limit
		if quietIndex >= 0 && slots > 0 {
			selected[quietIndex] = true
			slots--
		}
		for detail := len(normalized) - 1; detail >= 0 && slots > 0; detail-- {
			if !selected[detail] {
				selected[detail] = true
				slots--
			}
		}
		kept := make([]webChatDetail, 0, limit)
		for detail, value := range normalized {
			if selected[detail] {
				kept = append(kept, value)
				continue
			}
			count := 1
			if value.Kind == "thinking" && value.StepCount > 0 {
				count = value.StepCount
			}
			message.EarlierSteps += count
			truncated = true
		}
		message.Details = kept
		remaining -= len(kept)
	}
	return messages, truncated
}

func boundWebChatMessages(messages []webChatMessage) []webChatMessage {
	page, _, _ := pageWebChatMessages(messages, nil, webTranscriptRows)
	return foldWebChatMessages(page)
}

func preferredWebDetails(details []webChatDetail, limit int) []webChatDetail {
	if limit <= 0 || len(details) == 0 {
		return nil
	}
	if len(details) <= limit {
		return details
	}
	// Thinking summaries are the user's explicit reason for enabling this
	// surface. Keep them first, then fill the remaining budget with the newest
	// tools, and finally restore provider order for rendering.
	selected := map[int]bool{}
	for index, detail := range details {
		if detail.Kind == "thinking" && len(selected) < limit {
			selected[index] = true
		}
	}
	for index := len(details) - 1; index >= 0 && len(selected) < limit; index-- {
		selected[index] = true
	}
	out := make([]webChatDetail, 0, limit)
	for index, detail := range details {
		if selected[index] {
			out = append(out, detail)
		}
	}
	return out
}

func capWebRunes(value string, limit int, suffix string) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + suffix
}

type claudeToolResult struct {
	output string
	failed bool
}

const webActivityRunes = 8000

func claudeTranscriptContent(raw json.RawMessage) (string, []webChatDetail, map[string]claudeToolResult) {
	results := map[string]claudeToolResult{}
	if len(raw) == 0 {
		return "", nil, results
	}
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain, nil, results
	}
	var blocks []struct {
		Type, Text, Thinking, Name string
		ID                         string `json:"id"`
		ToolUseID                  string `json:"tool_use_id"`
		Input, Content             json.RawMessage
		IsError                    bool `json:"is_error"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil, results
	}
	var text []string
	var details []webChatDetail
	for _, block := range blocks {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				text = append(text, block.Text)
			}
		case "thinking":
			value := block.Thinking
			if value == "" {
				value = block.Text
			}
			value = redactAndCapWebActivity(value)
			if value != "" {
				details = append(details, webChatDetail{Kind: "thinking", Title: "Thinking", Text: value})
			}
		case "tool_use":
			input := redactAndCapWebActivity(compactJSON(block.Input))
			path := redactAndCapWebActivity(jsonStringField(block.Input, "file_path", "path"))
			details = append(details, webChatDetail{
				Kind: "tool", CorrelationID: block.ID, Title: fallbackString(block.Name, "Tool"),
				Text: input, FilePath: path,
			})
		case "tool_result":
			results[block.ToolUseID] = claudeToolResult{
				output: redactAndCapWebActivity(extractText(block.Content)),
				failed: block.IsError,
			}
		}
	}
	return strings.Join(text, "\n"), details, results
}

func redactAndCapWebActivity(value string) string {
	value, _ = secrets.Redact(value)
	runes := []rune(value)
	if len(runes) > webActivityRunes {
		return string(runes[:webActivityRunes]) + "\n[Activity truncated for display]"
	}
	return value
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) == nil {
		return compact.String()
	}
	return ""
}

func jsonStringField(raw json.RawMessage, keys ...string) string {
	var values map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return ""
	}
	for _, key := range keys {
		if value, ok := values[key].(string); ok {
			return value
		}
	}
	return ""
}

func fallbackString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// extractText pulls the concatenated text from a claude content field, which is
// either a plain string or an array of {type:"text",text:...} blocks.
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, bl := range blocks {
		if bl.Type == "text" && bl.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(bl.Text)
		}
	}
	return b.String()
}

// --- POST /api/chat: resume a session + send one turn, stream NDJSON ---

type webChatRequest = contract.ChatTurnRequest

// chatDecisionReg routes a phone's Allow/Deny for a running /api/chat turn back
// into that turn's stdin (agents.Chat reads decisionLines off `in`, so no core
// API change). Keyed by the turn's idempotency_key; the writer is the turn's
// io.Pipe. In-memory, per-process -- an approval is a seconds-scale interaction,
// and a server restart is a clean boundary (the turn is gone too).
type chatDecisionReg struct {
	mu sync.Mutex
	m  map[string]*io.PipeWriter
}

var chatDecisions = &chatDecisionReg{m: map[string]*io.PipeWriter{}}

func (c *chatDecisionReg) register(key string, pw *io.PipeWriter) {
	c.mu.Lock()
	c.m[key] = pw
	c.mu.Unlock()
}
func (c *chatDecisionReg) unregister(key string) {
	c.mu.Lock()
	delete(c.m, key)
	c.mu.Unlock()
}
func (c *chatDecisionReg) writer(key string) *io.PipeWriter {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[key]
}

// resultCloser wraps the NDJSON out stream and closes `pw` (EOF the turn's
// stdin, so agents.Chat returns after this one turn) once the terminal `result`
// event is seen -- the HTTP "one request = one turn" contract, preserved while
// keeping stdin OPEN for a mid-turn decision.
type resultCloser struct {
	w      io.Writer
	pw     *io.PipeWriter
	once   sync.Once
	closed bool
}

func (rc *resultCloser) Write(p []byte) (int, error) {
	n, err := rc.w.Write(p)
	if bytes.Contains(p, []byte(`"event":"result"`)) {
		rc.once.Do(func() { rc.closed = true; _ = rc.pw.Close() })
	}
	return n, err
}

func (s *webServer) handleChat(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		http.Error(w, `{"error":"chat is disabled; start the server with --allow-dispatch"}`, http.StatusForbidden)
		return
	}
	var req webChatRequest
	body, ok := readBoundedWebBody(w, r, maxWebTurnBodyBytes)
	if !ok {
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, `{"error":"invalid JSON body"}`, http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		http.Error(w, `{"error":"missing message"}`, http.StatusBadRequest)
		return
	}
	if req.Approve && strings.TrimSpace(req.IdempotencyKey) == "" {
		http.Error(w, `{"error":"approve requires idempotency_key (the decision channel key)"}`, http.StatusBadRequest)
		return
	}
	agentName := normalizedWebChatProvider(req.Agent)
	if req.Steering && (!req.Approve || !validWebCorrectionID(req.IdempotencyKey) || (agentName != "claude" && agentName != "codex") || (req.Mode != "" && req.Mode != "default")) {
		http.Error(w, `{"error":"steering requires an approved default-mode Claude or Codex chat"}`, http.StatusBadRequest)
		return
	}
	if agentName != "claude" {
		if _, ok := agents.LookupTurnAgent(agentName); !ok {
			http.Error(w, `{"error":"unsupported chat provider"}`, http.StatusBadRequest)
			return
		}
	}
	if req.Mode != "" && !agents.ValidModes[req.Mode] {
		http.Error(w, `{"error":"unsupported permission mode"}`, http.StatusBadRequest)
		return
	}
	autonomy, status := remoteChatAutonomy(req, agentName)
	if status != 0 {
		http.Error(w, `{"error":"requested autonomy is unavailable for this chat"}`, status)
		return
	}
	effort := strings.TrimSpace(req.Effort)
	if effort != "" && effort != "default" {
		var ok bool
		switch agentName {
		case "claude":
			catalog, _ := claude.Models()
			ok = claudeEffortAllowlist(catalog)[effort]
		case "codex":
			ok = map[string]bool{"minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true, "ultra": true}[effort]
		case "antigravity":
			ok = map[string]bool{"low": true, "medium": true, "high": true}[effort]
		}
		if !ok {
			http.Error(w, `{"error":"selected provider does not support that effort"}`, http.StatusBadRequest)
			return
		}
	}
	p, code := resolveProject(req.Project)
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	// Dedupe a retried turn (flaky link) so it can't spend a second slice of
	// quota. A duplicate key within the TTL is a no-op 409, not a re-run.
	if k := strings.TrimSpace(req.IdempotencyKey); k != "" && !s.idem.claim(k) {
		http.Error(w, `{"error":"duplicate turn (idempotency key already in flight)"}`, http.StatusConflict)
		return
	}

	if err := s.recordRemoteChatPosture(r, p.Name, agentName, req.Mode, autonomy); err != nil {
		webReadFailure(w, http.StatusInternalServerError, "record remote chat posture", err)
		return
	}

	// Stream ChatEvent NDJSON directly. Legacy requests own one turn; explicit
	// steering requests additionally own submitted corrections until their
	// dispositions/results settle. Both are bounded by request cancellation.
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no") // defeat proxy buffering (nginx)

	// Clear the server's blanket WriteTimeout (buildWebServer, 150s) for THIS
	// one connection. That ceiling is sized for the synchronous handlers
	// (dispatch's 60s subprocess, conduct/plan's 120s decompose) -- but
	// net/http's WriteTimeout is an ABSOLUTE deadline measured from when the
	// request's headers were read, not reset per Write, so it fires mid-stream
	// on any ordinary multi-tool-call turn, and is routinely exceeded by the
	// mobile-only approve=true interactive-approval wait (a human may not tap
	// Allow/Deny on their phone for minutes). The symptom was silent: the
	// client sees the connection die with no "error" event and no "result",
	// which from a phone reads as "I can view a chat but can't send into it"
	// (GET session reads finish in milliseconds and never approach the
	// ceiling). Request cancellation (r.Context(), honored by agents.Chat's
	// exec.CommandContext) remains the real bound on a runaway turn; this only
	// removes an UNRELATED transport-layer deadline that was never meant to
	// cap a long-lived stream. A non-net/http ResponseWriter (e.g. a test
	// double) returns http.ErrNotSupported here, which is expected and inert.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	fw := &webChatErrorSanitizer{w: &flushWriter{w: w}}

	ctx := r.Context()
	opts := agents.ChatOpts{
		Project:    p.Name,
		WorkingDir: p.WorkingDir,
		Mode:       req.Mode,
		Autonomy:   autonomy,
		ResumeID:   req.Resume,
		Model:      req.Model,
		Effort:     req.Effort,
		// req.PrivacyAck is accepted on the wire and not honoured: a web or
		// phone request is not the owner's app on the chat's own stdio, so it
		// cannot acknowledge a privacy review (privacygate seam.go).
		Incognito:   req.Incognito || req.PrivacyMode == "incognito" || req.PrivacyMode == "strict",
		PrivacyMode: req.PrivacyMode,
	}
	// Both agents.Chat and ChatViaAgent consume the desktop proxy's structured
	// user-turn envelope. A plain line is deliberately ignored by classifyInput;
	// sending one here left an approved Claude request open forever with no
	// events, which the phone could only render as its waiting placeholder.
	encoded, _ := json.Marshal(map[string]string{"text": req.Message})
	turnInput := string(encoded) + "\n"
	var in io.Reader = strings.NewReader(turnInput)
	var out io.Writer = fw
	if req.Approve {
		// STEERING: arm the interactive gate + keep stdin OPEN via a pipe so a
		// mid-turn decision (POST /api/chat/decision) can be fed as a
		// decisionLine. The message is written first; resultCloser EOFs the
		// pipe on the terminal result so the one-turn contract holds.
		opts.InteractiveApproval = true
		pr, pw := io.Pipe()
		in = pr
		out = &resultCloser{w: fw, pw: pw}
		if req.Steering {
			controlCtx, cancelControl := context.WithCancel(ctx)
			defer cancelControl()
			c := newWebChatControl(controlCtx, s, bearerToken(r), agentName, pw, []byte(turnInput))
			mobileChatControls.Lock()
			mobileChatControls.entries[req.IdempotencyKey] = c
			mobileChatControls.Unlock()
			defer func() {
				c.close()
				mobileChatControls.Lock()
				delete(mobileChatControls.entries, req.IdempotencyKey)
				mobileChatControls.Unlock()
			}()
			out = &webChatControlWriter{w: fw, c: c}
		}
		chatDecisions.register(req.IdempotencyKey, pw)
		defer chatDecisions.unregister(req.IdempotencyKey)
		defer pw.Close()
		if !req.Steering {
			go func() { _, _ = io.WriteString(pw, turnInput) }()
		}
	}
	var err error
	if agentName == "claude" {
		// The request owns either a finite string reader or the read end
		// of its steering pipe, so the classifier can be drained on exit.
		ownedIn, ok := in.(io.ReadCloser)
		if !ok {
			ownedIn = io.NopCloser(in)
		}
		err = agents.ChatWithOwnedInput(ctx, opts, ownedIn, out)
	} else if agent, ok := agents.LookupTurnAgent(agentName); ok {
		err = agents.ChatViaAgent(ctx, agent, opts, in, out)
	}
	if err != nil && ctx.Err() == nil {
		// A successful startup privacy event is already safe and complete. Its
		// returned cause remains available to CLI callers, not for re-encoding.
		var emitted interface{ PrivacyChatEventEmitted() bool }
		if errors.As(err, &emitted) && emitted.PrivacyChatEventEmitted() {
			return
		}
		// The stream already started (status 200 sent), so surface the error as
		// a final NDJSON error event rather than an HTTP code.
		_, message := webReadFailureCopy(http.StatusInternalServerError)
		// Preserve the established fixed validation hint without reflecting
		// arbitrary errors. The agent currently returns an untyped error.
		const incognitoResume = "incognito chat must start fresh; resume and fork would load or retain prior conversation state"
		if err.Error() == incognitoResume {
			message = incognitoResume
		} else {
			logWebReadFailure("chat turn", err)
		}
		enc := json.NewEncoder(fw)
		_ = enc.Encode(map[string]string{"event": "error", "message": message})
	}
}

// flushWriter flushes after every write so NDJSON events reach the phone as
// they're produced, not buffered until the turn ends.
type flushWriter struct{ w http.ResponseWriter }

func (fw *flushWriter) Write(b []byte) (int, error) {
	n, err := fw.w.Write(b)
	if f, ok := fw.w.(http.Flusher); ok {
		f.Flush()
	}
	return n, err
}

// writeJSON is the shared JSON responder for the read endpoints.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// --- GET /api/health: authenticated capability probe --------------------
//
// The client reachability contract (the app must never lie about why it's
// dead): a TIMEOUT means the Mac is unreachable; /healthz 204 (unauthenticated)
// means the server is up; a 401 HERE means the token is bad; a 200 confirms the
// token AND tells the client what this server can do (allow_dispatch gates the
// chat composer + dispatch buttons client-side). `now` lets the client detect
// clock skew when rendering snapshot ages.
func (s *webServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, contract.HealthResponse{
		OK:            true,
		App:           "commandem",
		Version:       resolveVersion(),
		AllowDispatch: s.cfg.AllowDispatch,
		Now:           time.Now().UTC().Format(time.RFC3339),
		// Claude auth health so the phone can show "agent runs unavailable" (no
		// token) or "renew your token soon" (aging) instead of silent failures.
		ClaudeAuth: claudeAuthStatus(time.Now()),
		// DeviceScope: this CALLER's own effective dispatch power, so a
		// client (the web/Android dashboard) can proactively disable
		// mutating controls instead of discovering a 403 per-button --
		// the same scope deviceScopeBlocksMutation already gates on, just
		// disclosed up front (see devices.go's Device.Scope doc comment).
		DeviceScope: s.callerDeviceScope(r),
	})
}

// callerDeviceScope reports the EFFECTIVE dispatch scope of the credential
// that authenticated r: "dispatch" for the static --token-file bearer
// (which predates per-device scoping and always had full power, matching
// deviceScopeBlocksMutation's own carve-out), else the paired device's
// scope normalized through deviceEffectiveScope. An unrecognized token
// (should be unreachable here -- the caller already passed the auth gate)
// conservatively reports "read".
func (s *webServer) callerDeviceScope(r *http.Request) string {
	if bearerAuth(r, s.cfg.Token) {
		return deviceScopeDispatch
	}
	scope, ok := s.devices.scopeFor(bearerToken(r))
	if !ok {
		return deviceScopeRead
	}
	return deviceEffectiveScope(scope)
}

const (
	mobileInteractionBodyLimit = 128 << 10
	mobileInteractionBatchMax  = 100
)

// handleMobileInteractionEvents imports the phone's local content-free journal
// into the same bounded corpus used by metrics, diagnostic export, and Replay.
// Only a paired-device token may upload: a static dashboard token cannot
// impersonate device-side evidence. Unknown JSON fields disappear when the
// fixed Event contract is decoded and re-encoded, while schema-invalid or
// content-bearing token fields reject the entire batch atomically.
func (s *webServer) handleMobileInteractionEvents(w http.ResponseWriter, r *http.Request) {
	if !s.devices.authenticate(bearerToken(r)) {
		http.Error(w, `{"error":"paired device token required"}`, http.StatusForbidden)
		return
	}
	body := http.MaxBytesReader(w, r.Body, mobileInteractionBodyLimit)
	var batch struct {
		Events []interactionevents.Event `json:"events"`
	}
	if err := json.NewDecoder(body).Decode(&batch); err != nil || len(batch.Events) == 0 || len(batch.Events) > mobileInteractionBatchMax {
		http.Error(w, `{"error":"invalid interaction event batch"}`, http.StatusBadRequest)
		return
	}
	for i := range batch.Events {
		event := &batch.Events[i]
		if event.Family != "mobile" || event.Producer != "ios_app" || event.DeviceID == "" || event.Redaction != "content-free" {
			http.Error(w, `{"error":"invalid mobile interaction event"}`, http.StatusBadRequest)
			return
		}
		if err := event.Validate(); err != nil {
			http.Error(w, `{"error":"invalid mobile interaction event"}`, http.StatusBadRequest)
			return
		}
	}
	journal := interactionevents.Journal{
		Path:     support.Path("interaction_ios_import.jsonl"),
		MaxLines: interactionevents.DefaultMaxLines,
		MaxAge:   interactionevents.DefaultRetention,
	}
	for _, event := range batch.Events {
		if _, err := journal.Append(event, false); err != nil {
			http.Error(w, `{"error":"interaction journal unavailable"}`, http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, map[string]any{"accepted": len(batch.Events)})
}

// --- POST /api/pair/preflight: prove CLI + server share pairing state -------

func (s *webServer) handlePairPreflight(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Proof string `json:"proof"`
	}
	body, ok := readBoundedWebBody(w, r, maxWebPairBodyBytes)
	if !ok {
		return
	}
	if err := json.Unmarshal(body, &req); err != nil ||
		!pairingPreflightMatches(strings.TrimSpace(req.Proof)) {
		// Deliberately generic. A valid proof is high-entropy and exists only
		// between the local CLI and the server it is checking.
		http.Error(w, `{"error":"pairing state mismatch"}`, http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- POST /api/pair: exchange a one-time pairing code for a device token ---

func (s *webServer) handlePair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	body, ok := readBoundedWebBody(w, r, maxWebPairBodyBytes)
	if !ok {
		return
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.Code) == "" {
		http.Error(w, `{"error":"invalid pairing request"}`, http.StatusBadRequest)
		return
	}
	if err := validateDeviceNameInput(req.Name); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, safeerr.Clean(err.Error(), "invalid device name")), http.StatusBadRequest)
		return
	}
	name, scope, loopbackOnly, ok, nameErr := consumePairingNamed(strings.TrimSpace(req.Code), req.Name, webRequestFromLoopback(r))
	if nameErr != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, safeerr.Clean(nameErr.Error(), "invalid device name")), http.StatusBadRequest)
		return
	}
	if !ok {
		// Deliberately generic: no signal whether a pairing is armed at all.
		http.Error(w, `{"error":"pairing failed"}`, http.StatusForbidden)
		return
	}
	// scope travels from the owner's `commandem pair --scope` choice through
	// consumePairing, already normalized -- the phone never chooses its own
	// power (Mission 803).
	token, finalName, err := mintDeviceTokenForSource(name, scope, loopbackOnly)
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "mint a paired device token", err)
		return
	}
	writeJSON(w, contract.PairResponse{Token: token, Name: finalName, Scope: scope, AllowDispatch: s.cfg.AllowDispatch})
}

// --- GET /api/pair/devices: read-only paired-device roster -----------------
//
// The web client's device-management screen (and Android's) needs the same
// roster `commandem pair --list` shows on the Mac, without shelling the CLI.
// Deliberately available to EVERY authenticated principal, including a
// read-scoped device: seeing who else is paired is status data, the same
// trust tier as seeing project status, and there is no write here -- minting,
// revoking, or rescoping a device stays a Mac-side `commandem pair` action
// (or DELETE /api/pair/current for self-revoke). Never includes the token
// hash.
func (s *webServer) handlePairDevices(w http.ResponseWriter, _ *http.Request) {
	ds, err := loadDevices()
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "list paired devices", err)
		return
	}
	ls, _ := loadLastSeen() // best-effort, same as pairList
	out := contract.PairDevicesResponse{SchemaVersion: 1, Devices: []contract.PairedDevice{}}
	for _, d := range ds.Devices {
		e := contract.PairedDevice{Name: d.Name, Created: d.Created.UTC().Format(time.RFC3339), Scope: deviceEffectiveScope(d.Scope)}
		seen := d.LastSeen
		if ls != nil {
			if t, ok := ls.Seen[d.Name]; ok {
				seen = t
			}
		}
		if !seen.IsZero() {
			e.LastSeen = seen.UTC().Format(time.RFC3339)
		}
		out.Devices = append(out.Devices, e)
	}
	writeJSON(w, out)
}

// --- DELETE /api/pair/current: revoke the calling paired device -----------

func (s *webServer) handleUnpairCurrent(w http.ResponseWriter, r *http.Request) {
	name, found, err := revokeDeviceToken(bearerToken(r))
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "revoke a paired device", err)
		return
	}
	if !found {
		// A static --token-file bearer is authenticated but does not represent a
		// revocable device. Keep that distinction explicit for the client.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": "this connection uses a static server token; remove it locally or revoke it on the Mac",
		})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "name": name})
}

// --- GET /api/run/diff: review an agent-run's branch from the phone ---
//
// The Cursor review-loop leg: an isolated (worktree) run lands its changes on a
// branch that persists in the repo. This serves that branch's diff -- computed
// against the merge-base with HEAD (the standard PR diff, so it shows exactly
// what the agent changed since it diverged) -- redacted for secrets and capped.
//
//   GET /api/run/diff?project=X&branch=Y      (or &run=<run_id>)
//
// Read-only: it runs `git diff`, never mutates. The branch is passed as an exec
// ARG (never a shell string) and rejected if it looks like a flag, so a token
// holder can't turn it into arbitrary git options.

const webDiffCap = 512 * 1024 // 512 KB of diff text; truncated past this

func (s *webServer) handleRunDiff(w http.ResponseWriter, r *http.Request) {
	p, code := resolveProject(r.URL.Query().Get("project"))
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	branch := strings.TrimSpace(r.URL.Query().Get("branch"))
	if runID := strings.TrimSpace(r.URL.Query().Get("run")); runID != "" && branch == "" {
		// Resolve the branch from the run id.
		if st, err := agents.LoadStore(); err == nil {
			for _, run := range st.ListRuns() {
				if run.RunID == runID {
					branch = run.WorktreeBranch
					break
				}
			}
		}
	}
	if branch == "" {
		http.Error(w, `{"error":"missing branch or run"}`, http.StatusBadRequest)
		return
	}
	if !validGitRef(branch) {
		http.Error(w, `{"error":"invalid branch name"}`, http.StatusBadRequest)
		return
	}

	diff, stat, truncated, err := gitBranchDiff(p.WorkingDir, branch)
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read run diff", err)
		return
	}
	redacted, _ := secrets.Redact(diff)
	writeJSON(w, map[string]any{
		"project": p.Name, "branch": branch, "stat": stat,
		"diff": redacted, "truncated": truncated,
	})
}

// validGitRef rejects refs that could be misread as a flag or a path traversal;
// git ref rules already forbid most odd characters, this guards the exec seam.
func validGitRef(ref string) bool {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") ||
		strings.ContainsAny(ref, " \t\n~^:?*[\\") {
		return false
	}
	return true
}

// gitBranchDiff returns the diff of `branch` since it diverged from HEAD
// (merge-base), its --shortstat line, and whether the diff was truncated at the
// cap. The branch is always passed after `--` never as an option.
func gitBranchDiff(dir, branch string) (diff, stat string, truncated bool, err error) {
	base := "HEAD"
	if mb, e := runGit(dir, "merge-base", "HEAD", branch); e == nil && strings.TrimSpace(mb) != "" {
		base = strings.TrimSpace(mb)
	}
	stat, _ = runGit(dir, "diff", "--shortstat", base, branch)
	stat = strings.TrimSpace(stat)
	full, err := runGit(dir, "diff", base, branch)
	if err != nil {
		return "", stat, false, err
	}
	if len(full) > webDiffCap {
		full = full[:webDiffCap] + "\n... [diff truncated at 512 KB -- review the rest on the Mac]\n"
		truncated = true
	}
	return full, stat, truncated, nil
}

// --- idempotency: dedupe chat-turn retries on flaky mobile links ---
//
// A dropped connection mid-turn makes a phone retry; without a guard that
// re-runs the turn and spends a second slice of quota. The client sends a
// stable idempotency_key per turn attempt (the SAME key on a retry); the first
// wins, a duplicate within the TTL gets 409 instead of a second claude spawn.
// In-memory by design: the risk is seconds-apart resends, and a server restart
// is a fine boundary.

type idemGuard struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func newIdemGuard() *idemGuard { return &idemGuard{seen: map[string]time.Time{}} }

const (
	idemTTL     = 15 * time.Minute
	idemMaxKeys = 4096
)

// claim records key and reports whether it is NEW (true = proceed, false = a
// duplicate within the TTL). Sweeps expired entries opportunistically.
func (g *idemGuard) claim(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if at, ok := g.seen[key]; ok && now.Sub(at) < idemTTL {
		return false
	}
	if len(g.seen) >= idemMaxKeys {
		for k, at := range g.seen {
			if now.Sub(at) >= idemTTL {
				delete(g.seen, k)
			}
		}
		if len(g.seen) >= idemMaxKeys { // still full of fresh keys: drop oldest
			var oldK string
			var oldAt time.Time
			for k, at := range g.seen {
				if oldK == "" || at.Before(oldAt) {
					oldK, oldAt = k, at
				}
			}
			delete(g.seen, oldK)
		}
	}
	g.seen[key] = now
	return true
}

// handleChatDecision feeds a phone's Allow/Deny for a RUNNING /api/chat turn
// (armed with approve=true) back into that turn's stdin as a decisionLine --
// mobile STEERING. Same --allow-dispatch + >=32-char token gate as /api/chat:
// it steers a live agent, so it is a mutating surface, not read-only.
func (s *webServer) handleChatDecision(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		http.Error(w, `{"error":"chat is disabled; start the server with --allow-dispatch"}`, http.StatusForbidden)
		return
	}
	var d contract.ChatDecisionRequest
	body, ok := readBoundedWebBody(w, r, maxWebTurnBodyBytes)
	if !ok {
		return
	}
	if err := json.Unmarshal(body, &d); err != nil {
		http.Error(w, `{"error":"invalid JSON body"}`, http.StatusBadRequest)
		return
	}
	if d.Decision != "allow" && d.Decision != "deny" {
		http.Error(w, `{"error":"decision must be allow or deny"}`, http.StatusBadRequest)
		return
	}
	if !validDeviceApprovalScope(d.Decision, d.Scope) {
		http.Error(w, errInvalidApprovalScope, http.StatusBadRequest)
		return
	}
	// A decisionLine is disambiguated from a user turn PURELY by a non-empty
	// confirm_id; without it the proxy would misread the line as a new turn.
	if strings.TrimSpace(d.ConfirmID) == "" {
		http.Error(w, `{"error":"missing confirm_id"}`, http.StatusBadRequest)
		return
	}
	pw := chatDecisions.writer(d.Key)
	if pw == nil {
		http.Error(w, `{"error":"no pending approval turn for that key"}`, http.StatusNotFound)
		return
	}
	// A remembered scope binds to the PENDING request's own pattern, read from
	// the shared registry by confirm_id; the client's pattern is never used.
	scope, pattern := d.Scope, ""
	var pending approvals.Entry
	if scope != "" {
		e, ok, _ := approvals.Get(d.ConfirmID)
		if !ok || strings.TrimSpace(e.Pattern) == "" || e.Kind == "cap" {
			http.Error(w, `{"error":"this request supports one-time approval only"}`, http.StatusBadRequest)
			return
		}
		pending, pattern = e, e.Pattern
	}
	source := "web_api"
	if d.Source == "mobile" {
		source = "mobile"
	}
	line, _ := json.Marshal(map[string]string{
		"confirm_id": d.ConfirmID, "decision": d.Decision,
		"reason": d.Reason, "scope": scope, "pattern": pattern,
		"source": source,
	})
	if _, err := pw.Write(append(line, '\n')); err != nil {
		http.Error(w, `{"error":"the turn is no longer accepting decisions"}`, http.StatusConflict)
		return
	}
	if scope != "" {
		s.recordDeviceGrant(r, pending, scope, pattern)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// errInvalidApprovalScope refuses a scope that is not session, project or
// global, or a scope on a deny.
const errInvalidApprovalScope = `{"error":"scope must be session, project or global, and only on an allow"}`

// validDeviceApprovalScope accepts the same scope vocabulary the Mac offers.
// Empty means one-time.
func validDeviceApprovalScope(decision, scope string) bool {
	if scope == "" {
		return true
	}
	return decision == "allow" && (scope == "session" || scope == "project" || scope == "global")
}

// recordDeviceGrant appends a device-originated remembered grant to
// device-grants.jsonl in the support directory, with the device name, so the
// owner can see it on the Mac and remove the rule with the policy verbs.
func (s *webServer) recordDeviceGrant(r *http.Request, e approvals.Entry, scope, pattern string) {
	device := "static-token"
	if !bearerAuth(r, s.cfg.Token) {
		if name, ok := s.devices.nameFor(bearerToken(r)); ok {
			device = name
		}
	}
	line, _ := json.Marshal(map[string]string{
		"ts": time.Now().UTC().Format(time.RFC3339), "device": device, "scope": scope,
		"project": e.Project, "tool": e.Tool, "pattern": pattern, "approval_id": e.ID,
	})
	if path := support.Path("device-grants.jsonl"); path != "" {
		_ = store.AppendLineCapped(path, line, 0o600, 2000)
	}
	fmt.Fprintf(os.Stderr, "commandem: device %q remembered an approval scope=%s project=%s tool=%s\n", device, scope, e.Project, e.Tool)
}
