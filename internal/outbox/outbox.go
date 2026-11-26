// Package outbox is the durable hand-off from Go notifications to the app.
//
// Trigger (owner decision 2026-11-04): several Go paths posted macOS banners
// through osascript, so the banner was attributed to Script Editor, a click
// opened a broken Script Editor document instead of Commandem, and the
// app's quiet-by-default policy was bypassed. Instead of posting, Go appends
// one Note to this outbox; the running app consumes it and posts natively
// (kind + destination, same interrupt policy).
//
// Wire: notification_outbox.jsonl in the support dir, one JSON object per
// line, additive (readers ignore unknown fields). Two line types:
//
//	{"v":1,"type":"note",  "id","ts","kind","level","title","body","destination","project","reference"}
//	{"v":1,"type":"claim", "id","ts","by"}
//
// A note is delivered by exactly one party: whoever appends the first claim
// line for its id, under the file's flock. The app claims then posts
// natively; Go claims then falls back to osascript only for a must-deliver
// kind while the app is not running. Claim-before-post is at-most-once (a
// crash between claim and post loses that banner, never doubles it), the
// same trade internal/deployalert makes. A torn tail line is skipped and the
// next append starts on a fresh line. The file is capped by lines; the
// oldest lines are dropped first (a note trimmed while still unclaimed is
// lost by that stated rule).
//
// Notes carry no secrets: callers pass only the user-visible title/body they
// would have shown in a banner.
package outbox

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion = 1
	// MaxLines caps the file. Notes are rare (tens a day at most).
	MaxLines = 1000
	// FileName lives in the support dir.
	FileName = "notification_outbox.jsonl"
)

// Kinds. The wire strings are what the app maps to its own notification kinds.
const (
	KindSignIn        = "sign_in_expired"
	KindDeploymentCap = "deployment_cap"
	KindCLIHealth     = "cli_health"
	KindClaudeVersion = "claude_version"
	KindDirectiveSync = "directive_sync"
	KindScreenshot    = "screenshot"
	KindAdmiral       = "admiral_alert"
)

// Level is how the app should present a note while it is running.
const (
	LevelAlert = "alert" // banner
	LevelQuiet = "quiet" // Notification Center only
)

// Policy is the one table deciding, per kind, what happens.
type Policy struct {
	// MustDeliver kinds still use osascript when the app is not running,
	// because losing them is worse than a Script Editor-attributed banner.
	// Every other kind waits in the outbox for the app.
	MustDeliver bool
	// Level is the presentation while the app runs.
	Level string
}

var policies = map[string]Policy{
	KindSignIn:        {MustDeliver: true, Level: LevelAlert},
	KindDeploymentCap: {MustDeliver: true, Level: LevelAlert},
	KindCLIHealth:     {Level: LevelQuiet},
	KindClaudeVersion: {Level: LevelQuiet},
	KindDirectiveSync: {Level: LevelQuiet},
	KindScreenshot:    {Level: LevelQuiet},
	KindAdmiral:       {Level: LevelAlert},
}

// PolicyFor returns the policy for kind. An unknown kind is quiet and waits.
func PolicyFor(kind string) Policy {
	if p, ok := policies[kind]; ok {
		return p
	}
	return Policy{Level: LevelQuiet}
}

// Note is one outbox record.
type Note struct {
	V           int    `json:"v"`
	Type        string `json:"type"`
	ID          string `json:"id"`
	TS          string `json:"ts"`
	Kind        string `json:"kind,omitempty"`
	Level       string `json:"level,omitempty"`
	Title       string `json:"title,omitempty"`
	Body        string `json:"body,omitempty"`
	Destination string `json:"destination,omitempty"`
	Project     string `json:"project,omitempty"`
	Reference   string `json:"reference,omitempty"`
	By          string `json:"by,omitempty"` // claim lines only
}

// Path is the production outbox file.
func Path() string { return support.Path(FileName) }

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "ob-" + hex.EncodeToString(b[:])
}

