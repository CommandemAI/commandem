package squadron

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/claudetranscript"
	"github.com/CommandemAI/commandem/internal/contract"
)

func messagesBoard(t *testing.T) *Squadron {
	t.Helper()
	s := New("Messages", "alpha", t0)
	s.Coordinator = "coordinator"
	if _, err := s.Join(JoinInput{ID: "builder", Task: "build it"}, t0); err != nil {
		t.Fatal(err)
	}
	s.AddEvent(t0.Add(time.Minute), EventTaskChanged, "builder", "slice one")
	return s
}

func TestMemberMessagesMergesOldestFirst(t *testing.T) {
	s := messagesBoard(t)
	res, err := s.MemberMessages("builder", MessagesInput{
		Notes: []NoteRow{{At: t0.Add(2 * time.Minute), From: "coordinator", To: "builder", Text: "go on", Inbound: true}},
		Transcript: []claudetranscript.Message{{
			Role: "assistant", Text: "working", TS: t0.Add(3 * time.Minute),
			Details: []contract.ChatDetail{{Kind: "tool", Title: "Read", Text: "{}", Output: "ok"}, {Kind: "thinking", Text: "hidden"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range res.Messages {
		kinds = append(kinds, m.Kind)
	}
	if got, want := strings.Join(kinds, ","), "brief,beat,note_in,text,tool_call,tool_result"; got != want {
		t.Fatalf("kinds = %s, want %s", got, want)
	}
}

func TestMemberMessagesPrivateReadsNothing(t *testing.T) {
	res, err := messagesBoard(t).MemberMessages("builder", MessagesInput{
		Private:    true,
		Transcript: []claudetranscript.Message{{Role: "user", Text: "SECRET-CANARY", TS: t0}},
	})
	if err != nil || len(res.Messages) != 0 || res.Messages == nil || res.Reason != PrivateChatReason {
		t.Fatalf("private lane must be an empty non-nil list with a reason: %+v %v", res, err)
	}
}

func TestMemberMessagesRedactsCapsAndLimits(t *testing.T) {
	s := messagesBoard(t)
	secret := "sk-" + "ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	res, err := s.MemberMessages("builder", MessagesInput{
		Brief: "key " + secret + " " + strings.Repeat("é", 3000),
	})
	if err != nil {
		t.Fatal(err)
	}
	brief := res.Messages[0]
	if strings.Contains(brief.Text, secret) || !brief.Truncated || len(brief.Text) > MessageTextCap {
		t.Fatalf("brief not redacted/capped: truncated=%v len=%d", brief.Truncated, len(brief.Text))
	}
	if !strings.HasSuffix(brief.Text, "é") {
		t.Fatal("cap split a rune")
	}
	res, _ = s.MemberMessages("builder", MessagesInput{Limit: 1})
	if len(res.Messages) != 1 || res.Messages[0].Kind != MessageBeat {
		t.Fatalf("limit must keep the newest: %+v", res.Messages)
	}
}

func TestMemberMessagesUnknownMember(t *testing.T) {
	if _, err := messagesBoard(t).MemberMessages("ghost", MessagesInput{}); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("want an error naming the member, got %v", err)
	}
}
