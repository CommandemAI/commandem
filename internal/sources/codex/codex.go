// Package codex reads OpenAI codex coding sessions for the cross-agent session
// graph. codex stores each session as ~/.codex/sessions/<YYYY>/<MM>/<DD>/
// rollout-<ts>-<uuid>.jsonl, where a `session_meta` line carries the cwd (so a
// session can be scoped to a commandem project) and `event_msg/user_message` +
// `event_msg/agent_message` lines carry the turns. We extract the neutral
// SessionData the graph engine consumes -- no codex-specific structure leaks
// past this package. This is an EXTERNAL contract (codex's on-disk format);
// re-verify on a codex upgrade, same caution as the claude reader.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
)

const parseCapLines = 2000 // bound per-file scanning on a long transcript

func sessionsRoot() (string, bool) {
	return sessionsRootAt("")
}

func sessionsRootAt(configured string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	root := filepath.Join(home, ".codex", "sessions")
	if configured == "" {
		configured = os.Getenv("CODEX_HOME")
	}
	if configured != "" {
		root = filepath.Join(configured, "sessions")
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return "", false
	}
	return root, true
}

// Discovered is a project found in codex history: its real working_dir (from a
// session's cwd) and how many codex sessions it has.
type Discovered struct {
	WorkingDir   string
	SessionCount int
}

// DiscoverProjects enumerates every working_dir codex has sessions for, so
// `commandem import` can register projects you've used codex (OpenAI) in -- not
// just claude. Reads only the session_meta line of each rollout for the cwd.
func DiscoverProjects() []Discovered {
	root, ok := sessionsRoot()
	if !ok {
		return nil
	}
	counts := map[string]int{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if cwd := readCwd(path); cwd != "" {
			counts[cwd]++
		}
		return nil
	})
	return discoveredFrom(counts)
}

// readCwd reads just the session_meta line's cwd (cheap; no full parse).
func readCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	if sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			Payload struct {
				Cwd string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Type == "session_meta" {
			return line.Payload.Cwd
		}
	}
	return ""
}

func discoveredFrom(counts map[string]int) []Discovered {
	home, _ := os.UserHomeDir()
	var out []Discovered
	for cwd, n := range counts {
		if cwd == "" || cwd == "/" || (home != "" && cwd == home) {
			continue
		}
		if strings.HasPrefix(cwd, "/tmp") || strings.HasPrefix(cwd, "/private/tmp") {
			continue
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			continue
		}
		out = append(out, Discovered{WorkingDir: cwd, SessionCount: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionCount > out[j].SessionCount })
	return out
}

// Sessions returns the codex sessions whose cwd matches workingDir, as
// graph-ready SessionData (Source="codex"). Missing codex install -> nil.
func Sessions(workingDir string) ([]sessiongraph.SessionData, error) {
	return SessionsAt("", workingDir)
}

func SessionsAt(home, workingDir string) ([]sessiongraph.SessionData, error) {
	return SessionsAtWithMetrics(home, workingDir, nil)
}

func SessionsAtWithMetrics(home, workingDir string, metrics *sessiongraph.InventoryMetrics) ([]sessiongraph.SessionData, error) {
	root, ok := sessionsRootAt(home)
	if !ok {
		return nil, nil
	}
	if metrics != nil {
		metrics.RootsScanned++
	}
	var out []sessiongraph.SessionData
	featureStarted := time.Now()
	cache := sessiongraph.LoadFeatureCache(support.Path("session_graph_codex_features.json"))
	if metrics != nil {
		metrics.FeatureUS += time.Since(featureStarted).Microseconds()
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if metrics != nil {
			metrics.FilesScanned++
		}
		featureStarted := time.Now()
		sd, cwd, cached := cache.Get(path, "codex-v2")
		ok := cached
		if !cached {
			sd, cwd, ok = parseFile(path)
			if ok {
				cache.Put(path, "codex-v2", cwd, sd)
			}
		}
		if metrics != nil {
			metrics.FeatureUS += time.Since(featureStarted).Microseconds()
		}
		if ok && sameWorkingDir(cwd, workingDir) {
			sd.CacheHit = cached
			out = append(out, sd)
		}
		return nil
	})
	featureStarted = time.Now()
	_ = cache.Save()
	if metrics != nil {
		metrics.FeatureUS += time.Since(featureStarted).Microseconds()
	}
	return out, nil
}

