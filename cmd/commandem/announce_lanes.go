package main

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/squadron"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanepark"
	"github.com/CommandemAI/commandem/internal/support"
)

// tryAnnounceInspection keeps inspection ahead of ordinary startup, which can
// migrate support state and load credentials. False stays on normal dispatch.
func tryAnnounceInspection(args []string) (bool, int) {
	potential := false
	for _, arg := range args {
		if arg == "--lanes" || strings.HasPrefix(arg, "--lanes=") ||
			arg == "--receipt" || strings.HasPrefix(arg, "--receipt=") {
			potential = true
			break
		}
	}
	if !potential {
		return false, 0
	}
	root := newRootCmd()
	announceCmd, _, err := root.Find([]string{"announce"})
	if err != nil {
		return false, 0
	}
	resolutionArgs, allWorkspaces := announceLanesResolutionArgs(args, announceCmd.Flags())
	cmd, remaining, err := root.Find(resolutionArgs)
	if err != nil || cmd.Name() != "announce" {
		return false, 0
	}
	if announceReceiptRequested(remaining, cmd.Flags()) {
		if allWorkspaces {
			fmt.Fprintln(os.Stderr, "commandem: announce --receipt accepts only --json and cannot use --all-workspaces.")
			return true, 2
		}
		cmd.InitDefaultHelpFlag()
		if err := cmd.ParseFlags(remaining); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem announce --receipt <id> [--json]")
			return true, 2
		}
		return true, cmdAnnounceReceipt(cmd, cmd.Flags().Args())
	}
	if !announceLanesRequested(remaining, cmd.Flags()) {
		return false, 0
	}
	if allWorkspaces {
		fmt.Fprintln(os.Stderr, "commandem: announce --lanes accepts only --json; incompatible flags: --all-workspaces; no note was staged.")
		return true, 2
	}
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(remaining); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: announce --lanes: invalid flags; only --json is accepted and no note was staged.")
		return true, 2
	}
	lanes, err := cmd.Flags().GetBool("lanes")
	if err != nil || !lanes {
		return false, 0
	}
	return true, cmdAnnounceLanes(cmd, cmd.Flags().Args())
}

// This classifier does not execute a command. Known value-taking flags own
// their next token; unknown flags cannot hide a subsequent read selector.
// A malformed selector always goes to strict refusal, even before later false.
func announceLanesRequested(args []string, flags *pflag.FlagSet) bool {
	selected, malformed := false, false
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			break
		}
		if strings.HasPrefix(token, "--") {
			name, value, hasValue := strings.Cut(token[2:], "=")
			if name == "lanes" {
				if !hasValue {
					selected = true
				} else if enabled, err := strconv.ParseBool(value); err == nil {
					selected = enabled
				} else {
					malformed = true
				}
				continue
			}
		}
		if announceLaneFlagConsumesNext(token, flags) && i+1 < len(args) {
			i++
		}
	}
	return selected || malformed
}

// The global workspace switch is stripped by ordinary startup. Resolve it
// without mutating the environment, then refuse it for a selected read mode.
func announceLanesResolutionArgs(args []string, flags *pflag.FlagSet) ([]string, bool) {
	resolved := make([]string, 0, len(args))
	allWorkspaces := false
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			resolved = append(resolved, args[i:]...)
			break
		}
		if token == "--all-workspaces" {
			allWorkspaces = true
			continue
		}
		resolved = append(resolved, token)
		if announceLaneFlagConsumesNext(token, flags) && i+1 < len(args) {
			i++
			resolved = append(resolved, args[i])
		}
	}
	return resolved, allWorkspaces
}

func announceLaneFlagConsumesNext(token string, flags *pflag.FlagSet) bool {
	if strings.HasPrefix(token, "--") {
		name, _, hasValue := strings.Cut(token[2:], "=")
		flag := flags.Lookup(name)
		return flag != nil && flag.NoOptDefVal == "" && !hasValue
	}
	if strings.HasPrefix(token, "-") {
		short := strings.TrimPrefix(token, "-")
		for j := 0; j < len(short); j++ {
			flag := flags.ShorthandLookup(short[j : j+1])
			if flag == nil {
				return false
			}
			if flag.NoOptDefVal == "" {
				return j == len(short)-1
			}
		}
	}
	return false
}

