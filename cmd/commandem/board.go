package main

// `commandem tell` posts a note to the cross-project message board; `commandem
// board` reads it. This is the "communicate with the others" fleet rung: a
// project (or the owner/orchestrator) leaves an ADDRESSED note that the
// recipient picks up when it next orients -- pull-based awareness + handoffs,
// never a trigger that starts another agent (the swarm line the doctrine holds).
//
// Sender resolution: --from wins; else the project whose working_dir contains
// the cwd; else the owner (owner request). Recipient: the literal "all" (broadcast) or
// a project pattern.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/messagehistory"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workspace"
)

func cmdTell(cmd *cobra.Command, args []string) int {
	kind, _ := cmd.Flags().GetString("kind")
	from, _ := cmd.Flags().GetString("from")
	theater, _ := cmd.Flags().GetString("theater")

	if !board.ValidKind(kind) {
		fmt.Fprintln(os.Stderr, "commandem: --kind must be note|handoff|status.")
		return 2
	}

	// --theater fans ONE message out as N individual per-project posts (see
	// tellTheater's doc comment); it takes the message as every remaining
	// positional, with no recipient positional at all (the recipient SET
	// comes from the theater, not from args[0]).
	if theater != "" {
		replyTo, _ := cmd.Flags().GetString("reply-to")
		ack, _ := cmd.Flags().GetBool("acknowledge")
		if replyTo != "" || ack {
			fmt.Fprintln(os.Stderr, "commandem: --theater fans out to several projects; --reply-to/--acknowledge name a single prior message and can't be combined with it.")
			return 2
		}
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, `commandem: usage: commandem tell --theater <name> "<message>"`)
			return 2
		}
		body := strings.TrimSpace(strings.Join(args, " "))
		if body == "" {
			fmt.Fprintln(os.Stderr, "commandem: tell --theater needs a nonempty message.")
			return 2
		}
		return tellTheater(theater, kind, from, body)
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, `commandem: usage: commandem tell <project|all> "<message>"  (or --theater <name> "<message>" to post to every project in a theater)`)
		return 2
	}
	to := args[0]
	body := strings.Join(args[1:], " ")

	// Recipient: literal "all" or a resolved project.
	toName := board.ToAll
	if !strings.EqualFold(to, board.ToAll) {
		p, code := resolveProject(to)
		if p == nil {
			return code
		}
		toName = p.Name
	}

	// Sender: --from (a project pattern, or (owner request)/(owner request)/(owner request) for the human),
	// else the project the cwd sits in, else the owner (""). Only the
	// CWD-inferred branch normalizes a workbench to its base project -- an
	// explicit --from is the "only when explicitly asked" exception and is
	// honored verbatim, even if it names a workbench.
	fromName := ""
	fromWorkbench := ""
	switch {
	case from == "":
		fromName = projectForCwdName()
	case isOwnerAlias(from):
		fromName = ""
	default:
		p, code := resolveProject(from)
		if p == nil {
			return code
		}
		fromName = p.Name
	}

	// The self-post guard compares the RAW (pre-normalization) identities: a
	// workbench posting to its OWN base project is a distinct registered
	// entity reporting up to the project's shared thread, not a project
	// talking to itself (that pattern is the dominant, legitimate real-world
	// use of `tell` from inside a workbench -- normalizing before this check
	// would wrongly refuse it).
	if strings.EqualFold(toName, fromName) && toName != board.ToAll {
		fmt.Fprintln(os.Stderr, "commandem: a project can't post to itself.")
		return 2
	}

	if from == "" {
		fromName, fromWorkbench = normalizeWorkbenchSender(fromName)
	}

	s, err := board.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	replyTo, _ := cmd.Flags().GetString("reply-to")
	ack, _ := cmd.Flags().GetBool("acknowledge")
	m, err := s.Post(board.Message{From: fromName, FromWorkbench: fromWorkbench, To: toName, Kind: kind, Body: body, ReplyTo: replyTo, Acknowledgement: ack})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	who := fromName
	if who == "" {
		who = "you"
	} else if m.FromWorkbench != "" {
		who = fmt.Sprintf("%s (workbench %s)", fromName, m.FromWorkbench)
	}
	fmt.Printf("Posted %s from %s to %s.\n", m.Kind, who, toName)
	return 0
}

