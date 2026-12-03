package main

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/stafflaunch"
)

func TestAdmiralStaffLaunchWritesIntentBeforeOpening(t *testing.T) {
	board := squadron.New("Staff fixture", "Fixture", time.Now())
	board.Standing = true
	board.OriginChatTab = "Fixture\x01admiral"
	board.StaffSeatLanes = map[squadron.StaffSeat]string{squadron.StaffAuditor: "Fixture\x01staff-auditor-old"}
	dir := filepath.Join(t.TempDir(), "launch-intents")
	intents := stafflaunch.New(dir)
	now := time.Now().UTC()
	opened := 0
	intent, err := requestStaffLaunch(board, squadron.StaffAuditor, intents, now, func(target string) error {
		opened++
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		if u.Scheme != "commandem" || u.Host != "staff" || u.Path != "/launch" || len(u.Query()) != 1 {
			t.Fatalf("unexpected launch URL: %s", target)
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