// Size bounds, in runes. A banner shows far less; an unbounded string from a
// caller must not bloat the file or the app's notification.
const (
	MaxTitleRunes = 120
	MaxBodyRunes  = 500
)

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// New builds a note for kind, stamping id, time and the policy level. Title
// and body are clipped to MaxTitleRunes and MaxBodyRunes.
func New(kind, title, body, destination, project string, now time.Time) Note {
	title, body = clip(title, MaxTitleRunes), clip(body, MaxBodyRunes)
	return Note{
		V: SchemaVersion, Type: "note", ID: newID(),
		TS:   now.UTC().Format(time.RFC3339Nano),
		Kind: kind, Level: PolicyFor(kind).Level,
		Title: title, Body: body, Destination: destination, Project: project,
	}
}

// RetentionError distinguishes a stored record from failure to append it.
// The retention bound still failed and remains an error; callers must not
// resend an already stored note as if persistence had failed.
type RetentionError struct{ Err error }

func (e *RetentionError) Error() string {
	return fmt.Sprintf("outbox record stored; retention trim failed: %v", e.Err)
}
func (e *RetentionError) Unwrap() error { return e.Err }

// WasStored reports the positive persistence fact carried by a trim failure.
func WasStored(err error) bool { var stored *RetentionError; return errors.As(err, &stored) }

// Append adds n to the file at path under the file lock, capped to MaxLines.
func Append(path string, n Note) error { return appendLine(path, n) }

func appendLine(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return store.WithLock(path, func() error {
		// A crash mid-write can leave a tail without a newline. Start on a
		// fresh line so the torn fragment does not swallow this record.
		if tailTorn(path) {
			if err := store.AppendLine(path, nil, 0o600); err != nil {
				return err
			}
		}
		if err := store.AppendLine(path, line, 0o600); err != nil {
			return err
		}
		if err := trim(path); err != nil {
			return &RetentionError{Err: err}
		}
		return nil
	})
}

func tailTorn(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return false
	}
	var b [1]byte
	if _, err := f.ReadAt(b[:], st.Size()-1); err != nil {
		return false
	}
	return b[0] != '\n'
}

func trim(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := store.SplitLines(data)
	if len(lines) <= MaxLines {
		return nil
	}
	keep := lines[len(lines)-MaxLines:]
	out := bytes.Join(keep, []byte("\n"))
	out = append(out, '\n')
	return store.WriteAtomic(path, out, 0o600)
}

// read parses every well-formed line; torn or foreign lines are skipped.
func read(path string) []Note {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []Note
	for _, l := range store.SplitLines(data) {
		var n Note
		// A line from a newer schema (or with none) is skipped, never
		// misread through fields whose meaning may have changed.
		if json.Unmarshal(l, &n) != nil || n.ID == "" || n.V != SchemaVersion {
			continue
		}
		out = append(out, n)
	}
	return out
}

// Unclaimed returns notes no party has claimed yet, oldest first.
func Unclaimed(path string) []Note {
	all := read(path)
	claimed := map[string]bool{}
	for _, n := range all {
		if n.Type == "claim" {
			claimed[n.ID] = true
		}
	}
	var out []Note
	for _, n := range all {
		if n.Type == "note" && !claimed[n.ID] {
			out = append(out, n)
		}
	}
	return out
}

// Claim records that `by` will deliver id. It returns false when id was
// already claimed (by anyone), so exactly one caller wins.
func Claim(path, id, by string, now time.Time) (bool, error) {
	won := false
	err := store.WithLock(path, func() error {
		for _, n := range read(path) {
			if n.Type == "claim" && n.ID == id {
				return nil
			}
		}
		c := Note{V: SchemaVersion, Type: "claim", ID: id, By: by, TS: now.UTC().Format(time.RFC3339Nano)}
		line, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if tailTorn(path) {
			if err := store.AppendLine(path, nil, 0o600); err != nil {
				return err
			}
		}
		if err := store.AppendLine(path, line, 0o600); err != nil {
			return err
		}
		won = true
		return nil
	})
	return won, err
}

// AppRunning reports whether the app is running, from a kernel flock the app
// holds for its whole life on <dir>/.app-running.lock. The OS drops the lock
// when the process exits or crashes, so a stale file cannot fool this: only a
// live holder makes the non-blocking try fail. A missing file means not
// running. The probe holds the lock for microseconds; the app takes it with a
// blocking acquire, so the two cannot starve each other.
func AppRunning(dir string) bool { return appRunning(filepath.Join(dir, PresenceFile)) }

// PresenceFile is the lock file the app holds while it runs.
const PresenceFile = ".app-running.lock"
