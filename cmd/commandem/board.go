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
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workspace"
)

func cmdTell(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, `commandem: usage: commandem tell <project|all> "<message>"`)
		return 2
	}
	to := args[0]
	body := strings.Join(args[1:], " ")
	kind, _ := cmd.Flags().GetString("kind")
	from, _ := cmd.Flags().GetString("from")

	if !board.ValidKind(kind) {
		fmt.Fprintln(os.Stderr, "commandem: --kind must be note|handoff|status.")
		return 2
	}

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
	// else the project the cwd sits in, else the owner ("").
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

	if strings.EqualFold(toName, fromName) && toName != board.ToAll {
		fmt.Fprintln(os.Stderr, "commandem: a project can't post to itself.")
		return 2
	}

	s, err := board.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	m, err := s.Post(board.Message{From: fromName, To: toName, Kind: kind, Body: body})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	who := fromName
	if who == "" {
		who = "you"
	}
	fmt.Printf("Posted %s from %s to %s.\n", m.Kind, who, toName)
	return 0
}

func cmdBoard(cmd *cobra.Command, args []string) int {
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
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}

	if scope != "" {
		printWorkContext(scope)
	}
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
	cwd = filepath.Clean(cwd)
	configs, err := registry.Load()
	if err != nil {
		return ""
	}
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
