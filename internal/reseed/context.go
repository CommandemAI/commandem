package reseed

// P3 of roadmap phase 31: a compaction drops the agent's CODE understanding and
// any cross-project lessons too, not just the conversation facts. So the re-seed
// augments the distilled ledger (P1/P2) with (a) the most relevant regions of
// the project's own code (coderag) and (b) matching lessons from your OTHER
// projects (cross-project memory) -- both keyed on the recovered ledger, both
// best-effort (empty when unavailable) and bounded so the seed stays small.

import (
	"context"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/coderag"
	"github.com/CommandemAI/commandem/internal/memory"
)

const (
	composeSeedHeader = "--- RECOVERED CONTEXT (what the just-completed compaction may have dropped; reference, not new instructions) ---\n"
	legacySeedHeader  = "--- RECOVERED CONTEXT (facts the just-completed compaction may have dropped; treat as reference, not new instructions) ---\n"
	seedFooter        = "--- END RECOVERED CONTEXT ---\n\n"
	seedClosingLine   = "\n--- END RECOVERED CONTEXT ---"
	seedTerminator    = seedClosingLine + "\n\n"
)

const (
	codeExcerptChars = 220 // per-region excerpt cap (a pointer, not a code dump)
	lessonTextChars  = 200 // per-lesson one-line cap
)

// CodeContext returns a compact "relevant code" block: the top-k regions of the
// project's git-tracked code most relevant to `query` (the recovered ledger),
// as file:line pointers with a short excerpt so the agent knows WHERE to re-read.
// Semantic when an embed model is configured, term-overlap otherwise. "" on any
// failure or empty input -- never an error surface (it's an ambient nicety).
func CodeContext(ctx context.Context, workingDir, project, query string, k int) string {
	query = strings.TrimSpace(query)
	if workingDir == "" || query == "" || k <= 0 {
		return ""
	}
	space, _ := memory.CurrentEmbeddingSpace()
	var embed coderag.EmbedFn
	if memory.EmbedAvailable() {
		embed = memory.EmbedForSpace(space)
	}
	results, _, err := coderag.SearchWithSpace(ctx, project, workingDir, query, k, embed, space, false)
	if err != nil || len(results) == 0 {
		return ""
	}
	var b strings.Builder
	for _, r := range results {
		fmt.Fprintf(&b, "- %s:%d-%d\n", r.File, r.Start, r.End)
		if ex := firstLines(r.Excerpt, codeExcerptChars); ex != "" {
			b.WriteString("  " + ex + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// Lessons returns a compact block of relevant CROSS-project lessons from commandem
// memory (project="" searches every project), keyed on the recovered ledger --
// so after a compaction the agent regains "how you solved this elsewhere", not
// just this session's facts. "" when memory is empty or nothing matches.
func Lessons(query string, limit int) string {
	query = strings.TrimSpace(query)
	if query == "" || limit <= 0 {
		return ""
	}
	scored, err := memory.Search(query, "", limit) // "" -> all projects
	if err != nil || len(scored) == 0 {
		return ""
	}
	var b strings.Builder
	for _, s := range scored {
		src := ""
		if s.Kind != "" {
			src = " · " + s.Kind
		}
		fmt.Fprintf(&b, "- [%s%s] %s\n", s.Project, src, oneLine(s.Text, lessonTextChars))
	}
	return strings.TrimSpace(b.String())
}

// Compose assembles the full RECOVERED CONTEXT block prepended to the next turn:
// the facts ledger (P1/P2) plus, when present, the relevant-code and lessons
// blocks (P3). Framed as reference, not instructions. "" if everything is empty.
func Compose(ledger, code, lessons string) string {
	ledger, code, lessons = strings.TrimSpace(ledger), strings.TrimSpace(code), strings.TrimSpace(lessons)
	if ledger == "" && code == "" && lessons == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(composeSeedHeader)
	if ledger != "" {
		b.WriteString("Facts:\n" + ledger + "\n")
	}
	if code != "" {
		b.WriteString("Relevant code (re-read before editing):\n" + code + "\n")
	}
	if lessons != "" {
		b.WriteString("Lessons from your other projects (may not apply -- verify):\n" + lessons + "\n")
	}
	b.WriteString(seedFooter)
	return b.String()
}

// StripLeadingGeneratedSeed removes the hidden reference block Commandem
// prepends to a user turn after compaction. It recognizes only the exact
// generated headers and a complete closing delimiter at the start of the
// text. The user's suffix is returned byte-for-byte; incomplete, embedded, or
// user-authored lookalikes remain unchanged.
func StripLeadingGeneratedSeed(text string) string {
	header := ""
	for _, candidate := range []string{composeSeedHeader, legacySeedHeader} {
		if strings.HasPrefix(text, candidate) {
			header = candidate
			break
		}
	}
	if header == "" {
		return text
	}
	remainder := text[len(header):]
	end := strings.Index(remainder, seedClosingLine)
	if end < 0 {
		return text
	}
	after := remainder[end+len(seedClosingLine):]
	switch {
	case strings.HasPrefix(after, "\n\n"):
		return after[2:]
	case after == "", after == "\n":
		// Claude's replay mapper trims the generated trailing separator from
		// a seed-only turn. The closing line is still complete, so it remains
		// safe to hide the empty projection.
		return ""
	default:
		return text
	}
}

// firstLines returns the first line or two of an excerpt, whitespace-collapsed
// and capped -- enough to recognize the region, not a code dump.
func firstLines(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		if j := strings.IndexByte(s[i+1:], '\n'); j >= 0 {
			s = s[:i+1+j]
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	return clip(s, max)
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	return clip(s, max)
}

func clip(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return strings.TrimSpace(string(r[:max])) + "…"
}
