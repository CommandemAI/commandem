package main

// `commandem chatsearch "<query>"` searches every registered project's
// provider-neutral conversation transcripts in parallel -- the conversation
// counterpart to `search` (which greps CODE). It answers the power-user
// question "which chat, in which repo, did I discuss X?" that a
// single-repo agent structurally cannot.
//
// Mechanics: for each project it lists the sessions (claude.Sessions,
// sidecar-cached) and scans each transcript for turns whose flattened
// text contains the query, returning a bounded, redacted snippet per
// match. Fleet-wide by default; --group/--tag scope a subset (the same
// vocabulary as repos/exec). --since bounds cost to recently-active
// sessions. Matched-turn text is secret-redacted like log/diff/search.
//
// Ranking is deterministic (hit count, then recency) -- no embeddings
// required. Semantic re-ranking when POLARIS_EMBED_MODEL is configured
// is a documented future sharpening, matching the memory/coderag pattern.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

type chatMatch struct {
	Role  string    `json:"role"`
	Text  string    `json:"text"` // bounded, redacted snippet centered on the match
	TS    time.Time `json:"ts"`
	Model string    `json:"model,omitempty"`
}

type chatSessionResult struct {
	SessionID              string                              `json:"session_id"`
	Source                 string                              `json:"source,omitempty"` // claude | codex | gemini | local
	Profile                string                              `json:"profile,omitempty"`
	Title                  string                              `json:"title,omitempty"`
	LastActivity           time.Time                           `json:"last_activity"`
	Hits                   int                                 `json:"hits"` // total matching turns (may exceed len(Matches) when capped)
	Matches                []chatMatch                         `json:"matches"`
	MatchesTruncated       bool                                `json:"matches_truncated,omitempty"`        // scoped mode only
	Omissions              *sessiongraph.ConversationOmissions `json:"omissions,omitempty"`                // scoped mode only
	CurrentSnapshotUnknown bool                                `json:"current_snapshot_unknown,omitempty"` // scoped Gemini only
}

type chatProjectResult struct {
	Project  string              `json:"project"`
	Hits     int                 `json:"hits"`
	Sessions []chatSessionResult `json:"sessions"`
}

