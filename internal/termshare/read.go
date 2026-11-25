package termshare

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Caps on what one read may return. They are fixed: no flag lifts them.
const (
	DefaultReadLines = 200
	MaxReadLines     = 400
	MaxReadBytes     = 64 << 10
)

// ErrSandboxed is what a Source returns when the terminal state it needs
// cannot be read because the caller is sandboxed (EACCES or EPERM on the
// protected stores). It is not the same as a tab that does not exist.
var ErrSandboxed = errors.New("terminal state is not readable from this sandbox")

// IsSandboxed reports whether err means a permission denial on protected
// terminal state.
func IsSandboxed(err error) bool {
	return errors.Is(err, ErrSandboxed) || errors.Is(err, fs.ErrPermission)
}

// ErrTabGone is what a Source returns for an unknown or closed tab.
var ErrTabGone = errors.New("terminal tab not found")

// TabInfo is what the read path needs to know about one holder.
type TabInfo struct {
	ID      string
	Origin  string // "owner" or "agent", from the holder's record
	Label   string
	Running bool
}

// Source is the holder side of a read: a lookup bound to one project and the
// screen text of one tab. cmd/commandem adapts terminals.Manager to it.
type Source interface {
	Lookup(id string) (TabInfo, error)
	Hardcopy(ctx context.Context, id string) (string, error)
}

// ReadRequest describes one read of a tab's text by an agent.
type ReadRequest struct {
	Project    string
	Tab        string
	Lines      int
	Via        string // "cli" or "mcp"
	Agent      string
	Lane       string
	Unattended bool // COMMANDEM_AGENT_RUN is set
	Plugin     bool // COMMANDEM_PLUGIN is set
	Restricted bool // the project's privacy classification is restricted
}

// ReadResult is the text served, already redacted and capped.
type ReadResult struct {
	Tab        string `json:"tab"`
	Origin     string `json:"origin"`
	Label      string `json:"label,omitempty"`
	Text       string `json:"text"`
	Lines      int    `json:"lines"`
	Bytes      int    `json:"bytes"`
	Redactions int    `json:"redactions"`
	Truncated  bool   `json:"truncated"`
}

// Refusal is a read that was not served. Reason is from RefusalReasons.
type Refusal struct{ Reason string }

func (r *Refusal) Error() string {
	switch r.Reason {
	case "not_shared":
		return "this terminal is not shared with agents; the owner turns that on from its tab menu or `commandem terminal share`"
	case "plugin":
		return "plugins cannot read terminals"
	case "restricted_project":
		return "terminals of a restricted project are never readable by agents"
	case "tab_gone":
		return "no such running terminal in this project"
	case "sandboxed":
		return ErrSandboxed.Error()
	}
	return "refused: " + r.Reason
}

var (
	csiRe = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
	oscRe = regexp.MustCompile("\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")
	dcsRe = regexp.MustCompile("\x1b[P^_X][^\x1b]*\x1b\\\\")
)

// Sanitize removes escape sequences and control characters from screen text,
// keeping newline and tab. What an agent receives is plain text.
func Sanitize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = dcsRe.ReplaceAllString(s, "")
	s = oscRe.ReplaceAllString(s, "")
	s = csiRe.ReplaceAllString(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == utf8.RuneError:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// unwrapRows rejoins rows that the screen wrapped. A hardcopy dump has one row
// per screen row, and a long line fills the window's width and continues on
// the next row, so a secret can straddle the break and escape every pattern.
// Every row as wide as the widest row in the dump (the window width, since no
// row can be wider) is joined to the row after it. Redaction runs on the
// joined copy. A line that merely happens to be exactly that wide is joined
// with its neighbor too, which costs only a missing line break. Rows narrower
// than 20 columns are never treated as wrapped.
func unwrapRows(text string) string {
	lines := strings.Split(text, "\n")
	width := 0
	for i, l := range lines {
		l = strings.TrimRight(l, " \t")
		lines[i] = l
		if n := utf8.RuneCountInString(l); n > width {
			width = n
		}
	}
	if width < 20 {
		return strings.Join(lines, "\n")
	}
	var out []string
	var cur strings.Builder
	for i, l := range lines {
		cur.WriteString(l)
		if utf8.RuneCountInString(l) == width && i+1 < len(lines) {
			continue
		}
		out = append(out, cur.String())
		cur.Reset()
	}
	return strings.Join(out, "\n")
}

// Prepare turns raw screen text into what an agent may see: sanitized,
// redacted (always, regardless of COMMANDEM_NO_REDACT), trailing blank space
// trimmed, then cut to the last maxLines lines and maxBytes bytes.
func Prepare(raw string, maxLines, maxBytes int) (text string, redactions int, truncated bool) {
	text = unwrapRows(Sanitize(raw))
	text, redactions = secrets.Redact(text)
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
		truncated = true
	}
	text = strings.Join(lines, "\n")
	if len(text) > maxBytes {
		text = text[len(text)-maxBytes:]
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		}
		for !utf8.ValidString(text) && len(text) > 0 {
			text = text[1:]
		}
		truncated = true
	}
	return text, redactions, truncated
}

