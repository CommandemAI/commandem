// Package claude surfaces Claude Code session state per project by
// reading ~/.claude/projects/<encoded-working-dir>/. It is the
// Claude-aware source the platform-ambition memory always anticipated:
// polaris tracks Claude work (sessions, transcripts), not just generic
// git/gh state.
//
// Two access tiers, deliberately split for performance:
//
//   - Fetch is stat-only (count files + newest mtime + best-effort
//     title). It runs inside the `polaris status` fan-out and must
//     stay sub-second across ~20 projects, so it never parses a full
//     transcript.
//   - Sessions / Transcript parse JSONL and are only invoked by the
//     explicit `polaris sessions` verb, where the cost is acceptable.
package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/project"
)

// nonAlnum matches every character Claude Code rewrites to '-' when it
// encodes a working_dir into a session directory name. Empirically the
// rule is "every non-alphanumeric becomes '-'", no collapsing/trim:
//
//	/Users/x/Documents/Shared/Stellar Research
//	  -> -Users-x-Documents-Shared-<redacted>-Research
//	/Users/x/Library/Mobile Documents/com~apple~CloudDocs/Code/c
//	  -> -Users-x-Library-Mobile-Documents-com-apple-CloudDocs-Code-c
var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// EncodePath maps a working_dir to its ~/.claude/projects subdir name.
func EncodePath(workingDir string) string {
	return nonAlnum.ReplaceAllString(workingDir, "-")
}

func projectsRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// sessionDir returns the ~/.claude/projects/<encoded> path for a
// working_dir, and whether it exists.
func sessionDir(workingDir string) (string, bool) {
	root, err := projectsRoot()
	if err != nil {
		return "", false
	}
	dir := filepath.Join(root, EncodePath(workingDir))
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return dir, true
}

// Fetch is the STAT-ONLY augmentation entry point for `polaris
// status`. Per working_dir: count *.jsonl transcripts and find the
// newest mtime — no transcript is opened or parsed (titles/per-session
// detail live behind `polaris sessions`). Returns a map keyed by
// working_dir; projects with no Claude history are absent.
func Fetch(ctx context.Context, workingDirs []string) map[string]project.ClaudeStatus {
	out := make(map[string]project.ClaudeStatus, len(workingDirs))
	for _, wd := range workingDirs {
		dir, ok := sessionDir(wd)
		if !ok {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var cs project.ClaudeStatus
		var newest os.FileInfo
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			cs.SessionCount++
			info, err := e.Info()
			if err != nil {
				continue
			}
			if newest == nil || info.ModTime().After(newest.ModTime()) {
				newest = info
			}
		}
		if cs.SessionCount == 0 {
			continue
		}
		if newest != nil {
			cs.LastActivity = newest.ModTime()
		}
		out[wd] = cs
	}
	return out
}

// Session is one Claude Code transcript, summarized for `polaris
// sessions` listing. Messages counts user+assistant turns only
// (queue-operation / file-history-snapshot / attachment noise excluded).
type Session struct {
	ID           string    `json:"id"`
	Title        string    `json:"title,omitempty"`
	LastActivity time.Time `json:"last_activity"`
	Messages     int       `json:"messages"`
	Path         string    `json:"path"`
}

// Sessions lists all sessions for a project's working_dir, newest
// first. Parses each transcript (bounded by file count, not size — we
// only scan for title + message count + last timestamp).
func Sessions(workingDir string) ([]Session, error) {
	dir, ok := sessionDir(workingDir)
	if !ok {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var sessions []Session
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		s := summarize(p)
		// Skip abandoned transcripts: a chat proxy spawn that never
		// received a user turn still leaves a <id>.jsonl with only a
		// system/init line. It has no content to resume and pollutes
		// the picker as "0001-01-01T00:00:00 · 0 msgs" (zero-value
		// time). Nothing meaningful is ever lost by hiding it.
		if s.Messages == 0 {
			continue
		}
		s.ID = strings.TrimSuffix(e.Name(), ".jsonl")
		s.Path = p
		sessions = append(sessions, s)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].LastActivity.After(sessions[j].LastActivity)
	})
	return sessions, nil
}

