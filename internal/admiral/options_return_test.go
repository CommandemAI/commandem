package admiral

import (
	"github.com/CommandemAI/commandem/internal/rules"
	"strings"
	"testing"
	"time"
)

func TestMalformedAdvertisedChoicesReturnToLane(t *testing.T) {
	s := step("fixture", "t-bad", "2026-11-29T10:00:00Z", rules.StepKindDecision)
	s.Note = "Choose one. Options: ???"
	q := BuildStepQueue([]rules.OwnerStep{s}, time.Date(2026, 11, 29, 11, 0, 0, 0, time.UTC), "admiral")
	if q.NextID != "" || q.Steps[0].Incomplete == "" {
		t.Fatalf("malformed choices must return, not post: %+v", q)
	}
	if !strings.Contains(ReturnMessage(q.Steps[0]), "could not be parsed") {
		t.Fatal(ReturnMessage(q.Steps[0]))
	}
}
