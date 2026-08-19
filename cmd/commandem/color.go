package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// CLI color + a cold-fetch spinner. Kept cmd-side (presentation only) and
// dep-free: TTY detection is a stdlib char-device stat, so no x/term dep.
//
// Doctrine: color is OFF unless stdout is a real terminal, so piped output
// (jq, files, the golden/e2e harness) stays byte-identical plain text. The
// NO_COLOR convention (https://no-color.org) and a COMMANDEM_COLOR override
// (always|never|auto) both win over auto-detection. Two consumers today
// (status, health); if a third appears this graduates to internal/.

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
)

var (
	colorOnce     sync.Once
	colorEnabled  bool
	colorOverride *bool // test seam: when non-nil, wins over detection
)

// useColor reports whether ANSI color should be emitted on stdout.
func useColor() bool {
	if colorOverride != nil {
		return *colorOverride
	}
	colorOnce.Do(func() {
		switch strings.ToLower(os.Getenv("COMMANDEM_COLOR")) {
		case "always", "force", "1", "yes":
			colorEnabled = true
			return
		case "never", "off", "0", "no":
			colorEnabled = false
			return
		}
		if _, ok := os.LookupEnv("NO_COLOR"); ok {
			colorEnabled = false
			return
		}
		colorEnabled = isTerminal(os.Stdout)
	})
	return colorEnabled
}

// isTerminal reports whether f is a character device (a terminal), using a
// stat rather than a platform ioctl so it needs no dependency.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// stdinIsInteractive reports whether stdin can actually answer a prompt.
//
// isTerminal alone is NOT enough here, and the difference is load-bearing:
// it stats for a character device, and /dev/null IS one -- so a redirected
// or test-harness stdin looks like a terminal, the prompt fires, the read
// hits EOF, and the answer counts as "no". That failure is silent and it
// breaks automation rather than protecting anyone (it took out the e2e
// harness the moment `add` grew a confirmation). A false positive is
// harmless for colour, which is the only thing isTerminal guarded before.
func stdinIsInteractive() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return false // pipe or file
	}
	// /dev/null is a character device too, and it is what exec.Cmd hands a
	// child with no Stdin -- so compare the DEVICE, not the mode. (FileInfo's
	// Name() is the *os.File's name, "stdin", never the device, which is the
	// trap this comment exists to save the next person from.)
	if devNull, err := os.Stat(os.DevNull); err == nil && os.SameFile(info, devNull) {
		return false
	}
	return true
}

// paint wraps s in the given ANSI code(s) when color is enabled, else returns
// s untouched. Codes are concatenated (e.g. bold+red).
func paint(s string, codes ...string) string {
	if !useColor() || len(codes) == 0 {
		return s
	}
	return strings.Join(codes, "") + s + ansiReset
}

// colorizeStateSummary tints a projectStateSummary string by its leading
// state word so FAILING/ERROR read red and OK reads green at a glance.
func colorizeStateSummary(s string) string {
	if !useColor() {
		return s
	}
	switch {
	case strings.HasPrefix(s, "FAILING"), strings.HasPrefix(s, "ERROR"):
		return paint(s, ansiRed)
	case strings.HasPrefix(s, "OK"):
		return paint(s, ansiGreen)
	case strings.HasPrefix(s, "running"), strings.HasPrefix(s, "finished"):
		return paint(s, ansiCyan)
	default:
		return s
	}
}

// colorizeGlyph tints a health glyph ([ok]/[!]/[-]/[?]) by status.
func colorizeGlyph(glyph, status string) string {
	if !useColor() {
		return glyph
	}
	switch status {
	case "pass":
		return paint(glyph, ansiGreen)
	case "fail":
		return paint(glyph, ansiRed)
	default:
		return paint(glyph, ansiDim)
	}
}

// spinner is a stderr-only "working..." indicator for operations (like a cold
// status fetch) that can take a couple of seconds. It writes nothing unless
// stderr is a TTY and the work outlasts a short grace period, so the fast
// cached path and piped/test output stay clean.
type spinner struct {
	stop chan struct{}
	done chan struct{}
}

func startSpinner(msg string) *spinner {
	if !isTerminal(os.Stderr) {
		return nil
	}
	s := &spinner{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		// Grace period: don't flash for sub-150ms (cached) fetches.
		select {
		case <-s.stop:
			return
		case <-time.After(150 * time.Millisecond):
		}
		i := 0
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for {
			fmt.Fprintf(os.Stderr, "\r%c %s", frames[i%len(frames)], msg)
			select {
			case <-s.stop:
				fmt.Fprint(os.Stderr, "\r\033[K") // clear the line
				return
			case <-tick.C:
				i++
			}
		}
	}()
	return s
}

// Stop halts the spinner and clears its line. Safe on a nil spinner.
func (s *spinner) Stop() {
	if s == nil {
		return
	}
	close(s.stop)
	<-s.done
}
