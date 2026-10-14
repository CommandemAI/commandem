package campaign

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)

func TestNewIDFormatAndIsID(t *testing.T) {
	id := NewID()
	if !IsID(id) {
		t.Fatalf("NewID() = %q does not match IsID", id)
	}
	if !strings.HasPrefix(id, "camp-") {
		t.Fatalf("NewID() = %q, want camp- prefix", id)
	}
	for _, bad := range []string{"", "camp-", "sw-1234567890-abcdef012345", "camp-1234567890-xyz", "../escape", "camp-1234567890-abcdef012345/../x"} {
		if IsID(bad) {
			t.Fatalf("IsID(%q) = true, want false", bad)
		}
	}
}

func TestNewSeedsDraftWithCreatedEvent(t *testing.T) {
	c := New("w42", "2026-W42", t0)
	if c.Status != StatusDraft {
		t.Fatalf("New() status = %s, want draft", c.Status)
	}
	if c.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("New() schema = %d, want %d", c.SchemaVersion, CurrentSchemaVersion)
	}
	if len(c.Events) != 1 || c.Events[0].Kind != EventCreated || c.Events[0].Actor != "owner" {
		t.Fatalf("New() events = %+v, want one EventCreated by owner", c.Events)
	}
}

func TestValidateRefusesStructuralOverflow(t *testing.T) {
	c := New("big", "2026-W42", t0)
	for i := 0; i < MaxGroups+1; i++ {
		c.Groups = append(c.Groups, Group{Index: i})
	}
	if err := c.Validate(); !errors.Is(err, ErrTooManyGroups) {
		t.Fatalf("Validate() err = %v, want ErrTooManyGroups", err)
	}
}

func TestValidateRefusesTooManyLanes(t *testing.T) {
	c := New("big", "2026-W42", t0)
	var lanes []Lane
	for i := 0; i < MaxLanesTotal+1; i++ {
		lanes = append(lanes, Lane{ID: fmt.Sprintf("g0-l%d", i), Project: "p", MissionRef: "p@m-0000000a", State: LanePlanned})
	}
	c.Groups = []Group{{Index: 0, Lanes: lanes}}
	if err := c.Validate(); !errors.Is(err, ErrTooManyLanes) {
		t.Fatalf("Validate() err = %v, want ErrTooManyLanes", err)
	}
}

func TestValidateRefusesDuplicateLaneID(t *testing.T) {
	c := New("dup", "2026-W42", t0)
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{ID: "g0-l1", Project: "a", MissionRef: "a@m-0000000a", State: LanePlanned}}},
		{Index: 1, Lanes: []Lane{{ID: "g0-l1", Project: "b", MissionRef: "b@m-0000000b", State: LanePlanned}}},
	}
	if err := c.Validate(); !errors.Is(err, ErrDuplicateLane) {
		t.Fatalf("Validate() err = %v, want ErrDuplicateLane", err)
	}
}

func TestValidateAcceptsAWellFormedRecord(t *testing.T) {
	c := New("ok", "2026-W42", t0)
	c.Groups = []Group{{Index: 0, Lanes: []Lane{{ID: "g0-l1", Project: "a", MissionRef: "a@m-0000000a", State: LanePlanned}}}}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate() of a well-formed record = %v, want nil", err)
	}
}

func TestBoundTruncatesNameAndCapsEvents(t *testing.T) {
	c := New(strings.Repeat("x", MaxNameBytes+100), "2026-W42", t0)
	for i := 0; i < MaxEvents+10; i++ {
		c.AppendEvent(Event{At: t0, Kind: EventPaused, Actor: "owner"})
	}
	c.Bound()
	if len(c.Name) > MaxNameBytes {
		t.Fatalf("Bound() left Name at %d bytes, want <= %d", len(c.Name), MaxNameBytes)
	}
	if !strings.HasSuffix(c.Name, TruncationMarker) {
		t.Fatalf("Bound() truncated Name without the truncation marker: %q", c.Name[len(c.Name)-30:])
	}
	if len(c.Events) != MaxEvents {
		t.Fatalf("events after overflow = %d, want %d (capped)", len(c.Events), MaxEvents)
	}
	if c.DroppedEvents == 0 {
		t.Fatal("DroppedEvents = 0, want > 0 after appending past MaxEvents")
	}
}

func TestLaneCount(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{ID: "g0-l1"}, {ID: "g0-l2"}}},
		{Index: 1, Lanes: []Lane{{ID: "g1-l1"}}},
	}
	if got := c.LaneCount(); got != 3 {
		t.Fatalf("LaneCount() = %d, want 3", got)
	}
}
