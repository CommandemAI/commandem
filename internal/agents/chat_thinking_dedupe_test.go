package agents

import "testing"

// A live claude turn puts its reasoning on the wire twice (thinking_delta
// stream, then the completed message's thinking block). The filter must
// deliver it once, keep the block when nothing streamed, and reset per turn.
func TestLiveThinkingFilterDropsDuplicateBlock(t *testing.T) {
	var f liveThinkingFilter
	got := f.apply([]ChatEvent{{Event: "thinking", Text: "let me "}, {Event: "thinking", Text: "think"}})
	if len(got) != 2 {
		t.Fatalf("deltas must pass through, got %d", len(got))
	}
	got = f.apply([]ChatEvent{{Event: "thinking", Text: "let me think", thinkingBlock: true}, {Event: "message", Role: "assistant", Text: "answer"}})
	if len(got) != 1 || got[0].Event != "message" {
		t.Fatalf("the whole block must be dropped after deltas streamed, got %+v", got)
	}
	// Next turn: no deltas streamed (summarized thinking) -> the block is the only copy; keep it.
	got = f.apply([]ChatEvent{{Event: "thinking", Text: "summary only", thinkingBlock: true}, {Event: "message", Role: "assistant", Text: "answer 2"}})
	if len(got) != 2 || got[0].Event != "thinking" {
		t.Fatalf("a block with no preceding deltas must be kept, got %+v", got)
	}
}

func TestLiveThinkingFilterResetsOnResultAndError(t *testing.T) {
	for _, terminal := range []string{"result", "error"} {
		var f liveThinkingFilter
		f.apply([]ChatEvent{{Event: "thinking", Text: "d"}})
		f.apply([]ChatEvent{{Event: terminal}})
		got := f.apply([]ChatEvent{{Event: "thinking", Text: "block", thinkingBlock: true}})
		if len(got) != 1 {
			t.Fatalf("after %s the next turn's block must be kept, got %+v", terminal, got)
		}
	}
}
