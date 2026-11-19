// Package quick is the data layer behind `commandem quick` -- the composer's
// QUICK ACTIONS menu (owner request 2026-10-29: "the actions menu seems like
// a dud so far ... frequent and useful messages, user scripts, stuff like
// that ... down here in the chat input area"). Route, never rebuild: every
// section is a thin read over an EXISTING subsystem --
//
//   - frequent:  internal/suggest's retrieval ranking over harvested prompts
//     (no model call, no --generate);
//   - saved:     internal/recipe's prompt-template library;
//   - scripts:   the project's own manifest commands (check/run/deploy),
//     installed plugins, and the additive `[[script]]` manifest table
//     (internal/registry.Script);
//   - context:   internal/recipe.Render's own {{diff}}/{{status}}/{{files}}
//     placeholder machinery, redacted.
//
// This package holds only what is PURE and testable without a project
// registry or a subprocess: the JSON-stable shapes, a bounded script
// executor, and small helpers (template input detection, redaction+preview).
// Everything that needs the registry, conversation history, or the plugin
// directory is gathered in cmd/commandem/quick.go and handed in -- the same
// "pure core, injected IO" split internal/suggest and internal/autopilot use.
package quick

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Status is the explicit disposition every section carries -- CLAUDE.md's
// "no silent empty" rule: a section is never just an empty array with no
// explanation of why.
type Status string

const (
	// StatusOK means the section computed normally and has >=0 items; an
	// empty Items with StatusOK would be a bug (use StatusEmpty instead).
	StatusOK Status = "ok"
	// StatusEmpty means the section ran fine but genuinely has nothing to
	// show right now (e.g. no prior prompts yet, no [[script]] declared).
	StatusEmpty Status = "empty"
	// StatusUnavailable means the section could not be computed at all
	// (e.g. no in-repo commandem.toml to read [[script]] from, no claude
	// session history readable).
	StatusUnavailable Status = "unavailable"
)

// Section is embedded (not nested) into each concrete section type so its
// fields flatten into the same JSON level -- {"status":...,"reason":...,
// "items":[...]} -- rather than nesting under a "section" key.
type Section struct {
	Status Status `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// OK returns a Section in the normal case.
func OK() Section { return Section{Status: StatusOK} }

// Empty returns a Section with an explicit, human-readable reason.
func Empty(reason string) Section { return Section{Status: StatusEmpty, Reason: reason} }

// Unavailable returns a Section with an explicit, human-readable reason.
func Unavailable(reason string) Section { return Section{Status: StatusUnavailable, Reason: reason} }

// FrequentItem is one retrieved prior-prompt suggestion (internal/suggest's
// Suggestion, trimmed to what the composer menu needs).
type FrequentItem struct {
	// ID is the stable pin id: "freq:" + hash of the normalized text.
	ID     string  `json:"id,omitempty"`
	Text   string  `json:"text"`
	Reason string  `json:"reason,omitempty"`
	Score  float64 `json:"score,omitempty"`
	// Agent/Profile name the transcript source the prompt came from; used
	// only for the bounded ranking boost, never as a filter.
	Agent   string `json:"agent,omitempty"`
	Profile string `json:"profile,omitempty"`
	Pinned  bool   `json:"pinned,omitempty"`
}

// FrequentSection is the top ~6 of the user's own frequent/relevant past
// messages for this project (free; no model call).
type FrequentSection struct {
	Section
	Items []FrequentItem `json:"items"`
}

// SavedItem is one user prompt template from the recipe library.
type SavedItem struct {
	ID          string `json:"id,omitempty"`
	Pinned      bool   `json:"pinned,omitempty"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Builtin     bool   `json:"builtin"`
	// NeedsInput reports whether the template references {{input}} -- the
	// composer seeds the cursor at that slot instead of appending blindly.
	NeedsInput bool `json:"needs_input"`
}

// SavedSection lists saved prompt templates: user recipes first, then a few
// builtins.
type SavedSection struct {
	Section
	Items []SavedItem `json:"items"`
}

// ScriptKind identifies where a runnable script came from.
type ScriptKind string

const (
	// ScriptKindManifest is one of the project's own check/run/deploy
	// commands.
	ScriptKindManifest ScriptKind = "manifest"
	// ScriptKindPlugin is an installed commandem plugin, run the same way
	// `commandem <name>` would dispatch it (so it keeps every install-time
	// rail -- sha re-verify, sandboxing, the agent-run refusal).
	ScriptKindPlugin ScriptKind = "plugin"
	// ScriptKindDeclared is one entry of the project's own `[[script]]`
	// manifest table.
	ScriptKindDeclared ScriptKind = "declared"
)

// ScriptItem is one runnable "user script" the quick-actions menu can
// dispatch via `commandem quick <pattern> --run <id>`.
type ScriptItem struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Kind        ScriptKind `json:"kind"`
	Command     string     `json:"command,omitempty"`
	Description string     `json:"description,omitempty"`
	// Outward marks a script that is outward-facing (today: the manifest's
	// deploy_command) -- `--run` refuses it without --yes.
	Outward bool `json:"outward,omitempty"`
	Pinned  bool `json:"pinned,omitempty"`
}

// ScriptsSection lists runnable scripts from the manifest commands,
// installed plugins, and the project's own `[[script]]` table.
type ScriptsSection struct {
	Section
	Items []ScriptItem `json:"items"`
}

// ContextItem is one insertable context snippet (a diff summary, git
// status, or the project's last known failing checks).
type ContextItem struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Preview string `json:"preview"`
	Bytes   int    `json:"bytes"`
	// Truncated means Preview was cut from a larger value (bounded on
	// purpose -- a read cap is not a render cap, but the composer draft is
	// user-editable text, not a layout surface, so the bound here exists to
	// keep one script output from ballooning a message, not to avoid a
	// SwiftUI layout cost).
	Truncated bool `json:"truncated,omitempty"`
}