// tellTheater fans ONE message out as N ordinary per-project board posts --
// never a new board.Message.To value, never a theater-as-broadcast token
// (theater-synergies-20261029/DESIGN.md section 3's explicit recommendation,
// so board.Message's schema and every existing consumer -- the menubar board
// tab, `board --json`, messagehistory -- need zero changes). Each post is
// addressed to a REAL, resolved project exactly like a hand-typed
// `tell <project> "..."`, so every existing For/Unread/UnreadCount matching
// rule applies unchanged.
//
// This is deliberately NOT a second `all`: CLAUDE.md's board-scoping
// directive ("Scope board posts to the project they're about") still holds
// -- --theater is for a note genuinely relevant to every member of that one
// theater, never a way to avoid picking one project, and resolving it never
// touches board.ToAll.
func tellTheater(theater, kind, from, body string) int {
	members, err := theaterProjectSet(theater)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(members) == 0 {
		fmt.Fprintf(os.Stderr, "commandem: theater %q has no member projects.\n", theater)
		return 1
	}
	names := make([]string, 0, len(members))
	for n := range members {
		names = append(names, n)
	}
	sort.Strings(names)

	// Sender resolution: identical to the single-recipient path above.
	fromName := ""
	switch {
	case from == "":
		fromName = projectForCwdName()
	case isOwnerAlias(from):
		fromName = ""
	default:
		p, code := resolveProject(from)
		if p == nil {
			return code
		}
		fromName = p.Name
	}
	fromWorkbench := ""
	if from == "" {
		fromName, fromWorkbench = normalizeWorkbenchSender(fromName)
	}

	s, err := board.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	var posted []string
	var skippedSelf string
	for _, toName := range names {
		// Self-post guard (same rule the single-recipient path enforces):
		// a theater fan-out quietly excludes the sender's own project
		// rather than refusing the whole broadcast over one member.
		if strings.EqualFold(toName, fromName) {
			skippedSelf = toName
			continue
		}
		if _, perr := s.Post(board.Message{From: fromName, FromWorkbench: fromWorkbench, To: toName, Kind: kind, Body: body}); perr != nil {
			fmt.Fprintf(os.Stderr, "commandem: post to %s: %v\n", toName, perr)
			return 1
		}
		posted = append(posted, toName)
	}

	who := fromName
	if who == "" {
		who = "you"
	} else if fromWorkbench != "" {
		who = fmt.Sprintf("%s (workbench %s)", fromName, fromWorkbench)
	}
	fmt.Printf("Posted %s from %s to %d project(s) in theater %q:\n", kind, who, len(posted), theater)
	for _, n := range posted {
		fmt.Printf("  - %s\n", n)
	}
	if skippedSelf != "" {
		fmt.Printf("  (skipped %s: a project can't post to itself)\n", skippedSelf)
	}
	return 0
}

