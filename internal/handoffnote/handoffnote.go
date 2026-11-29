// Package handoffnote keeps a per-project rolling handoff note: the WORKING state a
// new chat needs to pick up where the last one stopped (mission m-ee802714,
// "a chat never starts blind"). MEMORY.md holds durable facts; this holds what
// is in motion: open threads, in-flight work (including lanes or agents waiting
// on a reply), the current plan and the next step, each with the session and
// time it came from.
//
// Zero model calls. The note is rebuilt from the session's own compaction
// summary plus deterministic facts (branch, recent commits, roadmap Missions
// marked now). With no summary it falls back to bounded deterministic
// extraction from the last turns. It lives in the support dir, not the repo,
// is capped, is written with store.WriteAtomic, a corrupt file is quarantined
// to <name>.corrupt and read as empty, and a file stamped with a newer schema
// is never rewritten. Incognito and non-standard privacy chats never write it.
package handoffnote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Schema is the file schema this build reads and writes.
const Schema = 1

// Update kinds, recorded on each source.
const (
	KindCompaction = "compaction"
	KindIdle       = "idle"
	KindSessionEnd = "session_end"
)

// Caps (runes unless noted). The whole note stays well under FileCap bytes.
const (
	ItemCap       = 240
	PlanCap       = 400
	ItemsMax      = 6
	CommitsMax    = 5
	MissionsMax   = 5
	SourcesMax    = 5
	FileCap       = 8 << 10 // bytes; a larger rendering is trimmed, never grown
	tailTurns     = 12
	summaryScan   = 16 << 20
	gitTimeout    = 2 * time.Second
	DebounceAfter = 5 * time.Minute // idle updates closer than this are skipped
)

// ErrNewerSchema means the file on disk was written by a newer build.
var ErrNewerSchema = errors.New("handoffnote: note is stamped with a newer schema; not rewriting it")

// Source says which session produced the transcript-derived parts, and when.
type Source struct {
	Session string `json:"session"`
	Kind    string `json:"kind"`
	At      string `json:"at"`
}

// Note is the stored handoff. Fields only grow (additive schema).
type Note struct {
	Schema        int      `json:"schema"`
	Project       string   `json:"project"`
	UpdatedAt     string   `json:"updated_at"`
	Branch        string   `json:"branch,omitempty"`
	RecentCommits []string `json:"recent_commits,omitempty"`
	NowMissions   []string `json:"now_missions,omitempty"`
	Threads       []string `json:"threads,omitempty"`   // open threads
	InFlight      []string `json:"in_flight,omitempty"` // running work, lanes or agents waiting on replies
	Plan          string   `json:"plan,omitempty"`      // current plan and next step
	Sources       []Source `json:"sources,omitempty"`   // newest first
}

// Path is the note's file for a project ("" when there is no support dir).
func Path(project string) string {
	if project == "" {
		return ""
	}
	return support.Path("handoff-notes", slug(project)+".json")
}

var slugRe = regexp.MustCompile(`[^a-z0-9._-]+`)

func slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-.")
	if s == "" {
		return "project"
	}
	return s
}

// Load reads a project's note. A missing file is an empty note. A corrupt file
// is quarantined and read as empty. A newer-schema file returns ErrNewerSchema
// with the note it could read (callers may display it; writers must not write).
func Load(project string) (Note, error) {
	p := Path(project)
	if p == "" {
		return Note{}, nil
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return Note{}, nil
	}
	if err != nil {
		return Note{}, err
	}
	var n Note
	if json.Unmarshal(b, &n) != nil || n.Schema <= 0 {
		_, _ = store.QuarantineCorrupt(p)
		return Note{}, nil
	}
	if n.Schema > Schema {
		return n, ErrNewerSchema
	}
	return n, nil
}

// Input is one update request.
type Input struct {
	Project    string
	WorkingDir string
	// Transcript is the chat session's jsonl; "" extracts nothing from a transcript.
	Session    string
	Transcript string
	Kind       string
	// Privacy is the chat's privacy mode ("" or "standard" may write).
	Privacy   string
	Incognito bool
	Now       time.Time
}

