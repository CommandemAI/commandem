package squadron

import (
	"strings"
	"time"
)

// Activity states (vocab list squadron_activity_states, added with the view
// wiring). unknown carries a Reason: a lane Commandem cannot observe must not
// read healthy.
const (
	ActivityActive      = "active"
	ActivityToolRunning = "tool_running"
	ActivityTestRunning = "test_running"
	ActivityIdle        = "idle"
	ActivityStuck       = "stuck"
	ActivityUnknown     = "unknown"
)

// Activity is the derived, never-stored overlay on a member: what the lane is
// doing now, from its transcript tail and process facts, with zero model
// tokens. It carries tool names and file paths only, never command text or
// prose.
type Activity struct {
	State       string         `json:"state"`
	Source      string         `json:"source"`
	Reason      string         `json:"reason,omitempty"`
	LastTool    string         `json:"last_tool,omitempty"`
	LastToolAt  *time.Time     `json:"last_tool_at,omitempty"`
	IdleSeconds int64          `json:"idle_seconds"`
	Files       []string       `json:"files,omitempty"`
	FilesCount  int            `json:"files_count"`
	Recent      []ActivityTool `json:"recent,omitempty"`
}

// ActivityTool is one recent tool event.
type ActivityTool struct {
	At      time.Time `json:"at"`
	Tool    string    `json:"tool"`
	Path    string    `json:"path,omitempty"`
	IsError bool      `json:"is_error,omitempty"`
}

// ActivityEvent is one transcript tool call, oldest first. Path is set only for
// file tools. Pending means no result has come back. IsTest marks a call whose
// command looks like a test or build check; the command itself is not kept.
type ActivityEvent struct {
	At      time.Time
	Tool    string
	Path    string
	IsError bool
	Pending bool
	IsTest  bool
}

// ActivityInput is everything Derive reads.
type ActivityInput struct {
	Now time.Time
	// Known is false when no transcript could be read; Reason then says why.
	Known  bool
	Reason string
	// Private lanes (private or incognito chats) are never read.
	Private bool
	Events  []ActivityEvent
	// LastRecordAt is the newest transcript record of any kind.
	LastRecordAt time.Time
	// LastCommitAt and LastBeatAt are other signals the member already has.
	LastCommitAt time.Time
	LastBeatAt   time.Time
	ProcessAlive bool
	// StuckAfter is the silence that makes a live lane stuck (0 = 20 minutes).
	StuckAfter time.Duration
}

const (
	activityActiveWithin = 2 * time.Minute
	activityStuckAfter   = 20 * time.Minute
	activityPendingLines = 6 // an unanswered call may run this many stuck lines before it reads stuck
	activityMaxFiles     = 20
	activityMaxRecent    = 12
)

var activityFileWriters = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}

func unknownActivity(reason string) Activity {
	return Activity{State: ActivityUnknown, Source: "none", Reason: reason}
}

// DeriveActivity turns the input into an Activity. It reads only tool names,
// file paths, times and process facts; nothing the lane typed or ran.
func DeriveActivity(in ActivityInput) Activity {
	if in.Private {
		return unknownActivity("private chat: the lane is not observed")
	}
	if !in.Known {
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			reason = "transcript not found"
		}
		return unknownActivity(reason)
	}
	if len(in.Events) == 0 && in.LastRecordAt.IsZero() {
		return unknownActivity("no tool calls in the transcript yet")
	}
	newest := in.LastRecordAt
	for _, t := range []time.Time{in.LastCommitAt, in.LastBeatAt} {
		if t.After(newest) {
			newest = t
		}
	}
	if n := len(in.Events); n > 0 && in.Events[n-1].At.After(newest) {
		newest = in.Events[n-1].At
	}
	out := Activity{Source: "transcript"}
	if !newest.IsZero() && in.Now.After(newest) {
		out.IdleSeconds = int64(in.Now.Sub(newest) / time.Second)
	}
	line := in.StuckAfter
	if line <= 0 {
		line = activityStuckAfter
	}
	idle := time.Duration(out.IdleSeconds) * time.Second

	var pending *ActivityEvent
	for i := len(in.Events) - 1; i >= 0; i-- {
		if in.Events[i].Pending {
			pending = &in.Events[i]
			break
		}
	}
	switch {
	case !in.ProcessAlive:
		out.State = ActivityIdle
	case pending != nil:
		if in.Now.Sub(pending.At) > activityPendingLines*line {
			out.State = ActivityStuck
		} else if pending.IsTest {
			out.State = ActivityTestRunning
		} else {
			out.State = ActivityToolRunning
		}
	case idle <= activityActiveWithin:
		out.State = ActivityActive
	case idle < line:
		out.State = ActivityIdle
	default:
		out.State = ActivityStuck
	}

	if n := len(in.Events); n > 0 {
		last := in.Events[n-1]
		out.LastTool = last.Tool
		at := last.At
		out.LastToolAt = &at
		from := max(0, n-activityMaxRecent)
		for _, e := range in.Events[from:] {
			out.Recent = append(out.Recent, ActivityTool{At: e.At, Tool: e.Tool, Path: e.Path, IsError: e.IsError})
		}
		seen := map[string]bool{}
		for i := n - 1; i >= 0; i-- {
			e := in.Events[i]
			if !activityFileWriters[e.Tool] || e.Path == "" || seen[e.Path] {
				continue
			}
			seen[e.Path] = true
			if len(out.Files) < activityMaxFiles {
				out.Files = append(out.Files, e.Path)
			}
		}
		out.FilesCount = len(seen)
	}
	return out
}

// LooksLikeTestCommand reports whether a shell command looks like a test or
// build check. It is a conservative prefix heuristic; the labeled corpus that
// grades it (unit G4) will replace it before a result is shown as "passed".
func LooksLikeTestCommand(command string) bool {
	for _, seg := range strings.FieldsFunc(command, func(r rune) bool { return r == ';' || r == '|' || r == '&' || r == '\n' }) {
		f := strings.Fields(seg)
		// A slot wrapper runs everything after "--".
		for i, w := range f {
			if w == "--" {
				f = f[i+1:]
				break
			}
		}
		for len(f) > 0 && (strings.Contains(f[0], "=") || f[0] == "time" || f[0] == "sudo") {
			f = f[1:]
		}
		if len(f) == 0 {
			continue
		}
		bin := f[0]
		if i := strings.LastIndex(bin, "/"); i >= 0 {
			bin = bin[i+1:]
		}
		arg := ""
		if len(f) > 1 {
			arg = f[1]
		}
		switch bin {
		case "go", "swift", "cargo", "npm", "yarn", "pnpm", "xcodebuild":
			if arg == "test" || (arg == "run" && len(f) > 2 && f[2] == "test") {
				return true
			}
		case "make":
			if arg == "test" || strings.HasPrefix(arg, "test-") || arg == "ci-local" || arg == "check" {
				return true
			}
		case "pytest", "py.test", "gradlew":
			return bin != "gradlew" || arg == "test"
		case "python", "python3":
			if arg == "-m" && len(f) > 2 && (f[2] == "pytest" || f[2] == "unittest") {
				return true
			}
		}
	}
	return false
}