func cmdChatsearch(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	ignoreCase, _ := cmd.Flags().GetBool("i")
	maxStr, _ := cmd.Flags().GetString("max")
	maxPerSession, _ := strconv.Atoi(maxStr)
	role, _ := cmd.Flags().GetString("role")
	sinceStr, _ := cmd.Flags().GetString("since")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	project, _ := cmd.Flags().GetString("project")
	sessionID, _ := cmd.Flags().GetString("session")
	if cmd.Flags().Changed("session") && strings.TrimSpace(sessionID) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --session must not be empty")
		return 2
	}

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr,
			"commandem: usage: commandem chatsearch [flags] <query>")
		return 2
	}
	query := strings.Join(args, " ")

	role = strings.ToLower(strings.TrimSpace(role))
	if role != "" && role != "user" && role != "assistant" {
		fmt.Fprintln(os.Stderr,
			"commandem: --role must be user or assistant")
		return 2
	}

	var cutoff time.Time
	if sinceStr != "" {
		d, err := time.ParseDuration(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --since: %v\n", err)
			return 2
		}
		cutoff = time.Now().Add(-d)
	}

	// --project restricts to one project by name (prefix/substring match,
	// the same resolver every exec-shaped verb uses) -- the GUI chat find
	// bar's "This project" scope, distinct from --group/--tag's set scoping.
	selAll := group == "" && tag == "" && project == ""
	projects, err := selectExecProjects(selAll, tag, group, project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []chatProjectResult
		skipped []string // projects with no session history
	)
	if sessionID != "" {
		owner, candidate, err := exactSearchConversation(ctx, projects, sessionID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		pr, err := searchExactConversation(ctx, owner.Name, candidate, query, ignoreCase, role, cutoff, maxPerSession)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot search session %q completely: %v\n", sessionID, err)
			return 1
		}
		if pr.Hits > 0 || len(pr.Sessions) > 0 {
			results = append(results, pr)
		}
	} else {
		g, _ := errgroup.WithContext(ctx)
		g.SetLimit(sources.FanoutLimit)
		for _, p := range projects {
			p := p
			g.Go(func() error {
				pr, hasHistory := searchProjectChats(p.Name, p.WorkingDir,
					query, ignoreCase, role, cutoff, maxPerSession)
				mu.Lock()
				if !hasHistory {
					skipped = append(skipped, p.Name)
				} else if pr.Hits > 0 {
					results = append(results, pr)
				}
				mu.Unlock()
				return nil
			})
		}
		_ = g.Wait() // goroutines never return non-nil
	}

	// Most hits first, then name -- the strongest matches lead.
	sort.Slice(results, func(i, j int) bool {
		if results[i].Hits != results[j].Hits {
			return results[i].Hits > results[j].Hits
		}
		return results[i].Project < results[j].Project
	})
	sort.Strings(skipped)

	if asJSON {
		total := 0
		for _, r := range results {
			total += r.Hits
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"query":         query,
			"results":       results,
			"skipped":       skipped,
			"total_hits":    total,
			"project_count": len(results),
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	if len(results) == 0 {
		fmt.Printf("No conversation matches for %q across %d project(s).\n",
			query, len(projects))
		return 0
	}

	total := 0
	for _, r := range results {
		total += r.Hits
		fmt.Printf("=== %s (%d hit(s) in %d session(s)) ===\n",
			r.Project, r.Hits, len(r.Sessions))
		for _, s := range r.Sessions {
			when := s.LastActivity.Format("2006-01-02 15:04")
			title := ""
			if s.Title != "" {
				title = " " + s.Title
			}
			src := s.Source
			if src == "" {
				src = "claude"
			}
			if s.Profile != "" {
				src += "@" + s.Profile
			}
			// Full id (not shortened) so the "Open one" footer is copy-pasteable.
			fmt.Printf("  [%s] %s (%s, %d hit(s))%s\n", src, s.SessionID, when, s.Hits, title)
			if s.Omissions != nil {
				fmt.Printf("    Skipped %d oversized record(s) at physical record positions %v; logical turn positions unknown. These records were not searched.\n", s.Omissions.OversizedRecords, s.Omissions.RecordPositions)
				if s.Omissions.RecordPositionsTruncated {
					fmt.Println("    Physical record position list truncated after 1000 entries.")
				}
			}
			if s.CurrentSnapshotUnknown {
				fmt.Println("    Current Gemini snapshot is unknown after an oversized record; prior snapshot matches are withheld.")
			}
			for _, m := range s.Matches {
				fmt.Printf("    %s: %s\n", m.Role, m.Text)
			}
			if s.MatchesTruncated {
				fmt.Printf("    ... (%d more matching turns; scoped search retains at most %d snippets)\n", s.Hits-len(s.Matches), maxScopedChatMatches)
			} else if s.Hits > len(s.Matches) {
				fmt.Printf("    ... (%d more in this session; --max=0 for all)\n",
					s.Hits-len(s.Matches))
			}
		}
		fmt.Println()
	}
	fmt.Printf("%d hit(s) across %d project(s).\n", total, len(results))
	// Close the loop: how to open a matched conversation. Only claude
	// sessions are viewable via the CLI; codex/gemini are read in the app's
	// cross-agent session graph.
	fmt.Println("Open a matched session: commandem sessions <project> --agent <provider> --account <profile> --view --session <id>")
	return 0
}

// searchProjectChats scans one project's transcripts across EVERY engine
// (claude + codex + gemini). Returns the per-project result and whether the
// project has any session history at all (so a project with zero sessions is
// reported as skipped, not as a silent zero-hit -- the user knows it wasn't
// searchable). The cross-engine span is the point: a single-repo, single-agent
// search structurally cannot answer "which chat, in which repo, on which
// agent, did I discuss X?".
func searchProjectChats(name, workingDir, query string, ignoreCase bool,
	role string, cutoff time.Time, maxPerSession int) (chatProjectResult, bool) {
	convs := gatherConvSessions(workingDir)
	if len(convs) == 0 {
		return chatProjectResult{Project: name}, false
	}
	return searchConversations(name, convs, query, ignoreCase, role, cutoff, maxPerSession), true
}

// exactSearchConversation resolves identity before decoding any full transcript.
// IDs are exact, never filename inputs. A duplicate across projects, providers,
// or Profiles must be refused rather than silently choosing another archive.
func exactSearchConversation(ctx context.Context, projects []registry.ProjectConfig, id string) (registry.ProjectConfig, conversationCandidate, error) {
	var selected conversationCandidate
	var owner registry.ProjectConfig
	found := false
	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return registry.ProjectConfig{}, conversationCandidate{}, err
		}
		candidates := gatherConversationCandidates(project.WorkingDir)
		if err := ctx.Err(); err != nil {
			return registry.ProjectConfig{}, conversationCandidate{}, err
		}
		for _, candidate := range candidates {
			if candidate.id != id {
				continue
			}
			if found {
				return registry.ProjectConfig{}, conversationCandidate{}, fmt.Errorf("session %q is ambiguous across selected projects or provider/Profile archives; restrict --project when applicable", id)
			}
			selected, owner, found = candidate, project, true
		}
	}
	if !found {
		return registry.ProjectConfig{}, conversationCandidate{}, fmt.Errorf("no session %q in selected projects", id)
	}
	return owner, selected, nil
}

