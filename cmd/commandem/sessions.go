package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/spf13/cobra"
)

const maxGraphNodes = 500

// sessionProfiles returns every distinct state root for a provider. A managed
// profile wins when the inherited default points at the same directory (for
// example when commandem itself is launched from inside that named Codex
// profile), so the account label still identifies the real owner.
func sessionProfiles(agent string) []agentaccount.Profile {
	profiles, err := agentaccount.List(agent)
	if err != nil {
		return nil
	}
	var out []agentaccount.Profile
	byHome := map[string]int{}
	for _, p := range profiles {
		home := filepath.Clean(p.Home)
		if i, ok := byHome[home]; ok {
			if p.Managed && !out[i].Managed {
				out[i] = p
			}
			continue
		}
		byHome[home] = len(out)
		out = append(out, p)
	}
	return out
}

// gatherSessionData reads one project's graph-ready sessions across ALL agents
// (claude + codex + gemini), tagged with Source and Project, with probe/canary
// and one-shot fragments filtered. Returns the data and the skipped count.
func gatherSessionData(cfg registry.ProjectConfig) ([]sessiongraph.SessionData, int) {
	var data []sessiongraph.SessionData
	skipped := 0
	for _, profile := range sessionProfiles("claude") {
		cs, _ := claude.SessionsAt(profile.Home, cfg.WorkingDir)
		for _, s := range cs {
			sd, perr := sessiongraph.ParseSession(s.Path, s.ID)
			if perr != nil {
				continue
			}
			if s.Messages < sessiongraph.MinGraphMessages || sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Source = "claude"
			sd.Account = profile.Name
			sd.Project = cfg.Name
			data = append(data, sd)
		}
	}
	for _, profile := range sessionProfiles("codex") {
		more, _ := codex.SessionsAt(profile.Home, cfg.WorkingDir)
		for _, sd := range more {
			if sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Account = profile.Name
			sd.Project = cfg.Name
			data = append(data, sd)
		}
	}
	for _, profile := range sessionProfiles("gemini") {
		more, _ := gemini.SessionsAt(profile.Home, cfg.WorkingDir)
		for _, sd := range more {
			if sessiongraph.IsProbe(sd.Title) {
				skipped++
				continue
			}
			sd.Account = profile.Name
			sd.Project = cfg.Name
			data = append(data, sd)
		}
	}
	return data, skipped
}

