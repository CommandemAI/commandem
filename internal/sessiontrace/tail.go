package sessiontrace

import "github.com/CommandemAI/commandem/internal/squadron"

// DefaultTailBytes is the bounded read for a member's activity.
const DefaultTailBytes = 256 << 10

// TailInfo says how much of the file the tail reader looked at.
type TailInfo struct {
	BytesRead int64
	Truncated bool // the file was larger than the cap; the head was skipped
}

// ParseTail parses only the last maxBytes of the transcript. STUB.
func ParseTail(path, id string, maxBytes int64) (Trace, TailInfo, error) {
	return Trace{}, TailInfo{}, nil
}

// ActivityEvents converts the tool events of a trace for squadron.Derive. STUB.
func (t Trace) ActivityEvents() []squadron.ActivityEvent { return nil }
