package buildslot

import (
	"fmt"
	"os/exec"
	"strings"
)

// Priority is a job's class: where it queues and how it runs.
//
// Mechanism (2026-11-25): with several builds running, the app competes with
// them for CPU. Background work is niced so the system favors the app and
// interactive work (no background QoS: it throttled too hard); fast work (pushes, landings, short
// focused tests) gets a reserved slot and is never demoted.
type Priority string

const (
	PriorityFast       Priority = "fast"
	PriorityNormal     Priority = "normal"
	PriorityBackground Priority = "background"
	// PriorityRelease is for an RC or release build the owner is waiting on: it
	// queues ahead of normal and background jobs and bypasses the load-adaptive
	// hold (never the hard ceiling), and it never interrupts a running job.
	// Owner-chosen only: refused in unattended runs and plugins.
	PriorityRelease Priority = "release"
)

// ParsePriority validates an explicit --priority value.
func ParsePriority(s string) (Priority, error) {
	switch p := Priority(strings.ToLower(strings.TrimSpace(s))); p {
	case PriorityFast, PriorityNormal, PriorityBackground, PriorityRelease:
		return p, nil
	}
	return "", fmt.Errorf("unknown priority %q (fast|normal|background|release)", s)
}

// fastLabels is the whole definition of a "short focused job": an explicit
// --priority fast, or one of these labels. Duration is never guessed.
var fastLabels = map[string]bool{
	"push-main":    true, // the pre-push suite of a Commandem push
	"land":         true,
	"landing":      true,
	"focused-test": true, // a short, filtered test run
}

// backgroundLabels are jobs nobody waits on. Release builds and commit-gating
// hooks are NOT here: a person or a commit waits on them. Evidence
// (runs.jsonl, 2026-11-25): swift-test-focused under `taskpolicy -b` ran 53 s
// once and 1919 s another time, against 202-237 s at normal priority; the
// post-commit app build ran 44+ minutes while the owner waited on it.
var backgroundLabels = map[string]bool{
	"swift-rerun-failed": true,
	"harness-mutants":    true,
}

// DefaultPriority is the class a label gets when --priority is not given:
// the fast set above, background for unattended lane test runs (a "test" or
// "go-test" label prefix), normal otherwise.
func DefaultPriority(label string) Priority {
	l := strings.ToLower(strings.TrimSpace(label))
	switch {
	case fastLabels[l]:
		return PriorityFast
	case backgroundLabels[l], strings.HasPrefix(l, "test"), strings.HasPrefix(l, "go-test"):
		return PriorityBackground
	}
	return PriorityNormal
}

// Mechanisms recorded in the run log.
const (
	MechanismNone = ""
	MechanismNice = "nice10"
)

// WrapArgv returns the command line that runs argv at the class's priority,
// and the mechanism applied. Only background changes anything: `nice -n 10`
// on every Unix. It deliberately does not use macOS `taskpolicy -b`, whose
// background QoS pins work to efficiency cores and throttles I/O (measured
// 9x slowdowns on work people wait on). When nice is missing it returns argv
// unchanged and ok=false so the caller can say so. lookPath is injectable.
func WrapArgv(goos string, p Priority, argv []string, lookPath func(string) (string, error)) (wrapped []string, mechanism string, ok bool) {
	if p != PriorityBackground {
		return argv, MechanismNone, true
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if goos == "windows" {
		return argv, MechanismNone, false
	}
	path, err := lookPath("nice")
	if err != nil {
		return argv, MechanismNone, false
	}
	return append([]string{path, "-n", "10"}, argv...), MechanismNice, true
}