// cmdSessionsGraphAll builds ONE combined graph across every registered
// project's sessions (all agents). The payoff is the CROSS-project similarity
// edges: conversations about the same thing in different repos / different
// agents, surfaced in one map.
func cmdSessionsGraphAll(jsonOut, dot, analyze bool, model string) int {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no projects in the registry (run `commandem scan` or `commandem import`).")
		return 1
	}

	var data []sessiongraph.SessionData
	withSessions := 0
	truncated := false
	for i := range configs {
		d, _ := gatherSessionData(configs[i])
		if len(d) > 0 {
			withSessions++
		}
		data = append(data, d...)
		if len(data) >= maxGraphNodes {
			data = data[:maxGraphNodes]
			truncated = true
			break
		}
	}

	branches, _ := sessiongraph.Load()
	var embedFn func(string) ([]float32, error)
	if memory.EmbedAvailable() {
		embedFn = func(t string) ([]float32, error) { return memory.Embed(context.Background(), t) }
	}
	g := sessiongraph.Generate("", data, branches, embedFn) // "" -> per-node project
	anchors, _ := sessiongraph.LoadAnchors()
	sessiongraph.AttachRoadmapRefs(&g, anchors)

	if analyze {
		return analyzeSessionGraph(g, model)
	}

	switch {
	case jsonOut:
		return emitJSON(map[string]any{"nodes": g.Nodes, "edges": g.Edges, "truncated": truncated})
	case dot:
		fmt.Print(sessiongraph.DOT(g))
		return 0
	}

	// Text: a summary + the CROSS-project related pairs (the unique insight).
	bySource := map[string]int{}
	nodeByID := map[string]sessiongraph.Node{}
	for _, nd := range g.Nodes {
		bySource[nd.Source]++
		nodeByID[nd.ID] = nd
	}
	note := ""
	if truncated {
		note = fmt.Sprintf(" (capped at %d)", maxGraphNodes)
	}
	fmt.Printf("Combined session graph: %d project(s) with sessions, %d nodes%s "+
		"(claude %d, codex %d, gemini %d), %d edges.\n",
		withSessions, len(g.Nodes), note, bySource["claude"], bySource["codex"], bySource["gemini"], len(g.Edges))

	type pair struct {
		a, b sessiongraph.Node
		w    float64
	}
	var cross []pair
	for _, e := range g.Edges {
		if e.Kind != "similar" {
			continue
		}
		a, b := nodeByID[e.Parent], nodeByID[e.Child]
		if a.Project == "" || a.Project == b.Project {
			continue // same project (or untagged)
		}
		// Skip near-identical titles: a templated prompt repeated across repos
		// ("we moved the project...") is a duplicate, not an insight.
		if strings.EqualFold(shorten(a.Title, 32), shorten(b.Title, 32)) {
			continue
		}
		cross = append(cross, pair{a, b, e.Weight})
	}
	sort.Slice(cross, func(i, j int) bool { return cross[i].w > cross[j].w })
	if len(cross) == 0 {
		fmt.Println("\n(no cross-project related conversations found)")
		return 0
	}
	fmt.Println("\nRelated conversations across DIFFERENT projects:")
	for i, p := range cross {
		if i >= 20 {
			fmt.Printf("  ... and %d more\n", len(cross)-20)
			break
		}
		fmt.Printf("  [%s] %s  ~  [%s] %s  (%.2f)\n",
			p.a.Project, shorten(p.a.Title, 40), p.b.Project, shorten(p.b.Title, 40), p.w)
	}
	return 0
}

// analyzeSessionGraph runs an LLM over the combined cross-project session graph
// and prints a concise, actionable markdown analysis: themes that span repos,
// projects solving similar problems, and consolidation/coordination
// opportunities. The graph's payoff is exactly the cross-project similarity a
// per-node view can't summarize, so this turns the raw map into insight.
func analyzeSessionGraph(g sessiongraph.Graph, model string) int {
	titlesByProject := map[string][]string{}
	nodeByID := map[string]sessiongraph.Node{}
	for _, nd := range g.Nodes {
		nodeByID[nd.ID] = nd
		if nd.Project != "" && nd.Title != "" {
			titlesByProject[nd.Project] = append(titlesByProject[nd.Project], nd.Title)
		}
	}
	if len(titlesByProject) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no project sessions to analyze.")
		return 1
	}

	// Cross-project similar pairs (the unique signal), strongest first.
	type xp struct {
		ap, at, bp, bt string
		w              float64
	}
	var cross []xp
	for _, e := range g.Edges {
		if e.Kind != "similar" {
			continue
		}
		a, b := nodeByID[e.Parent], nodeByID[e.Child]
		if a.Project == "" || a.Project == b.Project {
			continue
		}
		if strings.EqualFold(shorten(a.Title, 32), shorten(b.Title, 32)) {
			continue
		}
		cross = append(cross, xp{a.Project, a.Title, b.Project, b.Title, e.Weight})
	}
	sort.Slice(cross, func(i, j int) bool { return cross[i].w > cross[j].w })

	var sb strings.Builder
	sb.WriteString("You are analyzing one developer's coding work across multiple projects, ")
	sb.WriteString("reconstructed from their AI coding sessions (claude/codex/gemini).\n\n")
	sb.WriteString("Session topics per project:\n")
	projs := make([]string, 0, len(titlesByProject))
	for p := range titlesByProject {
		projs = append(projs, p)
	}
	sort.Strings(projs)
	for _, p := range projs {
		ts := titlesByProject[p]
		if len(ts) > 12 {
			ts = ts[:12]
		}
		sb.WriteString(fmt.Sprintf("- %s: %s\n", p, strings.Join(ts, "; ")))
	}
	if len(cross) > 0 {
		sb.WriteString("\nConversations that are SIMILAR across DIFFERENT projects (strongest first):\n")
		for i, c := range cross {
			if i >= 25 {
				break
			}
			sb.WriteString(fmt.Sprintf("- [%s] %s ~ [%s] %s\n", c.ap, shorten(c.at, 50), c.bp, shorten(c.bt, 50)))
		}
	}
	sb.WriteString("\nWrite a concise, actionable analysis in markdown (under ~250 words):\n")
	sb.WriteString("1. **Cross-cutting themes** -- recurring problems/patterns showing up in multiple repos.\n")
	sb.WriteString("2. **Related work** -- which projects are solving similar problems (could share code/approach).\n")
	sb.WriteString("3. **Opportunities** -- concrete consolidation, shared-library extraction, or coordination worth doing.\n")
	sb.WriteString("Be specific to the projects/topics above; skip generic advice.\n")

	provider, err := llm.Resolve(model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: the %s provider isn't available (configure its CLI/credentials, or pass --model).\n", provider.Name())
		return 1
	}
	out, err := provider.Query(sb.String(), 1200)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: analysis failed: %v\n", err)
		return 1
	}
	fmt.Println(strings.TrimSpace(out))
	return 0
}