func cmdAnnounceLanes(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: announce --lanes takes no project or message; no note was staged.")
		return 2
	}
	incompatible := map[string]bool{}
	for _, flags := range []*pflag.FlagSet{cmd.Flags(), cmd.InheritedFlags(), cmd.PersistentFlags()} {
		flags.Visit(func(flag *pflag.Flag) {
			if flag.Name != "lanes" && flag.Name != "json" {
				incompatible["--"+flag.Name] = true
			}
		})
	}
	if len(incompatible) != 0 {
		names := make([]string, 0, len(incompatible))
		for name := range incompatible {
			names = append(names, name)
		}
		sort.Strings(names)
		fmt.Fprintf(os.Stderr, "commandem: announce --lanes accepts only --json; incompatible flags: %s; no note was staged.\n", strings.Join(names, ", "))
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	return showAnnounceLanes(jsonOut)
}

// announceLaneAlive says whether a ledger row's process still exists as the
// same process (pid plus start time, so a recycled pid is not a live lane).
// A variable so tests that use made-up pids can opt out.
var announceLaneAlive = realAnnounceLaneAlive

func realAnnounceLaneAlive(pid int64, lstart string) bool {
	return buildslot.ProcessAlive(int(pid), strings.Join(strings.Fields(lstart), " "))
}

// laneIsAlive checks one row's process. A row with no recorded pid is unknown
// (nil), never dead.
func laneIsAlive(lane chatlanes.Entry) *bool {
	if lane.PID == nil || *lane.PID <= 0 {
		return nil
	}
	start := ""
	if lane.Lstart != nil {
		start = *lane.Lstart
	}
	alive := announceLaneAlive(*lane.PID, start)
	return &alive
}

// markLaneLiveness stamps each row's `live` field on a copy for display. The
// rows themselves stay in the result: the startup read is read-only and other
// readers (and the stored ledger) must keep seeing every row. The count of
// rows whose process is gone is returned.
func markLaneLiveness(lanes []chatlanes.Entry) int {
	dead := 0
	for i := range lanes {
		lanes[i].Live = laneIsAlive(lanes[i])
		if lanes[i].Live != nil && !*lanes[i].Live {
			dead++
		}
	}
	return dead
}

// announceLaneProject reports a known project for a currently live exact lane.
// An unavailable ledger or unknown address leaves final routing to the watcher.
func announceLaneProject(address string) string {
	snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return ""
	}
	for _, lane := range snapshot.Lanes {
		if lane.Address == nil || normalizeAnnounceAddress(*lane.Address) != address || lane.Project == nil || *lane.Project == "" {
			continue
		}
		if live := laneIsAlive(lane); live != nil && *live {
			return *lane.Project
		}
	}
	return ""
}

