package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/ownereye"
	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/providertrace"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sessiontrace"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

type traceCandidate struct {
	id        string
	title     string
	path      string
	truncated bool
}

// cmdTrace reconstructs a provider-owned session through an explicit
// provider + Profile identity. A native session id is resolved only inside
// that selected owner; it is never searched across accounts and relabeled.
func cmdTrace(cmd *cobra.Command, args []string) int {
	sessionID, _ := cmd.Flags().GetString("session")
	stats, _ := cmd.Flags().GetBool("stats")
	all, _ := cmd.Flags().GetBool("all")
	n, _ := cmd.Flags().GetInt("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	agent, _ := cmd.Flags().GetString("agent")
	account, _ := cmd.Flags().GetString("account")
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent == "" {
		agent = "claude"
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem trace` requires a single project pattern.")
		return 2
	}
	if agent != "claude" && agent != "codex" && agent != "gemini" && agent != "local" {
		fmt.Fprintln(os.Stderr, "commandem: trace --agent must be claude, codex, gemini, or local")
		return 2
	}
	profile, profileHome, err := resolveTraceProfile(agent, account)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	identity := providerparity.Identity{Provider: agent, Profile: profile}
	if stats && agent != "claude" {
		fmt.Fprintf(os.Stderr, "commandem: tool-frequency stats are unavailable for %s traces; message Trace remains available without --stats.\n", agent)
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := checks.MatchConfig(args[0], configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if agent == "claude" {
		return traceClaude(*cfg, identity, profileHome, sessionID, stats, all, n, jsonOut)
	}
	trace, err := traceConversation(*cfg, identity, profileHome, sessionID, true)
	if err != nil {
		return reportTraceReadError(cfg.Name, identity, sessionID, err)
	}
	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "trace": trace})
	}
	printProviderTrace(cfg.Name, trace, all, n)
	return 0
}

// resolveTraceProfile deliberately uses storage Profiles rather than the
// process's active runtime home. If Commandem itself is running under a named
// CODEX_HOME, --account default must still mean the physical default archive.
func resolveTraceProfile(agent, requested string) (name, home string, err error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		requested = agentaccount.DefaultName
	}
	if agent == "local" {
		if !strings.EqualFold(requested, agentaccount.DefaultName) {
			return "", "", fmt.Errorf("--account is unavailable with --agent local")
		}
		return agentaccount.DefaultName, "", nil
	}
	profiles, err := agentaccount.StorageProfiles(agent)
	if err != nil {
		return "", "", err
	}
	for _, profile := range profiles {
		if strings.EqualFold(profile.Name, requested) {
			return profile.Name, profile.Home, nil
		}
	}
	return "", "", fmt.Errorf("%s account %q not found", agent, requested)
}

func traceClaude(cfg registry.ProjectConfig, identity providerparity.Identity, home, sessionID string, stats, all bool, n int, jsonOut bool) int {
	sessions, err := claude.SessionsAt(home, cfg.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading %s@%s sessions for %s: %v\n", identity.Provider, identity.Profile, cfg.Name, err)
		return 1
	}
	if len(sessions) == 0 {
		fmt.Printf("No %s sessions for %s under Profile %s.\n", identity.Provider, cfg.Name, identity.Profile)
		return 0
	}
	if stats && sessionID == "" {
		return traceProjectStats(cfg.Name, sessions, jsonOut)
	}
	candidates := make([]traceCandidate, 0, len(sessions))
	byID := make(map[string]claude.Session, len(sessions))
	for _, session := range sessions {
		candidates = append(candidates, traceCandidate{id: session.ID, title: session.Title, path: session.Path})
		byID[session.ID] = session
	}
	target, err := selectTraceCandidate(candidates, sessionID, true)
	if err != nil {
		return reportTraceReadError(cfg.Name, identity, sessionID, err)
	}
	source, err := sessiontrace.Parse(target.path, target.id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: parsing %s@%s session %s: %v\n", identity.Provider, identity.Profile, target.id, err)
		return 1
	}
	if stats {
		if jsonOut {
			return emitJSON(map[string]any{"project": cfg.Name, "identity": identity, "trace": source})
		}
		printTrace(cfg.Name, source, true, all, n)
		return 0
	}
	trace, err := providertrace.FromClaude(identity, source)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if trace.Title == "" {
		trace.Title = byID[target.id].Title
	}
	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "trace": trace})
	}
	printProviderTrace(cfg.Name, trace, all, n)
	return 0
}

func loadProviderTrace(workingDir string, identity providerparity.Identity, home, sessionID string) (providertrace.Trace, error) {
	if identity.Provider != "claude" {
		return traceConversation(registry.ProjectConfig{WorkingDir: workingDir}, identity, home, sessionID, false)
	}
	sessions, err := claude.SessionsAt(home, workingDir)
	if err != nil {
		return providertrace.Trace{}, err
	}
	candidates := make([]traceCandidate, 0, len(sessions))
	byID := make(map[string]claude.Session, len(sessions))
	for _, session := range sessions {
		candidates = append(candidates, traceCandidate{id: session.ID, title: session.Title, path: session.Path})
		byID[session.ID] = session
	}
	target, err := selectTraceCandidate(candidates, sessionID, false)
	if err != nil {
		return providertrace.Trace{}, err
	}
	source, err := sessiontrace.Parse(target.path, target.id)
	if err != nil {
		return providertrace.Trace{}, err
	}
	trace, err := providertrace.FromClaude(identity, source)
	if err == nil && trace.Title == "" {
		trace.Title = byID[target.id].Title
	}
	return trace, err
}

func traceConversation(cfg registry.ProjectConfig, identity providerparity.Identity, home, sessionID string, allowPrefix bool) (providertrace.Trace, error) {
	var candidates []traceCandidate
	switch identity.Provider {
	case "codex":
		sessions, err := codex.ListSessionsAt(home, cfg.WorkingDir)
		if err != nil {
			return providertrace.Trace{}, err
		}
		for _, session := range sessions {
			candidates = append(candidates, traceCandidate{id: session.ID, title: session.Title, path: session.Path, truncated: session.MessagesTruncated})
		}
	case "gemini":
		sessions, err := gemini.ListSessionsAt(home, cfg.WorkingDir)
		if err != nil {
			return providertrace.Trace{}, err
		}
		for _, session := range sessions {
			candidates = append(candidates, traceCandidate{id: session.ID, title: session.Title, path: session.Path, truncated: session.MessagesTruncated})
		}
	case "local":
		sessions, err := localchat.ListSessionInfo(cfg.WorkingDir)
		if err != nil {
			return providertrace.Trace{}, err
		}
		for _, session := range sessions {
			candidates = append(candidates, traceCandidate{id: session.ID, title: session.Title, path: session.Path, truncated: session.MessagesTruncated})
		}
	default:
		return providertrace.Trace{}, fmt.Errorf("unsupported trace provider %q", identity.Provider)
	}
	if len(candidates) == 0 {
		return providertrace.Trace{}, errNoTraceSessions
	}
	target, err := selectTraceCandidate(candidates, sessionID, allowPrefix)
	if err != nil {
		return providertrace.Trace{}, err
	}
	conversation := sessiongraph.ConvSession{ID: target.id, Source: identity.Provider, Title: target.title}
	switch identity.Provider {
	case "codex":
		return providertrace.ReadCodex(identity, target.path, target.id, cfg.WorkingDir)
	case "gemini":
		return providertrace.ReadGemini(identity, target.path, target.id, cfg.WorkingDir, home)
	case "local":
		history, readErr := localchat.ReadHistory(cfg.WorkingDir, target.id)
		if readErr != nil {
			return providertrace.Trace{}, readErr
		}
		target.truncated = target.truncated || history.Truncated
		for _, message := range history.Messages {
			timestamp, _ := time.Parse(time.RFC3339Nano, message.TS)
			conversation.Turns = append(conversation.Turns, sessiongraph.ConvTurn{Role: message.Role, Text: message.Text, TS: timestamp})
		}
	}
	return providertrace.FromConversation(identity, conversation, target.truncated)
}

var errNoTraceSessions = errors.New("no sessions in selected provider account")

func selectTraceCandidate(candidates []traceCandidate, requested string, allowPrefix bool) (traceCandidate, error) {
	if len(candidates) == 0 {
		return traceCandidate{}, errNoTraceSessions
	}
	if strings.TrimSpace(requested) == "" {
		return candidates[0], nil
	}
	var matches []traceCandidate
	for _, candidate := range candidates {
		if candidate.id == requested {
			return candidate, nil
		}
		if allowPrefix && strings.HasPrefix(candidate.id, requested) {
			matches = append(matches, candidate)
		}
	}
	if len(matches) == 0 {
		return traceCandidate{}, fmt.Errorf("session %q not found in selected provider account", requested)
	}
	if len(matches) > 1 {
		return traceCandidate{}, fmt.Errorf("session prefix %q is ambiguous in selected provider account", requested)
	}
	return matches[0], nil
}

func reportTraceReadError(project string, identity providerparity.Identity, requested string, err error) int {
	if errors.Is(err, errNoTraceSessions) {
		fmt.Printf("No %s sessions for %s under Profile %s.\n", identity.Provider, project, identity.Profile)
		return 0
	}
	label := requested
	if label == "" {
		label = "latest"
	}
	fmt.Fprintf(os.Stderr, "commandem: trace %s@%s session %s for %s: %v\n", identity.Provider, identity.Profile, label, project, err)
	return 1
}

// failureMarkAndLabel renders a tool result's error status through the
// closed FailureKind vocabulary (agents.ClassifyToolFailure): an ordinary
// command exit (exit/not_found) never reads as a failure mark, only a real
// disruption (blocked/denied/sandbox/timeout/error) does -- the same
// neutral-exit rule 877f660b shipped for the live chat transcript, now
// ported here. The kind is always shown alongside an errored result (even
// an ordinary one) so the owner can tell (owner request) from a sandbox denial
// without the alarm mark doing it for them.
//
// TRIGGER (owner's-eye audit on real data, commandem doctor --owner-eye,
// 2026-10-14): trace/sessiontrace.Trace.Errors presented 174/468 (37%)
// ordinary exits identically to 294 real failures -- every IsError result
// got the same bare "x" mark. This is the fix.
func failureMarkAndLabel(isError bool, kind string) (mark, label string) {
	if !isError {
		return " ", ""
	}
	if kind == "" {
		kind = agents.FailureError
	}
	label = fmt.Sprintf(" [%s]", kind)
	if ownereye.OrdinaryFailureKinds[kind] {
		return "·", label
	}
	return "✗", label
}

func printProviderTrace(project string, trace providertrace.Trace, all bool, n int) {
	title := trace.Title
	if title == "" {
		title = "(untitled)"
	}
	dur := ""
	if !trace.Start.IsZero() && !trace.End.IsZero() && trace.End.After(trace.Start) {
		dur = ", " + humanDur(trace.End.Sub(trace.Start))
	}
	fmt.Printf("%s - %s@%s session %s - %q%s\n", project, trace.Identity.Provider, trace.Identity.Profile, shortID(trace.SessionID), title, dur)
	fmt.Printf("Fidelity: messages %s · tools %s · results %s\n", trace.Fidelity.Messages, trace.Fidelity.Tools, trace.Fidelity.Results)
	for _, gap := range trace.Gaps {
		fmt.Printf("  gap[%s]: %s\n", gap.Area, gap.Reason)
	}

	events := trace.Events
	if !all && n > 0 && len(events) > n {
		fmt.Printf("(showing last %d of %d events; --all for the full trace)\n", n, len(events))
		events = events[len(events)-n:]
	}
	for _, event := range events {
		switch event.Kind {
		case providertrace.EventPrompt:
			fmt.Printf("\n● you: %s\n", event.Text)
		case providertrace.EventAssistant:
			fmt.Printf("\n● %s: %s\n", trace.Identity.Provider, event.Text)
		case providertrace.EventTool:
			isError := event.IsError != nil && *event.IsError
			mark, label := failureMarkAndLabel(isError, event.FailureKind)
			latency := ""
			if event.DurationMS != nil {
				latency = "  " + humanDur(time.Duration(*event.DurationMS)*time.Millisecond)
			}
			fmt.Printf("  %s %-12s %s%s%s\n", mark, event.Tool, event.ToolDetail, label, latency)
		case providertrace.EventToolResult:
			fmt.Printf("  result %s (status unknown): %s\n", event.Tool, event.Text)
		}
	}
}

func traceProjectStats(project string, sessions []claude.Session, jsonOut bool) int {
	counts := map[string]int{}
	var prompts, toolCalls, errCount, ordinaryCount int
	for _, s := range sessions {
		tr, err := sessiontrace.Parse(s.Path, s.ID)
		if err != nil {
			continue
		}
		prompts += tr.Prompts
		toolCalls += tr.ToolCalls
		errCount += tr.Errors
		ordinaryCount += countOrdinaryFailures(tr.Events)
		for k, v := range tr.ToolCounts {
			counts[k] += v
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{
			"project": project, "sessions": len(sessions), "prompts": prompts,
			"tool_calls": toolCalls, "errors": errCount,
			"errors_ordinary": ordinaryCount, "errors_real": errCount - ordinaryCount,
			"tool_counts": counts,
		})
	}
	fmt.Printf("%s - %d sessions, %d prompts, %d tool calls (%s)\n\n",
		project, len(sessions), prompts, toolCalls, erroredSummary(errCount, ordinaryCount))
	printHistogram(counts)
	return 0
}

// countOrdinaryFailures counts the events whose FailureKind is an ordinary
// command exit (OrdinaryFailureKinds: exit/not_found) among IsError events.
func countOrdinaryFailures(events []sessiontrace.Event) int {
	n := 0
	for _, e := range events {
		if e.IsError && ownereye.OrdinaryFailureKinds[e.FailureKind] {
			n++
		}
	}
	return n
}

// erroredSummary renders a session's "(N errored)" headline, breaking out
// how many of those were ordinary command exits so the number itself stops
// reading as N alarms when most of them are not (the second half of the
// same owner's-eye fix as failureMarkAndLabel).
func erroredSummary(total, ordinary int) string {
	if total == 0 {
		return "0 errored"
	}
	if ordinary == 0 {
		return fmt.Sprintf("%d errored", total)
	}
	if ordinary == total {
		return fmt.Sprintf("%d errored, all ordinary exits", total)
	}
	return fmt.Sprintf("%d errored: %d ordinary exit, %d real failure", total, ordinary, total-ordinary)
}

func printTrace(project string, tr sessiontrace.Trace, stats, all bool, n int) {
	title := tr.Title
	if title == "" {
		title = "(untitled)"
	}
	dur := ""
	if d := tr.Duration(); d > 0 {
		dur = ", " + humanDur(d)
	}
	fmt.Printf("%s - session %s - %q\n", project, shortID(tr.SessionID), title)
	fmt.Printf("%d prompts, %d tool calls (%s)%s\n\n", tr.Prompts, tr.ToolCalls, erroredSummary(tr.Errors, countOrdinaryFailures(tr.Events)), dur)

	if stats {
		printHistogram(tr.ToolCounts)
		return
	}

	events := tr.Events
	if !all && n > 0 && len(events) > n {
		fmt.Printf("(showing last %d of %d events; --all for the full trace)\n", n, len(events))
		events = events[len(events)-n:]
	}
	for _, e := range events {
		if e.Kind == "prompt" {
			fmt.Printf("\n● you: %s\n", e.Detail)
			continue
		}
		mark, label := failureMarkAndLabel(e.IsError, e.FailureKind)
		lat := ""
		if e.Dur > 0 {
			lat = "  " + humanDur(e.Dur)
		}
		fmt.Printf("  %s %-12s %s%s%s\n", mark, e.Tool, e.Detail, label, lat)
	}
}

func printHistogram(counts map[string]int) {
	if len(counts) == 0 {
		fmt.Println("(no tool calls)")
		return
	}
	type kv struct {
		name string
		n    int
	}
	pairs := make([]kv, 0, len(counts))
	max := 0
	for k, v := range counts {
		pairs = append(pairs, kv{k, v})
		if v > max {
			max = v
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].n != pairs[j].n {
			return pairs[i].n > pairs[j].n
		}
		return pairs[i].name < pairs[j].name
	})
	for _, p := range pairs {
		bar := 1
		if max > 0 {
			bar = 1 + (p.n*24)/max
		}
		fmt.Printf("  %-14s %5d  %s\n", p.name, p.n, strings.Repeat("█", bar))
	}
}

func humanDur(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
}
