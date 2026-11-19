// Package suggest proposes the developer's next chat message to their coding
// agent, derived from a project's provider-neutral conversation inventory.
//
// Two modes, both local-first (the doctrine):
//
//   - Retrieval (default, zero-cost): harvest the user's prior prompts from
//     the project's session transcripts, rank them by relevance-to-draft +
//     recency + how often they recur, collapse near-duplicates, return the
//     top few. With no draft it surfaces "what you usually ask here". An
//     optional embedding re-rank sharpens it when COMMANDEM_EMBED_MODEL is set
//     (bounded, falls back cleanly) -- the same infra `recall`/`context` use.
//
//   - Generation (opt-in, may spend tokens): a model reads the recent
//     conversation and synthesizes fresh next-prompts. The caller routes this
//     cost-first (local > gemini > openai > claude) so it prefers a free
//     on-device model. This is the interactive analog of `autopilot --seed`.
//
// The package is pure: session reading is injected via the claude reader, and
// generation via the minimal Querier interface, so ranking + parsing are
// unit-tested without spawning anything.
package suggest

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/polarisignore"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Prompt is one user-authored message harvested from a session transcript.
type Prompt struct {
	Text      string
	SessionID string
	Provider  string
	Profile   string
	TS        time.Time
}

// Suggestion is a proposed next chat message. Source is "history" (a real
// prior prompt surfaced by retrieval), "generated" (synthesized by a model),
// "reply" (an LLM smart-reply), or "answer" (a heuristic answer to a question
// the assistant posed -- see AnswerChips).
//
// Insert, when non-empty, means the chip is a DRAFT STARTER: tapping it places
// Insert in the composer with the cursor at the end (for the user to finish)
// instead of sending Text. "Yes, but ..." is the canonical case -- the label
// (Text) reads "Yes, but ..." but tapping seeds the composer with "Yes, but ".
// An empty Insert is the normal tap-to-send chip. The field is additive +
// omitempty, so older JSON consumers that ignore it just tap-to-send Text.
type Suggestion struct {
	Text      string  `json:"text"`
	Source    string  `json:"source"`
	Reason    string  `json:"reason,omitempty"`
	Score     float64 `json:"score,omitempty"`
	Insert    string  `json:"insert,omitempty"`
	Provider  string  `json:"provider,omitempty"`
	Profile   string  `json:"profile,omitempty"`
	SessionID string  `json:"session_id,omitempty"`
}

// EmbedFn matches memory.Embed: embed text to a vector. nil == term-overlap
// only (no embeddings configured).
type EmbedFn = func(context.Context, string) ([]float32, error)

// Querier is the minimal slice of llm.Provider that Generate needs, so this
// package doesn't import internal/llm and stays testable with a fake.
type Querier interface {
	Query(prompt string, maxTokens int) (string, error)
}

const (
	// maxHarvestSessions/maxPrompts bound the scan: cheap IO, but a project
	// with hundreds of sessions must not stall an interactive suggest call.
	maxHarvestSessions = 40
	maxPrompts         = 400
	// maxTurnsPerSession bounds the PER-SESSION read: HarvestPrompts used to
	// parse each whole transcript (claude.Transcript(path, 0)), which turned a
	// 200MB+ session into a 2-3.5s stall (measured). TailTurns seek-reads only
	// the last ~256KB, and since suggestions rank by recency/relevance the tail
	// is exactly the useful slice -- for a normal-size session it IS the whole
	// file, so nothing is lost there.
	maxTurnsPerSession = 200
	// minPromptLen drops trivially short turns ("ok", "go on") that carry no
	// reusable intent.
	minPromptLen = 10
	// maxPromptLen drops turns too long to be a REUSABLE opener chip: a pasted
	// file, a multi-paragraph spec, or -- the observed pollution -- a
	// programmatic `claude -p` prompt (e.g. a several-hundred-char LLM-judge
	// instruction from a research script) that landed in the project's session
	// history. A real tap-to-reuse suggestion is a sentence or two; anything
	// past this is not something a developer re-sends from a chip.
	maxPromptLen = 240
	// embedCap bounds how many candidates the optional embedding re-rank
	// embeds per call, so the semantic path stays cheap.
	embedCap = 24
)

// HarvestPrompts consumes the shared provider-neutral inventory and returns
// the user's own prompts with exact provider/Profile/session provenance.
// Sensitive-file references and credential-bearing turns are dropped before
// they can become a chip or enter an embedding request.
func HarvestPrompts(sessions []sessiongraph.ConvSession, ignorePatterns []string) []Prompt {
	var out []Prompt
	for i, s := range sessions {
		if i >= maxHarvestSessions || len(out) >= maxPrompts {
			break
		}
		turns := s.Turns
		if len(turns) > maxTurnsPerSession {
			turns = turns[len(turns)-maxTurnsPerSession:]
		}
		for _, t := range turns {
			if t.Role != "user" {
				continue
			}
			if polarisignore.MatchAny(ignorePatterns, t.Text) {
				continue
			}
			if _, masks := secrets.Redact(t.Text); masks > 0 {
				continue
			}
			text := cleanPrompt(t.Text)
			if text == "" {
				continue
			}
			out = append(out, Prompt{
				Text: text, SessionID: s.ID, Provider: s.Source,
				Profile: s.Profile, TS: t.TS,
			})
		}
	}
	// Sessions come newest-first but each transcript is oldest-first; sort the
	// whole pool newest-first so recency ranking is correct across sessions.
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS.After(out[j].TS) })
	if len(out) > maxPrompts {
		out = out[:maxPrompts]
	}
	return out
}

