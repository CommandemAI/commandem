package localchat

// thinkSplitter incrementally separates a reasoning model's in-band
// <think>...</think> blocks from the answer as the stream arrives, so the
// desktop renders LOCAL reasoning exactly like claude's (a thinking row,
// displayed and separate -- the owner's calibration), instead of the
// deliberation leaking into the reply bubble. The qwen3/r1 families put
// reasoning in-band (the model --grade lesson); a splitter beats stripping
// because the reasoning is RECORD, not noise.
//
// Incremental on purpose: a marker can arrive split across stream chunks
// ("<thi" + "nk>"), so emission holds back a marker-length tail until it is
// provably not a marker prefix. Feed returns zero or more (kind, text)
// segments in order; Flush drains the holdback at end of stream. An
// unterminated <think> stays thinking to the end (judge what came before --
// the stripThink contract, inverted to keep the text).

import "strings"

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

type thinkSegment struct {
	Thinking bool
	Text     string
}

type thinkSplitter struct {
	buf      strings.Builder
	inThink  bool
	finished bool
}

// Feed accepts the next stream chunk and returns the segments that are now
// unambiguous. Text inside <think>...</think> comes back Thinking=true with
// the markers removed.
func (t *thinkSplitter) Feed(chunk string) []thinkSegment {
	t.buf.WriteString(chunk)
	return t.drain(false)
}

// Flush drains everything at end of stream (no more chunks can complete a
// marker, so held-back text is emitted as it stands).
func (t *thinkSplitter) Flush() []thinkSegment {
	t.finished = true
	return t.drain(true)
}

func (t *thinkSplitter) drain(final bool) []thinkSegment {
	var out []thinkSegment
	s := t.buf.String()
	for {
		marker := thinkOpen
		if t.inThink {
			marker = thinkClose
		}
		if i := strings.Index(s, marker); i >= 0 {
			if i > 0 {
				out = append(out, thinkSegment{Thinking: t.inThink, Text: s[:i]})
			}
			s = s[i+len(marker):]
			t.inThink = !t.inThink
			continue
		}
		// No complete marker. Emit what cannot be part of one: hold back the
		// longest tail that is a prefix of the marker we are waiting for.
		hold := 0
		if !final {
			for n := min(len(marker)-1, len(s)); n > 0; n-- {
				if strings.HasSuffix(s, marker[:n]) {
					hold = n
					break
				}
			}
		}
		if emit := s[:len(s)-hold]; emit != "" {
			out = append(out, thinkSegment{Thinking: t.inThink, Text: emit})
		}
		s = s[len(s)-hold:]
		break
	}
	t.buf.Reset()
	t.buf.WriteString(s)
	return out
}
