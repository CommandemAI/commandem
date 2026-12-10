// Package claude surfaces Claude Code session state per project by
// reading ~/.claude/projects/<encoded-working-dir>/. It is the
// Claude-aware source the platform-ambition memory always anticipated:
// commandem tracks Claude work (sessions, transcripts), not just generic
// git/gh state.
//
// Two access tiers, deliberately split for performance:
//
//   - Fetch is stat-only (count files + newest mtime + best-effort
//     title). It runs inside the `commandem status` fan-out and must
//     stay sub-second across ~20 projects, so it never parses a full
//     transcript.
//   - Sessions / Transcript parse JSONL and are only invoked by the
//     explicit `commandem sessions` verb, where the cost is acceptable.
package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// nonAlnum matches every character Claude Code rewrites to '-' when it
// encodes a working_dir into a session directory name. Empirically the
// rule is "every non-alphanumeric becomes '-'", no collapsing/trim:
//
//	/Users/x/Documents/Shared/Acme Research
//	  -> -Users-x-Documents-Shared-Acme-Research
//	/Users/x/Library/Mobile Documents/com~apple~CloudDocs/Code/c
//	  -> -Users-x-Library-Mobile-Documents-com-apple-CloudDocs-Code-c
var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// EncodePath maps a working_dir to its ~/.claude/projects subdir name.
//
// EXTERNAL CONTRACT, not a commandem choice: claude itself names the session
// directories with this lossy scheme, so commandem must reproduce it BYTE-FOR-
// BYTE to find them. It is therefore intentionally NOT "fixed" to avoid the
// theoretical collision (e.g. `/foo_bar` and `/foo.bar` both -> `-foo-bar`):
// a hash or smarter escaping would no longer match the directories claude
// creates, breaking session lookup entirely. Any collision here is claude's,
// and commandem inherits it by necessity. Re-verify on a claude upgrade.
func EncodePath(workingDir string) string {
	return nonAlnum.ReplaceAllString(workingDir, "-")
}

func projectsRoot() (string, error) { return projectsRootAt("") }

func projectsRootAt(configDir string) (string, error) {
	if strings.TrimSpace(configDir) != "" {
		if !filepath.IsAbs(configDir) {
			return "", errors.New("CLAUDE_CONFIG_DIR must be absolute")
		}
		return filepath.Join(filepath.Clean(configDir), "projects"), nil
	}
	if configured := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", errors.New("CLAUDE_CONFIG_DIR must be absolute")
		}
		return filepath.Join(filepath.Clean(configured), "projects"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// sessionDir returns the ~/.claude/projects/<encoded> path for a
// working_dir, and whether it exists.
func sessionDir(workingDir string) (string, bool) { return sessionDirAt("", workingDir) }

func sessionDirAt(configDir, workingDir string) (string, bool) {
	root, err := projectsRootAt(configDir)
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

// SessionDirHidden reports whether the project's session folder under
// configDir exists but cannot be read because of a permission error (a lane's
// sandbox denying another account's home, or a chmod). sessionDirAt treats
// that the same as a missing folder, which made a hidden account read as
// "no sessions".
func SessionDirHidden(configDir, workingDir string) bool {
	root, err := projectsRootAt(configDir)
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(root, EncodePath(workingDir)))
	if err == nil {
		_, err = os.ReadDir(filepath.Join(root, EncodePath(workingDir)))
	}
	return errors.Is(err, fs.ErrPermission)
}

func MatrixProjectsRoot(configDir string) (string, error) { return projectsRootAt(configDir) }

// MatrixWorkingDir reads the provider-recorded cwd from the transcript. The
// directory name cannot prove identity because Claude's EncodePath is lossy.
func MatrixWorkingDir(path string) string { return readCWD(path) }

// MatrixSummaryFresh bypasses the legacy mtime/size sidecar after the Matrix
// content digest detects an in-place rewrite with unchanged file metadata.
func MatrixSummaryFresh(path string) Session { return summarize(path) }

// Discovered is a project found in claude's history: its REAL working_dir (read
// from a session's `cwd` field -- robust against the lossy dir-name encoding,
// which can't be reversed) and how many sessions it has.
type Discovered struct {
	WorkingDir   string `json:"working_dir"`
	SessionCount int    `json:"session_count"`
}

// DiscoverProjects enumerates every project you've used claude in (each subdir
// of ~/.claude/projects/), reading each one's real working_dir from a session's
// `cwd` and counting sessions. Dirs with no parseable session, or whose
// working_dir no longer exists on disk, are skipped. This is the basis of
// `commandem import` -- bootstrap commandem from your existing claude history
// instead of registering projects by hand. Sorted most-sessions first.
func DiscoverProjects() ([]Discovered, error) {
	root, err := projectsRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Discovered
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cwd, count := discoverDir(filepath.Join(root, e.Name()))
		if cwd == "" || count == 0 {
			continue
		}
		if info, serr := os.Stat(cwd); serr != nil || !info.IsDir() {
			continue // the working_dir is gone (moved/deleted)
		}
		if !looksLikeProject(cwd) {
			continue // home dir / a throwaway temp dir -- not a project worth importing
		}
		out = append(out, Discovered{WorkingDir: cwd, SessionCount: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionCount > out[j].SessionCount })
	return out, nil
}

// looksLikeProject filters the noise from claude history: the home directory
// itself and throwaway temp dirs are real claude-used cwds but not projects
// worth importing. A git repo is the strongest signal of a real project, so it
// always qualifies; otherwise we just exclude home/temp.
func looksLikeProject(path string) bool {
	home, _ := os.UserHomeDir()
	if path == "/" || (home != "" && path == home) {
		return false
	}
	for _, pre := range []string{"/tmp", "/private/tmp"} {
		if path == pre || strings.HasPrefix(path, pre+"/") {
			return false
		}
	}
	return true
}

func discoverDir(dir string) (cwd string, count int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		count++
		if cwd == "" {
			cwd = readCWD(filepath.Join(dir, e.Name()))
		}
	}
	return cwd, count
}