// MatrixSessionsRoot and MatrixParseFile expose the provider-owned inventory
// boundary to the combined Matrix index. Other session consumers keep their
// existing project-scoped behavior.
func MatrixSessionsRoot(home string) (string, bool) { return sessionsRootAt(home) }

// MatrixWorkingDir reads only the leading session metadata. The combined
// Matrix inventory uses it to reject unregistered projects before hashing or
// parsing prompt-derived transcript data.
func MatrixWorkingDir(path string) string { return readCwd(path) }

func MatrixParseFile(path string) (sessiongraph.SessionData, string, bool) {
	return parseFile(path)
}

// parseFile extracts the session's cwd + SessionData from one rollout jsonl.
func parseFile(path string) (sessiongraph.SessionData, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.SessionData{}, "", false
	}
	defer f.Close()
	return parseReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// parseReader is the pure core of parseFile: it folds a codex session JSONL
// stream into a SessionData, using idFallback when no session_meta id is found.
// Total -- malformed lines and payloads are skipped, never fatal -- so a corrupt
// or truncated transcript degrades to a partial/empty session rather than a
// panic. Split out so the fold is fuzzable without a temp file.
func parseReader(r io.Reader, idFallback string) (sessiongraph.SessionData, string, bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	var sd sessiongraph.SessionData
	sd.Source = "codex"
	sd.Runtime = "codex-cli"
	var cwd, eventFirstUser, modernFirstUser string
	var eventTimes, modernTimes []time.Time
	var modernUUIDs []string
	eventTurns, modernTurns := 0, 0

	for n := 0; sc.Scan() && n < parseCapLines; n++ {
		var line struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)

		switch line.Type {
		case "session_meta":
			var p struct {
				ID        string          `json:"id"`
				Cwd       string          `json:"cwd"`
				Timestamp string          `json:"timestamp"`
				Source    json.RawMessage `json:"source"`
			}
			if json.Unmarshal(line.Payload, &p) == nil {
				cwd = p.Cwd
				if isSubagentSource(p.Source) {
					return sessiongraph.SessionData{}, cwd, false
				}
				if p.ID != "" {
					sd.ID = p.ID
				}
			}
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(line.Payload, &p) != nil {
				continue
			}
			if p.Type == "user_message" || p.Type == "agent_message" {
				eventTurns++
				if !ts.IsZero() {
					eventTimes = append(eventTimes, ts)
				}
				if p.Type == "user_message" && eventFirstUser == "" {
					if mp := sessiongraph.MeaningfulPrompt(p.Message); mp != "" {
						eventFirstUser = mp
					}
				}
			}
		case "response_item":
			role, text, id, ok := responseMessage(line.Payload)
			if !ok {
				continue
			}
			modernTurns++
			if !ts.IsZero() {
				modernTimes = append(modernTimes, ts)
			}
			if id != "" {
				modernUUIDs = append(modernUUIDs, id)
			}
			if role == "user" && modernFirstUser == "" {
				modernFirstUser = sessiongraph.MeaningfulPrompt(text)
			}
		case "turn_context":
			var p struct {
				Model          string `json:"model"`
				ThreadSettings struct {
					Model string `json:"model"`
				} `json:"thread_settings"`
			}
			if json.Unmarshal(line.Payload, &p) == nil {
				if p.Model != "" {
					sd.Model = p.Model
				} else if p.ThreadSettings.Model != "" {
					sd.Model = p.ThreadSettings.Model
				}
			}
		}
	}

	if sd.ID == "" {
		sd.ID = idFallback
	}
	firstUser, turns := eventFirstUser, eventTurns
	sd.Times = eventTimes
	if modernTurns > 0 {
		firstUser, turns = modernFirstUser, modernTurns
		sd.Times, sd.UUIDs = modernTimes, modernUUIDs
	}
	if turns == 0 {
		return sessiongraph.SessionData{}, cwd, false // empty/aborted session
	}
	sd.Title = trunc(firstUser, 60)
	if sd.Title == "" {
		sd.Title = "(untitled codex session)"
	}
	sd.Summary = strings.TrimSpace(sd.Title + " " + trunc(firstUser, 400))
	return sd, cwd, true
}

