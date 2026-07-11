// Package log provides leveled diagnostic logging for commandem. All
// output goes to stderr; user-facing messages stay in the verb layer
// as direct fmt.Fprintf(os.Stderr, ...) calls. This package is for
// developer/operator diagnostics only.
//
// Usage: call Init() once from main (reads COMMANDEM_LOG_LEVEL env),
// then Debugf/Infof/Warnf/Errorf anywhere. Thread-safe (atomic
// level). No file rotation, no structured JSON -- just leveled
// stderr, the simplest thing that helps.
package log

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// Level controls verbosity. Default is Info.
type Level int32

const (
	Debug Level = iota
	Info
	Warn
	Error
)

// level is the package-global threshold. Messages below this level
// are suppressed. Stored as int32 for atomic load/store.
var level atomic.Int32

func init() {
	level.Store(int32(Info))
}

// Init reads COMMANDEM_LOG_LEVEL from the environment and sets the
// package-level threshold. Valid values: "debug", "info" (default),
// "warn", "error". Unrecognized values fall back to Info. Called
// once from main().
func Init() {
	if v := os.Getenv("COMMANDEM_LOG_LEVEL"); v != "" {
		level.Store(int32(parseLevel(v)))
	}
}

// SetLevel sets the threshold programmatically (useful in tests).
func SetLevel(l Level) {
	level.Store(int32(l))
}

// GetLevel returns the current threshold.
func GetLevel() Level {
	return Level(level.Load())
}

func parseLevel(s string) Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return Debug
	case "info":
		return Info
	case "warn":
		return Warn
	case "error":
		return Error
	default:
		return Info
	}
}

func logf(l Level, tag, format string, args ...any) {
	if Level(level.Load()) > l {
		return
	}
	msg := fmt.Sprintf(format, args...)
	// Timestamp every line: the launchd daemon/runner write stderr to a
	// log file over days, where "when did this happen" is otherwise
	// unanswerable. Local time, second precision -- enough to correlate
	// events without sub-second/zone noise.
	ts := time.Now().Format("2006-01-02 15:04:05")
	fmt.Fprintf(os.Stderr, "commandem: %s [%s] %s\n", ts, tag, msg)
}

// Debugf logs at Debug level.
func Debugf(format string, args ...any) { logf(Debug, "debug", format, args...) }

// Infof logs at Info level.
func Infof(format string, args ...any) { logf(Info, "info", format, args...) }

// Warnf logs at Warn level.
func Warnf(format string, args ...any) { logf(Warn, "warn", format, args...) }

// Errorf logs at Error level.
func Errorf(format string, args ...any) { logf(Error, "error", format, args...) }
