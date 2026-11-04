package screenshot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Detector names, used for Shot.Source and the watcher mode.
const (
	SourceFolder    = "folder"
	SourceSpotlight = "spotlight"
	SourceBoth      = "folder+spotlight"
	// ModeOff disables watching entirely (screenshot_sources = "off").
	ModeOff = "off"
)

// ErrSpotlightUnavailable is the parent of every SpotlightError, so
// errors.Is(err, ErrSpotlightUnavailable) still holds for any failure.
var ErrSpotlightUnavailable = errors.New("spotlight unavailable")

// Spotlight failure kinds. Only "missing" and "unsupported" are permanent;
// a timeout under load or a cancel says nothing about the next query.
const (
	ErrKindMissing     = "missing"
	ErrKindTimeout     = "timeout"
	ErrKindCanceled    = "canceled"
	ErrKindFailed      = "failed"
	ErrKindUnsupported = "unsupported"
)

// SpotlightError says why a Spotlight query did not produce a result.
type SpotlightError struct {
	Kind string
	Err  error
}

func (e *SpotlightError) Error() string {
	switch e.Kind {
	case ErrKindMissing:
		return "mdfind not found"
	case ErrKindTimeout:
		return "mdfind timed out"
	case ErrKindCanceled:
		return "mdfind canceled"
	case ErrKindUnsupported:
		return "Spotlight is not available on this platform"
	}
	if e.Err != nil {
		return "mdfind failed: " + e.Err.Error()
	}
	return "mdfind failed"
}

func (e *SpotlightError) Unwrap() error        { return e.Err }
func (e *SpotlightError) Is(target error) bool { return target == ErrSpotlightUnavailable }

// ErrorKind returns the failure kind of err, or "" for nil or a foreign error.
func ErrorKind(err error) string {
	var se *SpotlightError
	if errors.As(err, &se) {
		return se.Kind
	}
	return ""
}

// Permanent reports whether retrying cannot help.
func Permanent(err error) bool {
	k := ErrorKind(err)
	return k == ErrKindMissing || k == ErrKindUnsupported
}

// Runner runs a command and returns its stdout. Injected so the logic is
// testable without defaults or mdfind. The context kills the child on cancel.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// DefaultRunner runs the real command. CommandContext kills the child when
// ctx ends, so no process is orphaned when the watcher exits.
func DefaultRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

// Settings is what the screencapture preferences say about where captures go.
type Settings struct {
	Dir string `json:"dir"`
	// Key is where Dir came from: "location-screenshot", "location" or "default".
	Key string `json:"key"`
	// Target is target-screenshot ("file", "clipboard", "mail", ...); empty
	// when unset, which macOS treats as file.
	Target string `json:"target,omitempty"`
	// TargetIsFile is false only when Target is set to something other than
	// "file": new captures then leave no file in Dir.
	TargetIsFile bool `json:"target_is_file"`
	// Warning is human text when captures will not land in a folder.
	Warning string `json:"warning,omitempty"`
}

