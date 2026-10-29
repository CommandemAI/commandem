package continuation

import "testing"

func TestAutomaticEnvelopeClosedReasonsAndSeedOrder(t *testing.T) {
	for _, reason := range []AutomaticReason{AutomaticOperatorNote, AutomaticIdleContinue, AutomaticQuotaResume,
		AutomaticContextRetry, AutomaticReconnect, AutomaticRestoredMessage,
		AutomaticProviderRetry, AutomaticRoutedMessage, AutomaticDeferredMessage} {
		t.Run(string(reason), func(t *testing.T) {
			const body = " \tUnchanged genuine instruction.\n"
			const seed = "synthetic context\n\n"
			prefix := "⟳ commandem automatic v1: " + string(reason) + "\n\n"
			text := AutomaticEnvelope(reason, body)
			if text != prefix+body || ComposeAutomaticInput(text, seed) != prefix+seed+body {
				t.Fatal("automatic reason or original body moved/changed")
			}
			gotReason, gotBody, ok := SplitAutomaticEnvelope(text)
			if !ok || gotReason != reason || gotBody != body || !HasMeaningfulAutomaticInput(text) {
				t.Fatal("known reason/body not recognized consistently")
			}
		})
	}
}

func TestAutomaticEnvelopeOnlyDoesNotBecomeMeaningful(t *testing.T) {
	for _, text := range []string{
		AutomaticEnvelope(AutomaticOperatorNote, ""),
		AutomaticEnvelope(AutomaticOperatorNote, " \t\n"),
		AutomaticEnvelope(AutomaticReconnect, AutomaticEnvelope(AutomaticOperatorNote, "\n\t")),
	} {
		if HasMeaningfulAutomaticInput(text) {
			t.Fatal("explanatory markers alone manufactured pending work")
		}
	}
}

func TestAutomaticEnvelopeUnknownMalformedAndInteriorRemainLiteral(t *testing.T) {
	for _, text := range []string{
		"⟳ commandem automatic v999: operator_note\n\nLiteral body.",
		"⟳ commandem automatic v1: unknown_reason\n\nLiteral body.",
		"⟳ commandem automatic v1: operator_note\n",
		"Owner literal text: ⟳ commandem automatic v1: operator_note\n\n",
	} {
		_, body, ok := SplitAutomaticEnvelope(text)
		if ok || body != text || ComposeAutomaticInput(text, "seed") != "seed"+text || !HasMeaningfulAutomaticInput(text) {
			t.Fatal("ordinary literal marker-like input changed semantics")
		}
	}
	if AutomaticEnvelope(AutomaticReason("unknown_reason"), "literal") != "literal" {
		t.Fatal("invalid reason generated metadata")
	}
}

func TestAutomaticEnvelopeCompositionPeelsOnlyOneOuterPrefix(t *testing.T) {
	inner := "⟳ commandem automatic v1: operator_note\n\nGenuine literal inner payload."
	text := AutomaticEnvelope(AutomaticReconnect, inner)
	want := "⟳ commandem automatic v1: reconnect\n\nseed" + inner
	if ComposeAutomaticInput(text, "seed") != want || !HasMeaningfulAutomaticInput(text) {
		t.Fatal("inner payload bytes were recursively rewritten or lost")
	}
}
