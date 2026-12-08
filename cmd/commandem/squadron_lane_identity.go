package main

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// A legacy address identifies a key only when exactly one ledger row agrees
// with the recorded address and, when available, the recorded session.
func squadronLegacyLaneKey(lanes []chatlanes.Entry, member squadron.Member, project string) string {
	if member.ChatAddress == "" {
		return ""
	}
	var key string
	matches := 0
	for _, row := range lanes {
		if row.Address == nil || *row.Address != member.ChatAddress {
			continue
		}
		if member.SessionID != "" && (row.SessionID == nil || *row.SessionID != member.SessionID) {
			continue
		}
		matches++
		if row.PreferenceKey != nil && (project == "" || squadronLaneProjectMatches(project, row.Project)) {
			key = laneid.NormalizeKey(*row.PreferenceKey)
		}
	}
	if matches != 1 {
		return ""
	}
	return key
}

func squadronLedgerLanes() []chatlanes.Entry {
	snap, _ := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	return snap.Lanes
}

func squadronResolveProjectLane(project, key string) (chatlanes.Entry, error) {
	lane, ok := laneid.ResolveLiveLaneKey(key)
	if !ok {
		return chatlanes.Entry{}, fmt.Errorf("lane key %q has no unique verified live address", key)
	}
	if !squadronLaneProjectMatches(project, lane.Project) {
		return chatlanes.Entry{}, fmt.Errorf("lane key %q belongs to another project or has no recorded project", key)
	}
	return lane, nil
}

func squadronLaneProjectMatches(project string, laneProject *string) bool {
	if laneProject == nil || *laneProject == "" {
		return false
	}
	if strings.EqualFold(*laneProject, project) {
		return true
	}
	base, _ := normalizeWorkbenchSender(*laneProject)
	return strings.EqualFold(base, project)
}

func squadronMigrateLaneKeys(s *squadron.Squadron) bool {
	changed := false
	var lanes []chatlanes.Entry
	loaded := false
	for i := range s.Members {
		m := &s.Members[i]
		if m.LaneKey != "" || m.ChatAddress == "" || m.InProcess {
			continue
		}
		if !loaded {
			lanes, loaded = squadronLedgerLanes(), true
		}
		if key := squadronLegacyLaneKey(lanes, *m, s.Project); key != "" {
			m.LaneKey, changed = key, true
		}
	}
	return changed
}

func squadronLaneView(view squadron.View) squadron.View {
	for i := range view.Members {
		member := &view.Members[i]
		if member.LaneKey == "" && member.ChatAddress != "" && !member.InProcess {
			if member.Why != "" {
				member.Why += "; "
			}
			member.Why += "legacy lane key unresolved"
		}
	}
	return view
}

func squadronJoinLane(cmd *cobra.Command, board *squadron.Squadron, in *squadron.JoinInput) error {
	flags := cmd.Flags()
	caller := verifiedSquadronLaneKey()
	raw, _ := flags.GetString("lane-key")
	key := laneid.NormalizeKey(raw)
	if !flags.Changed("lane-key") {
		if flags.Changed("chat-address") && (caller == "" || in.ChatAddress != strings.TrimSpace(laneid.Caller().Address)) {
			return fmt.Errorf("joining another chat lane requires --as and --lane-key")
		}
		if member := board.Member(in.ID); member != nil && member.LaneKey != "" && member.LaneKey != caller {
			return fmt.Errorf("member %q belongs to lane key %q", in.ID, member.LaneKey)
		}
		if caller != "" {
			for _, member := range board.Members {
				if member.ID != in.ID && member.LaneKey == caller && !in.InProcess {
					return fmt.Errorf("lane key %q is already enrolled as %q; joining another lane requires --as and its --lane-key", caller, member.ID)
				}
			}
		}
		if caller != "" {
			lane, err := squadronResolveProjectLane(board.Project, caller)
			if err != nil {
				return err
			}
			in.ChatAddress, in.SessionID = *lane.Address, ""
			if lane.SessionID != nil {
				in.SessionID = *lane.SessionID
			}
		}
		in.LaneKey = caller
		return nil
	}
	if !flags.Changed("as") || key == "" {
		return fmt.Errorf("--lane-key enrollment requires --as and a non-empty key")
	}
	if caller == "" || caller != board.VerifiedCoordinatorLaneKey() {
		return fmt.Errorf("enrolling another lane requires the verified coordinator")
	}
	if key == caller || flags.Changed("chat-address") || flags.Changed("session") {
		return fmt.Errorf("provide the other lane's key without an address or session")
	}
	if member := board.Member(in.ID); member != nil && member.LaneKey != key {
		return fmt.Errorf("member %q already exists with a different lane identity", in.ID)
	}
	for _, member := range board.Members {
		if member.ID != in.ID && member.LaneKey == key {
			return fmt.Errorf("lane key %q is already enrolled as %q", key, member.ID)
		}
	}
	lane, err := squadronResolveProjectLane(board.Project, key)
	if err != nil {
		return err
	}
	in.LaneKey, in.ChatAddress = key, *lane.Address
	// Defaults obtained from the caller belong to the coordinator, not to
	// the lane being enrolled.
	if !flags.Changed("dir") {
		in.Dir = ""
	}
	if !flags.Changed("account") {
		in.Account = ""
		if lane.Account != nil {
			in.Account = *lane.Account
		}
	}
	if !flags.Changed("agent") {
		in.Agent = ""
		if lane.Agent != nil {
			in.Agent = *lane.Agent
		}
	}
	if !flags.Changed("model") {
		in.Model = ""
	}
	in.SessionID = ""
	if lane.SessionID != nil {
		in.SessionID = *lane.SessionID
	}
	return nil
}
