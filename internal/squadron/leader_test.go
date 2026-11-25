package squadron

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestJoinRecordsLeaderAdditively(t *testing.T) {
	now := time.Now()
	s := New("t", "p", now)
	if _, err := s.Join(JoinInput{ID: "w1", Role: "super", Leader: true}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "w2"}, now); err != nil {
		t.Fatal(err)
	}
	if !s.Member("w1").Leader || s.Member("w2").Leader {
		t.Fatal("leader flag wrong")
	}
	raw, _ := json.Marshal(s.Member("w2"))
	if strings.Contains(string(raw), "leader") {
		t.Fatalf("non-leader row must omit the field: %s", raw)
	}
}