// MostRecentSessionID returns the id of the project's newest session
// that actually contains a conversation, newest-first by file mtime.
// The chat proxy uses this to resume the latest conversation without
// the full Sessions() parse of every file. It does NOT use a raw size
// floor — a legitimate short exchange can be well under 2KB, and
// skipping it silently lost the conversation on resume. Instead it
// content-checks candidates newest-first (a cheap bounded head read)
// and returns the first with a real user/assistant turn, so abandoned
// snapshot-only stubs are rejected without dropping short sessions.
func MostRecentSessionID(workingDir string) (string, bool) {
	dir, ok := sessionDir(workingDir)
	if !ok {
		return "", false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	type cand struct {
		id   string
		path string
		mod  time.Time
	}
	var cands []cand
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		cands = append(cands, cand{
			id:   strings.TrimSuffix(e.Name(), ".jsonl"),
			path: filepath.Join(dir, e.Name()),
			mod:  info.ModTime(),
		})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })
	for _, c := range cands {
		if hasConversation(c.path) {
			return c.id, true
		}
	}
	return "", false
}

// hasConversation reports whether a transcript holds at least one
// user/assistant turn, scanning only a bounded prefix (a real session
// has a turn within the first lines; a stub is 1-3 lines, so this is
// cheap and stops early either way).
func hasConversation(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for i := 0; i < 400 && sc.Scan(); i++ {
		var tl struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue
		}
		if tl.Type == "user" || tl.Type == "assistant" {
			return true
		}
	}
	return false
}

// SessionPath returns the on-disk transcript path for a session id
// under a project's working_dir, and whether the file exists. The
// chat proxy uses this to prune a session it just created.
func SessionPath(workingDir, id string) (string, bool) {
	dir, ok := sessionDir(workingDir)
	if !ok || id == "" {
		return "", false
	}
	p := filepath.Join(dir, id+".jsonl")
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return "", false
	}
	return p, true
}

// PruneIfEmpty deletes a session transcript iff it has zero
// user/assistant turns — an abandoned proxy spawn (Chat tab opened,
// no message sent). It re-parses the file and only unlinks a
// genuinely empty one, so it can never destroy real history even if
// the caller's bookkeeping is wrong. Returns whether it removed it.
func PruneIfEmpty(workingDir, id string) bool {
	p, ok := SessionPath(workingDir, id)
	if !ok {
		return false
	}
	if summarize(p).Messages != 0 {
		return false
	}
	return os.Remove(p) == nil
}

type transcriptLine struct {
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Timestamp string          `json:"timestamp"`
	Message   json.RawMessage `json:"message"`
}

func summarize(path string) Session {
	var s Session
	var firstUserSnippet string
	f, err := os.Open(path)
	if err != nil {
		return s
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // match other scanners
	for sc.Scan() {
		var tl transcriptLine
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue
		}
		switch tl.Type {
		case "ai-title":
			if tl.Title != "" {
				s.Title = tl.Title
			}
		case "user", "assistant":
			s.Messages++
			// Capture the first user message as a fallback title
			// source. Claude doesn't always emit ai-title (short
			// sessions, older transcripts); without this, the
			// History pane and Chat picker show only the session
			// id prefix, which is unsearchable.
			if firstUserSnippet == "" && tl.Type == "user" {
				if snip := firstUserMessageSnippet(tl.Message); snip != "" {
					firstUserSnippet = snip
				}
			}
		}
		if tl.Timestamp != "" {
			if t, err := time.Parse(time.RFC3339Nano, tl.Timestamp); err == nil {
				if t.After(s.LastActivity) {
					s.LastActivity = t
				}
			}
		}
	}
	// AI-title wins (it's purposefully composed by claude); fall back
	// to the user-snippet only when ai-title is absent.
	if s.Title == "" && firstUserSnippet != "" {
		s.Title = firstUserSnippet
	}
	return s
}

// firstUserMessageSnippet pulls a short rendering of a user-message
// JSON blob. claude's transcript stores message.content as either a
// plain string OR an array of typed blocks ({type:"text", text:"..."}
// etc.). Both shapes happen in real transcripts; handle both. Returns
// a single-line snippet capped at ~80 runes so the picker stays
// scannable. Empty for tool-result-only or attachment-only messages.
func firstUserMessageSnippet(raw json.RawMessage) string {
	var env struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return ""
	}
	// String content (the common case for plain user turns).
	var asString string
	if json.Unmarshal(env.Content, &asString) == nil {
		return shortenSnippet(asString)
	}
	// Array of typed blocks; concatenate the text blocks.
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(env.Content, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, blk := range blocks {
		if blk.Type == "text" && blk.Text != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(blk.Text)
		}
	}
	return shortenSnippet(b.String())
}

