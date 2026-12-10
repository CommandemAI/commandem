// Package gemini reads Gemini CLI coding sessions for the cross-agent session
// graph. Gemini stores transcripts at ~/.gemini/tmp/<project>/chats/
// session-*.jsonl and maps each <project> dir to a real cwd via
// ~/.gemini/history/<project>/.project_root. The transcript is event-sourced:
// each `{"$set":{"messages":[...]}}` line is a full snapshot, so the LAST one
// holds the complete message list. We extract the neutral SessionData the graph
// engine consumes. EXTERNAL contract (Gemini's on-disk format); re-verify on a
// Gemini CLI upgrade.
package gemini

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
)

func geminiHome() (string, bool) { return geminiHomeAt("") }

func geminiHomeAt(profileHome string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	if profileHome != "" {
		home = profileHome
	} else if override := os.Getenv("GEMINI_CLI_HOME"); override != "" {
		home = override
	}
	g := filepath.Join(home, ".gemini")
	if info, err := os.Stat(g); err != nil || !info.IsDir() {
		return "", false
	}
	return g, true
}

// projectDir returns the gemini <project> name whose .project_root resolves to
// workingDir, by scanning ~/.gemini/history/*/.project_root.
func projectDir(geminiRoot, workingDir string) string {
	want := filepath.Clean(workingDir)

	for _, base := range []string{"history", "tmp"} {
		entries, err := os.ReadDir(filepath.Join(geminiRoot, base))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			b, err := os.ReadFile(filepath.Join(geminiRoot, base, e.Name(), ".project_root"))
			if err != nil {
				continue
			}
			if filepath.Clean(strings.TrimSpace(string(b))) == want {
				return e.Name()
			}
		}
	}

	return ""
}

// Discovered is a project found in gemini history: its real working_dir (from
// the project's .project_root) and how many gemini sessions it has.
type Discovered struct {
	WorkingDir   string
	SessionCount int
}

// DiscoverProjects enumerates every working_dir gemini has sessions for, so
// `commandem import` can register projects you've used the Gemini CLI in.
func DiscoverProjects() []Discovered {
	root, ok := geminiHome()
	if !ok {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(root, "history"))
	if err != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	var out []Discovered
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, "history", e.Name(), ".project_root"))
		if err != nil {
			continue
		}
		cwd := filepath.Clean(strings.TrimSpace(string(b)))
		if cwd == "" || cwd == "/" || (home != "" && cwd == home) ||
			strings.HasPrefix(cwd, "/tmp") || strings.HasPrefix(cwd, "/private/tmp") {
			continue
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			continue
		}
		n := 0
		if ce, err := os.ReadDir(filepath.Join(root, "tmp", e.Name(), "chats")); err == nil {
			for _, c := range ce {
				if !c.IsDir() && strings.HasPrefix(c.Name(), "session-") && strings.HasSuffix(c.Name(), ".jsonl") {
					n++
				}
			}
		}
		if n > 0 {
			out = append(out, Discovered{WorkingDir: cwd, SessionCount: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionCount > out[j].SessionCount })
	return out
}

// Sessions returns the Gemini sessions for workingDir as graph-ready
// SessionData (Source="gemini"). Missing gemini install / no matching project
// -> nil.
func Sessions(workingDir string) ([]sessiongraph.SessionData, error) {
	return SessionsAt("", workingDir)
}

// SessionsAt reads graph-ready sessions from one explicit account root.
func SessionsAt(profileHome, workingDir string) ([]sessiongraph.SessionData, error) {
	return SessionsAtWithMetrics(profileHome, workingDir, nil)
}

