package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/stafflaunch"
)

const staffLaunchLifetime = 5 * time.Minute

func admiralStaffStart(ctx context.Context, args []string, jsonOut bool) int {
	if len(args) != 2 || args[0] != "start" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem admiral staff start <role>")
		return 2
	}
	role := squadron.StaffSeat(args[1])
	if !role.Valid() {
		fmt.Fprintln(os.Stderr, "commandem: unknown staff role; choose auditor, researcher, diagnostician, release-watch, or fleet-watch")
		return 2
	}
	if runtime.GOOS != "darwin" {
		fmt.Fprintln(os.Stderr, "commandem: staff chat launch requires the Commandem macOS app")
		return 1
	}
	root, err := admiralStaffSupportRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	board, err := createAdmiralStaffBoardAt(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	intents := stafflaunch.New(filepath.Join(root, "orchestration", "staff", "launch-intents"))
	intent, err := requestStaffLaunch(board, role, intents, time.Now(), func(target string) error {
		return exec.CommandContext(ctx, "/usr/bin/open", "-g", target).Run()
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"admiral_staff_launch": map[string]string{"intent_id": intent.ID, "role": string(role)}})
	}
	fmt.Printf("Requested the %s staff chat (%s).\n", role, intent.ID)
	return 0
}

// requestStaffLaunch receives the board returned by the trusted authority path.
// The URL is a pointer to the intent and carries no authority of its own.
func requestStaffLaunch(board *squadron.Squadron, role squadron.StaffSeat, intents stafflaunch.Store, now time.Time, open func(string) error) (stafflaunch.Intent, error) {
	intent, err := intents.Create(stafflaunch.Spec{
		BoardID: board.ID, Role: role, Project: board.Project,
		ExpectedPriorLaneKey: board.StaffSeatLanes[role],
		AuthorizingLaneKey:   board.OriginChatTab,
	}, now, now.Add(staffLaunchLifetime))
	if err != nil {
		return stafflaunch.Intent{}, fmt.Errorf("could not record staff launch intent: %w", err)
	}
	target := url.URL{Scheme: "commandem", Host: "staff", Path: "/launch", RawQuery: url.Values{"intent": {intent.ID}}.Encode()}
	if err := open(target.String()); err != nil {
		return intent, fmt.Errorf("could not hand off staff launch %s to the Commandem app: %w", intent.ID, err)
	}
	return intent, nil
}