// Update rebuilds and stores the project's note. It writes nothing for an
// Incognito or non-standard-privacy chat. Idle updates are skipped when the
// note was written less than DebounceAfter ago. Best-effort callers ignore the
// error; it is never fatal to a chat.
func Update(in Input) error {
	if in.Incognito || (in.Privacy != "" && in.Privacy != "standard") {
		return nil
	}
	p := Path(in.Project)
	if p == "" {
		return nil
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	prev, err := Load(in.Project)
	if err != nil {
		return err // includes ErrNewerSchema: leave the file untouched
	}
	if in.Kind == KindIdle && prev.UpdatedAt != "" {
		if t, perr := time.Parse(time.RFC3339, prev.UpdatedAt); perr == nil && now.Sub(t) < DebounceAfter {
			return nil
		}
	}
	n := prev
	n.Schema = Schema
	n.Project = in.Project
	n.UpdatedAt = now.UTC().Format(time.RFC3339)
	n.Branch, n.RecentCommits = gitFacts(in.WorkingDir)
	n.NowMissions = nowMissions(in.WorkingDir)

	if ex, ok := extractFromTranscript(in.Transcript); ok {
		n.Threads, n.InFlight, n.Plan = ex.Threads, ex.InFlight, ex.Plan
		src := Source{Session: in.Session, Kind: in.Kind, At: n.UpdatedAt}
		kept := []Source{src}
		for _, s := range prev.Sources {
			if s.Session == src.Session && s.Kind == src.Kind {
				continue
			}
			kept = append(kept, s)
		}
		if len(kept) > SourcesMax {
			kept = kept[:SourcesMax]
		}
		n.Sources = kept
	}
	data, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return err
	}
	for len(data) > FileCap && (len(n.Threads) > 1 || len(n.InFlight) > 1) {
		if len(n.Threads) > 1 {
			n.Threads = n.Threads[:len(n.Threads)-1]
		}
		if len(n.InFlight) > 1 {
			n.InFlight = n.InFlight[:len(n.InFlight)-1]
		}
		data, _ = json.MarshalIndent(n, "", "  ")
	}
	if err := os.MkdirAll(dirOf(p), 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(p, append(data, '\n'), 0o600)
}

func dirOf(p string) string {
	if i := strings.LastIndex(p, "/"); i > 0 {
		return p[:i]
	}
	return "."
}

// Render formats the note for a fresh chat's seed. deterministicOnly leaves out
// everything derived from transcript text (threads, in-flight work, plan), the
// parts that must not cross to another provider; branch, commits and Missions
// are facts read from git and the roadmap and may cross. "" when empty.
func Render(n Note, deterministicOnly bool, now time.Time) string {
	var b strings.Builder
	if n.Branch != "" {
		fmt.Fprintf(&b, "Branch: %s\n", n.Branch)
	}
	if len(n.RecentCommits) > 0 {
		b.WriteString("Recent commits:\n")
		for _, c := range n.RecentCommits {
			b.WriteString("- " + c + "\n")
		}
	}
	if len(n.NowMissions) > 0 {
		b.WriteString("Roadmap, now: " + strings.Join(n.NowMissions, "; ") + "\n")
	}
	if !deterministicOnly {
		section := func(title string, items []string) {
			if len(items) == 0 {
				return
			}
			b.WriteString(title + ":\n")
			for _, it := range items {
				b.WriteString("- " + it + "\n")
			}
		}
		section("Open threads", n.Threads)
		section("In flight (including anything waiting on a reply)", n.InFlight)
		if n.Plan != "" {
			b.WriteString("Plan and next step: " + n.Plan + "\n")
		}
		if len(n.Sources) > 0 {
			s := n.Sources[0]
			fmt.Fprintf(&b, "(from session %.8s, %s, %s)\n", s.Session, s.Kind, s.At)
		}
	}
	return strings.TrimSpace(b.String())
}

func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:max-1]), " ") + "…"
}

// gitFacts reads the branch and the newest commit subjects, each bounded by a
// short timeout. Failures yield empty values.
func gitFacts(dir string) (branch string, commits []string) {
	if dir == "" {
		return "", nil
	}
	run := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	branch = run("rev-parse", "--abbrev-ref", "HEAD")
	for _, l := range strings.Split(run("log", "-n", fmt.Sprint(CommitsMax), "--format=%h %s"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			commits = append(commits, clip(l, 120))
		}
	}
	return branch, commits
}