func SessionsAtWithMetrics(profileHome, workingDir string, metrics *sessiongraph.InventoryMetrics) ([]sessiongraph.SessionData, error) {
	root, ok := geminiHomeAt(profileHome)
	if !ok {
		return nil, nil
	}
	if metrics != nil {
		metrics.RootsScanned++
	}
	proj := projectDir(root, workingDir)
	if proj == "" {
		return nil, nil
	}
	chats := filepath.Join(root, "tmp", proj, "chats")
	entries, err := os.ReadDir(chats)
	if err != nil {
		return nil, nil
	}
	var out []sessiongraph.SessionData
	featureStarted := time.Now()
	cache := sessiongraph.LoadFeatureCache(support.Path("session_graph_gemini_features.json"))
	if metrics != nil {
		metrics.FeatureUS += time.Since(featureStarted).Microseconds()
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "session-") || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if metrics != nil {
			metrics.FilesScanned++
		}
		path := filepath.Join(chats, e.Name())
		featureStarted := time.Now()
		sd, _, cached := cache.Get(path, "gemini-v2")
		ok := cached
		if !cached {
			sd, ok = parseFile(path)
			if ok {
				cache.Put(path, "gemini-v2", "", sd)
			}
		}
		if metrics != nil {
			metrics.FeatureUS += time.Since(featureStarted).Microseconds()
		}
		if ok {
			sd.CacheHit = cached
			out = append(out, sd)
		}
	}
	featureStarted = time.Now()
	_ = cache.Save()
	if metrics != nil {
		metrics.FeatureUS += time.Since(featureStarted).Microseconds()
	}
	return out, nil
}

func MatrixRoot(home string) (string, bool) { return geminiHomeAt(home) }

func MatrixParseFile(path string) (sessiongraph.SessionData, bool) { return parseFile(path) }

// geminiMessage is one entry in a $set.messages snapshot.
type geminiMessage struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"` // "user" | "gemini"/"model" | "..."
	Content   []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func parseFile(path string) (sessiongraph.SessionData, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.SessionData{}, false
	}
	defer f.Close()
	return parseReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// parseReader is the pure core of parseFile: it folds gemini's event-sourced
// session JSONL (each "$set" line carries the newest full message snapshot) into
// a SessionData, using idFallback when no sessionId is seen. Total -- malformed
// lines and entries are skipped -- so a corrupt or truncated chat degrades to a
// partial/empty session rather than a panic. Split out so the fold is fuzzable
// without a temp file.
func parseReader(r io.Reader, idFallback string) (sessiongraph.SessionData, bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	sd := sessiongraph.SessionData{Source: "gemini", Runtime: "gemini-cli"}
	var latest []geminiMessage

	for sc.Scan() {
		var meta struct {
			SessionID string `json:"sessionId"`
			Model     string `json:"model"`
			ModelID   string `json:"modelId"`
		}
		if json.Unmarshal(sc.Bytes(), &meta) == nil {
			if meta.SessionID != "" {
				sd.ID = meta.SessionID
			}
			if meta.Model != "" {
				sd.Model = meta.Model
			} else if meta.ModelID != "" {
				sd.Model = meta.ModelID
			}
		}
		var upd struct {
			Set struct {
				Messages []geminiMessage `json:"messages"`
			} `json:"$set"`
		}
		if json.Unmarshal(sc.Bytes(), &upd) == nil && upd.Set.Messages != nil {
			latest = upd.Set.Messages // event-sourced: keep the newest snapshot
		}
	}

	if sd.ID == "" {
		sd.ID = idFallback
	}
	var firstUser string
	turns := 0
	for _, m := range latest {
		t := strings.ToLower(m.Type)
		if t != "user" && t != "gemini" && t != "model" {
			continue // skip system/context entries
		}
		text := messageText(m)
		if isIgnoredGeminiTurn(t, text) {
			continue // e.g. the <session_context> setup injection: no resumable content by gemini's own definition
		}
		turns++
		if ts, err := time.Parse(time.RFC3339Nano, m.Timestamp); err == nil {
			sd.Times = append(sd.Times, ts)
		}
		if t == "user" && firstUser == "" {
			// Strip any OTHER leading wrapper tag (e.g. <ide_opened_file>) so
			// the title is the first real question (shared cleaner across all
			// parsers). The session_context/hook_context injection itself is
			// already excluded above.
			if mp := sessiongraph.MeaningfulPrompt(text); mp != "" {
				firstUser = mp
			}
		}
	}
	if turns == 0 {
		return sessiongraph.SessionData{}, false
	}
	sd.Title = trunc(firstUser, 60)
	if sd.Title == "" {
		sd.Title = "(untitled gemini session)"
	}
	sd.Summary = strings.TrimSpace(sd.Title + " " + trunc(firstUser, 400))
	return sd, true
}

