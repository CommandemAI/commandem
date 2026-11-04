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

// ErrSpotlightUnavailable means the Spotlight source cannot be used here
// (non-macOS, mdfind missing, or it failed). Callers fall back to the folder.
var ErrSpotlightUnavailable = errors.New("spotlight unavailable")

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
// only image files are kept. Any failure returns ErrSpotlightUnavailable.
func SpotlightSince(ctx context.Context, run Runner, since time.Time) ([]Shot, error) {
	if runtime.GOOS != "darwin" {
		return nil, ErrSpotlightUnavailable
	}
	date := "$time.today(-30)"
	if !since.IsZero() {
		date = "$time.iso(" + since.UTC().Format("2006-01-02T15:04:05Z") + ")"
	}
	out, err := run(ctx, "mdfind", "kMDItemIsScreenCapture == 1 && kMDItemFSContentChangeDate >= "+date)
	if err != nil {
		return nil, ErrSpotlightUnavailable
	}
	return parseMdfind(out), nil
}

func parseMdfind(out []byte) []Shot {
	var shots []Shot
	for _, line := range bytes.Split(out, []byte("\n")) {
		p := strings.TrimSpace(string(line))
		if p == "" || !hasImageExt(strings.ToLower(p)) {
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
