package buildslot

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Priority is a job's class: where it queues and how it runs.
//
// Mechanism (2026-11-25): with several builds running, the app competes with
// them for CPU and I/O. Background work runs at background QoS so the system
// favors the app and interactive work; fast work (pushes, landings, short
// focused tests) gets a reserved slot and is never demoted.
type Priority string

const (
	PriorityFast       Priority = "fast"
	PriorityNormal     Priority = "normal"
	PriorityBackground Priority = "background"
)

// ParsePriority validates an explicit --priority value.
func ParsePriority(s string) (Priority, error) {
	switch p := Priority(strings.ToLower(strings.TrimSpace(s))); p {
	case PriorityFast, PriorityNormal, PriorityBackground:
		return p, nil
	}
	return "", fmt.Errorf("unknown priority %q (fast|normal|background)", s)
}

// fastLabels is the whole definition of a "short focused job": an explicit
// --priority fast, or one of these labels. Duration is never guessed.
var fastLabels = map[string]bool{
	"push-main":    true, // the pre-push suite of a Commandem push
	"land":         true,
	"landing":      true,
	"focused-test": true, // a short, filtered test run
}

var backgroundLabels = map[string]bool{
	"menubar-build":      true, // post-commit release app build
	"build":              true, // menubar/build.sh default label
	"swift-test-focused": true,
	"swift-rerun-failed": true,
	"harness-mutants":    true,
}

// DefaultPriority is the class a label gets when --priority is not given:
// the fast set above, background for release builds and lane test runs
// (a "test" or "go-test" label prefix included), normal otherwise.
func DefaultPriority(label string) Priority {
	l := strings.ToLower(strings.TrimSpace(label))
	switch {
	case fastLabels[l]:
		return PriorityFast
	case backgroundLabels[l], strings.HasPrefix(l, "test"), strings.HasPrefix(l, "go-test"), strings.HasPrefix(l, "swift-test"):
		return PriorityBackground
	}
	return PriorityNormal
}

// WrapArgv returns the command line that runs argv at the class's priority.
// Only background changes anything. On macOS it is `taskpolicy -b` (background
// QoS and throttled I/O, inherited by the child's descendants, no root); on
// other Unix systems `nice -n 10`. When the tool is missing it returns argv
// unchanged and ok=false so the caller can say so. lookPath is injectable.
func WrapArgv(goos string, p Priority, argv []string, lookPath func(string) (string, error)) (wrapped []string, ok bool) {
	if p != PriorityBackground {
		return argv, true
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	var pre []string
	switch goos {
	case "darwin":
		path := "/usr/sbin/taskpolicy"
		if _, err := os.Stat(path); err != nil {
			var lerr error
			if path, lerr = lookPath("taskpolicy"); lerr != nil {
				return argv, false
			}
		}
		pre = []string{path, "-b"}
	case "windows":
		return argv, false
	default:
		path, err := lookPath("nice")
		if err != nil {
			return argv, false
		}
		pre = []string{path, "-n", "10"}
	}
	return append(pre, argv...), true
}
