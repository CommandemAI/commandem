package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/stafflaunch"
)

const staffLaunchBundleID = "com.scarcrux.commandem.menubar"

// staffLaunchAvailable is false while the app's seat starter is unwired
// (menubar UnwiredStaffSeatStarter always declines). The verb then refuses
// before it writes a board or an intent or opens the app, instead of
// reporting a request nothing can serve. Flip it when a real starter lands.
var staffLaunchAvailable = false

var errStaffLaunchUnavailable = errors.New("staff chat launch is not available in this build")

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
	if !staffLaunchAvailable {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", errStaffLaunchUnavailable)
		return 1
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
	intents := stafflaunch.New(root)
	intent, err := requestStaffLaunch(board, role, intents, time.Now(), func(name string, args ...string) error {
		return exec.CommandContext(ctx, name, args...).Run()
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
func requestStaffLaunch(board *squadron.Squadron, role squadron.StaffSeat, intents stafflaunch.Store, now time.Time, open func(string, ...string) error) (stafflaunch.Intent, error) {
	if !staffLaunchAvailable {
		return stafflaunch.Intent{}, errStaffLaunchUnavailable
	}
	intent, err := intents.Create(stafflaunch.Spec{
		BoardID: board.ID, Role: role, Project: board.Project,
		ExpectedPriorLaneKey: board.StaffSeatLanes[role],
		AuthorizingLaneKey:   board.OriginChatTab,
	}, now, now.Add(stafflaunch.MaxLifetime))
	if err != nil {
		return stafflaunch.Intent{}, fmt.Errorf("could not record staff launch intent: %w", err)
	}
	target := url.URL{Scheme: "commandem", Host: "staff", Path: "/launch", RawQuery: url.Values{"intent": {intent.ID}}.Encode()}
	if err := open("/usr/bin/open", "-g", "-b", staffLaunchBundleID, target.String()); err != nil {
		handoff := fmt.Errorf("could not hand off staff launch %s to the Commandem app: %w", intent.ID, err)
		if revokeErr := intents.Consume(intent, now); revokeErr != nil && !errors.Is(revokeErr, stafflaunch.ErrUnavailable) {
			return intent, errors.Join(handoff, fmt.Errorf("could not revoke staff launch intent: %w", revokeErr))
		}
		return intent, handoff
	}
	return intent, nil
}