// cleanPrompt normalizes a raw user turn to a reusable one-line prompt, or ""
// if it's noise: a slash command, a tool-result placeholder, a bare ack, too
// short, or a HARNESS-injected pseudo-message (compaction re-injection, auto-
// continue, IDE/system reminders) that the developer never actually typed.
func cleanPrompt(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// An automatic operator note is harness text, never something typed.
	if _, _, ok := continuation.SplitAutomaticEnvelope(s); ok {
		return ""
	}
	// A generated RECOVERED CONTEXT seed rides in front of the real turn:
	// drop it and keep only what the developer typed after it.
	s = strings.TrimSpace(reseed.StripLeadingGeneratedSeed(s))
	if s == "" {
		return ""
	}
	// Slash-command turns ("/clear", "/compact ...") are commands, not prompts.
	if strings.HasPrefix(s, "/") {
		return ""
	}
	// Whole-turn harness artifacts: a <task-notification>/<persisted-output>
	// block is NEVER part of a real prompt, and its NESTED tags defeat the
	// lazy paired regex below (match ends at the first inner close tag,
	// leaving residue) -- so the drop must run on the RAW text, first.
	if lowRaw := strings.ToLower(s); strings.Contains(lowRaw, "<task-notification") ||
		strings.Contains(lowRaw, "<persisted-output") {
		return ""
	}
	// Tool-result / attachment placeholders flatten() left behind, e.g. "[image]".
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return ""
	}
	// Strip harness/IDE-injected XML blocks that ride along inside a user turn.
	// A turn that is ONLY such a block becomes empty and drops; a real prompt
	// merely PREFIXED with one (e.g. an opened-file notice) still survives.
	s = strings.TrimSpace(injectedTagRE.ReplaceAllString(s, " "))
	if s == "" {
		return ""
	}
	// Collapse whitespace/newlines so a multi-line prompt reads as one chip.
	s = strings.Join(strings.Fields(s), " ")
	low := strings.ToLower(s)
	// Any injected tag markers still present (unpaired/malformed) => not a real
	// prompt.
	if strings.Contains(low, "<ide_") || strings.Contains(low, "<system-reminder") ||
		strings.Contains(low, "<command-") || strings.Contains(low, "<local-command") ||
		strings.Contains(low, "<task-notification") || strings.Contains(low, "<persisted-output") {
		return ""
	}
	// Harness-generated turns (compaction summary, auto-continue, caveats).
	for _, p := range injectedPrefixes {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	if isAck(s) {
		return ""
	}
	if isSteeringFiller(s) {
		return ""
	}
	// Programmatic ROLE prompts (a `claude -p` script prompt that landed in the
	// project's session history) CAST the model a role -- "You are auditing...",
	// "Act as a reviewer", "Your task is to..." -- and often demand a rigid
	// output ("Reply with exactly..."). A developer opener instead INSTRUCTS the
	// assistant ("add a retry", "why is X slow"); it never assigns it a persona.
	// Length alone doesn't separate these (a real detailed ask can be long), so
	// match the tell directly.
	if isRolePrompt(low) {
		return ""
	}
	if n := len([]rune(s)); n < minPromptLen || n > maxPromptLen {
		return ""
	}
	return s
}

// rolePromptPrefixes are openers that mark a turn as a PROGRAMMATIC prompt
// (casting the model a role / persona), never a developer's chat request.
var rolePromptPrefixes = []string{
	"you are ", "you're ", "you will be ", "your task is", "your job is",
	"act as ", "as an ai", "as a helpful", "system:", "instructions:",
	"pretend you", "imagine you are", "role:",
}

// isRolePrompt reports whether a (lowercased) turn opens like an LLM role/system
// prompt rather than a developer request. Prefix-anchored so a legitimate turn
// that merely mentions such a phrase mid-sentence ("explain why you are caching
// here") is unaffected.
func isRolePrompt(low string) bool {
	for _, p := range rolePromptPrefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

// isSteeringFiller catches short in-context continuations -- an ack/politeness
// word followed by a stub with no standalone content ("yes keep going", "ok do
// those", "sure, continue", "yes dig into that more"). A history CHIP should be
// a reusable prompt; these only make sense mid-conversation, so echoing them
// back is noise. An ack followed by a SUBSTANTIVE instruction ("yes, but add
// the regression test first") survives -- the peeled remainder still has real
// content words.
func isSteeringFiller(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	for _, a := range ackPrefixes {
		var rest string
		switch {
		case low == a:
			return true
		case strings.HasPrefix(low, a+" "):
			rest = strings.TrimPrefix(low, a+" ")
		case strings.HasPrefix(low, a+", "):
			rest = strings.TrimPrefix(low, a+", ")
		case strings.HasPrefix(low, a+","):
			rest = strings.TrimPrefix(low, a+",")
		default:
			continue
		}
		return contentWordCount(rest) < 2
	}
	return false
}

// contentWordCount counts words carrying standalone meaning: >=3 chars and not a
// stopword, demonstrative (that/those/it -- refers to prior context), or generic
// filler verb/adverb (do/keep/more -- no topic on their own).
func contentWordCount(s string) int {
	n := 0
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(w) >= 3 && !stopword[w] && !demonstrative[w] && !genericFiller[w] {
			n++
		}
	}
	return n
}

// ackPrefixes are the ack/politeness leaders that isSteeringFiller peels;
// longest-first so "yes please" matches before "yes".
var ackPrefixes = []string{
	"yes please", "please do", "go ahead", "sounds good", "ok", "okay", "yes", "yep",
	"yeah", "yup", "sure", "no", "nope", "please", "cool", "great", "nice", "perfect",
}

var demonstrative = map[string]bool{
	"that": true, "those": true, "this": true, "these": true, "it": true, "them": true,
	"they": true, "there": true, "here": true, "then": true, "such": true,
}

var genericFiller = map[string]bool{
	"do": true, "go": true, "get": true, "keep": true, "going": true, "make": true,
	"try": true, "continue": true, "more": true, "again": true, "just": true, "now": true,
	"some": true, "thing": true, "things": true, "one": true, "also": true, "too": true,
}