var identRe = regexp.MustCompile(`[^A-Za-z0-9._:@/ -]`)

// CleanIdent bounds a requester's self-reported name before it reaches the
// access log. The environment that carries it is forgeable, so the log keeps
// only a short plain label.
func CleanIdent(s string) string {
	s = identRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

var tabIDRe = regexp.MustCompile(`^[a-f0-9]{24}$`)

func (r ReadRequest) receipt(kind, origin, text, result, reason string) Access {
	a := NewAccess(kind, r.Project, "", origin, text)
	if tabIDRe.MatchString(r.Tab) {
		a.Tab = r.Tab
	}
	a.Requester = Requester{Agent: CleanIdent(r.Agent), Lane: CleanIdent(r.Lane), Via: r.Via}
	a.Result, a.Reason, a.Unattended = result, reason, r.Unattended
	return a
}

func refuse(req ReadRequest, kind, origin, reason string) error {
	// A refusal is refused even when the receipt cannot be written.
	_ = AppendAccess(req.receipt(kind, origin, "", ResultRefused, reason))
	return &Refusal{Reason: reason}
}

// Read serves one read of a shared tab, or refuses it. Every outcome, served
// or refused, appends a content-free row to the access log; if that row cannot
// be written the text is not released.
func Read(ctx context.Context, src Source, req ReadRequest) (ReadResult, error) {
	if req.Via != "cli" && req.Via != "mcp" {
		return ReadResult{}, fmt.Errorf("terminal read: unknown channel %q", req.Via)
	}
	if req.Plugin {
		return ReadResult{}, refuse(req, AccessRead, "", "plugin")
	}
	if req.Restricted {
		return ReadResult{}, refuse(req, AccessRead, "", "restricted_project")
	}
	tab, err := src.Lookup(req.Tab)
	if err != nil && IsSandboxed(err) {
		return ReadResult{}, refuse(req, AccessRead, "", "sandboxed")
	}
	if err != nil || !tab.Running {
		return ReadResult{}, refuse(req, AccessRead, "", "tab_gone")
	}
	share, err := LoadShare()
	if err != nil {
		if IsSandboxed(err) {
			return ReadResult{}, refuse(req, AccessRead, tab.Origin, "sandboxed")
		}
		return ReadResult{}, refuse(req, AccessRead, tab.Origin, "not_shared")
	}
	origin := EffectiveOrigin(share, tab.ID, tab.Origin)
	if !EffectiveShared(share, tab.ID, tab.Origin) {
		return ReadResult{}, refuse(req, AccessRead, origin, "not_shared")
	}
	n := req.Lines
	if n <= 0 {
		n = DefaultReadLines
	}
	if n > MaxReadLines {
		n = MaxReadLines
	}
	raw, err := src.Hardcopy(ctx, tab.ID)
	if err != nil {
		return ReadResult{}, fmt.Errorf("terminal read: %w", err)
	}
	text, redactions, truncated := Prepare(raw, n, MaxReadBytes)
	row := req.receipt(AccessRead, origin, text, ResultServed, "")
	row.Redactions = redactions
	if err := AppendAccess(row); err != nil {
		return ReadResult{}, fmt.Errorf("terminal read: the access log is unavailable, so nothing was released: %w", err)
	}
	return ReadResult{Tab: tab.ID, Origin: origin, Label: CleanIdent(tab.Label), Text: text,
		Lines: row.Lines, Bytes: row.Bytes, Redactions: redactions, Truncated: truncated}, nil
}

// ReadAccess returns the receipts for a project, oldest first, newer than
// since (zero means all). Unreadable lines are skipped.
func ReadAccess(project string, since time.Time) ([]Access, error) {
	f, err := os.Open(AccessPath())
	if errors.Is(err, os.ErrNotExist) {
		return []Access{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []Access{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var a Access
		if json.Unmarshal(sc.Bytes(), &a) != nil || a.Project != project {
			continue
		}
		if !since.IsZero() {
			at, err := time.Parse(time.RFC3339, a.At)
			if err != nil || at.Before(since) {
				continue
			}
		}
		out = append(out, a)
	}
	return out, sc.Err()
}
