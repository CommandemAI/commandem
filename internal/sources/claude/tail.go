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