func shortenSnippet(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	const cap = 80
	if len([]rune(s)) <= cap {
		return s
	}
	r := []rune(s)
	return string(r[:cap-1]) + "..."
}

// Turn is one rendered conversation turn for `polaris sessions --view`.
type Turn struct {
	Role string    `json:"role"`
	Text string    `json:"text"`
	TS   time.Time `json:"ts"`
}

type msgEnvelope struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// Transcript returns the last n user/assistant turns of a session
// file, oldest-first, with content flattened to plain text (tool
// calls and attachments collapsed to a short placeholder).
func Transcript(path string, n int) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var turns []Turn
	for sc.Scan() {
		var tl transcriptLine
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue
		}
		if tl.Type != "user" && tl.Type != "assistant" {
			continue
		}
		var env msgEnvelope
		if json.Unmarshal(tl.Message, &env) != nil {
			continue
		}
		text := flatten(env.Content)
		if strings.TrimSpace(text) == "" {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)
		turns = append(turns, Turn{Role: env.Role, Text: text, TS: ts})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if n > 0 && len(turns) > n {
		turns = turns[len(turns)-n:]
	}
	return turns, nil
}

// Stats aggregates a project's Claude usage across every session
// transcript: message counts by role and token totals. One streaming
// pass per file (bounded by transcript bytes, not held in memory).
// Input tokens fold in cache create/read so the figure reflects real
// context billed, not just fresh input.
type Stats struct {
	Sessions          int   `json:"sessions"`
	UserMessages      int   `json:"user_messages"`
	AssistantMessages int   `json:"assistant_messages"`
	InputTokens       int64 `json:"input_tokens"`
	OutputTokens      int64 `json:"output_tokens"`
}

func Aggregate(workingDir string) (Stats, error) {
	dir, ok := sessionDir(workingDir)
	if !ok {
		return Stats{}, nil
	}
	return AggregateFrom(dir)
}

// AggregateFrom is the path-injectable all-time aggregate (so the
// JSONL parsing + token math is unit-testable without ~/.claude). A
// missing dir is "no sessions", not an error.
func AggregateFrom(dir string) (Stats, error) {
	all, _, err := AggregateWindowFrom(dir, time.Time{}, time.Time{})
	return all, err
}

// AggregateWithWindow returns all-time stats and, when since is
// non-zero, stats restricted to messages timestamped at/after since
// (the current rate-limit rolling window) — in ONE pass per
// transcript, so the windowed figure costs no extra parse.
func AggregateWithWindow(workingDir string, since time.Time) (all, window Stats, err error) {
	return AggregateWindowRange(workingDir, since, time.Time{})
}

// AggregateWindowRange is AggregateWithWindow with an upper bound:
// the window counts messages in [since, until]. until.IsZero() means
// open-ended (up to now). Used by the phase-3 estimator to measure
// what was consumed in a PAST window up to the moment the included
// allowance was hit.
func AggregateWindowRange(workingDir string, since, until time.Time) (all, window Stats, err error) {
	dir, ok := sessionDir(workingDir)
	if !ok {
		return Stats{}, Stats{}, nil
	}
	return AggregateWindowFrom(dir, since, until)
}