func cmdSessions(cmd *cobra.Command, args []string) int {
	view, _ := cmd.Flags().GetBool("view")
	sessionID, _ := cmd.Flags().GetString("session")
	nStr, _ := cmd.Flags().GetString("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	graph, _ := cmd.Flags().GetBool("graph")
	dot, _ := cmd.Flags().GetBool("dot")
	all, _ := cmd.Flags().GetBool("all")
	analyze, _ := cmd.Flags().GetBool("analyze")
	model, _ := cmd.Flags().GetString("model")
	useWorkbench, _ := cmd.Flags().GetBool("workbench")

	agent, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	allAccounts, _ := cmd.Flags().GetBool("all-accounts")
	if agent == "" {
		agent = "claude"
	}
	ledger, _ := cmd.Flags().GetBool("ledger")
	if agent != "claude" && agent != "codex" && agent != "gemini" && agent != "local" {
		fmt.Fprintln(os.Stderr, "commandem: sessions --agent must be claude, codex, gemini, or local")
		return 2
	}
	if allAccounts && strings.TrimSpace(accountName) != "" {
		fmt.Fprintln(os.Stderr, "commandem: --all-accounts and --account cannot be used together")
		return 2
	}
	if allAccounts && (view || ledger) {
		fmt.Fprintln(os.Stderr, "commandem: --all-accounts is for session listings; select --account when viewing one session")
		return 2
	}
	var agentHome, resolvedAccount string
	if agentaccount.Supports(agent) {
		account, err := agentaccount.Resolve(agent, accountName)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		agentHome = account.Home
		resolvedAccount = account.Name
	} else if accountName != "" && accountName != agentaccount.DefaultName {
		fmt.Fprintf(os.Stderr, "commandem: --account is unavailable with --agent %s\n", agent)
		return 2
	} else if allAccounts {
		fmt.Fprintf(os.Stderr, "commandem: --all-accounts is unavailable with --agent %s\n", agent)
		return 2
	}
	if agent != "claude" && (graph || ledger || all || analyze || dot) {
		fmt.Fprintln(os.Stderr, "commandem: --agent codex/gemini/local supports session listing and --view; graph/ledger options are separate")
		return 2
	}

	n, err := strconv.Atoi(nStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --n %q: %v\n", nStr, err)
		return 2
	}

	// --graph --all: one combined graph across EVERY registered project's
	// sessions (all agents) -- no pattern needed.
	if graph && all {
		return cmdSessionsGraphAll(jsonOut, dot, analyze, model)
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem sessions` requires a single project pattern (or --graph --all).")
		return 2
	}
	pattern := args[0]

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintf(os.Stderr,
			"commandem: no projects in commandem registry (%s).\n"+
				"commandem: run `commandem scan` (or `commandem import`) to register projects.\n",
			registry.Dir())
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if useWorkbench {
		routed, rerr := agentWorkbenchConfig(*cfg, agent)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: sessions workbench: %v\n", rerr)
			return 1
		}
		cfg = routed
	}

	if agent == "gemini" {
		return cmdGeminiSessions(*cfg, view, sessionID, n, jsonOut, agentHome, resolvedAccount, allAccounts)
	}
	if agent == "codex" {
		return cmdCodexSessions(*cfg, view, sessionID, n, jsonOut, agentHome, resolvedAccount, allAccounts)
	}
	if agent == "local" {
		return cmdLocalSessions(*cfg, view, sessionID, n, jsonOut)
	}

	var sessions []claude.Session
	if allAccounts {
		for _, profile := range sessionProfiles("claude") {
			more, readErr := claude.SessionsAt(profile.Home, cfg.WorkingDir)
			if readErr != nil {
				err = readErr
				break
			}
			for i := range more {
				more[i].Account = profile.Name
			}
			sessions = append(sessions, more...)
		}
		sort.Slice(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	} else {
		sessions, err = claude.SessionsAt(agentHome, cfg.WorkingDir)
		for i := range sessions {
			sessions[i].Account = resolvedAccount
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading sessions for %s: %v\n", cfg.Name, err)
		return 1
	}

	// --graph: the session graph for this project -- a "Loom". It PROCESSES the
	// existing session transcripts (sessiongraph.Generate) into nodes + edges:
	// branch edges (recorded lineage + shared-uuid-prefix inference) and similar
	// edges (cosine over session summaries when an embed model is configured,
	// else keyword overlap). text | dot | json.
	if graph {
		data, skipped := gatherSessionData(*cfg)
		branches, _ := sessiongraph.Load()
		var embedFn func(string) ([]float32, error)
		if memory.EmbedAvailable() {
			embedFn = func(t string) ([]float32, error) { return memory.Embed(context.Background(), t) }
		}
		g := sessiongraph.Generate(cfg.Name, data, branches, embedFn)
		anchors, _ := sessiongraph.LoadAnchors()
		sessiongraph.AttachRoadmapRefs(&g, anchors)
		switch {
		case jsonOut:
			return emitJSON(map[string]any{"nodes": g.Nodes, "edges": g.Edges})
		case dot:
			fmt.Print(sessiongraph.DOT(g))
		default:
			note := ""
			if skipped > 0 {
				note = fmt.Sprintf(" (%d trivial/probe session(s) skipped)", skipped)
			}
			fmt.Printf("Session graph for %s (%d sessions%s):\n%s", cfg.Name, len(data), note, sessiongraph.Text(g))
		}
		return 0
	}

	if len(sessions) == 0 {
		if jsonOut && !view && !ledger {
			return emitJSON(map[string]any{"provider": "claude", "sessions": []claude.Session{}})
		}
		fmt.Printf("No Claude sessions for %s (%s).\n", cfg.Name, cfg.WorkingDir)
		return 0
	}

	// --ledger: show the compaction re-seed ledger (phase 31 P2) for a session
	// -- the durable facts recovered across auto-compacts, injected into the
	// next turn. A plain markdown file the user can edit (path printed).
	if ledger, _ := cmd.Flags().GetBool("ledger"); ledger {
		target := sessions[0]
		if sessionID != "" {
			found := false
			for _, s := range sessions {
				if s.ID == sessionID {
					target, found = s, true
					break
				}
			}
			if !found {
				fmt.Fprintf(os.Stderr, "commandem: no session %q for %s.\n", sessionID, cfg.Name)
				return 1
			}
		}
		body, lerr := reseed.Load(target.ID)
		if lerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading ledger: %v\n", lerr)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{
				"session": target.ID, "path": reseed.Path(target.ID), "ledger": body,
			})
		}
		if strings.TrimSpace(body) == "" {
			fmt.Printf("No re-seed ledger for session %s.\n"+
				"(It fills in only after a context compaction, and needs a free on-device/local model.)\n",
				shortID(target.ID))
			return 0
		}
		fmt.Printf("Re-seed ledger for %s (session %s):\n\n%s\n\nEdit: %s\n",
			cfg.Name, shortID(target.ID), strings.TrimRight(body, "\n"), reseed.Path(target.ID))
		return 0
	}

	if view {
		turns := n
		if turns == 0 {
			turns = 20
		}
		latest := sessions[0]
		if sessionID != "" {
			found := false
			for _, s := range sessions {
				if s.ID == sessionID {
					latest = s
					found = true
					break
				}
			}
			if !found {
				fmt.Fprintf(os.Stderr,
					"commandem: no session %q for %s.\n", sessionID, cfg.Name)
				return 1
			}
		}
		tr, err := claude.Transcript(latest.Path, turns)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading transcript: %v\n", err)
			return 1
		}
		printSessionTranscript(cfg.Name, latest, tr, jsonOut)
		return 0
	}

	printSessionsList(cfg.Name, pattern, sessions, n, jsonOut)
	return 0
}

// printSessionTranscript renders a single session's transcript turns.
func printSessionTranscript(projectName string, s claude.Session, tr []claude.Turn, jsonOut bool) {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		for _, t := range tr {
			_ = enc.Encode(t)
		}
		return
	}
	title := s.Title
	if title == "" {
		title = "(untitled)"
	}
	fmt.Printf("%s - session %s - %q (%d turns shown)\n\n",
		projectName, shortID(s.ID), title, len(tr))
	for _, t := range tr {
		who := t.Role
		if who == "assistant" {
			who = "claude"
		}
		fmt.Printf("[%s] %s\n", who, t.Text)
	}
}

// printSessionsList renders the session listing (table or JSON).
func printSessionsList(projectName, pattern string, sessions []claude.Session, n int, jsonOut bool) {
	if jsonOut {
		// Object with a named key, never a bare array (the --json contract) --
		// keeps a future additive field non-breaking. The menubar decoder is
		// tolerant of both shapes, so this migration needs no lockstep release.
		if sessions == nil {
			sessions = []claude.Session{}
		}
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(map[string]any{"provider": "claude", "sessions": sessions})
		return
	}
	limit := len(sessions)
	if n > 0 && n < limit {
		limit = n
	}
	fmt.Printf("Claude sessions for %s (%d total):\n\n", projectName, len(sessions))
	for _, s := range sessions[:limit] {
		ago := "?"
		if !s.LastActivity.IsZero() {
			ago = rules.CompactSince(time.Since(s.LastActivity)) + " ago"
		}
		title := s.Title
		if title == "" {
			title = "(untitled)"
		}
		fmt.Printf("  %s  %-10s  %3d msgs  %s\n",
			shortID(s.ID), ago, s.Messages, title)
	}
	if limit < len(sessions) {
		fmt.Printf("\n  ... %d older (raise --n to see more)\n", len(sessions)-limit)
	}
	fmt.Printf("\nView the latest: commandem sessions %s --view\n", pattern)
}

// shortID trims a session UUID to its first segment for compact display.
func shortID(id string) string {
	if i := strings.IndexByte(id, '-'); i > 0 {
		return id[:i]
	}
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ----- init / add (project manifest contract) -----------------------