func readCWD(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for i := 0; sc.Scan() && i < 20; i++ { // cwd appears on the early lines
		var line struct {
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.CWD != "" {
			return line.CWD
		}
	}
	return ""
}

// Fetch is the STAT-ONLY augmentation entry point for `commandem
// status`. Per working_dir: count *.jsonl transcripts and find the
// newest mtime — no transcript is opened or parsed (titles/per-session
// detail live behind `commandem sessions`). Returns a map keyed by
// working_dir; projects with no Claude history are absent.
func Fetch(_ context.Context, workingDirs []string) map[string]project.ClaudeStatus {
	out := make(map[string]project.ClaudeStatus, len(workingDirs))
	for _, wd := range workingDirs {
		dir, ok := sessionDir(wd)
		if !ok {
			continue
		}
		if cs, present := scanSessionDir(dir); present {
			out[wd] = cs
		}
	}
	return out
}

// claudeStatEntry memoizes one session dir's stat-only scan across the
// long-lived stream/daemon process.
type claudeStatEntry struct {
	dirMod     time.Time
	newestPath string // "" for an empty dir
	newestMod  time.Time
	status     project.ClaudeStatus
	present    bool // has >=1 transcript
}

// claudeStatCache is keyed by session dir (bounded by the project count, so it
// doesn't grow unbounded). For a one-shot CLI it starts empty (one full scan,
// no regression); the win is for the long-lived stream/daemon that calls Fetch
// every few seconds.
var (
	claudeStatMu    sync.Mutex
	claudeStatCache = map[string]claudeStatEntry{}
)

// scanSessionDir returns the stat-only ClaudeStatus for one session dir, reusing
// the cached scan when BOTH the dir's entry set (dir mtime) and its newest
// transcript (one stat) are unchanged -- 2 stats instead of ReadDir + N stats.
// Correctness: the ACTIVE dir's newest transcript is appended each tick, so its
// stat differs and it is fully rescanned -> LastActivity (the signal rules.Focus
// reads) stays fresh. Only IDLE dirs -- the majority -- hit the fast path.
func scanSessionDir(dir string) (project.ClaudeStatus, bool) {
	di, err := os.Stat(dir)
	if err != nil {
		return project.ClaudeStatus{}, false
	}
	dirMod := di.ModTime()

	claudeStatMu.Lock()
	ent, cached := claudeStatCache[dir]
	claudeStatMu.Unlock()
	if cached && ent.dirMod.Equal(dirMod) {
		if ent.newestPath == "" {
			return ent.status, ent.present // dir was empty; entry set unchanged
		}
		if fi, serr := os.Stat(ent.newestPath); serr == nil && fi.ModTime().Equal(ent.newestMod) {
			return ent.status, ent.present
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return project.ClaudeStatus{}, false
	}
	var cs project.ClaudeStatus
	var newest os.FileInfo
	var newestPath string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		cs.SessionCount++
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		if newest == nil || info.ModTime().After(newest.ModTime()) {
			newest = info
			newestPath = filepath.Join(dir, e.Name())
		}
	}
	entry := claudeStatEntry{dirMod: dirMod, newestPath: newestPath, status: cs, present: cs.SessionCount > 0}
	if newest != nil {
		cs.LastActivity = newest.ModTime()
		entry.newestMod = newest.ModTime()
		entry.status = cs
	}
	claudeStatMu.Lock()
	claudeStatCache[dir] = entry
	claudeStatMu.Unlock()
	return cs, entry.present
}

// Session is one Claude Code transcript, summarized for `commandem
// sessions` listing. Messages counts user+assistant turns only
// (queue-operation / file-history-snapshot / attachment noise excluded).
type Session struct {
	ID           string    `json:"id"`
	Account      string    `json:"account,omitempty"`
	Title        string    `json:"title,omitempty"`
	LastActivity time.Time `json:"last_activity"`
	Messages     int       `json:"messages"`
	Path         string    `json:"path"`
}

// Sessions lists all sessions for a project's working_dir, newest
// first. Parses each transcript (bounded by file count, not size — we
// only scan for title + message count + last timestamp).
func Sessions(workingDir string) ([]Session, error) { return SessionsAt("", workingDir) }

func SessionsAt(configDir, workingDir string) ([]Session, error) {
	return SessionsAtWithMetrics(configDir, workingDir, nil)
}

func SessionsAtWithMetrics(configDir, workingDir string, metrics *sessiongraph.InventoryMetrics) ([]Session, error) {
	dir, ok := sessionDirAt(configDir, workingDir)
	if !ok {
		return nil, nil
	}
	if metrics != nil {
		metrics.RootsScanned++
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
		if metrics != nil {
			metrics.FilesScanned++
		}
		p := filepath.Join(dir, e.Name())
		// Sidecar-cached: only a transcript whose (mtime, size) changed since
		// the last invocation is actually re-parsed (see diskcache.go) -- the
		// difference between ~1s and ~ms for `sessions` on a big project.
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		featureStarted := time.Now()
		s := summarizeCached(p, info.ModTime(), info.Size())
		if metrics != nil {
			metrics.FeatureUS += time.Since(featureStarted).Microseconds()
		}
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

// sessionIDRe constrains a session id to the shape claude actually produces
// (UUIDs; the test fixtures use bare words) -- NO path separators, `..`, or a
// leading dash. It is the traversal guard for SessionPath: the web/node
// /api/session endpoint feeds a user-supplied id here, and without this a
// `?id=../../<uuid>` reads an arbitrary .jsonl anywhere on the host (an
// authenticated arbitrary-file read on a LAN/internet-frontable server).
var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// validSessionID rejects anything that could escape the session dir.
func validSessionID(id string) bool {
	return id != "" && !strings.Contains(id, "..") && sessionIDRe.MatchString(id)
}

// SessionPath returns the on-disk transcript path for a session id
// under a project's working_dir, and whether the file exists. The
// chat proxy uses this to prune a session it just created. The id is
// validated (see sessionIDRe) so a caller-supplied value can't traverse
// out of the session dir.
func SessionPath(workingDir, id string) (string, bool) { return SessionPathAt("", workingDir, id) }

// LatestTranscriptMTime is the newest transcript (.jsonl) modification time
// for the project's working dir across the given account homes: the "last
// chat" signal the owner-step stale filter uses. A directory mtime moves only
// when an entry is added or removed, never when a transcript is appended to,
// and each account has its own home, so this reads file times in every home.
// ok is false when no home holds a transcript.
func LatestTranscriptMTime(workingDir string, homes []string) (time.Time, bool) {
	var newest time.Time
	for _, home := range homes {
		dir, ok := sessionDirAt(home, workingDir)
		if !ok {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
	}
	return newest, !newest.IsZero()
}

func SessionPathAt(configDir, workingDir, id string) (string, bool) {
	dir, ok := sessionDirAt(configDir, workingDir)
	if !ok || !validSessionID(id) {
		return "", false
	}
	p := filepath.Join(dir, id+".jsonl")
	// Defense in depth: the resolved path must stay inside the session dir.
	if rel, err := filepath.Rel(dir, p); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return "", false
	}
	return p, true
}

// Ownership classifies where a resume candidate's transcript actually lives,
// relative to the set of dirs a project is allowed to resume from.
//
// Why this exists (the 2026-10-13 Samplemeter incident): claude's own --resume
// looks a session id up GLOBALLY across every ~/.claude/projects/<encoded>
// dir, not scoped to the cwd it is launched in. SessionPathAt alone can only
// answer "does it exist under THIS one dir" -- when that is false, the
// caller has no way to tell "doesn't exist anywhere" (safe; claude rejects
// it) apart from "exists under a DIFFERENT project" (dangerous; claude
// happily loads the foreign conversation while running with this project's
// cwd, which is exactly what resumed Samplemeter's pane into demo-capstone's
// session). CheckOwnership is the check that distinguishes the three.
type Ownership int

const (
	// OwnershipUnknown means the id was empty/malformed, or the session
	// store couldn't be read (e.g. an unresolvable CLAUDE_CONFIG_DIR).
	// Callers must not refuse a resume on this alone.
	OwnershipUnknown Ownership = iota
	// OwnershipAllowed: found under one of the candidate dirs (the
	// project's own working_dir, one of its registered workbenches, or a
	// rename-copied encoded dir among them). Safe to --resume.
	OwnershipAllowed
	// OwnershipForeign: the transcript exists, but ONLY under a dir that
	// is not a candidate -- the session belongs to a different project.
	// MUST NOT be passed to --resume.
	OwnershipForeign
	// OwnershipMissing: no transcript with this id exists anywhere in the
	// claude session store. Not foreign -- just unresumable (deleted, or
	// never written).
	OwnershipMissing
)

func (o Ownership) String() string {
	switch o {
	case OwnershipAllowed:
		return "allowed"
	case OwnershipForeign:
		return "foreign"
	case OwnershipMissing:
		return "missing"
	default:
		return "unknown"
	}
}

// CheckOwnership verifies that session id belongs to one of candidateDirs
// (typically a project's own working_dir plus its registered workbench
// worktrees) before anything resumes it. When the classification is
// OwnershipAllowed or OwnershipForeign, the second return is the exact dir
// the transcript was found under (for logging/diagnosis); it is "" for
// Unknown/Missing.
//
// candidateDirs may be found-in-multiple-places (e.g. a rename copies the
// old encoded dir to the new one, per the standing CLAUDE.md directive) --
// CheckOwnership returns Allowed the moment ANY candidate matches, without
// caring whether the same id also exists elsewhere.
func CheckOwnership(configDir string, candidateDirs []string, id string) (Ownership, string) {
	if !validSessionID(id) {
		return OwnershipUnknown, ""
	}
	seen := make(map[string]bool, len(candidateDirs))
	for _, dir := range candidateDirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		if _, ok := SessionPathAt(configDir, dir, id); ok {
			return OwnershipAllowed, dir
		}
	}
	root, err := projectsRootAt(configDir)
	if err != nil {
		return OwnershipUnknown, ""
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		// No claude session store at all (brand new CLAUDE_CONFIG_DIR, or
		// claude simply never run) means there is nothing to be foreign to --
		// that's Missing, same as "scanned and found nothing." Any OTHER read
		// failure (permissions, a corrupt non-dir at that path) is genuinely
		// Unknown: we could not determine ownership either way.
		if os.IsNotExist(err) {
			return OwnershipMissing, ""
		}
		return OwnershipUnknown, ""
	}
	fname := id + ".jsonl"
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(root, e.Name(), fname)
		if info, serr := os.Stat(p); serr == nil && !info.IsDir() {
			return OwnershipForeign, filepath.Join(root, e.Name())
		}
	}
	return OwnershipMissing, ""
}

// PruneIfEmpty deletes a session transcript iff it has zero
// user/assistant turns — an abandoned proxy spawn (Chat tab opened,
// no message sent). It re-parses the file and only unlinks a
// genuinely empty one, so it can never destroy real history even if
// the caller's bookkeeping is wrong. Returns whether it removed it.
func PruneIfEmpty(workingDir, id string) bool { return PruneIfEmptyAt("", workingDir, id) }

func PruneIfEmptyAt(configDir, workingDir, id string) bool {
	p, ok := SessionPathAt(configDir, workingDir, id)
	if !ok {
		return false
	}
	if summarize(p).Messages != 0 {
		return false
	}
	return os.Remove(p) == nil
}

type transcriptLine struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Timestamp string `json:"timestamp"`
	// Compaction fields (roadmap phase 31). On-disk compaction markers are
	// CAMELCASE (the live Agent-SDK stream is snake_case -- see the
	// reference_claude_compaction_signals memory). A compact_boundary rides
	// under type=="system"; isCompactSummary marks the re-injected summary
	// message; uuid identifies each turn so the DROPPED set (turns claude did
	// not preserve) is derivable. Unused by the other consumers of this struct.
	Subtype          string `json:"subtype"`
	UUID             string `json:"uuid"`
	RequestID        string `json:"requestId"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	// IsMeta and PromptSource mark user lines the harness or Commandem
	// injected rather than the owner typing them (Turn.Injected).
	IsMeta          bool             `json:"isMeta"`
	PromptSource    string           `json:"promptSource"`
	CompactMetadata *compactMetadata `json:"compactMetadata"`
	Message         json.RawMessage  `json:"message"`
}

// compactMetadata is the on-disk (camelCase) compaction record payload. See
// reference_claude_compaction_signals for the full wire shape.
type compactMetadata struct {
	Trigger           string `json:"trigger"` // "auto" | "manual"
	PreTokens         int    `json:"preTokens"`
	PostTokens        int    `json:"postTokens"`
	PreservedMessages struct {
		UUIDs    []string `json:"uuids"`
		AllUUIDs []string `json:"allUuids"`
	} `json:"preservedMessages"`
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
	// A scanner error here (e.g. a transcript line past the 8MB cap)
	// leaves a partial summary. This is best-effort picker metadata, so
	// we deliberately return what we parsed -- a slightly-short message
	// count or missing title beats dropping the session from the picker
	// entirely. (The load-bearing parsers, Transcript and
	// AggregateWindowFrom, DO surface sc.Err to their callers.) Touch it
	// so the tolerance is explicit, not an accidental omission.
	_ = sc.Err()
	return s
}

// summarizeFrom folds the transcript bytes at/after `from` into `base` -- a
// summary already computed for the prefix [0, from). It exists because the
// ACTIVE session's transcript grows every turn (often 100MB+, up to 245MB
// observed) and the (mtime,size) cache key changes on each append, so
// summarizeCached would otherwise re-scan the whole file on every `sessions`
// call -- the reported "sessions load slowly". Transcripts are append-only
// JSONL, so the summary is incremental: Messages is additive, LastActivity is
// monotonic, and a Title once set is kept. Result: O(appended bytes), not
// O(file). Falls back to a full summarize() on any doubt (bad seek, or `from`
// not on a line boundary) so correctness never depends on the fast path.
func summarizeFrom(path string, from int64, base Session) Session {
	if from <= 0 {
		return summarize(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return base
	}
	defer f.Close()
	// `from` is the previous file size; for append-only JSONL that is the byte
	// just after a '\n'. Verify it, so a mid-write stat can't seek us into the
	// middle of a line (which would miscount). On any mismatch, full re-scan.
	var b [1]byte
	if _, err := f.ReadAt(b[:], from-1); err != nil || b[0] != '\n' {
		return summarize(path)
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return summarize(path)
	}
	s := base
	var firstUserSnippet string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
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
			if s.Title == "" && firstUserSnippet == "" && tl.Type == "user" {
				if snip := firstUserMessageSnippet(tl.Message); snip != "" {
					firstUserSnippet = snip
				}
			}
		}
		if tl.Timestamp != "" {
			if t, err := time.Parse(time.RFC3339Nano, tl.Timestamp); err == nil && t.After(s.LastActivity) {
				s.LastActivity = t
			}
		}
	}
	_ = sc.Err()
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

// harnessTagRes match the paired context blocks the Claude Code harness
// and IDE bridge prepend to user turns (e.g. <ide_opened_file>...,
// <system-reminder>...). They are protocol noise, not the user's prose,
// so a session title derived from the first user message must drop them
// or every IDE-started session shows "<ide_opened_file>The user opened
// ..." in the picker instead of what was actually asked. Per-tag (not
// one alternation) so a close tag can't mis-match a different open tag.
var harnessTagRes = func() []*regexp.Regexp {
	tags := []string{
		"ide_opened_file", "ide_selection", "ide_diagnostics",
		"system-reminder", "task-notification",
		"user-prompt-submit-hook", "persisted-output",
	}
	out := make([]*regexp.Regexp, len(tags))
	for i, t := range tags {
		out[i] = regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(t) + `\b[^>]*>.*?</` + regexp.QuoteMeta(t) + `>`)
	}
	return out
}()

// StripHarnessTags removes those wrapper blocks, leaving the user's
// actual text. If the message was ONLY context (returns ""), the caller
// falls through to the next user message for the title. EXPORTED because
// the reply-chip pipeline must strip the same noise: a session tail that
// ends in a <task-notification> block was reaching `suggest --reply`
// verbatim, so the suggested messages echoed raw harness XML.
func StripHarnessTags(s string) string {
	for _, re := range harnessTagRes {
		s = re.ReplaceAllString(s, "")
	}
	return strings.TrimSpace(s)
}

func shortenSnippet(s string) string {
	s = StripHarnessTags(s)
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	const cap = 80
	if len([]rune(s)) <= cap {
		return s
	}
	r := []rune(s)
	return string(r[:cap-1]) + "..."
}

// Turn is one rendered conversation turn for `commandem sessions --view`.
type Turn struct {
	Role string    `json:"role"`
	Text string    `json:"text"`
	TS   time.Time `json:"ts"`
	// Model is the assistant message's model id (e.g. "claude-opus-4-8"),
	// empty on user turns. Additive/omitempty; feeds the model-aware stall
	// threshold in internal/rules (a deep model legitimately goes silent
	// longer than a fast one).
	Model string `json:"model,omitempty"`
	// UUID is the transcript record's own id (additive, omitempty). It lets a
	// caller name one message durably, for example an owner step's anchor.
	UUID string `json:"uuid,omitempty"`
	// Injected marks a user turn the owner did not type: harness meta lines
	// (image companions), compaction summaries, system-sourced task
	// notifications, and Commandem automatic notes (operator notes, announces).
	// In-process only (json "-"), so no wire shape changes.
	Injected bool `json:"-"`
}

type msgEnvelope struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
	Model   string `json:"model"`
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
	return parseTurns(f, n)
}

// VisibleTranscript returns only user/assistant text blocks from one exact
// transcript. Unlike Transcript it omits tool, thinking, image, and protocol
// blocks entirely, which makes it suitable for a reviewed Matrix bridge.
func VisibleTranscript(path string, n int) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return visibleTurns(f, n)
}

// VisibleTranscriptTail is VisibleTranscript restricted to the last maxBytes of
// the file (see TranscriptTail): full, unclipped text blocks and each record's
// uuid, with a bounded read. maxBytes <= 0 reads the whole file.
func VisibleTranscriptTail(path string, n int, maxBytes int64) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if maxBytes > 0 {
		if st, serr := f.Stat(); serr == nil && st.Size() > maxBytes {
			if _, serr := f.Seek(st.Size()-maxBytes, io.SeekStart); serr == nil {
				br := bufio.NewReaderSize(f, 64*1024)
				_, _ = br.ReadString('\n')
				r = br
			}
		}
	}
	return visibleTurns(r, n)
}

func visibleTurns(r io.Reader, n int) ([]Turn, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var turns []Turn
	for sc.Scan() {
		var tl transcriptLine
		if json.Unmarshal(sc.Bytes(), &tl) != nil || (tl.Type != "user" && tl.Type != "assistant") {
			continue
		}
		var env struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			Model   string          `json:"model"`
		}
		if json.Unmarshal(tl.Message, &env) != nil || (env.Role != "user" && env.Role != "assistant") {
			continue
		}
		text := visibleMessageText(env.Content)
		if env.Role == "user" {
			text = StripHarnessTags(text)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)
		injected := env.Role == "user" && (tl.IsMeta || tl.IsCompactSummary ||
			tl.PromptSource == "system" || IsInjectedUserText(text))
		turns = append(turns, Turn{Role: env.Role, Text: text, TS: ts, Model: env.Model, UUID: tl.UUID, Injected: injected})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if n > 0 && len(turns) > n {
		turns = turns[len(turns)-n:]
	}
	return turns, nil
}

// injectedUserPrefixes lead user turns that arrive in the transcript as
// ordinary user-role text (promptSource "sdk", same as typed) but are not the
// owner. Seen in real transcripts: "⟳ commandem automatic v1: operator_note"
// followed by "[operator from @<lane>] ..." (lane notes and announces), the
// compaction continuation text, and command caveats.
var injectedUserPrefixes = []string{
	"⟳ commandem automatic v1:",
	"commandem automatic v1:",
	"[operator from @",
	"[note from @",
	"this session is being continued from a previous conversation",
	"caveat: the messages below were generated by the user while running",
	// Slash-command plumbing stored as user records (e.g. /compact output).
	"<local-command-caveat>",
	"<local-command-stdout>",
	"<local-command-stderr>",
	"<command-name>",
	"<command-message>",
	"<command-args>",
}

// IsInjectedUserText reports whether a user turn's text is a generated note
// rather than something the owner typed.
func IsInjectedUserText(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	for _, p := range injectedUserPrefixes {
		if strings.HasPrefix(t, strings.ToLower(p)) {
			return true
		}
	}
	return isAdmiralPost(t)
}

// Markers of the two messages the app posts into the Admiral chat as an
// ordinary user turn: a Lookout wake ("Lookout wake #N ...") and an owner step
// posted for the owner to answer ("[commandem owner step <task id>] ..."). They
// are matched only at the START of the task text (after the optional
// "@Name " handle and the subagent delegation lead), so an owner who quotes
// one mid-sentence is still read as the owner.
const (
	admiralWakeMarker     = "lookout wake #"
	admiralStepPostMarker = "[commandem owner step "
	delegationLead        = "use the "
	delegationTail        = " subagent to handle this request:"
)

// isAdmiralPost takes already lowercased, trimmed text.
func isAdmiralPost(t string) bool {
	if strings.HasPrefix(t, delegationLead) {
		if i := strings.Index(t, delegationTail); i > 0 && !strings.ContainsAny(t[len(delegationLead):i], " \n") {
			t = strings.TrimSpace(t[i+len(delegationTail):])
		}
	}
	if strings.HasPrefix(t, "@") {
		if i := strings.IndexAny(t, " \t\n"); i > 0 {
			t = strings.TrimSpace(t[i:])
		}
	}
	return strings.HasPrefix(t, admiralWakeMarker) || strings.HasPrefix(t, admiralStepPostMarker)
}

func visibleMessageText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var out []string
	for _, block := range blocks {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			out = append(out, strings.TrimSpace(block.Text))
		}
	}
	return strings.Join(out, "\n")
}

// parseTurns is the shared scan loop behind Transcript and
// TranscriptTail: parse user/assistant turns from r, oldest-first,
// capped to the last n.
func parseTurns(r io.Reader, n int) ([]Turn, error) {
	var turns []Turn
	if err := visitTurns(r, func(turn Turn) { turns = append(turns, turn) }); err != nil {
		return nil, err
	}
	if n > 0 && len(turns) > n {
		turns = turns[len(turns)-n:]
	}
	return turns, nil
}

// VisitTranscript scans every readable turn without retaining the transcript.
// Scan errors are returned so exact-session search cannot claim a partial read
// is a complete zero-hit result. Existing Transcript behavior is unchanged.
func VisitTranscript(path string, visit func(Turn)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return visitTurns(f, visit)
}

// VisitTranscriptSkippingOversized preserves the ordinary 8 MiB record bound,
// but drains oversized records and reports physical positions instead of
// abandoning every subsequent turn. Ordinary Transcript/VisitTranscript keep
// their existing scanner and error behavior.
func VisitTranscriptSkippingOversized(path string, visit func(Turn)) (*sessiongraph.ConversationOmissions, error) {
	return VisitTranscriptSkippingOversizedContext(context.Background(), path, visit)
}

func VisitTranscriptSkippingOversizedContext(ctx context.Context, path string, visit func(Turn)) (*sessiongraph.ConversationOmissions, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := sessiongraph.NewConversationRecordScannerContext(ctx, f, 8*1024*1024)
	err = visitTurnsScanner(sc, visit)
	return sc.Omissions(), err
}

func visitTurns(r io.Reader, visit func(Turn)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	return visitTurnsScanner(sc, visit)
}

func visitTurnsScanner(sc sessiongraph.ConversationScanner, visit func(Turn)) error {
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
		visit(Turn{Role: env.Role, Text: text, TS: ts, Model: env.Model, UUID: tl.UUID})
	}
	return sc.Err()
}

// TranscriptTail is Transcript restricted to the last maxBytes of the
// file: it seeks near EOF, discards the first (possibly partial) line,
// and parses only what follows. For a large transcript (a long agent
// session can exceed 100MB) this is the difference between one bounded
// read and a full re-parse just to render a "last turn" line, which is
// what makes it safe for POLLED hot paths (the live-activity line in
// /api/queue and `queue --watch`) where Transcript is not (the package
// doc's two-tier doctrine). A file smaller than maxBytes is parsed
// whole. maxBytes <= 0 means no bound (identical to Transcript).
func TranscriptTail(path string, n int, maxBytes int64) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if maxBytes > 0 {
		if st, serr := f.Stat(); serr == nil && st.Size() > maxBytes {
			if _, serr := f.Seek(st.Size()-maxBytes, io.SeekStart); serr == nil {
				br := bufio.NewReaderSize(f, 64*1024)
				// Discard the (almost certainly partial) first line so the
				// scanner starts on a whole record.
				_, _ = br.ReadString('\n')
				r = br
			}
		}
	}
	return parseTurns(r, n)
}

// NewestSessionFile returns the most-recently-written transcript path
// for a project's working_dir and its mtime, by directory stat ONLY --
// no transcript content is read. ok=false when the project has no
// session dir or no transcripts. It exists for polled hot paths that
// need "which session is live right now?" without Sessions()' full
// parse of every transcript in the dir (for a project with a long
// claude history that is hundreds of MB per call). NB: unlike
// Sessions(), this does not exclude abandoned zero-message spawns --
// callers pairing it with TranscriptTail get zero turns for those and
// should degrade to "no activity".
func NewestSessionFile(workingDir string) (path string, mod time.Time, ok bool) {
	return NewestSessionFileAt("", workingDir)
}

// NewestSessionFileAt is NewestSessionFile inside one provider Profile.
func NewestSessionFileAt(configDir, workingDir string) (path string, mod time.Time, ok bool) {
	dir, found := sessionDirAt(configDir, workingDir)
	if !found {
		return "", time.Time{}, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", time.Time{}, false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		if !ok || info.ModTime().After(mod) {
			mod = info.ModTime()
			path = filepath.Join(dir, e.Name())
			ok = true
		}
	}
	return path, mod, ok
}

// SessionFileByID returns the transcript of ONE named session inside a
// project's session dir by a single stat (no directory listing, no parse).
// ok=false when the id is not a plain file stem (separators, dots) or the
// file does not exist there. It exists so a polled surface can show THAT
// session's activity instead of "the newest one in the directory".
func SessionFileByID(workingDir, id string) (path string, mod time.Time, ok bool) {
	if id == "" || strings.ContainsAny(id, "/\\.\x00") {
		return "", time.Time{}, false
	}
	dir, found := sessionDirAt("", workingDir)
	if !found {
		return "", time.Time{}, false
	}
	p := filepath.Join(dir, id+".jsonl")
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return "", time.Time{}, false
	}
	return p, info.ModTime(), true
}

// OwnedSessionID reports the session id commandem can resume to nudge a project:
// lastChat (a chat proxy's last session id) IFF it is the project's CURRENT
// newest transcript on disk, else "". A match means commandem owns the live
// conversation; a mismatch means lastChat points at an older session and a
// nudge would resume the wrong one. The single ownership rule shared by the
// snapshot stamp and the `nudge` verb, so they can't drift.
func OwnedSessionID(workingDir, lastChat string) string {
	return OwnedSessionIDAt("", workingDir, lastChat)
}

// OwnedSessionIDAt applies the same ownership test inside one selected
// Profile, preventing a named-account nudge from resuming a default-account
// transcript with a coincidentally reused project path.
func OwnedSessionIDAt(configDir, workingDir, lastChat string) string {
	if lastChat == "" {
		return ""
	}
	path, _, ok := NewestSessionFileAt(configDir, workingDir)
	if !ok {
		return ""
	}
	return OwnedSessionIDForPath(path, lastChat)
}

// OwnedSessionIDForPath is OwnedSessionID against a newest-transcript path the
// caller already has, so a caller that just called NewestSessionFile (e.g. the
// snapshot stall pass) needn't scan the session dir a second time.
func OwnedSessionIDForPath(newestPath, lastChat string) string {
	if lastChat == "" || newestPath == "" {
		return ""
	}
	if strings.TrimSuffix(filepath.Base(newestPath), ".jsonl") == lastChat {
		return lastChat
	}
	return ""
}

// lastTurnTailBytes bounds the tail read behind LastTurn. Large enough that a
// verbose final assistant turn (tool dumps) still fits after the partial-line
// discard, small enough to stay a sub-millisecond read on a multi-hundred-MB
// transcript -- the two-tier doctrine (Fetch stays stat-only; parsing is
// bounded).
const lastTurnTailBytes = 256 * 1024

// LastTurnFrom is LastTurn against an explicit transcript path (path-
// injectable for tests, mirroring Aggregate/AggregateFrom).
func LastTurnFrom(path string) (role string, ts time.Time, model string, ok bool) {
	// Memoized by (mtime, size): the stall-band merge calls this on EVERY
	// stream tick for each candidate project, but an idle transcript does not
	// change between ticks -- so the tail parse (up to 256KB) ran repeatedly
	// for identical bytes (perf-audit finding). The stream daemon is
	// long-lived, so an in-memory memo holds across ticks; a changed file
	// (new mtime/size) re-parses. Reset-bounded, not FIFO: the key space is
	// one entry per project, tiny.
	info, statErr := os.Stat(path)
	if statErr == nil {
		lastTurnMu.Lock()
		if e, hit := lastTurnCache[path]; hit &&
			e.mod.Equal(info.ModTime()) && e.size == info.Size() {
			lastTurnMu.Unlock()
			return e.role, e.ts, e.model, e.ok
		}
		lastTurnMu.Unlock()
	}
	role, ts, model, ok = lastTurnParse(path)
	if statErr == nil {
		lastTurnMu.Lock()
		if len(lastTurnCache) > 512 { // runaway backstop, never expected
			lastTurnCache = map[string]lastTurnEntry{}
		}
		lastTurnCache[path] = lastTurnEntry{
			mod: info.ModTime(), size: info.Size(),
			role: role, ts: ts, model: model, ok: ok,
		}
		lastTurnMu.Unlock()
	}
	return role, ts, model, ok
}

var (
	lastTurnMu    sync.Mutex
	lastTurnCache = map[string]lastTurnEntry{}
)

type lastTurnEntry struct {
	mod         time.Time
	size        int64
	role, model string
	ts          time.Time
	ok          bool
}

func lastTurnParse(path string) (role string, ts time.Time, model string, ok bool) {
	turns, err := TranscriptTail(path, 0, lastTurnTailBytes)
	if err != nil || len(turns) == 0 {
		return "", time.Time{}, "", false
	}
	last := turns[len(turns)-1]
	// Model comes from the most recent ASSISTANT turn in the tail: if the user
	// spoke last, the relevant model is the one that was (or should be)
	// responding.
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Model != "" {
			model = turns[i].Model
			break
		}
	}
	return last.Role, last.TS, model, true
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

// AggregateWithWindowAt binds transcript accounting to one explicit Claude
// Profile root. Usage and quota surfaces must not combine a named Profile's
// allowance with the inherited default Profile's transcript history.
func AggregateWithWindowAt(configDir, workingDir string, since time.Time) (all, window Stats, err error) {
	dir, ok := sessionDirAt(configDir, workingDir)
	if !ok {
		return Stats{}, Stats{}, nil
	}
	return AggregateWindowFrom(dir, since, time.Time{})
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
// sessionMsg is a compact, parsed transcript message held in the per-file
// record cache -- enough to aggregate all-time totals AND any window/range.
type sessionMsg struct {
	ts        time.Time
	assistant bool
	in, out   int64
	// Parse-only buckets: a streamed message merges each bucket before summing.
	// Disk records need only the resulting aggregate, never another merge.
	fresh, cacheCreate, cacheRead int64
}

type recordEntry struct {
	mod  time.Time
	size int64
	msgs []sessionMsg
}

var (
	recordCache = map[string]recordEntry{}
	recordOrder []string
	recordMu    sync.Mutex
)

const recordCacheLimit = 4000

// fileRecords parses a transcript's per-message records ONCE per file version,
// caching by (path, mtime, size). Shared by every aggregation pass, so the
// expensive line-by-line JSON parse isn't repeated: notably the `usage`
// double-parse (AggregateWithWindow + AggregateRanges) now hits the cache, and
// the long-lived daemon reuses idle transcripts across ticks. FIFO-bounded. The
// cached slice is immutable, so returning it under-then-outside the lock is safe
// for concurrent readers (the errgroup fan-out).
func fileRecords(path string, mod time.Time, size int64) ([]sessionMsg, error) {
	recordMu.Lock()
	if e, ok := recordCache[path]; ok && e.mod.Equal(mod) && e.size == size {
		msgs := e.msgs
		recordMu.Unlock()
		return msgs, nil
	}
	recordMu.Unlock()

	// Disk layer (diskcache.go): the in-memory cache dies with each one-shot
	// CLI invocation, so `usage`/`stats` re-parsed every transcript on every
	// call. A sidecar hit skips the parse entirely for unchanged files.
	if msgs, ok := loadRecordsDisk(path, mod, size); ok {
		storeRecords(path, mod, size, msgs)
		return msgs, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var msgs []sessionMsg
	// One assistant message is streamed as several lines (one per content
	// block) that share message.id + requestId and repeat the same usage;
	// only output_tokens grows. Merge them at the field-wise maximum so a
	// message counts once (the rule internal/tokens uses too).
	byMsg := map[string]int{}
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
		rec := sessionMsg{assistant: tl.Type == "assistant"}
		if tl.Timestamp != "" {
			if t, perr := time.Parse(time.RFC3339Nano, tl.Timestamp); perr == nil {
				rec.ts = t
			}
		}
		if rec.assistant {
			var m struct {
				ID    string `json:"id"`
				Usage struct {
					Input       int64 `json:"input_tokens"`
					Output      int64 `json:"output_tokens"`
					CacheCreate int64 `json:"cache_creation_input_tokens"`
					CacheRead   int64 `json:"cache_read_input_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(tl.Message, &m) == nil {
				rec.fresh, rec.cacheCreate, rec.cacheRead = m.Usage.Input, m.Usage.CacheCreate, m.Usage.CacheRead
				rec.in = rec.fresh + rec.cacheCreate + rec.cacheRead
				rec.out = m.Usage.Output
				if m.ID != "" {
					key := m.ID + "\x00" + tl.RequestID
					if i, seen := byMsg[key]; seen {
						prior := &msgs[i]
						prior.fresh = max(prior.fresh, rec.fresh)
						prior.cacheCreate = max(prior.cacheCreate, rec.cacheCreate)
						prior.cacheRead = max(prior.cacheRead, rec.cacheRead)
						prior.in = prior.fresh + prior.cacheCreate + prior.cacheRead
						if rec.out > msgs[i].out {
							msgs[i].out = rec.out
						}
						continue
					}
					byMsg[key] = len(msgs)
				}
			}
		}
		msgs = append(msgs, rec)
	}
	if serr := sc.Err(); serr != nil {
		return nil, serr
	}
	storeRecords(path, mod, size, msgs)
	saveRecordsDisk(path, mod, size, msgs)
	return msgs, nil
}