func showAnnounceLanes(jsonOut bool) int {
	snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read chat lane ledger: invalid or unreadable source; no note was staged.")
		return 1
	}
	var prunedDead int
	prunedDead = markLaneLiveness(snapshot.Lanes)
	parks, parkErr := lanepark.Read(lanepark.Path())
	if parkErr != nil {
		snapshot.Limits = append(snapshot.Limits, "lane parks were not applied: "+parkErr.Error())
		parks = nil
	}
	namesStatus := attachAnnounceLaneNames(&snapshot)
	open := chatlanes.ReadOpenTabs(support.InspectionPath("chat_open_tabs"), time.Now())
	if bindings, nameErr := announce.ListNames(); nameErr == nil {
		for i := range open.Tabs {
			for _, binding := range bindings {
				if binding.AliasFor == "" && binding.Project == open.Tabs[i].Project && announce.SameLaneKey(binding.PreferenceKey, open.Tabs[i].PreferenceKey) {
					open.Tabs[i].Names = append(open.Tabs[i].Names, binding.Name)
				}
			}
			sort.Strings(open.Tabs[i].Names)
		}
	} else {
		open.Warnings = append(open.Warnings, "presence_names_unavailable")
	}
	parkRows := laneParkRows(snapshot.Lanes, parks, time.Now(), parkErr == nil)
	if jsonOut {
		return emitJSON(struct {
			chatlanes.Snapshot
			NamesSourceStatus    string              `json:"names_source_status"`
			OpenTabs             []chatlanes.OpenTab `json:"open_tabs"`
			OpenTabsSourceStatus string              `json:"open_tabs_source_status"`
			OpenTabsWarnings     []string            `json:"open_tabs_warnings"`
			LaneSquadrons        []laneSquadron      `json:"lane_squadrons"`
			LaneParks            []laneParkRow       `json:"lane_parks"`
			PrunedDeadLanes      int                 `json:"dead_lanes"`
		}{Snapshot: snapshot, NamesSourceStatus: namesStatus, OpenTabs: open.Tabs,
			OpenTabsSourceStatus: open.SourceStatus, OpenTabsWarnings: open.Warnings,
			LaneSquadrons:   laneSquadrons(snapshot.Lanes, squadron.OpenAt(support.InspectionPath("squadrons"))),
			LaneParks:       parkRows,
			PrunedDeadLanes: prunedDead})
	}
	fmt.Println("Chat lane ledger snapshot (not verified live).")
	fmt.Printf("Source status: %s\n", snapshot.SourceStatus)
	if prunedDead > 0 {
		fmt.Printf("%d ledger row(s) below are marked not live: their process is gone.\n", prunedDead)
	}
	fmt.Printf("Names source status: %s\n", namesStatus)
	if len(snapshot.Lanes) == 0 {
		if snapshot.SourceStatus == chatlanes.SourceMissing {
			fmt.Println("No ledger file is available; whether any chats are live is unknown.")
		} else {
			fmt.Println("No lane rows are recorded in this ledger snapshot.")
		}
	}
	for i, lane := range snapshot.Lanes {
		notLive := ""
		if lane.Live != nil && !*lane.Live {
			notLive = " NOT LIVE (process gone)"
		}
		fmt.Printf("Lane %d: project=%s agent=%s state=%s%s\n", i+1, announceLaneString(lane.Project), announceLaneString(lane.Agent), lane.State, notLive)
		fmt.Printf("  address=%s session_id=%s\n", announceLaneString(lane.Address), announceLaneString(lane.SessionID))
		fmt.Printf("  pid=%s lstart=%s ownerPid=%s ownerLstart=%s\n", announceLaneNumber(lane.PID), announceLaneString(lane.Lstart), announceLaneNumber(lane.OwnerPID), announceLaneString(lane.OwnerLstart))
		fmt.Printf("  preferenceKey=%s last_turn_end=%s\n", announceLaneString(lane.PreferenceKey), announceLaneString(lane.LastTurnEnd))
		if len(lane.Names) > 0 {
			fmt.Printf("  names=@%s\n", strings.Join(lane.Names, ", @"))
		}
		if lane.LaneName != "" {
			fmt.Printf("  lane=@%s\n", lane.LaneName)
		}
		if lane.Workbench {
			fmt.Printf("  workbench=%s\n", announceLaneText(lane.WorkbenchSlot))
		}
		if park, ok := lanepark.Match(parks, time.Now(), laneParkIDs(lane)...); ok {
			fmt.Printf("  parked until=%s condition=%s reason=%s\n", strconv.Quote(park.Until), strconv.Quote(park.Condition), strconv.Quote(park.Reason))
		}
		fmt.Printf("  preview=%s\n", announceLanePreview(lane.Preview))
	}
	fmt.Printf("Open-tab report source status: %s (reported mounts; publisher liveness not verified).\n", open.SourceStatus)
	for _, tab := range open.Tabs {
		fmt.Printf("Open tab: project=%s agent=%s state=\"open, chat not started\"\n", announceLaneText(tab.Project), announceLaneText(tab.Agent))
		fmt.Printf("  preferenceKey=%s observed_at=%s\n", announceLaneText(tab.PreferenceKey), tab.ObservedAt)
		if len(tab.Names) > 0 {
			fmt.Printf("  names=@%s\n", strings.Join(tab.Names, ", @"))
		}
	}
	for _, warning := range open.Warnings {
		fmt.Printf("Open-tab warning: %s\n", warning)
	}
	fmt.Println("Limit: Open-tab reports are time-bounded observations, not running processes or startup/delivery authorization.")
	if len(snapshot.Warnings) == 0 {
		fmt.Println("Warnings: none.")
	}
	for _, warning := range snapshot.Warnings {
		where := "source"
		if warning.Index != nil {
			where = fmt.Sprintf("source row index %d", *warning.Index)
		}
		fmt.Printf("Warning: %s field=%s code=%s\n", where, announceLaneText(warning.Field), announceLaneText(warning.Code))
	}
	for _, limit := range snapshot.Limits {
		fmt.Printf("Limit: %s\n", announceLaneText(limit))
	}
	return 0
}

