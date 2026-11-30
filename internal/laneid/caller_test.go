package laneid

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

const birth = "start-1"

func liveMatch(pid int, b string) bool { return pid == 23 && b == birth }

func row(addr, session, key string, pid int64) chatlanes.Entry {
	e := chatlanes.Entry{Address: ref(addr), PID: ref(pid), Lstart: ref(birth), Agent: ref("codex"), Account: ref("acct")}
	if session != "" {
		e.SessionID = ref(session)
	}
	if key != "" {
		e.PreferenceKey = ref(key)
	}
	return e
}

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestCallerOrder(t *testing.T) {
	const addr = "codex@00000000-0000-4000-8000-000000000001"
	lanes := []chatlanes.Entry{row(addr, "s-ledger", "tab-1", 23)}
	t.Run("env session wins, row fills the lane", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_SESSION_ID": "s-env", "COMMANDEM_CHAT_ADDRESS": addr}), Lanes: lanes, ProcessMatches: liveMatch})
		if id.SessionID != "s-env" || id.LaneKey != "tab-1" || id.Address != addr || id.Account != "acct" {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("claude engine id", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"CLAUDE_CODE_SESSION_ID": "s-claude"})})
		if id.SessionID != "s-claude" {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("address row gives session", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_CHAT_ADDRESS": addr}), Lanes: lanes, ProcessMatches: liveMatch})
		if id.SessionID != "s-ledger" || id.LaneKey != "tab-1" || id.Source != "address" {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("dead process: reused address does not inherit", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_CHAT_ADDRESS": addr}), Lanes: lanes, ProcessMatches: func(int, string) bool { return false }})
		if id.Resolved() {
			t.Fatalf("closed tab's address inherited: %+v", id)
		}
	})
	t.Run("preference key with new address", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_CHAT_PREFERENCE_KEY": "tab-1", "COMMANDEM_CHAT_ADDRESS": "codex@00000000-0000-4000-8000-000000000002"}), Lanes: lanes, ProcessMatches: liveMatch})
		if id.LaneKey != "tab-1" || id.SessionID != "s-ledger" || id.Source != "preference_key" {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("stopped tab keeps its key but not the stale session", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_CHAT_PREFERENCE_KEY": "tab-1"}), Lanes: lanes, ProcessMatches: func(int, string) bool { return false }})
		if id.LaneKey != "tab-1" || id.SessionID != "" {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("ancestry", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(nil), Lanes: lanes, ProcessMatches: liveMatch,
			Ancestry: func() (int, string, bool) { return 23, birth, true }})
		if id.SessionID != "s-ledger" || id.LaneKey != "tab-1" || id.Source != "ancestry" || id.PID != 23 {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("nothing", func(t *testing.T) {
		if id := CallerFrom(Deps{Getenv: envOf(nil)}); id.Resolved() {
			t.Fatalf("%+v", id)
		}
	})
	t.Run("member and parent from env", func(t *testing.T) {
		id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_SQUADRON_MEMBER": "m1", "COMMANDEM_SQUADRON_PARENT_SESSION": "p"})})
		if id.MemberID != "m1" || id.ParentSession != "p" {
			t.Fatalf("%+v", id)
		}
	})
}

func TestSameHolder(t *testing.T) {
	for _, tc := range []struct {
		name string
		h    Holder
		c    Identity
		want bool
	}{
		{"same session", Holder{SessionID: "a"}, Identity{SessionID: "a"}, true},
		{"same tab, new session", Holder{SessionID: "a", LaneKey: "tab"}, Identity{SessionID: "b", LaneKey: "tab"}, true},
		{"other tab", Holder{SessionID: "a", LaneKey: "tab"}, Identity{SessionID: "b", LaneKey: "tab2"}, false},
		{"subagent of holder", Holder{SessionID: "a"}, Identity{SessionID: "x", ParentSession: "a"}, true},
		{"holder is subagent, caller parent", Holder{ParentSession: "a", MemberID: "m"}, Identity{SessionID: "a", MemberID: "m"}, true},
		{"different member", Holder{ParentSession: "a", MemberID: "m"}, Identity{SessionID: "a", MemberID: "n"}, false},
		{"member needed", Holder{SessionID: "a", MemberID: "m"}, Identity{SessionID: "a"}, false},
		{"empty never matches", Holder{}, Identity{}, false},
		{"empty key does not match empty key", Holder{LaneKey: ""}, Identity{LaneKey: ""}, false},
	} {
		if got := SameHolder(tc.h, tc.c); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeKey(t *testing.T) {
	if got := NormalizeKey("proj\x01tab:2"); got != "proj|tab:2" {
		t.Fatal(got)
	}
	long := make([]byte, 600)
	for i := range long {
		long[i] = 'a'
	}
	if got := NormalizeKey(string(long)); len(got) > 100 || got != NormalizeKey(string(long)) {
		t.Fatal(got)
	}
	id := CallerFrom(Deps{Getenv: envOf(map[string]string{"COMMANDEM_CHAT_PREFERENCE_KEY": "p\x01tab:1"}),
		Lanes: []chatlanes.Entry{row("codex@00000000-0000-4000-8000-000000000001", "s", "p\x01tab:1", 23)}, ProcessMatches: liveMatch})
	if id.LaneKey != "p|tab:1" || id.SessionID != "s" {
		t.Fatalf("%+v", id)
	}
}