// cleanContext prepares one transcript turn for the generate prompt: it strips
// harness/IDE-injected blocks AND flatten()'s tool-call placeholders
// ("[tool_use: Bash]", "[tool_result]", "[image]"), collapses whitespace, and
// returns "" if nothing conversational remains -- so the model sees dialogue,
// not plumbing.
func cleanContext(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if _, _, ok := continuation.SplitAutomaticEnvelope(s); ok {
		return ""
	}
	s = strings.TrimSpace(reseed.StripLeadingGeneratedSeed(s))
	if s == "" {
		return ""
	}
	// Whole-turn harness artifacts drop on the RAW text (see cleanPrompt).
	if lowRaw := strings.ToLower(s); strings.Contains(lowRaw, "<task-notification") ||
		strings.Contains(lowRaw, "<persisted-output") {
		return ""
	}
	s = injectedTagRE.ReplaceAllString(s, " ")
	s = bracketPlaceholderRE.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	low := strings.ToLower(s)
	if strings.Contains(low, "<ide_") || strings.Contains(low, "<system-reminder") ||
		strings.Contains(low, "<command-") || strings.Contains(low, "<local-command") ||
		strings.Contains(low, "<task-notification") || strings.Contains(low, "<persisted-output") {
		return ""
	}
	for _, p := range injectedPrefixes {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	return s
}

// bracketPlaceholderRE matches flatten()'s short bracketed placeholders for tool
// calls / results / attachments (bounded length so it can't eat real prose in
// brackets across a whole line).
var bracketPlaceholderRE = regexp.MustCompile(`\[[^\]]{0,40}\]`)

// listPrefixRE matches ONE leading list marker a model may prepend to a
// suggestion ("1. ", "2) ", "- ", "* ", "## "). Anchored + requires a trailing
// space so it can't strip real content ("3D...", "500 errors", "16-bit").
var listPrefixRE = regexp.MustCompile(`^\s*(?:[-*#•]+\s+|\d{1,3}[.)]\s+)`)

// injectedTagRE matches harness/IDE-injected XML blocks that appear inside user
// turns (opened-file notices, system reminders, slash-command echoes).
var injectedTagRE = regexp.MustCompile(`(?s)<(ide_opened_file|ide_selection|ide_diagnostics|system-reminder|command-name|command-message|command-args|local-command-stdout|local-command-stderr|user-prompt-submit-hook|task-notification|persisted-output)>.*?</[a-z_-]+>`)

// injectedPrefixes flag whole user turns the harness generated, not the
// developer -- compaction re-injection, auto-continue, and command caveats.
var injectedPrefixes = []string{
	"this session is being continued from a previous conversation",
	"continue from where you left off",
	"continue the conversation from where it left off",
	"caveat: the messages below were generated by the user while running",
	"your task is to create a detailed summary of the conversation",
	// An automatic note (operator note, retry, ...) after a source flattened it:
	// the lead is no longer followed by a blank line, so the envelope parser
	// cannot see it. Claude-sourced turns are flattened to one line.
	"⟳ commandem automatic v1:",
	"commandem automatic v1:",
	// A generated seed that StripLeadingGeneratedSeed could not remove (truncated
	// header or missing closing line) is still not a prompt.
	"--- recovered context (",
	"--- end recovered context",
}

// Retrieve ranks harvested prompts as history suggestions. With a query, term
// relevance dominates (irrelevant prompts drop out); without one, recency +
// recurrence choose "what you usually ask here". Near-duplicates collapse,
// counting recurrence. When embed != nil and a query is present, the top
// candidates are re-ranked by embedding cosine (bounded; falls back on error).
// accepts (normalized text -> how many times you've tapped that suggestion)
// gives a bounded re-rank boost, so what you actually pick rises over what's
// merely frequent/recent. nil disables it (the retrieval path is unchanged).
func Retrieve(prompts []Prompt, query string, n int, embed EmbedFn, accepts map[string]int) []Suggestion {
	if n <= 0 {
		n = 5
	}
	// Collapse near-duplicates by a normalized key; keep the most-recent
	// instance and count how often the prompt recurs.
	type agg struct {
		p     Prompt
		count int
	}
	byKey := map[string]*agg{}
	var order []string
	for _, p := range prompts {
		k := normalize(p.Text)
		if k == "" {
			continue
		}
		if a, ok := byKey[k]; ok {
			a.count++
			if p.TS.After(a.p.TS) {
				a.p = p
			}
		} else {
			byKey[k] = &agg{p: p, count: 1}
			order = append(order, k)
		}
	}
	if len(byKey) == 0 {
		return nil
	}

	now := time.Now()
	var newest time.Time
	for _, a := range byKey {
		if a.p.TS.After(newest) {
			newest = a.p.TS
		}
	}

	qTerms := tokenize(query)
	var results []Suggestion
	for _, k := range order {
		a := byKey[k]
		rec := recencyScore(a.p.TS, now)
		freq := freqNorm(a.count)
		var total float64
		var reason string
		if len(qTerms) > 0 {
			rel := overlap(qTerms, tokenize(a.p.Text))
			if rel == 0 {
				continue // with a query, drop prompts that don't relate
			}
			total = 0.6*rel + 0.25*rec + 0.15*freq
			reason = "relevant to your draft"
		} else {
			total = 0.6*rec + 0.4*freq
			if a.count > 1 {
				reason = fmt.Sprintf("asked %d times", a.count)
			} else {
				reason = "recent"
			}
		}
		if boost := acceptBoost(accepts[k]); boost > 0 {
			total += boost
			if reason != "" {
				reason += ", you pick this"
			} else {
				reason = "you pick this"
			}
		}
		results = append(results, Suggestion{
			Text: a.p.Text, Source: "history", Reason: provenanceReason(reason, a.p), Score: total,
			Provider: a.p.Provider, Profile: a.p.Profile, SessionID: a.p.SessionID,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })

	if embed != nil && len(qTerms) > 0 && len(results) > 1 {
		results = embedRerank(results, query, embed)
	}
	if len(results) > n {
		results = results[:n]
	}
	return results
}

func provenanceReason(reason string, prompt Prompt) string {
	if prompt.Provider == "" {
		return reason
	}
	owner := prompt.Provider
	if prompt.Profile != "" {
		owner += "@" + prompt.Profile
	}
	if reason == "" {
		return owner
	}
	return reason + " · " + owner
}

// embedRerank re-orders the top candidates by cosine similarity to the query.
// Bounded to embedCap embeds; any embed failure leaves the input order intact.
func embedRerank(in []Suggestion, query string, embed EmbedFn) []Suggestion {
	// Bound the (up to embedCap) sequential embed calls so a wedged embedding
	// provider can't hang an interactive suggest.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	qv, err := embed(ctx, query)
	if err != nil || len(qv) == 0 {
		return in
	}
	lim := len(in)
	if lim > embedCap {
		lim = embedCap
	}
	type sc struct {
		s   Suggestion
		cos float64
	}
	head := make([]sc, 0, lim)
	for i := 0; i < lim; i++ {
		v, verr := embed(ctx, in[i].Text)
		if verr != nil || len(v) == 0 {
			head = append(head, sc{s: in[i], cos: -1})
			continue
		}
		head = append(head, sc{s: in[i], cos: cosine(qv, v)})
	}
	sort.SliceStable(head, func(i, j int) bool { return head[i].cos > head[j].cos })
	out := make([]Suggestion, 0, len(in))
	for _, h := range head {
		s := h.s
		if h.cos >= 0 {
			s.Score = h.cos
		}
		out = append(out, s)
	}
	return append(out, in[lim:]...)
}

// Generate synthesizes fresh next-message suggestions from the recent
// conversation using q (a model the caller has routed, cost-first). Returns up
// to n suggestions, source "generated".
func Generate(ctx context.Context, q Querier, recent []sessiongraph.ConvTurn, projectName, state string, n int) ([]Suggestion, error) {
	if n <= 0 {
		n = 3
	}
	out, err := q.Query(buildGeneratePrompt(recent, projectName, state, n), 400)
	if err != nil {
		return nil, err
	}
	return parseGenerated(out, n), nil
}

// buildGeneratePrompt assembles a compact instruction: recent turns as context
// plus a request for n concise, imperative next-messages, one per line.
func buildGeneratePrompt(recent []sessiongraph.ConvTurn, projectName, state string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are helping a developer decide their next message to a coding agent working on the %q project.\n", projectName)
	if strings.TrimSpace(state) != "" {
		fmt.Fprintf(&b, "Current state: %s\n", strings.TrimSpace(state))
	}
	// Feed only CONVERSATIONAL turns: strip flatten()'s tool-call placeholders
	// ("[tool_use: Bash]", "[tool_result]") and harness-injected noise, so a
	// small on-device model isn't derailed into echoing them back. Keep the
	// last few non-empty turns.
	var convo []string
	for _, t := range recent {
		c := cleanContext(t.Text)
		if c == "" {
			continue
		}
		role := t.Role
		if role == "" {
			role = "user"
		}
		convo = append(convo, role+": "+clip(c, 240))
	}
	if len(convo) > 6 {
		convo = convo[len(convo)-6:]
	}
	if len(convo) > 0 {
		b.WriteString("\nRecent conversation (oldest to newest):\n")
		for _, line := range convo {
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "\nPropose %d distinct next messages the developer might send. Each must be a concrete, imperative instruction (<= 16 words), on its own line, with NO numbering, bullets, or quotes. Output only the %d lines.\n", n, n)
	return b.String()
}

// optionLineRE matches one item of a menu the assistant offered: a numbered
// ("1." / "1)" / "(1)"), lettered ("a." / "(b)"), or bulleted ("- " / "* " /
// "• ") line. Group 1 is the option text after the marker.
var optionLineRE = regexp.MustCompile(`(?m)^\s*(?:\(?[0-9]{1,2}[.)]|\(?[a-zA-Z][.)]|[-*•])\s+(\S.*?)\s*$`)

// choiceCueRE signals the assistant is asking the developer to CHOOSE (so a
// nearby list is a menu of options, not just a bulleted explanation).
var choiceCueRE = regexp.MustCompile(`(?i)\b(which (one|option|approach|do you)|prefer|choose|pick one|option [0-9a-z]|approach|go with|your call|either one|which\?)\b`)

// proposalOpenerRE signals a yes/no PROPOSAL ("Should I ...?", "Want me to
// ...?") -- the class of question whose natural replies are Yes / No / "Yes,
// but ...". Deliberately narrow (openers, not any "?"), so an open question
// ("what do you think?") falls through to the LLM instead of getting Yes/No.
var proposalOpenerRE = regexp.MustCompile(`(?i)\b(should i|should we|shall i|shall we|do you want me to|want me to|would you like me to|would you like me|can i go ahead|should i go ahead|go ahead and|ok(ay)? to|is it ok|does (that|this) (work|sound good)|sound good|shall i proceed|proceed\?|want me to proceed)\b`)

// proposalActionRE captures the proposed ACTION after a proposal opener, up to
// the question mark, so the affirmative chip can REFERENCE it ("Yes, run the
// probe") instead of a canned bare "Yes" -- the whole point of the reply bar is
// to answer THIS question. Non-greedy so it stops at the first "?".
var proposalActionRE = regexp.MustCompile(`(?i)(?:should|shall|do you want me to|want me to|would you like me to|can i|may i)\s+(?:i\s+|we\s+)?(.{2,70}?)\s*\?`)

// actionFillerRE strips a leading filler word so the extracted action reads as
// a clean imperative ("go ahead and run X" -> "run X").
var actionFillerRE = regexp.MustCompile(`(?i)^(go ahead and|go ahead|please|just|now|maybe|also)\s+`)

// proposalAction extracts + tidies the proposed action from a proposal tail, or
// returns "" when nothing clean extracts (the caller then uses a bare "Yes").
func proposalAction(tail string) string {
	m := proposalActionRE.FindStringSubmatch(tail)
	if len(m) < 2 {
		return ""
	}
	act := strings.TrimSpace(actionFillerRE.ReplaceAllString(strings.TrimSpace(m[1]), ""))
	// First clause only keeps the chip terse.
	if i := strings.IndexAny(act, ",;"); i > 0 {
		act = strings.TrimSpace(act[:i])
	}
	act = strings.TrimRight(act, " .")
	// Too long to be a tap chip, or collapsed to nothing -> bare "Yes" is cleaner.
	if act == "" || len([]rune(act)) > 44 {
		return ""
	}
	return act
}

// replyPreambleRE catches a leaked meta line a small model sometimes prepends
// instead of just replying ("Here are three replies the developer might tap...",
// "Sure, here you go"). Such a line is never a real tap-reply, so drop it.
var replyPreambleRE = regexp.MustCompile(`(?i)(here are|here're|here is|following are|sure,? here|these are|reply the developer|replies the developer|developer might (tap|send)|smart[- ]?repl(y|ies)|as an ai)`)

// AnswerChips returns heuristic reply Suggestions that directly ANSWER a
// question the assistant just posed -- WITHOUT calling a model. Two shapes are
// detected:
//
//   - An option MENU (a numbered/lettered/bulleted list plus a "which do you
//     prefer?"-style choice cue): one tap-to-send chip per option (up to a
//     small cap), plus a "Something else ..." draft starter.
//   - A yes/no PROPOSAL ("Should I ...?", "Want me to ...?"): Yes / No /
//     "Yes, but ..." (the last a draft starter that seeds the composer).
//
// It returns nil for anything else -- an open question, or a plain statement --
// so the caller falls back to the LLM SmartReplies path. Being deterministic
// and free, this is both the token-efficient path (no per-turn spend) AND the
// only path that works when no on-device model is configured.
func AnswerChips(assistantMsg string, n int) []Suggestion {
	if n <= 0 {
		n = 3
	}
	// Line-preserving clean: strip harness/tool noise but KEEP newlines, since
	// option-menu detection anchors on line starts (cleanContext flattens
	// whitespace, which would collapse a menu into one line and hide it).
	msg := cleanForAnswer(assistantMsg)
	if msg == "" {
		return nil
	}
	if chips := optionMenuChips(msg, n); chips != nil {
		return chips
	}
	// An inline "A or B?" is answered with the options, not Yes/No.
	if chips := orChoiceChips(msg, n); chips != nil {
		return chips
	}
	// An inline enumerated "(a)...(b)...(c)" choice is answered with the letters.
	if chips := LetterChoiceChips(msg, n); chips != nil {
		return chips
	}
	return yesNoChips(msg, n)
}

// MenuChips is AnswerChips restricted to the deterministic option-MENU case (one
// chip per listed option), or nil. Split out so a caller can take the menu
// extraction -- which is already contextual, free, and exact -- while routing
// the NON-menu case to a contextual LLM reply instead of the generic yes/no
// fallback (which reads as canned). Reply-bar quality: menus stay deterministic;
// open questions get real answers when a free on-device model is available.
// optionBlockRE matches the DIRECTED machine-readable option block: a fenced
// ```options block the agent is instructed (by the brief directive) to emit when
// it offers the user a choice. Unlike the prose heuristics (optionMenuChips etc.),
// this is EXACT -- the agent self-structures its options, so commandem renders
// them as tappable/editable chips with zero guessing and zero model call. Tolerant
// of a leading language hint and CRLF.
var optionBlockRE = regexp.MustCompile("(?is)```[ \\t]*options(?:-multi)?[ \\t]*\\r?\\n(.*?)\\r?\\n```")

// optionEnumStripRE removes a leading list marker: "- ", "* ", "1. ", "2) ", "a) ".
var optionEnumStripRE = regexp.MustCompile(`^\s*(?:[-*]\s+|\(?[0-9a-zA-Z][.)]\s+)`)

// OptionBlockChips extracts the agent's DIRECTED option block into one chip per
// line (leading bullet/number stripped). This is the reliable path the "provide
// options in a parseable format" directive enables: nil when the block is absent,
// so callers fall through to the prose heuristics + model.
func OptionBlockChips(assistantMsg string, n int) []Suggestion {
	if n <= 0 {
		n = 3
	}
	m := optionBlockRE.FindStringSubmatch(assistantMsg)
	if len(m) < 2 {
		return nil
	}
	var res []Suggestion
	seen := map[string]bool{}
	for _, raw := range strings.Split(m[1], "\n") {
		line := strings.TrimSpace(optionEnumStripRE.ReplaceAllString(strings.TrimSpace(raw), ""))
		if line == "" || seen[strings.ToLower(line)] {
			continue
		}
		seen[strings.ToLower(line)] = true
		res = append(res, Suggestion{Text: line, Source: "options", Reason: "directed option"})
		if len(res) >= 8 { // a real choice menu is short; hard cap
			break
		}
	}
	if len(res) < 2 { // a single "option" isn't a choice
		return nil
	}
	return res
}

func MenuChips(assistantMsg string, n int) []Suggestion {
	if n <= 0 {
		n = 3
	}
	msg := cleanForAnswer(assistantMsg)
	if msg == "" {
		return nil
	}
	return optionMenuChips(msg, n)
}

// YesNoChips is AnswerChips restricted to the yes/no PROPOSAL fallback, or nil.
// The zero-model path for a "Should I ...?" message: instant, free, and the only
// thing that works when no on-device/local model is configured.
func YesNoChips(assistantMsg string, n int) []Suggestion {
	if n <= 0 {
		n = 3
	}
	msg := cleanForAnswer(assistantMsg)
	if msg == "" {
		return nil
	}
	return yesNoChips(msg, n)
}

// cleanForAnswer strips injected-tag blocks and bracketed tool placeholders and
// collapses intra-line whitespace, but preserves newlines (the list structure
// AnswerChips reads). Distinct from cleanContext, which flattens everything for
// the generate prompt.
func cleanForAnswer(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = injectedTagRE.ReplaceAllString(s, " ")
	s = bracketPlaceholderRE.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		lines[i] = strings.Join(strings.Fields(ln), " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// optionMenuChips extracts an option menu, or returns nil. It requires >= 2
// list items AND either a choice cue or a trailing "?", to avoid firing on a
// bulleted explanation of work already done.
func optionMenuChips(msg string, n int) []Suggestion {
	m := optionLineRE.FindAllStringSubmatch(msg, -1)
	if len(m) < 2 {
		return nil
	}
	if !choiceCueRE.MatchString(msg) && !endsWithQuestion(msg) {
		return nil
	}
	// Menus are short; show every option (capped) rather than silently
	// truncating a choice below n. Hard cap 5 so a huge bulleted list (likely
	// not a real menu) can't flood the bar.
	cap := n
	if len(m) > cap {
		cap = len(m)
	}
	if cap > 5 {
		cap = 5
	}
	var res []Suggestion
	seen := map[string]bool{}
	for _, g := range m {
		label := optionLabel(g[1])
		if label == "" {
			continue
		}
		key := normalize(label)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		res = append(res, Suggestion{Text: label, Source: "answer"})
		if len(res) >= cap {
			break
		}
	}
	if len(res) < 2 {
		return nil // couldn't recover two distinct options -> not a real menu
	}
	// Leave a redirect if there's room; developers rarely want ONLY the menu.
	if len(res) < 5 {
		res = append(res, Suggestion{Text: "Something else ...", Insert: "Actually, ", Source: "answer"})
	}
	return res
}

// enumMarkerRE finds an INLINE enumerated option marker -- "(a)"/"a)"/"a." or
// "(1)"/"1)"/"1." -- anywhere in the prose (not line-anchored, unlike a bulleted
// menu). Group 1 is the label char. Requires a trailing space so a bare "(b)."
// mid-sentence ("I'd lean (b).") doesn't count.
var enumMarkerRE = regexp.MustCompile(`(?i)(?:^|[\s(])([a-h1-9])[.)]\s`)

// LetterChoiceChips answers an INLINE enumerated choice -- "... (a) ... (b) ...
// or (c) ..." -- with the option LABELS ("a", "b", "c") plus "All of the above",
// rather than the option text. It's the companion to optionMenuChips (which
// needs a line-per-option list and emits the full text): inline options are
// usually long clauses, so the letter is the tap-able answer. Returns nil unless
// the markers form a real leading sequence (a,b[,c...] or 1,2[,3...]) AND the
// message is a question -- precision over recall, so a stray "(a)"/"(b)" in
// prose doesn't fabricate a menu.
func LetterChoiceChips(msg string, n int) []Suggestion {
	if n <= 0 {
		n = 3
	}
	m := cleanForAnswer(msg)
	if !strings.Contains(m, "?") {
		return nil
	}
	var labels []string
	for _, mm := range enumMarkerRE.FindAllStringSubmatch(m, -1) {
		labels = append(labels, strings.ToLower(mm[1]))
	}
	seq := leadingChoiceSequence(labels)
	if len(seq) < 2 {
		return nil
	}
	var res []Suggestion
	for _, l := range seq {
		res = append(res, Suggestion{Text: l, Source: "answer"})
	}
	res = append(res, Suggestion{Text: "All of the above", Source: "answer"})
	return res
}

// leadingChoiceSequence returns the longest leading run of labels that forms a
// consecutive enumeration -- a,b,c... (from the first label if it's "a"/"1") --
// so "a b c b" (a trailing "I'd lean (b)") yields [a,b,c], and a non-sequence
// ("a c") yields nothing.
func leadingChoiceSequence(labels []string) []string {
	if len(labels) < 2 {
		return nil
	}
	first := labels[0]
	if first != "a" && first != "1" {
		return nil // a real enumeration starts at a / 1
	}
	want := rune(first[0])
	var seq []string
	for _, l := range labels {
		if len(l) == 1 && rune(l[0]) == want {
			seq = append(seq, l)
			want++
		} else if len(seq) >= 2 {
			break // sequence ended; a later stray marker is fine
		} else {
			return nil
		}
	}
	return seq
}

// OrChoiceChips returns one chip per alternative when the assistant's last
// message ends in an inline "A or B?" (or "A, B, or C?") choice -- the class of
// question whose right answer is one of the options offered, NOT a Yes/No. It's
// deterministic (no model), so the chip is EXACTLY one of the options the agent
// named -- the most-relevant possible reply, and reliable even with no on-device
// model. Returns nil for anything that isn't cleanly a short either/or, so a
// messy or open question falls through to the LLM.
func OrChoiceChips(msg string, n int) []Suggestion {
	if n <= 0 {
		n = 3
	}
	return orChoiceChips(cleanForAnswer(msg), n)
}

// lastQuestionClause returns the final "?"-terminated sentence of s (the ask
// usually sits last), or "" if the message doesn't end in a question.
func lastQuestionClause(s string) string {
	s = strings.TrimRight(s, " \t\r\n)]*`\"'")
	if !strings.HasSuffix(s, "?") {
		return ""
	}
	// Back up to the previous sentence boundary so a preceding statement
	// ("The parser is done. A or B?") doesn't get folded into the choice.
	body := strings.TrimSuffix(s, "?")
	if i := strings.LastIndexAny(body, ".!?\n"); i >= 0 {
		body = body[i+1:]
	}
	return strings.TrimSpace(body)
}

// choiceStemWordRE strips leading question-stem/function words from an
// alternative so "should I use Postgres" -> "Postgres". Applied repeatedly.
var choiceStemWordRE = regexp.MustCompile(`(?i)^(?:should|shall|do|does|would|could|can|will|want|me|to|i|we|you|use|using|go|with|pick|prefer|rather|like|which|one|option|the|a|an|just)\b[\s,]*`)

// altSplitRE splits a choice body into alternatives on ", or " / " or " / ", ".
var altSplitRE = regexp.MustCompile(`(?i)\s*,?\s+or\s+|\s*,\s*`)

// clauseMarkerRE flags a fragment that is a CLAUSE, not a tap-able option (it
// still contains a subject/verb like "you want" or a stray "?"). Such a split
// means the either/or wasn't clean, so we bail to the LLM rather than emit junk.
var clauseMarkerRE = regexp.MustCompile(`(?i)\b(i|we|you|it|that|this)\s+(want|think|should|could|would|need|prefer|do|are|is)\b|\b(and|but|hope|maybe)\b|\?`)

// orChoiceChips is the impl. Precision-first: any implausible alternative aborts
// the whole extraction (nil), so a bad guess never reaches the reply bar.
// residualStemRE flags a stem word left in a supposed option -- a sign the
// lead-in didn't fully strip ("store should we use: Postgres"). Such a label is
// junk, so the whole extraction is abandoned to the LLM.
var residualStemRE = regexp.MustCompile(`(?i)\b(should|shall|which|want|would you|do you|use\b.*:|:)\b`)

func orChoiceChips(msg string, n int) []Suggestion {
	q := lastQuestionClause(msg)
	if q == "" || !strings.Contains(strings.ToLower(q), " or ") {
		return nil
	}
	// Strip a "lead-in: A or B" preamble (e.g. "Which store should we use: X or
	// Y") down to the option list after the colon, when that still holds the
	// choice. Handles the common "question: A or B?" shape the word-level stem
	// strip alone can't.
	if i := strings.Index(q, ":"); i >= 0 {
		if after := strings.TrimSpace(q[i+1:]); strings.Contains(strings.ToLower(after), " or ") {
			q = after
		}
	}
	parts := altSplitRE.Split(q, -1)
	if len(parts) < 2 {
		return nil
	}
	var res []Suggestion
	seen := map[string]bool{}
	for _, p := range parts {
		// Strip leading stem words repeatedly ("should i use" -> "").
		label := strings.TrimSpace(p)
		for {
			stripped := choiceStemWordRE.ReplaceAllString(label, "")
			if stripped == label {
				break
			}
			label = stripped
		}
		label = optionLabel(label)
		// Reject anything that isn't a clean, short, tap-able option -- and when
		// one part is bad, abandon the whole choice (defer to the LLM).
		r := []rune(label)
		if len(r) < 2 || len(r) > 30 || !hasLetter(label) ||
			clauseMarkerRE.MatchString(label) || residualStemRE.MatchString(label) {
			return nil
		}
		key := normalize(label)
		// A bare negation alternative ("... or not?", "... or don't?") means the
		// message is really yes/no framed -- let yesNoChips handle it.
		switch key {
		case "not", "no", "nope", "dont":
			return nil
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		res = append(res, Suggestion{Text: label, Source: "answer"})
	}
	if len(res) < 2 || len(res) > 4 {
		return nil // not a clean 2-4 way choice
	}
	// A redirect draft starter, so the developer isn't boxed into the offered set.
	if len(res) < 5 {
		res = append(res, Suggestion{Text: "Something else ...", Insert: "Actually, ", Source: "answer"})
	}
	return res
}

func hasLetter(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// yesNoChips returns Yes / No / "Yes, but ..." when msg reads as a yes/no
// proposal, else nil. A proposal is an opener match with a question mark or a
// soft confirm cue nearby (checked on the tail, where the ask usually sits).
func yesNoChips(msg string, n int) []Suggestion {
	tail := msg
	if r := []rune(tail); len(r) > 280 {
		tail = string(r[len(r)-280:])
	}
	if !proposalOpenerRE.MatchString(tail) {
		return nil
	}
	// A "Should I use A or B?" is a CHOICE, not a yes/no -- let OrChoiceChips (or
	// the LLM) answer it instead of offering a nonsensical "Yes, use A or B".
	if orChoiceChips(msg, 3) != nil {
		return nil
	}
	if !strings.Contains(tail, "?") && !softConfirmCue(tail) {
		return nil
	}
	// Reference the proposed action so the affirmative is SPECIFIC ("Yes, run
	// the probe") not a canned bare "Yes". Falls back to "Yes" when no clean
	// action extracts (a soft-confirm cue with no verb phrase).
	yes := "Yes"
	if act := proposalAction(tail); act != "" {
		yes = "Yes, " + act
	}
	chips := []Suggestion{
		{Text: yes, Source: "answer"},
		{Text: "No", Source: "answer"},
		{Text: "Yes, but ...", Insert: "Yes, but ", Source: "answer"},
	}
	if n < len(chips) {
		chips = chips[:n]
	}
	return chips
}

// optionLabel turns a raw menu-item body into a short chip label: first line
// only, trailing punctuation trimmed, clipped so a long item can't overflow.
func optionLabel(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\n"); i >= 0 {
		s = s[:i]
	}
	// Drop a leading "**Bold**:" or "Title -" prefix down to its essence only
	// if it's short; otherwise keep the whole (clipped) line.
	s = strings.TrimSpace(strings.Trim(s, "*`"))
	s = strings.TrimRight(s, " .:;,-")
	return clip(strings.TrimSpace(s), 52)
}

// endsWithQuestion reports whether the last sentence-bearing char is '?'.
func endsWithQuestion(s string) bool {
	s = strings.TrimRight(s, " \t\r\n)]*`\"'")
	return strings.HasSuffix(s, "?")
}

// softConfirmCue catches yes/no proposals that omit the "?" ("let me know if
// that works", "sound good").
func softConfirmCue(s string) bool {
	low := strings.ToLower(s)
	for _, cue := range []string{"let me know if", "sound good", "lmk", "if that works", "does that work", "if you're good"} {
		if strings.Contains(low, cue) {
			return true
		}
	}
	return false
}

// SmartReplies proposes SHORT tap-to-send developer replies to the coding
// agent's most recent message -- the "smart reply" analog of a messaging app's
// suggested responses. Unlike Generate (which proposes what to ask NEXT from
// scratch), this is REACTIVE: it reads what the assistant just said and offers
// natural, distinct replies the developer might tap. q is routed cost-first by
// the caller (on-device preferred, since this fires on every completed turn).
// Returns up to n, source "reply"; nil when there's nothing to reply to.
func SmartReplies(ctx context.Context, q Querier, assistantMsg, projectName string, n int) ([]Suggestion, error) {
	if n <= 0 {
		n = 3
	}
	// Strip tool-call placeholders + harness noise so the model replies to the
	// prose the developer actually saw, not plumbing.
	msg := cleanContext(assistantMsg)
	if strings.TrimSpace(msg) == "" {
		return nil, nil
	}
	out, err := q.Query(buildReplyPrompt(msg, projectName, n), 200)
	if err != nil {
		return nil, err
	}
	return parseReplies(out, n), nil
}

// buildReplyPrompt asks the model for short, developer-voiced replies to the
// assistant's last message. It is FEW-SHOT (a small on-device model mimics the
// terse example style far better than it follows abstract rules) and avoids
// category words like "approve"/"redirect" -- a small model parrots those into
// the reply itself ("Redirect to the next milestone"). The message is clipped so
// a long assistant turn can't overflow a small context window.
func buildReplyPrompt(assistantMsg, projectName string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "A developer is pair-programming with an AI coding assistant on the %q project.\n\n", projectName)
	// A COMPLETE worked example (message -> replies), not just style strings. A
	// small on-device model parrots bare examples regardless of the real
	// message; a full input->output pair instead teaches "answer THIS message".
	// The example deliberately shows a QUESTION being ANSWERED (the reported
	// failure: replies that ignore what the agent actually asked).
	b.WriteString("EXAMPLE (a different conversation):\n")
	b.WriteString("Assistant said: \"The parser works. I can add tests now, or refactor the tokenizer first. Which do you want?\"\n")
	b.WriteString("Good replies:\nAdd tests now\nRefactor first\nRefactor, then tests\n\n")
	b.WriteString("Now the REAL conversation. The assistant just said:\n\"\"\"\n")
	b.WriteString(clip(assistantMsg, 1200))
	b.WriteString("\n\"\"\"\n\n")
	fmt.Fprintf(&b, "Write %d replies the DEVELOPER might tap to send back.\n", n)
	b.WriteString("Rules:\n")
	// The load-bearing rule for the reported problem: actually RESPOND to it.
	b.WriteString("- ANSWER the message. If it asked a question, answer THAT question; if it offered options, pick one; if it proposed a plan, say go-ahead or give a correction.\n")
	// The reported failure: the model INVENTED options (d)/(e) not in the
	// message. A tap-to-send reply must never fabricate a choice.
	b.WriteString("- If the message lists explicit options, every reply must be one of THOSE exact options -- never invent a new one.\n")
	// The reported failure: canned pleasantries ("Great, thanks!") on a message
	// that was a STATEMENT of completed work, not a question.
	b.WriteString("- If it only reported finished work and asked nothing, reply with the NEXT action to take, not a thank-you.\n")
	b.WriteString("- The developer's voice, talking TO the assistant.\n")
	b.WriteString("- TERSE: 2 to 6 words. Sound like texting. No filler, no trailing punctuation.\n")
	b.WriteString("- Specific to THIS message, and distinct from each other.\n")
	b.WriteString("- Never restate the question, and never a category label like \"approve\" or \"redirect\".\n\n")
	fmt.Fprintf(&b, "Output ONLY %d reply lines for the real message above -- nothing else. No greeting, no preamble, no sign-off, no explanation, no numbers, bullets, quotes, or labels. Just the replies, one per line.\n", n)
	return b.String()
}

// parseReplies turns a model's line-per-reply output into short reply
// Suggestions. Unlike parseGenerated it ALLOWS short lines ("Ship it", "Add a
// test") -- an ack is a legitimate smart reply -- and drops over-long ones (the
// model explaining instead of replying).
func parseReplies(out string, n int) []Suggestion {
	const (
		minReplyLen = 2
		maxReplyLen = 64 // ~2-8 words; a leaked preamble is caught by replyPreambleRE, not length
	)
	var res []Suggestion
	seen := map[string]bool{}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		line = listPrefixRE.ReplaceAllString(line, "")
		line = strings.Trim(line, "\"'`")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		// Drop a leaked preamble/header line ("Here are three replies:") -- a
		// real tap-reply never ends with a colon.
		if strings.HasSuffix(line, ":") || replyPreambleRE.MatchString(line) {
			continue
		}
		r := []rune(line)
		if len(r) < minReplyLen || len(r) > maxReplyLen {
			continue // too short to mean anything, or the model wrote a paragraph
		}
		key := normalize(line)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		res = append(res, Suggestion{Text: line, Source: "reply"})
		if len(res) >= n {
			break
		}
	}
	return res
}

// parseGenerated turns a model's line-per-suggestion output into Suggestions,
// stripping numbering/bullets/quotes and dropping empties/dupes.
func parseGenerated(out string, n int) []Suggestion {
	var res []Suggestion
	seen := map[string]bool{}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		// Strip a SINGLE leading list marker ("1. ", "- ", "* ", "2) ", "## ").
		// NOT a character cutset -- TrimLeft("-*0123456789.)# ") ate real content
		// like "3D export is broken" -> "D export..." or "500 errors" -> "errors".
		line = listPrefixRE.ReplaceAllString(line, "")
		line = strings.Trim(line, "\"'`")
		line = strings.TrimSpace(line)
		// Reject tool-call placeholders the model may have parroted from context.
		// Match the bracketed placeholder forms only, so a legitimate line that
		// merely mentions "tool_use" (e.g. "add a tool_use test") survives.
		low := strings.ToLower(line)
		if strings.HasPrefix(line, "[") ||
			strings.Contains(low, "[tool_use") || strings.Contains(low, "[tool_result") {
			continue
		}
		if len([]rune(line)) < minPromptLen {
			continue
		}
		key := normalize(line)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		res = append(res, Suggestion{Text: line, Source: "generated"})
		if len(res) >= n {
			break
		}
	}
	return res
}

// --- ranking helpers ---

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimRight(s, ".!?, ")
}

// Normalize exposes the key normalization Retrieve uses to collapse duplicate
// prompts, so a caller building an acceptance map keys it the same way the
// candidates are keyed (otherwise the boost would never match).
func Normalize(s string) string { return normalize(s) }

// acceptWeight bounds the acceptance re-rank: an accepted suggestion can gain at
// most this much, so "what you pick" lifts a candidate above merely-frequent or
// merely-recent ones without ever overriding relevance-to-draft.
const acceptWeight = 0.35

// acceptBoost turns an acceptance count into a bounded score bump, asymptoting
// to acceptWeight (1 tap ~0.18, 2 ~0.23, 5 ~0.29). Zero/negative -> no boost.
func acceptBoost(count int) float64 {
	if count <= 0 {
		return 0
	}
	return acceptWeight * (1 - 1/float64(1+count))
}

func tokenize(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if len(f) >= 3 && !stopword[f] {
			out = append(out, f)
		}
	}
	return out
}

// overlap is the fraction of query terms present in the prompt.
func overlap(q, p []string) float64 {
	if len(q) == 0 {
		return 0
	}
	set := make(map[string]bool, len(p))
	for _, t := range p {
		set[t] = true
	}
	hit := 0
	for _, t := range q {
		if set[t] {
			hit++
		}
	}
	return float64(hit) / float64(len(q))
}

// recencyScore decays from 1.0 (now) with a ~1-week half-life, floor 0.
func recencyScore(t, now time.Time) float64 {
	if t.IsZero() {
		return 0
	}
	age := now.Sub(t).Hours()
	if age < 0 {
		age = 0
	}
	return 1.0 / (1.0 + age/168.0)
}

// freqNorm gives a single occurrence no credit and diminishing credit after:
// 1->0, 2->0.5, 3->0.67, ...
func freqNorm(count int) float64 {
	if count < 1 {
		return 0
	}
	return 1.0 - 1.0/float64(count)
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func clip(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// isAck reports whether s is a bare acknowledgement with no reusable intent.
func isAck(s string) bool {
	return ackWords[strings.ToLower(strings.TrimRight(s, ".!? "))]
}

var ackWords = map[string]bool{
	"ok": true, "okay": true, "yes": true, "yep": true, "yeah": true, "yup": true,
	"no": true, "nope": true, "sure": true, "go": true, "go on": true, "do it": true,
	"continue": true, "keep going": true, "proceed": true, "next": true, "done": true,
	"thanks": true, "thank you": true, "ty": true, "k": true, "kk": true, "cool": true,
	"nice": true, "great": true, "perfect": true, "yes please": true, "please do": true,
}

// stopword is a small function-word set excluded from term matching so overlap
// keys on content, not glue.
var stopword = map[string]bool{
	"the": true, "and": true, "for": true, "you": true, "our": true, "can": true,
	"are": true, "was": true, "with": true, "that": true, "this": true, "have": true,
	"from": true, "into": true, "your": true, "how": true, "why": true, "what": true,
	"when": true, "where": true, "will": true, "should": true, "would": true, "could": true,
}
