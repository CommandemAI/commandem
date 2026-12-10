package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/claudetranscript"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// squadronMessages prints one member's merged message view: the squadron
// record, announce notes and the member's redacted transcript. A thin shell
// over squadron.MemberMessages.
func squadronMessages(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 0 {
		return squadronUsage("--limit must not be negative")
	}
	pattern, id := squadronSplit(rest)
	if id == "" {
		return squadronUsage("usage: commandem squadron messages <project> <squadron-id> --as <member> [--json] [--limit N]")
	}
	member, _ := cmd.Flags().GetString("as")
	if strings.TrimSpace(member) == "" {
		return squadronUsage("squadron messages requires --as <member>")
	}
	sq, code := squadronResolveRef(cmd, id)
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	m := sq.Member(member)
	if m == nil {
		return squadronErr(fmt.Errorf("squadron %s has no member %q", sq.ID, member))
	}
	lanes := squadronMemberLedgerLanes(*m)
	in := squadron.MessagesInput{Limit: limit}
	for _, lane := range lanes {
		if lane.Mode != nil && squadronPrivateLaneMode(*lane.Mode) {
			in.Private = true
		}
	}
	if !in.Private {
		in.Brief = squadronMemberBrief(*m)
		in.Notes = squadronMemberNotes(sq.Project, *m, lanes)
		in.Transcript = squadronMemberTranscript(sq, *m)
	}
	res, err := sq.MemberMessages(member, in)
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		return emitJSON(res)
	}
	if res.Reason != "" {
		fmt.Printf("%s: no messages shown (%s)\n", member, res.Reason)
		return 0
	}
	for _, msg := range res.Messages {
		label := msg.Kind
		if msg.Tool != "" {
			label += " " + msg.Tool
		}
		text := strings.ReplaceAll(msg.Text, "\n", " ")
		if msg.Truncated {
			text += " [truncated]"
		}
		fmt.Printf("%s  %-11s  %s\n", msg.At.Local().Format("2006-01-02 15:04:05"), label, text)
	}
	return 0
}

// squadronPrivateLaneMode says whether a lane ledger mode is a private chat.
func squadronPrivateLaneMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "private", "incognito", "strict":
		return true
	}
	return false
}

func squadronMemberLedgerLanes(m squadron.Member) []chatlanes.Entry {
	var out []chatlanes.Entry
	for _, lane := range squadronLedgerLanes() {
		switch {
		case lane.Address != nil && m.ChatAddress != "" && *lane.Address == m.ChatAddress:
		case lane.SessionID != nil && m.SessionID != "" && *lane.SessionID == m.SessionID:
		default:
			continue
		}
		out = append(out, lane)
	}
	return out
}

func squadronMemberBrief(m squadron.Member) string {
	if m.BriefID == "" {
		return ""
	}
	stored, err := ordersStore().Load(m.BriefID)
	if err != nil || stored == nil {
		return ""
	}
	return stored.Text
}

func squadronMemberNotes(project string, m squadron.Member, lanes []chatlanes.Entry) []squadron.NoteRow {
	ids := map[string]bool{}
	add := func(v string) {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			ids[v] = true
		}
	}
	add(m.ID)
	add(m.ChatAddress)
	add(m.LaneKey)
	for _, lane := range lanes {
		if lane.Address != nil {
			add(*lane.Address)
		}
		add(lane.LaneName)
		for _, n := range lane.Names {
			add(n)
		}
	}
	match := func(v string) bool {
		v = strings.ToLower(strings.TrimSpace(v))
		return v != "" && (ids[v] || ids[strings.SplitN(v, "@", 2)[0]])
	}
	receipts, _ := announce.ListReceipts(0)
	var out []squadron.NoteRow
	for _, r := range receipts {
		in, from := match(r.To), match(r.From)
		if !in && !from {
			continue
		}
		out = append(out, squadron.NoteRow{
			At: r.ResolvedAt, From: r.From, To: r.To, Text: announce.ReceiptSummary(r), Inbound: in && !from,
		})
	}
	return out
}

// squadronMemberTranscript reads the member's Claude session when one is
// recorded and found; any other lane has no transcript here.
func squadronMemberTranscript(sq *squadron.Squadron, m squadron.Member) []claudetranscript.Message {
	if m.SessionID == "" || (m.Agent != "" && !strings.EqualFold(m.Agent, "claude")) {
		return nil
	}
	dirs := []string{m.WorkbenchDir}
	if cfg, _ := resolveConfig(sq.Project); cfg != nil {
		dirs = append(dirs, cfg.WorkingDir)
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		path, ok := claude.SessionPath(filepath.Clean(dir), m.SessionID)
		if !ok {
			// Claude names the session folder after its resolved cwd, but a
			// member joined by a symlinked path (macOS /var, /tmp) keeps that
			// path as recorded.
			real, err := filepath.EvalSymlinks(dir)
			if err != nil || real == filepath.Clean(dir) {
				continue
			}
			if path, ok = claude.SessionPath(real, m.SessionID); !ok {
				continue
			}
		}
		snap, err := claudetranscript.Read(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not read the member transcript: %v\n", err)
			return nil
		}
		return snap.Messages
	}
	return nil
}