func announceLaneNumber(value *int64) string {
	if value == nil {
		return "unknown"
	}
	return strconv.FormatInt(*value, 10)
}

func announceLaneString(value *string) string {
	if value == nil {
		return "unknown"
	}
	return strconv.Quote(announceLaneText(*value))
}

func announceLanePreview(value *string) string {
	if value == nil {
		return "unknown"
	}
	runes := []rune(announceLaneText(*value))
	if len(runes) > chatlanes.MaxPreviewRunes {
		runes = runes[:chatlanes.MaxPreviewRunes]
	}
	return string(runes)
}

func announceLaneText(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, value)
}

// laneParkRow is one ledger lane's park, joined at read time. The ledger
// file is not rewritten. active is false when the lane is not parked.
type laneParkRow struct {
	Address   string `json:"address,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Until     string `json:"until,omitempty"`
	Condition string `json:"condition,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Active    bool   `json:"active"`
}

func laneParkIDs(lane chatlanes.Entry) []string {
	ids := []string{laneParkPtr(lane.Address), laneParkPtr(lane.SessionID), lane.LaneName}
	ids = append(ids, lane.Names...)
	return ids
}

func laneParkPtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func laneParkRows(lanes []chatlanes.Entry, parks []lanepark.Park, now time.Time, applied bool) []laneParkRow {
	if !applied {
		return nil
	}
	rows := make([]laneParkRow, 0, len(lanes))
	for _, lane := range lanes {
		row := laneParkRow{Address: laneParkPtr(lane.Address), SessionID: laneParkPtr(lane.SessionID)}
		if park, ok := lanepark.Match(parks, now, laneParkIDs(lane)...); ok {
			row.Until, row.Condition, row.Reason, row.Active = park.Until, park.Condition, park.Reason, true
		}
		rows = append(rows, row)
	}
	return rows
}

// laneSquadron says which squadron a ledger lane belongs to and how it got
// there. enrolled_by is dispatch, fanout, manual, or none (outside any
// squadron). Additive to `announce --lanes --json`.
type laneSquadron struct {
	Address      string `json:"address,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	SquadronID   string `json:"squadron_id,omitempty"`
	SquadronName string `json:"squadron_name,omitempty"`
	EnrolledBy   string `json:"enrolled_by"`
}

func laneSquadrons(lanes []chatlanes.Entry, st *squadron.Store) []laneSquadron {
	all, _, _ := st.ListReadOnly()
	out := make([]laneSquadron, 0, len(lanes))
	for _, l := range lanes {
		row := laneSquadron{EnrolledBy: "none"}
		if l.Address != nil {
			row.Address = *l.Address
		}
		if l.SessionID != nil {
			row.SessionID = *l.SessionID
		}
	find:
		for _, sq := range all {
			if sq.Closed() {
				continue
			}
			for _, m := range sq.Members {
				if m.LeftAt != nil {
					continue
				}
				if (row.SessionID != "" && m.SessionID == row.SessionID) || (row.Address != "" && m.ChatAddress == row.Address) {
					row.SquadronID, row.SquadronName, row.EnrolledBy = sq.ID, sq.Title, m.EnrolledBy
					if row.EnrolledBy == "" {
						row.EnrolledBy = "manual"
					}
					break find
				}
			}
		}
		out = append(out, row)
	}
	return out
}