// ContextSection lists insertable context snippets.
type ContextSection struct {
	Section
	Items []ContextItem `json:"items"`
}

// Quick is the full `commandem quick <pattern> --json` payload, nested under
// a top-level "quick" key per the CLI convention (an object, never a bare
// array, so schema_version-style metadata can grow later without breaking a
// consumer that decodes this shape).
type Quick struct {
	Project string `json:"project"`
	// Cache is "live" (computed now), "cached" (served by --cached) or
	// "empty" (--cached with nothing usable on disk).
	Cache    string `json:"cache,omitempty"`
	CachedAt string `json:"cached_at,omitempty"`
	Stale    bool   `json:"stale,omitempty"`
	// Freshness of a cached payload: age, and the git HEAD then vs now (read
	// from .git without running git). Cached Context must not be inserted
	// into a prompt as current when HeadChanged is true or the age is large.
	AgeSeconds  *int64          `json:"age_seconds,omitempty"`
	CachedHead  string          `json:"cached_head,omitempty"`
	Head        string          `json:"head,omitempty"`
	HeadChanged *bool           `json:"head_changed,omitempty"`
	SourceMS    *SourceMS       `json:"source_ms,omitempty"`
	Pinned      *PinnedSection  `json:"pinned,omitempty"`
	Frequent    FrequentSection `json:"frequent"`
	Saved       SavedSection    `json:"saved"`
	Scripts     ScriptsSection  `json:"scripts"`
	Context     ContextSection  `json:"context"`
}

// inputPlaceholderRE matches a recipe template's {{input}} placeholder
// (tolerant of internal whitespace, matching internal/recipe's own
// placeholderRe shape) -- used only to DETECT the reference for the "needs
// input" listing flag; rendering itself always goes through
// internal/recipe.Render (never a second renderer).
var inputPlaceholderRE = regexp.MustCompile(`\{\{\s*input\s*\}\}`)

// NeedsInput reports whether a recipe template references {{input}}, so the
// quick-actions menu can seed the composer's cursor at that slot instead of
// just appending the rendered text.
func NeedsInput(template string) bool { return inputPlaceholderRE.MatchString(template) }

// clipBytes cuts s to at most max bytes on a UTF-8 rune boundary.
func clipBytes(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// RedactedPreview redacts likely secrets out of raw, then bounds it to at
// most max bytes, reporting the ORIGINAL byte length and whether it was cut.
// Redaction runs first so a cut can never leave half a credential unmasked
// (the same ordering internal/secrets' own CLI redaction uses).
func RedactedPreview(raw string, max int) (preview string, originalBytes int, truncated bool) {
	red := secrets.Apply(raw)
	originalBytes = len(red)
	preview, truncated = clipBytes(red, max)
	return preview, originalBytes, truncated
}

// ScriptRunResult is one `--run` execution outcome.
type ScriptRunResult struct {
	Output     string `json:"output"`
	ExitCode   int    `json:"exit_code"`
	Truncated  bool   `json:"truncated,omitempty"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

// DefaultScriptTimeout is the bound applied when the caller doesn't override
// it -- long enough for an ordinary check/build command, short enough that a
// hung script can't wedge the composer's "run" action indefinitely.
const DefaultScriptTimeout = 120 * time.Second

// MaxScriptOutputBytes caps the combined stdout+stderr RunScript returns
// (~16KB per the design: enough to show a real result, bounded so a
// runaway/looping script can't flood the composer or the response).
const MaxScriptOutputBytes = 16 * 1024

// boundedBuffer keeps at most max+1 bytes (the +1 lets the caller detect
// truncation) and silently drops the rest, so a chatty command's memory use
// stays bounded regardless of how much it writes.
type boundedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.max + 1 - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil // never error the caller's writer on overflow
}

// RunScript runs command via `sh -c` in workingDir, bounded by timeout
// (DefaultScriptTimeout if <= 0), capturing combined stdout+stderr up to
// MaxScriptOutputBytes and redacting likely secrets before returning. A
// non-zero exit is reported as ExitCode (Error stays empty); a start
// failure or a timeout is reported via Error/TimedOut. This is the ONE
// executor both a manifest command/`[[script]]` entry AND a listed plugin
// (re-invoked as `commandem <name>`, which keeps every plugin install-time
// rail) run through -- never a free-form caller-chosen command.
func RunScript(ctx context.Context, workingDir, command string, timeout time.Duration) ScriptRunResult {
	if timeout <= 0 {
		timeout = DefaultScriptTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := time.Now()
	c := exec.CommandContext(runCtx, "sh", "-c", command)
	c.Dir = workingDir
	out := &boundedBuffer{max: MaxScriptOutputBytes}
	c.Stdout = out
	c.Stderr = out
	runErr := c.Run()
	elapsed := time.Since(started).Milliseconds()

	raw := out.buf.String()
	captureTruncated := len(raw) > MaxScriptOutputBytes
	if captureTruncated {
		raw = secrets.ApplyTruncatedPrefix(raw)
	}
	preview, _, truncated := RedactedPreview(raw, MaxScriptOutputBytes)
	truncated = truncated || captureTruncated
	res := ScriptRunResult{Output: preview, Truncated: truncated, DurationMS: elapsed}

	if runCtx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		res.ExitCode = -1
		res.Error = "script timed out after " + timeout.String()
		return res
	}
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
			return res
		}
		res.ExitCode = -1
		res.Error = strings.TrimSpace(runErr.Error())
		return res
	}
	res.ExitCode = 0
	return res
}
