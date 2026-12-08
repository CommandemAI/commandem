package squadron

import "time"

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

// DeriveActivity turns the input into an Activity. STUB: returns the zero value.
func DeriveActivity(in ActivityInput) Activity { return Activity{} }

// LooksLikeTestCommand reports whether a shell command looks like a test or
// build check. STUB.
func LooksLikeTestCommand(command string) bool { return false }