// responseMessage reads the current Codex message record. Modern rollouts may
// omit the older event_msg/user_message + agent_message duplicates entirely,
// so every transcript consumer must understand this shape.
func responseMessage(raw json.RawMessage) (role, text, id string, ok bool) {
	var p struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		ID      string `json:"id"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Type != "message" ||
		(p.Role != "user" && p.Role != "assistant") {
		return "", "", "", false
	}
	var parts []string
	for _, part := range p.Content {
		if part.Type == "input_text" || part.Type == "output_text" {
			parts = append(parts, part.Text)
		}
	}
	text = strings.TrimSpace(strings.Join(parts, "\n"))
	return p.Role, text, p.ID, text != ""
}

func isSubagentSource(raw json.RawMessage) bool {
	var source map[string]json.RawMessage
	return json.Unmarshal(raw, &source) == nil && source["subagent"] != nil
}

func trunc(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); n >= 0 && len(r) > n {
		return string(r[:n])
	}
	return s
}

// SearchSessions returns the codex sessions whose cwd matches workingDir
// with their FULL turns, for cross-engine conversation search
// (`chatsearch`). Sessions() carries only the summary; this collects every
// user_message/agent_message. Missing codex install -> nil.
func SearchSessions(workingDir string) ([]sessiongraph.ConvSession, error) {
	return SearchSessionsAt("", workingDir)
}

// SearchSessionsAt reads full conversation turns from one explicit account
// root. History/Replay callers use this instead of mutating CODEX_HOME, so two
// Profiles can be inspected concurrently without changing process identity.
func SearchSessionsAt(home, workingDir string) ([]sessiongraph.ConvSession, error) {
	root, ok := sessionsRootAt(home)
	if !ok {
		return nil, nil
	}
	var out []sessiongraph.ConvSession
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		// The cwd sits in the leading session_meta line: check it before the
		// full parse, or every project re-reads every (possibly huge) rollout.
		if !sameWorkingDir(rolloutCwd(path), workingDir) {
			return nil
		}
		if cs, cwd, ok := parseConvFile(path); ok && sameWorkingDir(cwd, workingDir) {
			out = append(out, cs)
		}
		return nil
	})
	return out, nil
}

func parseConvFile(path string) (sessiongraph.ConvSession, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.ConvSession{}, "", false
	}
	defer f.Close()
	return parseConvReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// ReadConversation reads one exact indexed rollout instead of scanning an
// account. Matrix bridge extraction uses it only after the caller has bound
// and re-hashed the source path from the local index.
func ReadConversation(path string) (sessiongraph.ConvSession, bool) {
	cs, _, ok := parseConvFile(path)
	return cs, ok
}

// ReadConversationMatches scans the whole rollout, matching before the legacy
// newest-turn retention cap. Only limit projected matches per representation
// are retained; modern response messages still supersede legacy event copies.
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
	cs, _, ok, hits, err := parseConvReaderMatching(ctx, f, strings.TrimSuffix(filepath.Base(path), ".jsonl"), match, limit)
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

// parseConvReader folds a codex rollout JSONL into a ConvSession carrying
// every turn (vs parseReader, which keeps only the first prompt for the
// graph). Total: malformed lines are skipped, never fatal.
func parseConvReader(r io.Reader, idFallback string) (sessiongraph.ConvSession, string, bool) {
	cs, cwd, ok, _, _ := parseConvReaderMatching(context.Background(), r, idFallback, nil, 0)
	return cs, cwd, ok
}

func parseConvReaderMatching(ctx context.Context, r io.Reader, idFallback string, match func(sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool), limit int) (sessiongraph.ConvSession, string, bool, int, error) {
	ordinary := bufio.NewScanner(r)
	ordinary.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var sc sessiongraph.ConversationScanner = ordinary
	var records *sessiongraph.ConversationRecordScanner
	if match != nil {
		records = sessiongraph.NewConversationRecordScannerContext(ctx, r, 8*1024*1024)
		sc = records
	}

	cs := sessiongraph.ConvSession{Source: "codex"}
	var cwd, eventFirstUser, modernFirstUser string
	var eventTurns, modernTurns []sessiongraph.ConvTurn
	events := sessiongraph.ConvMatchCollector{Match: match, Limit: limit}
	modern := sessiongraph.ConvMatchCollector{Match: match, Limit: limit}
	var eventCount, modernCount int

	// No line cap here, unlike parseReader: one codex exec thread can run for
	// days (a 41k-line, 387MB rollout on 2026-09-23), and a head-only cap
	// dropped every recent turn AND dated the session to its first day, so
	// search could not find the day's work at all. Tool-call lines dominate
	// such files, so a byte pre-filter skips them before any JSON decode, and
	// only the newest maxConvTurns turns are kept.
	for sc.Scan() {
		raw := sc.Bytes()
		if !convCandidate(raw) {
			continue
		}
		var line struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(raw, &line) != nil {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)

		switch line.Type {
		case "session_meta":
			var p struct {
				ID     string          `json:"id"`
				Cwd    string          `json:"cwd"`
				Source json.RawMessage `json:"source"`
			}
			if json.Unmarshal(line.Payload, &p) == nil {
				cwd = p.Cwd
				if isSubagentSource(p.Source) {
					return sessiongraph.ConvSession{}, cwd, false, 0, nil
				}
				if p.ID != "" {
					cs.ID = p.ID
				}
			}
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(line.Payload, &p) != nil {
				continue
			}
			role := ""
			switch p.Type {
			case "user_message":
				role = "user"
			case "agent_message":
				role = "assistant"
			default:
				continue
			}
			text := strings.TrimSpace(p.Message)
			if text == "" {
				continue
			}
			eventCount++
			turn := sessiongraph.ConvTurn{Role: role, Text: text, TS: ts}
			if match != nil {
				events.Add(turn)
			} else {
				eventTurns = appendBounded(eventTurns, turn)
			}
			if role == "user" && eventFirstUser == "" {
				if mp := sessiongraph.MeaningfulPrompt(text); mp != "" {
					eventFirstUser = mp
				}
			}
		case "response_item":
			role, text, _, ok := responseMessage(line.Payload)
			if !ok {
				continue
			}
			modernCount++
			turn := sessiongraph.ConvTurn{Role: role, Text: text, TS: ts}
			if match != nil {
				modern.Add(turn)
			} else {
				modernTurns = appendBounded(modernTurns, turn)
			}
			if role == "user" && modernFirstUser == "" {
				modernFirstUser = sessiongraph.MeaningfulPrompt(text)
			}
		}
	}

	if cs.ID == "" {
		cs.ID = idFallback
	}
	if records != nil {
		cs.Omissions = records.Omissions()
	}
	firstUser := eventFirstUser
	cs.Turns = eventTurns
	hits := events.Hits
	if match != nil {
		cs.Turns = events.Turns
	}
	if modernCount > 0 {
		firstUser = modernFirstUser
		cs.Turns = modernTurns
		if match != nil {
			cs.Turns = modern.Turns
			hits = modern.Hits
		}
	}
	if eventCount+modernCount == 0 {
		if cs.Omissions != nil {
			return cs, cwd, true, 0, sc.Err()
		}
		return sessiongraph.ConvSession{}, "", false, 0, sc.Err()
	}
	for _, turn := range cs.Turns {
		if !turn.TS.IsZero() && turn.TS.After(cs.LastActivity) {
			cs.LastActivity = turn.TS
		}
	}
	cs.Title = trunc(firstUser, 60)
	return cs, cwd, true, hits, sc.Err()
}

// maxConvTurns bounds one session's in-memory turns for conversation search;
// the newest are kept because that is what a search is usually for.
const maxConvTurns = 4000

func appendBounded(turns []sessiongraph.ConvTurn, t sessiongraph.ConvTurn) []sessiongraph.ConvTurn {
	turns = append(turns, t)
	if len(turns) > maxConvTurns {
		turns = turns[len(turns)-maxConvTurns:]
	}
	return turns
}

// convCandidate is a cheap byte test for lines that can carry session
// metadata or a conversation turn. False positives are decoded and rejected
// normally; it only has to never reject a real turn.
func convCandidate(raw []byte) bool {
	switch {
	case bytes.Contains(raw, []byte(`"session_meta"`)):
		return true
	case bytes.Contains(raw, []byte(`"user_message"`)), bytes.Contains(raw, []byte(`"agent_message"`)):
		return true
	case bytes.Contains(raw, []byte(`"response_item"`)):
		// Quotes inside message text are always escaped, so an unescaped
		// "type":"message" can only be the item's own type field.
		return bytes.Contains(raw, []byte(`"type":"message"`))
	}
	return false
}

// rolloutCwd reads only the leading lines of a rollout for its session cwd.
func rolloutCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for n := 0; sc.Scan() && n < 20; n++ {
		if !bytes.Contains(sc.Bytes(), []byte(`"session_meta"`)) {
			continue
		}
		var line struct {
			Payload struct {
				Cwd string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil {
			return line.Payload.Cwd
		}
	}
	return ""
}

// DiscoveryRoot is the folder DiscoverProjects reads, for messages that say
// where an empty search looked. Empty when it cannot be resolved.
func DiscoveryRoot() string {
	r, _ := sessionsRoot()
	return r
}
