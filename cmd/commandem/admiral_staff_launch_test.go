package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/stafflaunch"
)

func TestAdmiralStaffLaunchWritesIntentBeforeOpening(t *testing.T) {
	enableStaffLaunch(t)
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private staff launch intent requires descriptor-relative filesystem operations")
	}
	board := squadron.New("Staff fixture", "Fixture", time.Now())
	board.Standing = true
	board.OriginChatTab = "Fixture\x01admiral"
	board.StaffSeatLanes = map[squadron.StaffSeat]string{squadron.StaffAuditor: "Fixture\x01staff-auditor-old"}
	root := t.TempDir()
	dir := filepath.Join(root, "orchestration", "staff", "launch-intents")
	intents := stafflaunch.New(root)
	now := time.Now().UTC()
	opened := 0
	intent, err := requestStaffLaunch(board, squadron.StaffAuditor, intents, now, func(name string, args ...string) error {
		opened++
		if name != "/usr/bin/open" || len(args) != 4 ||
			!slices.Equal(args[:3], []string{"-g", "-b", "com.scarcrux.commandem.menubar"}) {
			t.Fatalf("staff opener = %q %q, want the Commandem bundle without focusing it", name, args)
		}
		u, err := url.Parse(args[3])
		if err != nil {
			t.Fatal(err)
		}
		if u.Scheme != "commandem" || u.Host != "staff" || u.Path != "/launch" || len(u.Query()) != 1 {
			t.Fatalf("unexpected launch URL: %s", u)
		}
		id := u.Query().Get("intent")
		record, err := intents.Read(id, now)
		if err != nil {
			t.Fatalf("open called before a readable intent existed: %v", err)
		}
		if record.BoardID != board.ID || record.Role != squadron.StaffAuditor ||
			record.AuthorizingLaneKey != board.OriginChatTab || record.ExpectedPriorLaneKey != board.StaffSeatLanes[squadron.StaffAuditor] ||
			record.ExpectedLaneKey != board.Project+"\x01staff-auditor-"+id || !record.ExpiresAt.Equal(now.Add(5*time.Minute)) {
			t.Fatalf("unexpected launch intent: %+v", record)
		}
		info, err := os.Stat(filepath.Join(dir, id+".json"))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("expected private intent file: %v", err)
		}
		return nil
	})
	if err != nil || opened != 1 || intent.ID == "" {
		t.Fatalf("launch handoff = %d opens, %v", opened, err)
	}
}

func TestAdmiralStaffLaunchConsumesIntentWhenOpenFails(t *testing.T) {
	enableStaffLaunch(t)
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private staff launch intent requires descriptor-relative filesystem operations")
	}
	board := squadron.New("Staff fixture", "Fixture", time.Now())
	board.Standing = true
	board.OriginChatTab = "Fixture\x01admiral"
	intents := stafflaunch.New(t.TempDir())
	now := time.Now().UTC()
	openErr := errors.New("fixture opener error")
	var openedID string
	_, err := requestStaffLaunch(board, squadron.StaffAuditor, intents, now, func(_ string, args ...string) error {
		target, err := url.Parse(args[len(args)-1])
		if err != nil {
			t.Fatal(err)
		}
		openedID = target.Query().Get("intent")
		if _, err := intents.Read(openedID, now); err != nil {
			t.Fatalf("intent unavailable at handoff: %v", err)
		}
		return openErr
	})
	if !errors.Is(err, openErr) || openedID == "" {
		t.Fatalf("launch error = %v, opened intent = %q", err, openedID)
	}
	if _, err := intents.Read(openedID, now); !errors.Is(err, stafflaunch.ErrUnavailable) {
		t.Fatalf("failed handoff intent is still usable or cleanup was unverified: %v", err)
	}
}

// enableStaffLaunch turns the verb on for the tests of the mechanism itself.
func enableStaffLaunch(t *testing.T) {
	t.Helper()
	staffLaunchAvailable = true
	t.Cleanup(func() { staffLaunchAvailable = false })
}

// The app cannot start a seat chat yet (its starter always declines), so the
// verb must refuse before it records an intent or opens the app.
func TestAdmiralStaffLaunchIsRefusedBeforeAnyIntentOrOpen(t *testing.T) {
	board := squadron.New("Staff fixture", "Fixture", time.Now())
	board.Standing = true
	board.OriginChatTab = "Fixture\x01admiral"
	root := t.TempDir()
	opened := 0
	_, err := requestStaffLaunch(board, squadron.StaffAuditor, stafflaunch.New(root), time.Now().UTC(), func(string, ...string) error {
		opened++
		return nil
	})
	if err == nil || opened != 0 {
		t.Fatalf("launch must be refused without opening the app: err=%v opens=%d", err, opened)
	}
	if _, statErr := os.Stat(filepath.Join(root, "orchestration", "staff", "launch-intents")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("a refused launch must write no intent directory or file: %v", statErr)
	}
}