// nowMissions lists the titles of the project's roadmap Missions marked now.
func nowMissions(dir string) []string {
	if dir == "" {
		return nil
	}
	cfg, err := registry.LoadManifest(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range cfg.Missions {
		if m.Status == "now" && len(out) < MissionsMax {
			out = append(out, clip(m.Title, 120))
		}
	}
	return out
}

type extraction struct {
	Threads, InFlight []string
	Plan              string
}

var (
	waitRe = regexp.MustCompile(`(?i)\b(waiting (on|for)|awaiting|blocked on|pending (a )?reply|no reply (yet|from)|hasn'?t replied|haven'?t heard)\b`)
	// headingRe matches "Heading: inline text" (marker optional) or a bare
	// marked heading ("## Heading", "7. Heading", "**Heading**").
	headingRe = regexp.MustCompile(`^\s*(#{1,6}\s*|\d+[.)]\s*|\*\*)?([A-Za-z][A-Za-z /&-]{2,40}?)(?:\*{0,2}:\*{0,2}\s*(.*)|\*{0,2}\s*)$`)
	bulletRe  = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+(.*)$`)
)

type sectionKind int

const (
	secNone sectionKind = iota
	secThreads
	secInFlight
	secPlan
)

func classify(h string) sectionKind {
	l := strings.ToLower(h)
	switch {
	case strings.Contains(l, "next step"), strings.Contains(l, "plan"):
		return secPlan
	case strings.Contains(l, "current work"), strings.Contains(l, "in progress"), strings.Contains(l, "in-flight"), strings.Contains(l, "in flight"), strings.Contains(l, "waiting"):
		return secInFlight
	case strings.Contains(l, "pending"), strings.Contains(l, "open"), strings.Contains(l, "todo"), strings.Contains(l, "remaining"):
		return secThreads
	}
	return secNone
}

// fromSummary pulls the three sections out of a compaction summary, then adds
// any "waiting on" lines found anywhere in it.
func fromSummary(sum string) extraction {
	var ex extraction
	cur := secNone
	var plan []string
	add := func(k sectionKind, text string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		switch k {
		case secThreads:
			if len(ex.Threads) < ItemsMax {
				ex.Threads = append(ex.Threads, clip(text, ItemCap))
			}
		case secInFlight:
			if len(ex.InFlight) < ItemsMax {
				ex.InFlight = append(ex.InFlight, clip(text, ItemCap))
			}
		case secPlan:
			plan = append(plan, text)
		}
	}
	for _, line := range strings.Split(sum, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := headingRe.FindStringSubmatch(line); m != nil && (m[1] != "" || strings.Contains(line, ":")) &&
			(classify(m[2]) != secNone || strings.HasSuffix(strings.TrimSpace(line), ":")) {
			cur = classify(m[2])
			add(cur, m[3])
			continue
		}
		if m := bulletRe.FindStringSubmatch(line); m != nil && cur != secNone {
			add(cur, m[1])
			continue
		}
		if cur != secNone {
			add(cur, line)
		}
	}
	if len(plan) > 0 {
		ex.Plan = clip(strings.Join(plan, " "), PlanCap)
	}
	for _, line := range strings.Split(sum, "\n") {
		if waitRe.MatchString(line) && len(ex.InFlight) < ItemsMax {
			t := clip(strings.TrimLeft(line, " -*•#"), ItemCap)
			if !contains(ex.InFlight, t) {
				ex.InFlight = append(ex.InFlight, t)
			}
		}
	}
	return ex
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// extractFromTranscript prefers the session's own last compaction summary;
// without one it falls back to bounded extraction from the last turns.
func extractFromTranscript(path string) (extraction, bool) {
	if path == "" {
		return extraction{}, false
	}
	if sum, ok := claude.LastCompactSummaryTail(path, summaryScan); ok {
		// Redact before extraction so a clip cannot cut a token below the
		// detector's length (mission m-17cf3691).
		ex := fromSummary(secrets.Apply(sum))
		if len(ex.Threads)+len(ex.InFlight) > 0 || ex.Plan != "" {
			return ex, true
		}
	}
	turns := claude.TailTurns(path, tailTurns)
	if len(turns) == 0 {
		return extraction{}, false
	}
	var ex extraction
	for i := range turns {
		turns[i].Text = secrets.Apply(turns[i].Text)
	}
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Role == "user" && len(ex.Threads) == 0 {
			ex.Threads = []string{"Last request: " + clip(t.Text, ItemCap-14)}
		}
		if t.Role == "assistant" && ex.Plan == "" {
			ex.Plan = "Last reply: " + clip(t.Text, PlanCap-12)
		}
	}
	for _, t := range turns {
		for _, line := range strings.Split(t.Text, "\n") {
			if waitRe.MatchString(line) && len(ex.InFlight) < ItemsMax {
				s := clip(strings.TrimLeft(line, " -*•#"), ItemCap)
				if !contains(ex.InFlight, s) {
					ex.InFlight = append(ex.InFlight, s)
				}
			}
		}
	}
	return ex, true
}
