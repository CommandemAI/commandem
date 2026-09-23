package continuation

import "strings"

// Halt reasons, the shared vocabulary for "should the loop keep poking this
// session?". They are the Go half of the menubar's
// CommandemChat.autoContinueHaltReason -- one classifier family, one corpus
// (contract/continuation_corpus.json), so the GUI auto-continue loop and the
// CLI stall classifier cannot disagree about what a tail means.
//
// The three non-empty values map onto the corpus `state` label:
//
//	HaltOptions, HaltAwaitingDecision -> "waiting_on_user"
//	HaltDonePhrase                    -> "done"
//	"" (no halt)                      -> "idle_after_reply"
const (
	// HaltOptions: the agent emitted an ```options fence -- it is asking the
	// user to pick, and the chips are already on screen.
	HaltOptions = "options"
	// HaltDonePhrase: a HIGH-SPECIFICITY declaration that nothing remains.
	// Deliberately narrow: "done" / "complete" alone appear constantly in
	// healthy mid-task narration, and a loose matcher would silently stop
	// auto-continue on a session that was still working.
	HaltDonePhrase = "done_phrase"
	// HaltAwaitingDecision: the tail is a question to the user, or an explicit
	// hand-back phrase. Answering it is the user's job; `commandem suggest
	// --reply` exists for that, and a continuation would be guessing.
	HaltAwaitingDecision = "awaiting_decision"
)

// donePhrases are the declarations ported verbatim from the Swift
// autoContinueHaltReason list, plus the equally specific forms the corpus
// exercises. Every entry must be a phrase that cannot plausibly appear
// mid-task -- see HaltDonePhrase.
var donePhrases = []string{
	"no next action",
	"no action to take",
	"nothing further",
	"nothing is outstanding",
	"nothing outstanding",
	"nothing to continue",
	"nothing left to do",
	"further action would be padding",
	"it will keep getting this answer",
	"there is nothing else to do",
	"no remaining work",
	"no further work",
	"nothing remains",
}

// decisionPhrases are explicit hand-backs that need no question mark.
var decisionPhrases = []string{
	"let me know",
	"would you like",
	"do you want me to",
	"which would you prefer",
	"your call",
	"waiting for your",
	"waiting on your",
	"tell me which",
	"confirm before i",
	"shall i proceed",
	"need your decision",
	"how would you like",
}

// HaltReason names why an auto-continue loop should STOP at this tail, or ""
// when the tail is an ordinary mid-task statement the loop may continue from.
//
// Callers pass the agent's last reply (Tail() clips to the classifier window);
// an empty tail returns "" -- absence of evidence is not a halt, and every
// caller gates on its own separate inputs before acting.
//
// Order is GUI parity: the options fence outranks a done phrase, which
// outranks a bare question. A tail that both declares completion AND asks a
// question is reported as done (the GUI halts identically either way; only
// the recorded reason differs).
func HaltReason(tail string) string {
	raw := strings.TrimSpace(tail)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "```options") {
		return HaltOptions
	}
	low := strings.ToLower(raw)
	if containsAny(low, donePhrases) {
		return HaltDonePhrase
	}
	if containsAny(low, decisionPhrases) || endsWithQuestion(raw) {
		return HaltAwaitingDecision
	}
	return ""
}

// endsWithQuestion reports whether the LAST non-empty line is a question. The
// last line is the agent's parting move; an earlier rhetorical "why is this
// slow?" inside narration is not a hand-back, so whole-tail matching would
// false-positive (the same reason Classify reads a tail, not the message).
func endsWithQuestion(raw string) bool {
	lines := strings.Split(raw, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		// Trailing formatting (a closing fence, a bare bullet) is not the
		// sentence; keep walking past it.
		if l == "```" || l == "-" || l == "*" {
			continue
		}
		return strings.HasSuffix(l, "?")
	}
	return false
}