// isIgnoredGeminiTurn mirrors history.go's displayMessage content filter
// (isIgnoredGeminiUserContent) for the other two gemini readers in this
// package: the session-graph reader (parseReader, feeds Sessions()/the
// cross-agent graph) and the chatsearch reader (parseConvReader, feeds
// SearchSessions()). All three must agree on what counts as a real turn, or
// a session whose only "user" message is the <session_context> setup
// injection (no resumable content by gemini-cli's own definition) is
// excluded from resume but still surfaces -- untitled, or with the raw setup
// blob leaking into a chatsearch snippet -- from the graph/search readers
// (Mission m-ac920c5c task t-e7e59015, the residual half aaf04ef2 left out
// of scope). text is assumed already trimmed (messageText does this).
func isIgnoredGeminiTurn(role, text string) bool {
	return text == "" || (role == "user" && isIgnoredGeminiUserContent(text))
}

func messageText(m geminiMessage) string {
	var parts []string
	for _, c := range m.Content {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func trunc(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); n >= 0 && len(r) > n {
		return string(r[:n])
	}
	return s
}

// SearchSessions returns the Gemini sessions for workingDir with their FULL
// turns, for cross-engine conversation search (`chatsearch`). Sessions()
// carries only the summary; this collects every user/model turn from the
// newest snapshot. Missing gemini install / no matching project -> nil.
func SearchSessions(workingDir string) ([]sessiongraph.ConvSession, error) {
	return SearchSessionsAt("", workingDir)
}

// SearchSessionsAt reads full conversation turns from one explicit account
// root without mutating GEMINI_CLI_HOME in the process.
func SearchSessionsAt(profileHome, workingDir string) ([]sessiongraph.ConvSession, error) {
	root, ok := geminiHomeAt(profileHome)
	if !ok {
		return nil, nil
	}
	proj := projectDir(root, workingDir)
	if proj == "" {
		return nil, nil
	}
	chats := filepath.Join(root, "tmp", proj, "chats")
	entries, err := os.ReadDir(chats)
	if err != nil {
		return nil, nil
	}
	var out []sessiongraph.ConvSession
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "session-") || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if cs, ok := parseConvFile(filepath.Join(chats, e.Name())); ok {
			out = append(out, cs)
		}
	}
	return out, nil
}

func parseConvFile(path string) (sessiongraph.ConvSession, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.ConvSession{}, false
	}
	defer f.Close()
	return parseConvReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// ReadConversation reads one exact indexed chat instead of scanning a
// Profile. Matrix bridge extraction calls it only after validating the index
// identity and source digest.
func ReadConversation(path string) (sessiongraph.ConvSession, bool) {
	return parseConvFile(path)
}

// ReadConversationMatches retains bounded projected matches from the latest
// conversation snapshot. Oversized records are omitted with physical positions;
// actual read failures remain errors. An oversized unknown record invalidates
// prior snapshot authority until a later readable messages snapshot replaces it.
func ReadConversationMatches(path string, match func(sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool), limit int) (sessiongraph.ConvSession, int, error) {
	return ReadConversationMatchesContext(context.Background(), path, match, limit)
}

func ReadConversationMatchesContext(ctx context.Context, path string, match func(sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool), limit int) (sessiongraph.ConvSession, int, error) {
	if err := ctx.Err(); err != nil {
		return sessiongraph.ConvSession{}, 0, err
	}
	if match == nil || limit <= 0 {
		return sessiongraph.ConvSession{}, 0, fmt.Errorf("matching requires a predicate and positive retention limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.ConvSession{}, 0, err
	}
	defer f.Close()
	cs, ok, hits, err := parseConvReaderMatching(ctx, f, strings.TrimSuffix(filepath.Base(path), ".jsonl"), match, limit)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return sessiongraph.ConvSession{}, 0, err
	}
	if !ok {
		return sessiongraph.ConvSession{}, 0, fmt.Errorf("no readable conversation turns")
	}
	return cs, hits, nil
}