func cmdBoard(cmd *cobra.Command, args []string) int {
	history, _ := cmd.Flags().GetBool("history")
	if history {
		return cmdMessageHistory(cmd, args)
	}
	for _, flag := range []string{"source", "outcome", "lane", "include-bodies", "history-privacy"} {
		if cmd.Flags().Changed(flag) {
			fmt.Fprintln(os.Stderr, "commandem: --"+flag+" requires --history")
			return 2
		}
	}

	n, _ := cmd.Flags().GetInt("n")
	unread, _ := cmd.Flags().GetBool("unread")
	markRead, _ := cmd.Flags().GetBool("mark-read")
	asJSON, _ := cmd.Flags().GetBool("json")

	s, err := board.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	var (
		msgs  []board.Message
		scope string
	)
	if len(args) > 0 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		scope = p.Name
		if unread {
			msgs, err = s.Unread(scope)
		} else {
			msgs, err = s.For(scope, n)
		}
	} else {
		if unread {
			msgs, err = s.UnreadAll()
		} else {
			msgs, err = s.List(n)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// Scope the unscoped board to the active workspace (the Home reads this):
	// keep broadcasts and any note to/from a member. An explicit `board <project>`
	// is already scoped to that project. nil = no workspace = no-op;
	// --all-workspaces bypasses via ActiveName.
	if len(args) == 0 {
		if members := workspace.MemberNames(); members != nil {
			kept := msgs[:0]
			for _, m := range msgs {
				if m.To == board.ToAll || members[m.To] || members[m.From] {
					kept = append(kept, m)
				}
			}
			msgs = kept
		}
	}

	members := workspace.MemberNames()
	if scope != "" {
		members = map[string]bool{scope: true}
	}
	links := loadExperimentLinks(members)
	if asJSON {
		// Persist before reporting success. Home uses the returned identities to
		// update its cached rows, so emitting JSON before a failed write would
		// make the UI claim messages were read when the board still said unread.
		if markRead {
			if err := s.MarkRead(idsOf(msgs)...); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: mark read: %v\n", err)
				return 1
			}
		}
		if msgs == nil {
			msgs = []board.Message{}
		}
		out := map[string]any{
			"schema_version": 1,
			"scope":          scope,
			"unread_only":    unread,
			"messages":       msgs,
			"content_notice": board.EnvelopePreamble,
		}
		attachExperimentLinks(out, links)
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}

	if scope != "" {
		printWorkContext(scope)
	}
	renderExperimentLinks(os.Stdout, links)
	if len(msgs) == 0 {
		if unread {
			fmt.Println("No unread messages.")
		} else {
			fmt.Println("No messages on the board yet. Post one with `commandem tell <project> \"...\"`.")
		}
		return 0
	}
	for _, m := range msgs {
		renderBoardMessage(m)
	}
	if markRead {
		if err := s.MarkRead(idsOf(msgs)...); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: mark read: %v\n", err)
			return 1
		}
		fmt.Printf("\nMarked %d message(s) read.\n", len(msgs))
	}
	return 0
}

func renderBoardMessage(m board.Message) {
	from := m.From
	if from == "" {
		from = "you"
	} else if m.FromWorkbench != "" {
		from = fmt.Sprintf("%s (workbench %s)", m.From, m.FromWorkbench)
	}
	badge := " "
	if !m.Read {
		badge = "•"
	}
	kind := ""
	if m.Kind != "" && m.Kind != board.KindNote {
		kind = " (" + m.Kind + ")"
	}
	fmt.Printf("%s [%s] %s → %s%s\n    %s\n",
		badge, shortTime(m.At), from, m.To, kind, m.Body)
}

// shortTime renders an RFC3339 stamp as a compact local "01-02 15:04".
func shortTime(rfc string) string {
	t, err := time.Parse(time.RFC3339Nano, rfc)
	if err != nil {
		return rfc
	}
	return t.Local().Format("01-02 15:04")
}

func idsOf(msgs []board.Message) []string {
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	return ids
}

func isOwnerAlias(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "you", "me", "owner", "self":
		return true
	}
	return false
}

// projectForCwdName returns the registered project whose working_dir contains
// the current directory (longest-prefix wins), or "" if the cwd is outside
// every tracked repo.
func projectForCwdName() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	configs, err := registry.Load()
	if err != nil {
		return ""
	}
	return projectForCwdNameIn(cwd, configs)
}

