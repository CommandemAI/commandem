package ownerask

import "testing"

func TestAdvertisedUnparsedDecisionFailsClosed(t *testing.T) {
	got := FindAnswer(AnswerOptions{DecisionStep: true, OptionsExpected: true})
	if got.Answered || got.Note != "options_unparsed" {
		t.Fatalf("unparsed decision: %+v", got)
	}
}