const maxScopedChatMatches = 1000

// searchExactConversation matches during decoding, before a provider's replay
// tail cap can discard an old hit. Raw turn text is projected immediately to
// the existing bounded, redacted snippet; only capped matches survive the scan.
func searchExactConversation(ctx context.Context, name string, candidate conversationCandidate, query string, ignoreCase bool, role string, cutoff time.Time, maxMatches int) (chatProjectResult, error) {
	pr := chatProjectResult{Project: name}
	if err := ctx.Err(); err != nil {
		return pr, err
	}
	if candidate.provider != "claude" && candidate.provider != "codex" && candidate.provider != "gemini" {
		return pr, fmt.Errorf("whole-session search supports Claude, Codex and Gemini archives; provider %q is unsupported", candidate.provider)
	}
	if !cutoff.IsZero() && candidate.lastActivity.Before(cutoff) {
		return pr, nil
	}
	if maxMatches <= 0 || maxMatches > maxScopedChatMatches {
		maxMatches = maxScopedChatMatches
	}
	match := func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) {
		if (role != "" && turn.Role != role) || !textMatches(turn.Text, query, ignoreCase) {
			return sessiongraph.ConvTurn{}, false
		}
		turn.Text = secrets.Apply(snippet(turn.Text, query, ignoreCase))
		return turn, true
	}
	var conversation sessiongraph.ConvSession
	var hits int
	var err error
	switch candidate.provider {
	case "claude":
		matches := sessiongraph.ConvMatchCollector{Match: match, Limit: maxMatches}
		conversation.Omissions, err = claude.VisitTranscriptSkippingOversizedContext(ctx, candidate.path, func(turn claude.Turn) {
			matches.Add(sessiongraph.ConvTurn{Role: turn.Role, Text: turn.Text, TS: turn.TS, Model: turn.Model})
		})
		conversation.Turns, hits = matches.Turns, matches.Hits
	case "codex":
		conversation, hits, err = codex.ReadConversationMatchesContext(ctx, candidate.path, match, maxMatches)
	case "gemini":
		conversation, hits, err = gemini.ReadConversationMatchesContext(ctx, candidate.path, match, maxMatches)
	}
	if err != nil {
		return pr, err
	}
	if candidate.provider != "claude" && conversation.ID != candidate.id {
		return pr, fmt.Errorf("archive identity changed during search")
	}
	if hits == 0 && conversation.Omissions == nil {
		return pr, nil
	}
	session := chatSessionResult{
		SessionID: candidate.id, Source: candidate.provider, Profile: candidate.profile,
		Title: secrets.Apply(candidate.title), LastActivity: candidate.lastActivity,
		Hits: hits, MatchesTruncated: hits > len(conversation.Turns),
		Omissions:              conversation.Omissions,
		CurrentSnapshotUnknown: conversation.CurrentSnapshotUnknown,
	}
	if session.CurrentSnapshotUnknown {
		session.Title = ""
	}
	for _, turn := range conversation.Turns {
		session.Matches = append(session.Matches, chatMatch{Role: turn.Role, Text: turn.Text, TS: turn.TS, Model: turn.Model})
	}
	pr.Hits, pr.Sessions = hits, []chatSessionResult{session}
	return pr, nil
}