// AggregateWindowFrom is the path-injectable core. since.IsZero()
// means "all-time only" (window stays empty and the per-line time
// parse is skipped). until bounds the window above (zero = open).
// Lines without a parseable timestamp are NOT counted toward the
// window — an honest undercount beats guessing.
func AggregateWindowFrom(dir string, since, until time.Time) (all, window Stats, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return all, window, nil
		}
		return all, window, err
	}
	windowed := !since.IsZero()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		all.Sessions++
		f, ferr := os.Open(filepath.Join(dir, e.Name()))
		if ferr != nil {
			continue
		}
		sessionInWindow := false
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			var tl transcriptLine
			if json.Unmarshal(sc.Bytes(), &tl) != nil {
				continue
			}
			if tl.Type != "user" && tl.Type != "assistant" {
				continue
			}
			inWin := false
			if windowed && tl.Timestamp != "" {
				if t, perr := time.Parse(time.RFC3339Nano, tl.Timestamp); perr == nil &&
					!t.Before(since) && (until.IsZero() || !t.After(until)) {
					inWin = true
				}
			}
			var in, out int64
			if tl.Type == "assistant" {
				var m struct {
					Usage struct {
						Input       int64 `json:"input_tokens"`
						Output      int64 `json:"output_tokens"`
						CacheCreate int64 `json:"cache_creation_input_tokens"`
						CacheRead   int64 `json:"cache_read_input_tokens"`
					} `json:"usage"`
				}
				if json.Unmarshal(tl.Message, &m) == nil {
					in = m.Usage.Input + m.Usage.CacheCreate + m.Usage.CacheRead
					out = m.Usage.Output
				}
				all.AssistantMessages++
				all.InputTokens += in
				all.OutputTokens += out
			} else {
				all.UserMessages++
			}
			if inWin {
				sessionInWindow = true
				if tl.Type == "assistant" {
					window.AssistantMessages++
					window.InputTokens += in
					window.OutputTokens += out
				} else {
					window.UserMessages++
				}
			}
		}
		serr := sc.Err()
		if sessionInWindow {
			window.Sessions++
		}
		f.Close()
		// Surface a scan failure (e.g. a line over the 8MB buffer)
		// rather than silently returning undercounted totals — the
		// caller can skip/flag the project instead of trusting wrong
		// usage numbers.
		if serr != nil {
			return all, window, fmt.Errorf("scan %s: %w", e.Name(), serr)
		}
	}
	return all, window, nil
}

// TimeRange is a half-open-ish window [Since, Until]; a zero Until
// means open-ended (up to now).
type TimeRange struct{ Since, Until time.Time }

// AggregateRanges sums assistant output tokens per range in ONE pass
// per transcript (vs. the old one-full-parse-per-range, which was
// windows*projects re-parses). Result is index-aligned to ranges.
// Only output tokens are needed by the phase-3 estimator, so this
// stays deliberately minimal.
func AggregateRanges(workingDir string, ranges []TimeRange) ([]int64, error) {
	out := make([]int64, len(ranges))
	if len(ranges) == 0 {
		return out, nil
	}
	dir, ok := sessionDir(workingDir)
	if !ok {
		return out, nil
	}
	return aggregateRangesFrom(dir, ranges)
}

func aggregateRangesFrom(dir string, ranges []TimeRange) ([]int64, error) {
	out := make([]int64, len(ranges))
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}
		return out, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		f, ferr := os.Open(filepath.Join(dir, e.Name()))
		if ferr != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			var tl transcriptLine
			if json.Unmarshal(sc.Bytes(), &tl) != nil || tl.Type != "assistant" ||
				tl.Timestamp == "" {
				continue
			}
			t, perr := time.Parse(time.RFC3339Nano, tl.Timestamp)
			if perr != nil {
				continue
			}
			var m struct {
				Usage struct {
					Output int64 `json:"output_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(tl.Message, &m) != nil {
				continue
			}
			for i, r := range ranges {
				if !t.Before(r.Since) && (r.Until.IsZero() || !t.After(r.Until)) {
					out[i] += m.Usage.Output
				}
			}
		}
		serr := sc.Err()
		f.Close()
		if serr != nil {
			return out, fmt.Errorf("scan %s: %w", e.Name(), serr)
		}
	}
	return out, nil
}

// flatten reduces a message's content (string, or array of typed
// blocks) to a single readable line. Tool-use / tool-result / image
// blocks collapse to a bracketed tag so the view stays scannable.
func flatten(content any) string {
	switch v := content.(type) {
	case string:
		return oneLine(v)
	case []any:
		var parts []string
		for _, blk := range v {
			m, ok := blk.(map[string]any)
			if !ok {
				continue
			}
			switch m["type"] {
			case "text":
				if s, ok := m["text"].(string); ok {
					parts = append(parts, oneLine(s))
				}
			case "tool_use":
				name, _ := m["name"].(string)
				parts = append(parts, "[tool_use: "+name+"]")
			case "tool_result":
				parts = append(parts, "[tool_result]")
			case "image":
				parts = append(parts, "[image]")
			}
		}
		return strings.Join(parts, " ")
	default:
		return ""
	}
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > 200 {
		s = string(r[:200]) + "..."
	}
	return s
}