func readDefault(run Runner, key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := run(ctx, "defaults", "read", "com.apple.screencapture", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ReadSettings resolves the save folder: location-screenshot, then location,
// then ~/Desktop. It also honours target-screenshot.
func ReadSettings(run Runner) Settings {
	s := Settings{TargetIsFile: true}
	if v := readDefault(run, "location-screenshot"); v != "" {
		s.Dir, s.Key = expandTilde(v), "location-screenshot"
	} else if v := readDefault(run, "location"); v != "" {
		s.Dir, s.Key = expandTilde(v), "location"
	} else {
		s.Dir, s.Key = defaultDir("Desktop"), "default"
	}
	if t := readDefault(run, "target-screenshot"); t != "" {
		s.Target = t
		if !strings.EqualFold(t, "file") {
			s.TargetIsFile = false
			s.Warning = "screenshots are set to go to " + t + ", not a file; new captures will not appear in " + s.Dir
		}
	}
	return s
}

// SpotlightSince asks Spotlight for screen captures changed at or after since
// (zero means the last 30 days). Paths that no longer exist are dropped and
// only image files are kept. A failure returns a *SpotlightError. NOTE: an
// empty, successful result does not mean "no screenshots": mdfind also exits 0
// when indexing is off or a folder is excluded. Use ProbeIndexing for context.
func SpotlightSince(ctx context.Context, run Runner, since time.Time) ([]Shot, error) {
	if runtime.GOOS != "darwin" {
		return nil, &SpotlightError{Kind: ErrKindUnsupported}
	}
	date := "$time.today(-30)"
	if !since.IsZero() {
		date = "$time.iso(" + since.UTC().Format("2006-01-02T15:04:05Z") + ")"
	}
	out, err := run(ctx, "mdfind", "kMDItemIsScreenCapture == 1 && kMDItemFSContentChangeDate >= "+date)
	if err != nil {
		kind := ErrKindFailed
		switch {
		case errors.Is(err, exec.ErrNotFound):
			kind = ErrKindMissing
		case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
			kind = ErrKindTimeout
		case errors.Is(ctx.Err(), context.Canceled):
			kind = ErrKindCanceled
		}
		return nil, &SpotlightError{Kind: kind, Err: err}
	}
	return parseMdfind(out), nil
}

// Indexing states from ProbeIndexing.
const (
	IndexEnabled  = "enabled"
	IndexDisabled = "disabled"
	IndexUnknown  = "unknown"
)

// ProbeIndexing asks `mdutil -s` whether Spotlight indexes the volume holding
// dir (falling back to "/"). It cannot see per-folder exclusions, so "enabled"
// is not proof a given folder is indexed. Any failure is "unknown".
func ProbeIndexing(ctx context.Context, run Runner, dir string) string {
	for _, p := range []string{dir, "/"} {
		if p == "" {
			continue
		}
		out, err := run(ctx, "mdutil", "-s", p)
		if err != nil {
			continue
		}
		l := strings.ToLower(string(out))
		switch {
		case strings.Contains(l, "indexing disabled"):
			return IndexDisabled
		case strings.Contains(l, "indexing enabled"):
			return IndexEnabled
		}
	}
	return IndexUnknown
}

// EmptyNote is the honest sentence for a successful Spotlight query that
// returned nothing.
func EmptyNote(indexing string) string {
	switch indexing {
	case IndexDisabled:
		return "Spotlight returned nothing and indexing is off for this volume"
	case IndexEnabled:
		return "Spotlight returned nothing (indexing is on, but a folder may be excluded); that is not proof there are none"
	}
	return "Spotlight returned nothing; indexing may be off"
}

func parseMdfind(out []byte) []Shot {
	var shots []Shot
	for _, line := range bytes.Split(out, []byte("\n")) {
		// Trim only the line ending: a file name may begin or end with spaces.
		p := strings.TrimRight(string(line), "\r")
		if strings.TrimSpace(p) == "" || !hasImageExt(strings.ToLower(p)) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		shots = append(shots, Shot{Path: p, ModTime: info.ModTime().Unix(), Source: SourceSpotlight})
	}
	return shots
}

// CanonPath is the dedupe key: symlinks resolved when the file exists,
// otherwise just cleaned.
func CanonPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Merge unions shot lists, deduped by canonical path, newest first. A path
// seen by more than one source is labelled "folder+spotlight".
func Merge(lists ...[]Shot) []Shot {
	byPath := map[string]*Shot{}
	var order []string
	for _, l := range lists {
		for _, s := range l {
			k := CanonPath(s.Path)
			if cur, ok := byPath[k]; ok {
				if cur.Source != s.Source && s.Source != "" {
					cur.Source = SourceBoth
				}
				continue
			}
			c := s
			byPath[k] = &c
			order = append(order, k)
		}
	}
	out := make([]Shot, 0, len(order))
	for _, k := range order {
		out = append(out, *byPath[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ModTime > out[j].ModTime })
	return out
}

// UseFolder and UseSpotlight say which detectors a mode enables. An unknown
// mode behaves as the default, folder+spotlight.
func UseFolder(mode string) bool    { return mode != SourceSpotlight && mode != ModeOff }
func UseSpotlight(mode string) bool { return mode != SourceFolder && mode != ModeOff }

// Announcer decides which observed shots are new. Both detectors feed it;
// whichever sees a path first wins and the other is silent. Only files with a
// modification time at or after the watcher start count, so a backlog or a
// moved-in old file is never announced.
type Announcer struct {
	start int64
	seen  map[string]bool
}

// NewAnnouncer starts the clock at start.
func NewAnnouncer(start time.Time) *Announcer {
	return &Announcer{start: start.Unix(), seen: map[string]bool{}}
}

// Observe returns the not-yet-announced shots from one detector, oldest first.
func (a *Announcer) Observe(shots []Shot) []Shot {
	var out []Shot
	for _, s := range shots {
		if s.ModTime < a.start {
			continue
		}
		k := CanonPath(s.Path)
		if a.seen[k] {
			continue
		}
		a.seen[k] = true
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ModTime < out[j].ModTime })
	return out
}

// Tag returns shots labelled with a detector name (Recent leaves Source
// empty so its callers' exact comparisons stay unchanged).
func Tag(shots []Shot, source string) []Shot {
	out := make([]Shot, len(shots))
	for i, s := range shots {
		s.Source = source
		out[i] = s
	}
	return out
}
