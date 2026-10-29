package agents

import "testing"

const testedAutomaticPrefix = "⟳ commandem automatic v1: operator_note\n\n"

func TestChatAutomaticEnvelopeOnlyCannotConsumeSeed(t *testing.T) {
	got := automaticPendingPipeline(t, userTurn{Text: testedAutomaticPrefix + " \t "})
	if len(got.frames) > 0 && got.singleText(t) != got.seedBefore+testedAutomaticPrefix+" \t " {
		t.Fatal("INSTRUMENT_INVALID: exact admitted original materialization")
	}
	if len(got.frames) != 0 || got.seedAfter != got.seedBefore || got.pending != 0 {
		t.Errorf("AUTOMATIC_ENVELOPE_IS_NOT_PENDING_INPUT: frames=%d retained=%t pending=%d", len(got.frames), got.seedAfter == got.seedBefore, got.pending)
	}
}
func TestChatAutomaticEnvelopeStaysBeforeRealSeedAndBody(t *testing.T) {
	const body = "Deliver this genuine queued operator instruction."
	got := automaticPendingPipeline(t, userTurn{Text: testedAutomaticPrefix + body})
	actual := got.singleText(t)
	if actual != got.seedBefore+testedAutomaticPrefix+body && actual != testedAutomaticPrefix+got.seedBefore+body {
		t.Fatal("INSTRUMENT_INVALID: unexpected wire materialization")
	}
	if actual != testedAutomaticPrefix+got.seedBefore+body {
		t.Error("AUTOMATIC_ENVELOPE_REPLAY_REASON_MUST_PRECEDE_SEED")
	}
}
func TestChatAutomaticEnvelopeUnknownVersionRemainsLiteral(t *testing.T) {
	const literal = "⟳ commandem automatic v999: operator_note\n\nOwner literal text."
	got := automaticPendingPipeline(t, userTurn{Text: literal})
	if got.singleText(t) != got.seedBefore+literal {
		t.Error("Unknown marker-like owner text must remain byte-exact ordinary input")
	}
}
