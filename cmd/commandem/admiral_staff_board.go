package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/store"
)

const admiralStaffBoardTitle = "the Admiral's staff"

func admiralStaffRegisteredLane(binding announce.NameBinding, lane *chatlanes.Entry) bool {
	return lane != nil && lane.Project != nil && lane.PreferenceKey != nil &&
		*lane.Project == binding.Project && *lane.PreferenceKey == binding.PreferenceKey
}

func admitAdmiralStaffCreator(binding announce.NameBinding, caller *chatlanes.Entry, terminal bool) error {
	if binding.Name != admiralRegisteredName || binding.AliasFor != "" || strings.TrimSpace(binding.Project) == "" ||
		binding.PreferenceKey != binding.Project+admiralPanelKeySuffix {
		return fmt.Errorf("the Admiral's canonical panel must be registered")
	}
	if caller != nil {
		if !admiralStaffRegisteredLane(binding, caller) {
			return fmt.Errorf("staff board creation requires the registered Admiral lane or the owner terminal")
		}
	} else if !terminal {
		return fmt.Errorf("staff board creation requires the registered Admiral lane or the owner terminal")
	}
	return nil
}

func newAdmiralStaffBoard(binding announce.NameBinding, target chatlanes.Entry, now time.Time) (*squadron.Squadron, error) {
	if !admiralStaffRegisteredLane(binding, &target) {
		return nil, fmt.Errorf("the registered Admiral lane is unavailable")
	}
	address, sessionID := "", ""
	if target.Address != nil {
		address = *target.Address
	}
	if target.SessionID != nil {
		sessionID = *target.SessionID
	}
	sq := squadron.New(admiralStaffBoardTitle, binding.Project, now)
	sq.Standing = true
	sq.Coordinator = admiralRegisteredName
	sq.OriginChat = address
	sq.OriginChatTab = binding.PreferenceKey
	sq.AddEvent(now, squadron.EventCreated, sq.Coordinator, sq.Title)
	if _, err := sq.Join(squadron.JoinInput{
		ID: sq.Coordinator, Role: "coordinator", ChatAddress: address, SessionID: sessionID,
	}, now); err != nil {
		return nil, err
	}
	if err := sq.BindCoordinator(sq.Coordinator, laneid.NormalizeKey(binding.PreferenceKey), now); err != nil {
		return nil, err
	}
	return sq, nil
}

// createAdmiralStaffBoard assembles the coordinator member and verified
// binding before a single create. It never enrolls the standing staff roles
// as live lanes. There is no command or automatic caller for this draft.
func createAdmiralStaffBoard() (*squadron.Squadron, error) {
	root, err := admiralStaffSupportRoot()
	if err != nil {
		return nil, err
	}
	ledger := filepath.Join(root, "chat_processes.json")
	binding, err := announce.LookupNameAt(filepath.Join(root, "announce_names.json"), admiralRegisteredName)
	if err != nil {
		return nil, fmt.Errorf("the Admiral's canonical panel must be registered")
	}
	caller, err := laneid.ObservedCallerLane(ledger)
	if err != nil {
		return nil, err
	}
	_, agentRun := os.LookupEnv("COMMANDEM_AGENT_RUN")
	terminal := !agentRun && os.Getenv("COMMANDEM_PLUGIN") == "" && !laneid.Caller().Resolved()
	if err := admitAdmiralStaffCreator(binding, caller, terminal); err != nil {
		return nil, err
	}
	snapshot, err := chatlanes.Read(ledger)
	if err != nil || snapshot.SourceStatus != chatlanes.SourceAvailable || len(snapshot.Warnings) != 0 {
		return nil, fmt.Errorf("chat lane ledger is unavailable or incomplete")
	}
	resolved, unique := laneid.ResolveKey(binding.PreferenceKey, snapshot.Lanes, admiralProcessMatches)
	if !unique || !admiralStaffRegisteredLane(binding, &resolved) {
		return nil, fmt.Errorf("the registered Admiral lane must be uniquely live before creating its board")
	}
	if caller != nil && (caller.PID == nil || resolved.PID == nil || *caller.PID != *resolved.PID ||
		caller.Lstart == nil || resolved.Lstart == nil || *caller.Lstart != *resolved.Lstart) {
		return nil, fmt.Errorf("the registered Admiral lane changed during authority verification")
	}
	sq, err := newAdmiralStaffBoard(binding, resolved, time.Now())
	if err != nil {
		return nil, err
	}
	return storeAdmiralStaffBoard(squadron.OpenAt(filepath.Join(root, "squadrons")), sq)
}

func admiralStaffSupportRoot() (string, error) {
	account, err := user.Current()
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return "", fmt.Errorf("could not identify the local account for staff authority")
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(account.HomeDir, "Library", "Application Support", "commandem"), nil
	case "linux":
		return filepath.Join(account.HomeDir, ".local", "share", "commandem"), nil
	default:
		return "", fmt.Errorf("staff authority requires verifiable process ancestry")
	}
}

func storeAdmiralStaffBoard(st *squadron.Store, candidate *squadron.Squadron) (*squadron.Squadron, error) {
	unlock, err := store.Lock(filepath.Join(st.Dir(), "admiral-staff"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	boards, skipped, err := st.ListReadOnly()
	if err != nil || skipped != 0 {
		return nil, fmt.Errorf("could not verify existing staff boards")
	}
	var existing *squadron.Squadron
	for _, board := range boards {
		if board.Closed() || !board.Standing || board.Project != candidate.Project {
			continue
		}
		if existing != nil || board.CoordinatorBinding == nil ||
			*board.CoordinatorBinding != *candidate.CoordinatorBinding ||
			board.OriginChatTab != candidate.OriginChatTab {
			return nil, fmt.Errorf("conflicting standing board requires owner review")
		}
		existing = board
	}
	if existing != nil {
		return existing, nil
	}
	if err := st.Create(candidate); err != nil {
		return nil, err
	}
	return candidate, nil
}