// parseConvReader folds gemini's event-sourced JSONL into a ConvSession
// carrying every turn from the newest snapshot (vs parseReader, which keeps
// only the first prompt for the graph). Total: malformed lines skipped.
func parseConvReader(r io.Reader, idFallback string) (sessiongraph.ConvSession, bool) {
	cs, ok, _, _ := parseConvReaderMatching(context.Background(), r, idFallback, nil, 0)
	return cs, ok
}

func parseConvReaderMatching(ctx context.Context, r io.Reader, idFallback string, match func(sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool), limit int) (sessiongraph.ConvSession, bool, int, error) {
	ordinary := bufio.NewScanner(r)
	ordinary.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	var sc sessiongraph.ConversationScanner = ordinary
	var records *sessiongraph.ConversationRecordScanner
	if match != nil {
		records = sessiongraph.NewConversationRecordScannerContext(ctx, r, 16*1024*1024)
		sc = records
	}

	cs := sessiongraph.ConvSession{Source: "gemini"}
	var latest []geminiMessage
	var observedOmissions int64
	invalidateSupersededSnapshot := func() {
		if records == nil || records.Omissions() == nil {
			return
		}
		if skipped := records.Omissions().OversizedRecords; skipped > observedOmissions {
			observedOmissions = skipped
			latest = nil
			cs.CurrentSnapshotUnknown = true
		}
	}

	for sc.Scan() {
		invalidateSupersededSnapshot()
		var meta struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(sc.Bytes(), &meta) == nil && meta.SessionID != "" {
			cs.ID = meta.SessionID
		}
		var upd struct {
			Set struct {
				Messages []geminiMessage `json:"messages"`
			} `json:"$set"`
		}
		if json.Unmarshal(sc.Bytes(), &upd) == nil && upd.Set.Messages != nil {
			latest = upd.Set.Messages
			cs.CurrentSnapshotUnknown = false
		}
	}
	// Scan can consume a final oversized record without yielding another token.
	invalidateSupersededSnapshot()

	if cs.ID == "" {
		cs.ID = idFallback
	}
	if records != nil {
		cs.Omissions = records.Omissions()
	}
	var firstUser string
	matches := sessiongraph.ConvMatchCollector{Match: match, Limit: limit}
	turnCount := 0
	for _, m := range latest {
		if match != nil && ctx.Err() != nil {
			return sessiongraph.ConvSession{}, false, 0, ctx.Err()
		}
		role := ""
		switch strings.ToLower(m.Type) {
		case "user":
			role = "user"
		case "gemini", "model":
			role = "assistant"
		default:
			continue
		}
		text := messageText(m)
		if isIgnoredGeminiTurn(role, text) {
			// e.g. the <session_context> setup injection: not real, searchable
			// content by gemini's own definition, so it must not leak into a
			// chatsearch snippet or count toward hasResumableContent below.
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, m.Timestamp)
		turnCount++
		turn := sessiongraph.ConvTurn{Role: role, Text: text, TS: ts}
		if match != nil {
			matches.Add(turn)
		} else {
			cs.Turns = append(cs.Turns, turn)
		}
		if !ts.IsZero() && ts.After(cs.LastActivity) {
			cs.LastActivity = ts
		}
		if role == "user" && firstUser == "" {
			if mp := sessiongraph.MeaningfulPrompt(text); mp != "" {
				firstUser = mp
			}
		}
	}
	if turnCount == 0 {
		if cs.Omissions != nil {
			return cs, true, 0, sc.Err()
		}
		return sessiongraph.ConvSession{}, false, 0, sc.Err()
	}
	if match != nil {
		cs.Turns = matches.Turns
	}
	cs.Title = trunc(firstUser, 60)
	return cs, true, matches.Hits, sc.Err()
}

// DiscoveryRoot is the folder DiscoverProjects reads, for messages that say
// where an empty search looked. Empty when it cannot be resolved.
func DiscoveryRoot() string {
	r, _ := geminiHome()
	if r == "" {
		return ""
	}
	return filepath.Join(r, "history")
}
