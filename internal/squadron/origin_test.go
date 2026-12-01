package squadron

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRebindOriginRecordsPreviousAndNewRoutes(t *testing.T) {
	now := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	s := New("Board", "Project", now)
	s.OriginChat, s.OriginChatTab = "old-live-address", "Project\x01tab:1"
	store := OpenAt(t.TempDir())
	if err := store.Create(s); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(s.ID, func(current *Squadron) error {
		return current.RebindOrigin("Project\x01tab:2", "Build chat", "", now)
	}); err != nil {
		t.Fatal(err)
	}
	current, err := store.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	view := Derive(current, now, Deps{})
	if view.OriginChatTab != "Project\x01tab:2" || view.OriginChat != "" || len(view.Events) != 1 {
		t.Fatalf("origin view = %+v", view)
	}
	ev := view.Events[0]
	if ev.Kind != EventOriginChatMove || ev.Seq == 0 || ev.OriginMove == nil ||
		ev.OriginMove.FromAddress != "old-live-address" || ev.OriginMove.FromTab != "Project\x01tab:1" ||
		ev.OriginMove.ToTab != "Project\x01tab:2" || ev.OriginMove.ToLabel != "Build chat" {
		t.Fatalf("move event = %+v, move = %+v", ev, ev.OriginMove)
	}
	if err := current.RebindOrigin("Project\x01tab:2", "Renamed", "replacement-live-address", now); err != nil {
		t.Fatal(err)
	}
	if len(current.Events) != 1 || current.OriginChat != "" {
		t.Fatalf("same stable chat rebound: %+v", current)
	}
}

func TestRebindOriginQuietlyBindsOrUpgrades(t *testing.T) {
	now := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	t.Run("initial bind", func(t *testing.T) {
		s := New("Board", "Project", now)
		if err := s.RebindOrigin("Project", "Chat", "", now); err != nil || s.OriginChatTab != "Project" || len(s.Events) != 0 {
			t.Fatalf("initial origin = %+v, %v", s, err)
		}
	})
	t.Run("legacy upgrade", func(t *testing.T) {
		s := New("Board", "Project", now)
		s.OriginChat = "legacy-live-address"
		if err := s.UpgradeOrigin("different-address", "Project\x01tab:2"); err != nil || s.OriginChatTab != "" {
			t.Fatalf("unmatched upgrade = %+v, %v", s, err)
		}
		if err := s.RebindOrigin("Project\x01tab:1", "Chat", "legacy-live-address", now); err != nil {
			t.Fatal(err)
		}
		if s.OriginChatTab != "Project\x01tab:1" || len(s.Events) != 0 {
			t.Fatalf("same legacy origin announced a move: %+v", s)
		}
	})
	t.Run("legacy move", func(t *testing.T) {
		s := New("Board", "Project", now)
		s.OriginChat = "legacy-live-address"
		if err := s.RebindOrigin("Project\x01tab:2", "Other chat", "", now); err != nil {
			t.Fatal(err)
		}
		if len(s.Events) != 1 || s.Events[0].OriginMove == nil ||
			s.Events[0].OriginMove.FromTab != "" || s.Events[0].OriginMove.FromAddress != "legacy-live-address" {
			t.Fatalf("legacy move origin = %+v", s.Events)
		}
	})
}

func TestRebindOriginRejectsUnsafeIdentityAndClosedBoard(t *testing.T) {
	now := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	s := New("Board", "Project", now)
	for _, input := range []struct{ tab, label, address string }{
		{"", "Chat", ""},
		{"\x01Project", "Chat", ""},
		{"Project\x01\x01other", "Chat", ""},
		{"Project\tother", "Chat", ""},
		{"Project", "Bad\nName", ""},
		{"Project", "Chat", "bad\x00address"},
		{strings.Repeat("a", maxFieldBytes+1), "Chat", ""},
	} {
		if err := s.RebindOrigin(input.tab, input.label, input.address, now); err == nil {
			t.Fatalf("accepted invalid origin %#v", input)
		}
	}
	if s.OriginChat != "" || s.OriginChatTab != "" || len(s.Events) != 0 {
		t.Fatalf("invalid rebind mutated origin: %+v", s)
	}
	if err := s.Close(now); err != nil {
		t.Fatal(err)
	}
	if err := s.RebindOrigin("Project", "Chat", "", now); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed origin = %v", err)
	}
}

func TestValidOriginRouteTabKeyParts(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"Commandem\x01tab:23", true},
		{"Commandem\x01secondary\x01tab:1", true},
		{"Commandem", true},
		{"\x01admiral", false},
		{"a\x01\x01b", false},
		{"a\x01", false},
		{"a\x01b\x02c", false},
		{"a\x01b\nc", false},
		{"a\x01b\x01c\x7f", false},
	}
	for _, c := range cases {
		if got := validOriginRoute(c.key, true); got != c.want {
			t.Errorf("validOriginRoute(%q, tab) = %v, want %v", c.key, got, c.want)
		}
	}
	if validOriginRoute("a\x01b", false) {
		t.Error("an address must not accept the tab separator")
	}
}
