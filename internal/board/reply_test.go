package board

import "testing"

func TestExactReplyAndReciprocalAcknowledgement(t *testing.T) {
	s, e := OpenIn(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	parent, e := s.Post(Message{From: "A", To: "B", Body: "probe"})
	if e != nil {
		t.Fatal(e)
	}
	ack, e := s.Post(Message{From: "B", To: "A", Body: "read", ReplyTo: parent.ID, Acknowledgement: true})
	if e != nil {
		t.Fatal(e)
	}
	msgs, e := s.List(0)
	if e != nil || len(msgs) != 2 || msgs[0].ReplyTo != parent.ID || !msgs[0].Acknowledgement || msgs[0].ID != ack.ID {
		t.Fatal(msgs, e)
	}
	for _, m := range []Message{{From: "B", To: "A", Body: "missing ref", Acknowledgement: true}, {From: "A", To: "B", Body: "self echo", ReplyTo: parent.ID, Acknowledgement: true}, {From: "C", To: "A", Body: "wrong sender", ReplyTo: parent.ID, Acknowledgement: true}, {From: "B", To: "A", Body: "unknown", ReplyTo: "absent", Acknowledgement: true}} {
		if _, e = s.Post(m); e == nil {
			t.Fatalf("invalid acknowledgement accepted %+v", m)
		}
	}
}
