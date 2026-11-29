package ownerask

import (
	"strings"
	"testing"
	"time"
)

func TestHandledNamesMissingAnswerOrRelay(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	for _, c := range []struct {
		answered bool
		reason   string
	}{{false, "not_answered"}, {true, "answered_without_relay"}} {
		err := MutateAnswers(func(f *AnswersFile) bool { f.Answers["t-reason"] = AnswerEntry{Answered: c.answered}; return true })
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = MarkHandled("t-reason", "fixture", "told lane", time.Now())
		if err == nil || !strings.Contains(err.Error(), c.reason) {
			t.Fatalf("want %s: %v", c.reason, err)
		}
	}
}