// storeRecords puts a parse result into the in-memory FIFO cache (shared by
// the fresh-parse path and the disk-cache hit path).
func storeRecords(path string, mod time.Time, size int64, msgs []sessionMsg) {
	recordMu.Lock()
	if _, ok := recordCache[path]; !ok {
		recordOrder = append(recordOrder, path)
	}
	recordCache[path] = recordEntry{mod: mod, size: size, msgs: msgs}
	if len(recordCache) > recordCacheLimit {
		drop := recordOrder[0]
		recordOrder = recordOrder[1:]
		delete(recordCache, drop)
	}
	recordMu.Unlock()
}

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
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		// Parse (or reuse the cached parse of) the transcript's messages.
		msgs, serr := fileRecords(filepath.Join(dir, e.Name()), info.ModTime(), info.Size())
		if serr != nil {
			// Surface a scan failure (e.g. a line over the 8MB buffer) rather
			// than returning undercounted totals -- the caller can skip/flag
			// the project instead of trusting wrong usage numbers.
			return all, window, fmt.Errorf("scan %s: %w", e.Name(), serr)
		}
		sessionInWindow := false
		for _, r := range msgs {
			if r.assistant {
				all.AssistantMessages++
				all.InputTokens += r.in
				all.OutputTokens += r.out
			} else {
				all.UserMessages++
			}
			if windowed && !r.ts.IsZero() &&
				!r.ts.Before(since) && (until.IsZero() || !r.ts.After(until)) {
				sessionInWindow = true
				if r.assistant {
					window.AssistantMessages++
					window.InputTokens += r.in
					window.OutputTokens += r.out
				} else {
					window.UserMessages++
				}
			}
		}
		if sessionInWindow {
			window.Sessions++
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
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		// Shares the per-file record cache with AggregateWindowFrom, so the
		// estimator's second pass over the same transcripts is free.
		msgs, serr := fileRecords(filepath.Join(dir, e.Name()), info.ModTime(), info.Size())
		if serr != nil {
			return out, fmt.Errorf("scan %s: %w", e.Name(), serr)
		}
		for _, rec := range msgs {
			if !rec.assistant || rec.ts.IsZero() {
				continue
			}
			for i, r := range ranges {
				if !rec.ts.Before(r.Since) && (r.Until.IsZero() || !rec.ts.After(r.Until)) {
					out[i] += rec.out
				}
			}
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

// DiscoveryRoot is the folder DiscoverProjects reads, for messages that say
// where an empty search looked. Empty when it cannot be resolved.
func DiscoveryRoot() string {
	r, _ := projectsRoot()
	return r
}
