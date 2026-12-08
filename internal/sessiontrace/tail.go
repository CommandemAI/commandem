package sessiontrace

import (
	"bufio"
	"io"
	"os"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// DefaultTailBytes is the bounded read for a member's activity.
const DefaultTailBytes = 256 << 10

// TailInfo says how much of the file the tail reader looked at.
type TailInfo struct {
	BytesRead int64
	Truncated bool // the file was larger than the cap; the head was skipped
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// ParseTail parses only the last maxBytes of the transcript, the same idiom as
// claude.TranscriptTail: seek near the end, drop the first (probably partial)
// line, fold what follows with the whole-file parser. A smaller file is parsed
// whole. maxBytes <= 0 means DefaultTailBytes: this reader is always bounded.
func ParseTail(path, id string, maxBytes int64) (Trace, TailInfo, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultTailBytes
	}
	f, err := os.Open(path)
	if err != nil {
		return Trace{}, TailInfo{}, err
	}
	defer f.Close()
	var info TailInfo
	counted := &countingReader{r: f}
	var r io.Reader = counted
	if st, serr := f.Stat(); serr == nil && st.Size() > maxBytes {
		if _, serr := f.Seek(st.Size()-maxBytes, io.SeekStart); serr == nil {
			info.Truncated = true
			br := bufio.NewReaderSize(counted, 64*1024)
			_, _ = br.ReadString('\n') // the cut line is partial
			r = br
		}
	}
	tr, err := parseReader(r, id)
	info.BytesRead = counted.n
	return tr, info, err
}

// ActivityEvents converts the tool events of a trace for squadron.DeriveActivity.
// Only tool names, file paths, times and result state cross: a Bash command is
// reduced to a test/not-test flag and never kept.
func (t Trace) ActivityEvents() []squadron.ActivityEvent {
	var out []squadron.ActivityEvent
	for _, e := range t.Events {
		if e.Kind != "tool" {
			continue
		}
		ev := squadron.ActivityEvent{At: e.TS, Tool: e.Tool, IsError: e.IsError, Pending: !e.ResultObserved}
		switch e.Tool {
		case "Read", "Write", "Edit", "MultiEdit", "NotebookEdit":
			ev.Path = e.Detail
		case "Bash":
			ev.IsTest = squadron.LooksLikeTestCommand(e.Detail)
		}
		out = append(out, ev)
	}
	return out
}