// projectForCwdNameIn is projectForCwdName's pure matching core, extracted
// so a caller that already holds a loaded registry (e.g. `commandem recall`,
// which also needs the full config list for its [memory] share opt-out) can
// reuse it without a second registry.Load() -- on a real fleet-sized
// registry (167 project TOMLs, measured 2026-10-15) that second parse was a
// genuinely measurable chunk of `commandem recall`'s wall time, not a
// rounding error. See recall_scope.go's resolveCallerProject.
func projectForCwdNameIn(cwd string, configs []registry.ProjectConfig) string {
	cwd = filepath.Clean(cwd)
	best, bestLen := "", -1
	for _, c := range configs {
		wd := strings.TrimSpace(c.WorkingDir)
		if wd == "" || wd == "." {
			continue
		}
		wd = filepath.Clean(board.ExpandHome(wd))
		if cwd == wd || strings.HasPrefix(cwd, wd+string(os.PathSeparator)) {
			if len(wd) > bestLen {
				best, bestLen = c.Name, len(wd)
			}
		}
	}
	return best
}

// printWorkContext prints what a project is currently working on -- the "context
// about what they're doing separately" half, read from commandem's OWN roadmap
// data (no subprocess): the mission in `now` (else the first `next`) + its goal.
func printWorkContext(name string) {
	configs, err := registry.Load()
	if err != nil {
		return
	}
	for _, c := range configs {
		if c.Name != name {
			continue
		}
		// The registry copy drops the [[mission]] block; the roadmap lives in the
		// in-repo commandem.toml. Read it the way the roadmap verb does.
		wd := filepath.Clean(board.ExpandHome(c.WorkingDir))
		cfg, lerr := registry.LoadManifest(wd)
		if lerr != nil {
			return
		}
		rm := cfg.RoadmapValue()
		nowMission, campaign := "", ""
		for _, ph := range rm.Missions {
			if ph.Status == "now" {
				nowMission, campaign = ph.Title, ph.Campaign
				break
			}
		}
		if nowMission == "" {
			for _, ph := range rm.Missions {
				if ph.Status == "next" {
					nowMission = "(next) " + ph.Title
					campaign = ph.Campaign
					break
				}
			}
		}
		if nowMission == "" {
			nowMission = "no current Mission"
		}
		fmt.Printf("%s — working on: %s\n", name, nowMission)
		if campaign != "" {
			fmt.Printf("  Campaign: %s\n", campaign)
		}
		fmt.Println()
		return
	}
}

func cmdMessageHistory(cmd *cobra.Command, args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: board --history accepts at most one project")
		return 2
	}
	for _, flag := range []string{"unread", "mark-read"} {
		if b, _ := cmd.Flags().GetBool(flag); b {
			fmt.Fprintln(os.Stderr, "commandem: history is read-only; --"+flag+" is unavailable")
			return 2
		}
	}
	o := messagehistory.Options{}
	o.Limit, _ = cmd.Flags().GetInt("n")
	o.Source, _ = cmd.Flags().GetString("source")
	o.Outcome, _ = cmd.Flags().GetString("outcome")
	o.Lane, _ = cmd.Flags().GetString("lane")
	o.Bodies, _ = cmd.Flags().GetBool("include-bodies")
	rawPrivacy, _ := cmd.Flags().GetString("history-privacy")
	mode, err := privacy.ParseMode(rawPrivacy)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	o.Privacy = mode
	if len(args) == 1 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		o.Project = p.Name
	} else {
		o.Members = workspace.MemberNames()
	}
	r, err := messagehistory.Build(support.Dir(), o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: history JSON:", err)
			return 1
		}
		return 0
	}
	fmt.Printf("Messaging history: %d rows (%d omitted). %s\n", len(r.Entries), r.Omitted, r.Privacy)
	for _, e := range r.Entries {
		fmt.Printf("%s  %s  %s  %s -> %s  [%s]\n", e.At, e.Source, e.Stage, e.From, e.To, e.ID)
		fmt.Println("  " + e.Summary + "; link: " + e.LinkStatus)
		if e.Body != "" {
			fmt.Println("  " + e.Body)
		}
	}
	for _, c := range r.Coverage {
		fmt.Printf("%s: %d read, %d invalid, %d duplicate; unavailable=%t; truncated=%t; %s\n", c.Source, c.Records, c.Invalid, c.Duplicates, c.Unavailable, c.Truncated, c.Retention)
	}
	for _, limit := range r.Limits {
		fmt.Println("Limit: " + limit)
	}
	return 0
}
