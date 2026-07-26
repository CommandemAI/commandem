package claude

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"time"
)

// TailTurns returns up to maxTurns of the newest real user/assistant turns
// from a session transcript, oldest-first. It SEEKS to the file tail (last
// tailBytes) instead of scanning the whole file -- real sessions run 100MB+
// (the bounded-replay work measured 128MB/193MB), and a nudge/continuation
// composer only needs the last exchange. The first (possibly torn) line after
// the seek is discarded.
func TailTurns(path string, maxTurns int) []Turn {
	const tailBytes = 256 * 1024
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	if st, err := f.Stat(); err == nil && st.Size() > tailBytes {
		if _, err := f.Seek(st.Size()-tailBytes, 0); err != nil {
			return nil
		}
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	first := true
	var turns []Turn
	for sc.Scan() {
		if first {
			first = false
			// After a mid-file seek this line is almost certainly torn; a
			// whole-file read's first line parses fine and is kept below.
			var probe transcriptLine
			if json.Unmarshal(sc.Bytes(), &probe) != nil {
				continue
			}
			if t, ok := turnFromLine(sc.Bytes()); ok {
				turns = append(turns, t)
			}
			continue
		}
		if t, ok := turnFromLine(sc.Bytes()); ok {
			turns = append(turns, t)
		}
	}
	if len(turns) > maxTurns {
		turns = turns[len(turns)-maxTurns:]
	}
	return turns
}

// turnFromLine decodes one transcript line into a Turn (the same filtering
// as DroppedTurns: real user/assistant turns only, no compact summaries).
func turnFromLine(b []byte) (Turn, bool) {
	var tl transcriptLine
	if json.Unmarshal(b, &tl) != nil {
		return Turn{}, false
	}
	if tl.Type != "user" && tl.Type != "assistant" {
		return Turn{}, false
	}
	if tl.IsCompactSummary {
		return Turn{}, false
	}
	var env msgEnvelope
	if json.Unmarshal(tl.Message, &env) != nil {
		return Turn{}, false
	}
	text := flatten(env.Content)
	if strings.TrimSpace(text) == "" {
		return Turn{}, false
	}
	ts, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)
	return Turn{Role: env.Role, Text: text, TS: ts}, true
}

// LastCompactSummaryTail returns the text of the NEWEST claude-written
// compaction summary in a session transcript, scanning only the last maxScan
// bytes. A marathon transcript runs 100-215MB and its most recent summary
// lives near the tail (observed: 20 compactions over 215MB -- one every
// ~10MB), so a bounded reverse-window scan finds it without paying for the
// whole file -- the same seek discipline as TailTurns. This is the free,
// already-written recap reseed.ContinuationSeed carries into a fresh session
// when the original is too large to replay. ok=false when no summary appears
// in the scanned window (the caller degrades to tail turns alone).
func LastCompactSummaryTail(path string, maxScan int64) (string, bool) {
	if maxScan <= 0 {
		maxScan = 16 << 20
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > maxScan {
		if _, err := f.Seek(st.Size()-maxScan, 0); err != nil {
			return "", false
		}
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var last string
	for sc.Scan() {
		var tl transcriptLine
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue // includes the torn first line after a mid-file seek
		}
		if !tl.IsCompactSummary || len(tl.Message) == 0 {
			continue
		}
		var env msgEnvelope
		if json.Unmarshal(tl.Message, &env) != nil {
			continue
		}
		if t := strings.TrimSpace(fullText(env.Content)); t != "" {
			last = t
		}
	}
	if last == "" {
		return "", false
	}
	return last, true
}

// fullText extracts a message's complete text (string content, or its text
// blocks joined) UNCAPPED -- unlike flatten/oneLine, whose 200-rune snippets
// exist for scannable list views. The compaction summary this feeds is
// valuable precisely for its body; the continuation-seed layer applies its
// own size cap.
func fullText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, blk := range v {
			if m, ok := blk.(map[string]any); ok && m["type"] == "text" {
				if s, ok := m["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