func searchConversations(name string, convs []sessiongraph.ConvSession, query string, ignoreCase bool,
	role string, cutoff time.Time, maxPerSession int) chatProjectResult {
	pr := chatProjectResult{Project: name}
	for _, cs := range convs {
		if !cutoff.IsZero() && cs.LastActivity.Before(cutoff) {
			continue
		}
		var matches []chatMatch
		hits := 0
		for _, t := range cs.Turns {
			if role != "" && t.Role != role {
				continue
			}
			if !textMatches(t.Text, query, ignoreCase) {
				continue
			}
			hits++
			if maxPerSession > 0 && len(matches) >= maxPerSession {
				continue // keep counting hits, stop collecting snippets
			}
			matches = append(matches, chatMatch{
				Role:  t.Role,
				Text:  secrets.Apply(snippet(t.Text, query, ignoreCase)),
				TS:    t.TS,
				Model: t.Model,
			})
		}
		if hits > 0 {
			pr.Hits += hits
			pr.Sessions = append(pr.Sessions, chatSessionResult{
				SessionID:    cs.ID,
				Source:       cs.Source,
				Profile:      cs.Profile,
				Title:        cs.Title,
				LastActivity: cs.LastActivity,
				Hits:         hits,
				Matches:      matches,
			})
		}
	}
	// Strongest sessions first within the project.
	sort.Slice(pr.Sessions, func(i, j int) bool {
		if pr.Sessions[i].Hits != pr.Sessions[j].Hits {
			return pr.Sessions[i].Hits > pr.Sessions[j].Hits
		}
		return pr.Sessions[i].LastActivity.After(pr.Sessions[j].LastActivity)
	})
	return pr
}

// gatherConvSessions is the unbounded search projection of the shared
// provider-neutral inventory. Interactive consumers use bounded values.
func gatherConvSessions(workingDir string) []sessiongraph.ConvSession {
	return gatherConversationInventory(workingDir, 0, 0)
}

// textMatches reports whether needle occurs in haystack (case-insensitively
// when ignoreCase). Distinct from verbs.go's containsFold, which tests
// slice membership.
func textMatches(haystack, needle string, ignoreCase bool) bool {
	if ignoreCase {
		return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
	}
	return strings.Contains(haystack, needle)
}

// snippet returns a bounded window of text centered on the first match,
// with surrounding whitespace collapsed to single spaces so a giant
// tool dump or pasted file can't flood the terminal (a read/IO cap is
// not a render cap). Rune-boundary safe.
func snippet(text, query string, ignoreCase bool) string {
	flat := strings.Join(strings.Fields(text), " ")
	hay := flat
	q := query
	if ignoreCase {
		hay = strings.ToLower(flat)
		q = strings.ToLower(query)
	}
	const pad = 90
	idx := strings.Index(hay, q)
	if idx < 0 { // matched on the raw text but not the collapsed form; show the head
		if len(flat) > 2*pad {
			return truncRune(flat, 2*pad) + "..."
		}
		return flat
	}
	start := idx - pad
	if start < 0 {
		start = 0
	}
	end := idx + len(q) + pad
	if end > len(flat) {
		end = len(flat)
	}
	for start > 0 && !utf8.RuneStart(flat[start]) {
		start--
	}
	for end < len(flat) && !utf8.RuneStart(flat[end]) {
		end++
	}
	s := flat[start:end]
	if start > 0 {
		s = "..." + s
	}
	if end < len(flat) {
		s = s + "..."
	}
	return s
}

// truncRune cuts s to at most n bytes without splitting a rune.
func truncRune(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
