package main

import (
	"errors"
	"os/user"
	"path/filepath"
	"runtime"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// checkStaffBuildAdmission pins both records to the OS account's normal
// support root. A caller-selected HOME or support override cannot hide staff
// membership. This policy is scoped to the supported ancestry platforms.
func checkStaffBuildAdmission() error {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil
	}
	account, err := user.Current()
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return errors.New("could not resolve the local account for build admission")
	}
	root := filepath.Join(account.HomeDir, ".local", "share", "commandem")
	if runtime.GOOS == "darwin" {
		root = filepath.Join(account.HomeDir, "Library", "Application Support", "commandem")
	}
	return checkStandingBuildAdmission(root, func(ledger string) string {
		caller, ok := laneid.AuthenticatedCallerAt(ledger)
		if !ok {
			return ""
		}
		return caller.LaneKey
	})
}

func checkStandingBuildAdmission(root string, callerLane func(string) string) error {
	key := callerLane(filepath.Join(root, "chat_processes.json"))
	if key == "" {
		return nil
	}
	boards, skipped, err := squadron.OpenAt(filepath.Join(root, "squadrons")).ListReadOnly()
	if err != nil || skipped != 0 {
		return errors.New("could not confirm standing squadron build admission")
	}
	for _, board := range boards {
		if !board.Standing || board.Closed() {
			continue
		}
		for _, rawKey := range board.StaffSeatLanes {
			if laneid.NormalizeKey(rawKey) == key {
				return errors.New("standing squadron staff cannot take build slots or workbenches; ask the coordinator")
			}
		}
		for memberID, trustedKey := range board.TrustedMemberLanes {
			if trustedKey != key {
				continue
			}
			member := board.Member(memberID)
			if member == nil || !member.Live() || board.CurrentCoordinator() != memberID {
				// A non-staff member (builder, reviewer) may build: the refusal
				// above covers staff seats only.
				continue
			}
			binding := board.CoordinatorBinding
			if binding != nil && binding.MemberID == memberID && binding.LaneKey == key {
				continue
			}
			// An advisory coordinator label with no verified binding is not
			// the coordinator.
			return errors.New("standing squadron staff cannot take build slots or workbenches; ask the coordinator")
		}
	}
	return nil
}
