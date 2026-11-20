// Package longrun ports beacon's long-running-job tracking: process
// detection via process_pattern + pgrep, log_glob latest-file resolution,
// completion_marker / progress_regex parsing. This is phase 11d of the
// absorption: commandem computes the same RunningPID / LastCompletion /
// progress fields beacon used to surface via its status output, but
// directly from filesystem + process state instead of asking beacon.
package longrun

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
	"sync"

	"github.com/CommandemAI/commandem/internal/registry"
)

// State is the long-running-job snapshot for one project. Mirrors
// beacon's per-row schema where it overlaps (running_pid,
// last_completion, etc.); fields are pointers when "absent" is
// distinct from "zero/empty".
type State struct {
	RunningPID     *int
	RunningElapsed string
	LastCompletion string
	// LastCompletionAt is the latest log's mtime (RFC3339), the clock the
	// finished-run attention window ages from. Empty when unknown.
	LastCompletionAt string
	Completed        bool // true iff completion_marker found in latest log
	Error            string
	ProgressDone     *int
	ProgressTotal    *int
}

// Inspect returns the long-running state for a project. Nil State + nil
// error means "not a long-running project" (no process_pattern).
// Per-step failures (glob errors, unreadable log, etc.) land in
// State.Error rather than the error return so one bad project doesn't
// kill the source fan-out.
func Inspect(ctx context.Context, cfg registry.ProjectConfig) (*State, error) {
	if cfg.ProcessPattern == "" {
		return nil, nil // not a long-running project
	}

	state := &State{}

	// Process detection: pgrep -f matches anywhere in the command line,
	// which is what beacon's process_pattern semantics expects.
	if pid := pgrepFirst(ctx, cfg.ProcessPattern); pid > 0 {
		state.RunningPID = &pid
		if e := psElapsed(ctx, pid); e != "" {
			state.RunningElapsed = e
		}
	}

	// Latest log via log_glob (relative to working_dir).
	if cfg.LogGlob != "" {
		latest, latestErr := findLatestLog(cfg.WorkingDir, cfg.LogGlob)
		if latestErr != nil {
			state.Error = latestErr.Error()
			return state, nil
		}
		if latest != "" {
			state.LastCompletion = filepath.Base(latest)
			if info, err := os.Stat(latest); err == nil {
				state.LastCompletionAt = info.ModTime().UTC().Format(time.RFC3339)
			}
			if content, err := readTail(latest, 64*1024); err == nil {
				if cfg.CompletionMarker != "" && strings.Contains(content, cfg.CompletionMarker) {
					state.Completed = true
				}
				if cfg.ProgressRegex != "" {
					if done, ok := lastProgress(content, cfg.ProgressRegex); ok {
						state.ProgressDone = &done
					}
				}
				if cfg.ProgressTotal > 0 {
					total := cfg.ProgressTotal
					state.ProgressTotal = &total
				}
			}
		}
	}

	return state, nil
}

// pgrepFirst returns the first matching PID, or 0 if no match. Uses
// `pgrep -f` so the pattern matches against the full command line.
func pgrepFirst(ctx context.Context, pattern string) int {
	out, err := exec.CommandContext(ctx, "pgrep", "-f", pattern).Output()
	if err != nil {
		// pgrep returns exit 1 when no match; that's a non-error here.
		return 0
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return 0
	}
	pid, err := strconv.Atoi(lines[0])
	if err != nil {
		return 0
	}
	return pid
}

// psElapsed returns the elapsed-time string for a pid via `ps -o etime=`.
// Format is one of "MM:SS", "HH:MM:SS", or "DD-HH:MM:SS" (macOS BSD ps).
func psElapsed(ctx context.Context, pid int) string {
	out, err := exec.CommandContext(ctx, "ps", "-o", "etime=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// findLatestLog returns the absolute path of the most-recently-modified
// file matching working_dir/logGlob, or "" if no match. An ABSOLUTE logGlob
// (e.g. "/tmp/train-*.log", "~/Library/Logs/x.log") is used as-is -- a
// long-running job whose log lives OUTSIDE the repo (a /tmp scratch log, a
// system log dir) can still be tracked; only a relative glob is joined to the
// working dir. `~` is expanded first so a home-relative glob works too.
func findLatestLog(workingDir, logGlob string) (string, error) {
	pattern := support.ExpandHome(logGlob)
	if !filepath.IsAbs(pattern) {
		pattern = filepath.Join(workingDir, pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", fmt.Errorf("glob %s: %w", pattern, err)
	}
	var latest string
	var latestMtime int64
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil {
			continue
		}
		if t := info.ModTime().Unix(); t > latestMtime {
			latestMtime = t
			latest = m
		}
	}
	return latest, nil
}

// readTail returns the last `limit` bytes of a file as a string.
// Reading the tail (instead of the whole file) keeps long-running logs
// cheap to scan; a 64KB tail is more than enough for completion
// markers and recent progress lines.
func readTail(path string, limit int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() > limit {
		if _, err := f.Seek(info.Size()-limit, io.SeekStart); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

var (
	compiledRegexCache   = make(map[string]*regexp.Regexp)
	compiledRegexCacheMu sync.Mutex
)

// cachedCompile returns a compiled regexp for pattern, caching it for
// future calls. Returns nil on invalid patterns.
func cachedCompile(pattern string) *regexp.Regexp {
	compiledRegexCacheMu.Lock()
	defer compiledRegexCacheMu.Unlock()
	if re, ok := compiledRegexCache[pattern]; ok {
		return re
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	compiledRegexCache[pattern] = re
	return re
}

// lastProgress finds the last match of progressRegex in content and
// returns the first captured group as an integer. The regex is
// expected to have a single capture group around the progress number
// (e.g., `window (\d+) done`).
func lastProgress(content, progressRegex string) (int, bool) {
	re := cachedCompile(progressRegex)
	if re == nil {
		return 0, false
	}
	matches := re.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return 0, false
	}
	last := matches[len(matches)-1]
	if len(last) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(last[1])
	if err != nil {
		return 0, false
	}
	return n, true
}
