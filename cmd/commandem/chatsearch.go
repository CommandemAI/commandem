package main

// `commandem chatsearch "<query>"` searches every registered project's
// Claude conversation transcripts in parallel -- the conversation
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

	"github.com/CommandemAI/commandem/internal/agentaccount"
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
	SessionID    string      `json:"session_id"`
	Source       string      `json:"source,omitempty"` // claude | codex | gemini
	Title        string      `json:"title,omitempty"`
	LastActivity time.Time   `json:"last_activity"`
	Hits         int         `json:"hits"` // total matching turns (may exceed len(Matches) when capped)
	Matches      []chatMatch `json:"matches"`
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

	selAll := group == "" && tag == ""
	projects, err := selectExecProjects(selAll, tag, group, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []chatProjectResult
		skipped []string // projects with no session history
	)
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
			// Full id (not shortened) so the "Open one" footer is copy-pasteable.
			fmt.Printf("  [%s] %s (%s, %d hit(s))%s\n", src, s.SessionID, when, s.Hits, title)
			for _, m := range s.Matches {
				fmt.Printf("    %s: %s\n", m.Role, m.Text)
			}
			if s.Hits > len(s.Matches) {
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
	fmt.Println("Open a [claude] session: commandem sessions <project> --view --session <id>")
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
	return pr, true
}

// gatherConvSessions collects a project's full-turn sessions from every
// engine AND every account home (agentaccount.StorageProfiles), converging on
// the neutral sessiongraph.ConvSession. Named profiles keep their transcripts
// under isolated homes (codex-accounts/<name>/sessions, ...); reading only the
// default root left the graph blind to all work done under a named account.
// A session seen under two roots is kept once. A missing engine or profile
// simply contributes nothing.
func gatherConvSessions(workingDir string) []sessiongraph.ConvSession {
	var out []sessiongraph.ConvSession
	seen := map[string]bool{}
	keep := func(cs sessiongraph.ConvSession) {
		key := cs.Source + ":" + cs.ID
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, cs)
	}
	for _, home := range accountHomes("claude") {
		sessions, err := claude.SessionsAt(home, workingDir)
		if err != nil {
			continue
		}
		for _, s := range sessions {
			// Transcript(path, 0) returns every user/assistant turn,
			// oldest-first, tool calls/attachments flattened.
			turns, terr := claude.Transcript(s.Path, 0)
			if terr != nil {
				continue
			}
			ct := make([]sessiongraph.ConvTurn, 0, len(turns))
			for _, t := range turns {
				ct = append(ct, sessiongraph.ConvTurn{Role: t.Role, Text: t.Text, TS: t.TS, Model: t.Model})
			}
			keep(sessiongraph.ConvSession{
				ID: s.ID, Source: "claude", Title: s.Title,
				LastActivity: s.LastActivity, Turns: ct,
			})
		}
	}
	for _, home := range accountHomes("codex") {
		if cx, err := codex.SearchSessionsAt(home, workingDir); err == nil {
			for _, cs := range cx {
				keep(cs)
			}
		}
	}
	for _, home := range accountHomes("gemini") {
		if gm, err := gemini.SearchSessionsAt(home, workingDir); err == nil {
			for _, cs := range gm {
				keep(cs)
			}
		}
	}
	return out
}

// accountHomes lists every on-disk account root for agent. "" (the reader's
// own default resolution) always leads, so an inherited CLAUDE_CONFIG_DIR /
// CODEX_HOME keeps working even when the profile registry is unreadable.
func accountHomes(agent string) []string {
	homes := []string{""}
	profiles, err := agentaccount.StorageProfiles(agent)
	if err != nil {
		return homes
	}
	for _, p := range profiles {
		if p.Name == agentaccount.DefaultName || p.Home == "" {
			continue
		}
		homes = append(homes, p.Home)
	}
	return homes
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
