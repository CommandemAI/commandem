package laneid

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func ref[T any](v T) *T { return &v }

func TestResolveExactLiveSession(t *testing.T) {
	const (
		session = "session-1"
		birth   = "current process start"
	)
	old := chatlanes.Entry{
		SessionID: ref(session), Address: ref("claude@00000000-0000-4000-8000-000000000001"),
		PID: ref(int64(23)), Lstart: ref("old process start"),
	}
	current := chatlanes.Entry{
		SessionID: ref(session), Address: ref("claude@00000000-0000-4000-8000-000000000002"),
		PID: ref(int64(23)), Lstart: ref(birth), Project: ref("Fixture"),
	}
	other := chatlanes.Entry{
		SessionID: ref("Session-1"), Address: ref("claude@00000000-0000-4000-8000-000000000003"),
		PID: ref(int64(23)), Lstart: ref(birth),
	}
	noPID := current
	noPID.PID = nil
	noBirth := current
	noBirth.Lstart = nil
	badAddress := current
	badAddress.Address = ref("not a lane address")
	ambiguous := current
	ambiguous.Address = ref("claude@00000000-0000-4000-8000-000000000004")
	matches := func(pid int, start string) bool { return pid == 23 && start == birth }
	for _, tc := range []struct {
		name    string
		id      string
		rows    []chatlanes.Entry
		address *string
	}{
		{"current replaces stale", session, []chatlanes.Entry{old, other, current}, current.Address},
		{"stale is never returned", session, []chatlanes.Entry{old, other}, nil},
		{"address metadata required", session, []chatlanes.Entry{badAddress}, nil},
		{"process metadata required", session, []chatlanes.Entry{noPID, noBirth}, nil},
		{"multiple live addresses are unresolved", session, []chatlanes.Entry{current, ambiguous}, nil},
		{"missing session is unresolved", "", []chatlanes.Entry{current}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Resolve(tc.id, tc.rows, matches)
			if tc.address == nil {
				if ok || got.Address != nil {
					t.Fatalf("unresolved lookup returned a destination: %+v", got)
				}
				return
			}
			if !ok || got.Address == nil || *got.Address != *tc.address || got.Project == nil || *got.Project != "Fixture" {
				t.Fatalf("resolved %+v, want %s in Fixture", got, *tc.address)
			}
		})
	}
}
