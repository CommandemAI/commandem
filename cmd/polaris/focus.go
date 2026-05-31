package main

// `polaris focus` starts a focus session on a project. During focus,
// other projects are treated as lower-priority by the notification
// watcher and the attention bucket renders the focused project
// prominently. The timer runs in the foreground with a countdown
// progress bar; Ctrl-C triggers --stop logic (clean exit with elapsed
// summary).

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// FocusState is persisted in focus.json while a session is active.
type FocusState struct {
	Project         string    `json:"project"`
	Started         time.Time `json:"started"`
	DurationMinutes int       `json:"duration_minutes"`
}

// Remaining returns the time left in the focus session, or zero if
// expired.
func (f *FocusState) Remaining() time.Duration {
	end := f.Started.Add(time.Duration(f.DurationMinutes) * time.Minute)
	rem := time.Until(end)
	if rem < 0 {
		return 0
	}
	return rem
}

func focusPath() string {
	return support.Path("focus.json")
}

func loadFocus() (*FocusState, error) {
	data, err := os.ReadFile(focusPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read focus: %w", err)
	}
	var f FocusState
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse focus: %w", err)
	}
	return &f, nil
}

func saveFocus(f *FocusState) error {
	path := focusPath()
	if path == "" {
		return errors.New("could not resolve support directory")
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o644)
}

func removeFocus() {
	_ = os.Remove(focusPath())
}

// ActiveFocus returns the currently focused project name, or "" if no
// focus session is active (missing, expired, or unreadable). Safe to
// call from any goroutine (reads the file each time).
func ActiveFocus() string {
	f, err := loadFocus()
	if err != nil || f == nil {
		return ""
	}
	if f.Remaining() == 0 {
		return ""
	}
	return f.Project
}

func cmdFocus(args []string) int {
	fs := flag.NewFlagSet("focus", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris focus [<pattern>] [--duration <dur>] [--stop] [--status]")
		fmt.Fprintln(fs.Output(),
			"  Start a focus session on a project (default 25m Pomodoro).")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "  polaris focus <project>              start 25m focus")
		fmt.Fprintln(fs.Output(), "  polaris focus <project> --duration 45m  custom duration")
		fmt.Fprintln(fs.Output(), "  polaris focus --stop                 stop current focus early")
		fmt.Fprintln(fs.Output(), "  polaris focus --status               show current focus state")
		fs.PrintDefaults()
	}
	duration := fs.String("duration", "25m", "Focus session duration (Go syntax: 25m, 1h, 45m).")
	stop := fs.Bool("stop", false, "Stop the current focus session early.")
	status := fs.Bool("status", false, "Show current focus state.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *status {
		return focusStatus()
	}
	if *stop {
		return focusStop()
	}

	positional := fs.Args()
	if len(positional) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: focus requires a project pattern (or --stop/--status).")
		return 2
	}
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: focus accepts one project pattern.")
		return 2
	}

	// Parse duration.
	dur, err := time.ParseDuration(*duration)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: invalid duration %q (examples: 25m, 1h, 45m)\n", *duration)
		return 2
	}
	if dur <= 0 {
		fmt.Fprintln(os.Stderr, "polaris: duration must be positive.")
		return 2
	}
	minutes := int(dur.Minutes())
	if minutes < 1 {
		minutes = 1
	}

	// Resolve project.
	p, code := resolveProject(positional[0])
	if p == nil {
		return code
	}

	// Check for existing focus.
	existing, _ := loadFocus()
	if existing != nil && existing.Remaining() > 0 {
		fmt.Fprintf(os.Stderr, "polaris: already focusing on %q (%s remaining). Use --stop first.\n",
			existing.Project, formatDuration(existing.Remaining()))
		return 1
	}

	// Write focus state.
	state := &FocusState{
		Project:         p.Name,
		Started:         time.Now(),
		DurationMinutes: minutes,
	}
	if err := saveFocus(state); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	fmt.Printf("Focus: %s (%dm). Notifications for other projects suppressed.\n",
		p.Name, minutes)

	// Run the countdown timer in the foreground. Ctrl-C triggers stop logic.
	return focusCountdown(state, p.WorkingDir)
}

func focusStatus() int {
	f, err := loadFocus()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if f == nil {
		fmt.Println("No active focus session.")
		return 0
	}
	rem := f.Remaining()
	if rem == 0 {
		// Expired session left behind; clean it up.
		removeFocus()
		fmt.Println("No active focus session.")
		return 0
	}
	elapsed := time.Since(f.Started)
	fmt.Printf("Focus: %s\n", f.Project)
	fmt.Printf("  Started:   %s\n", f.Started.Local().Format("15:04"))
	fmt.Printf("  Duration:  %dm\n", f.DurationMinutes)
	fmt.Printf("  Elapsed:   %s\n", formatDuration(elapsed))
	fmt.Printf("  Remaining: %s\n", formatDuration(rem))
	return 0
}

func focusStop() int {
	f, err := loadFocus()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if f == nil {
		fmt.Println("No active focus session.")
		return 0
	}
	elapsed := time.Since(f.Started)
	removeFocus()
	fmt.Printf("Focus stopped: %s (elapsed %s).\n", f.Project, formatDuration(elapsed))
	return 0
}

// focusCountdown runs the foreground countdown. Returns when the timer
// expires or Ctrl-C is pressed.
func focusCountdown(state *FocusState, workingDir string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	totalDur := time.Duration(state.DurationMinutes) * time.Minute
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Ctrl-C: clean up and show elapsed.
			elapsed := time.Since(state.Started)
			removeFocus()
			fmt.Printf("\r\033[K") // clear the progress line
			fmt.Printf("Focus interrupted: %s (elapsed %s).\n",
				state.Project, formatDuration(elapsed))
			return 0
		case <-ticker.C:
			rem := state.Remaining()
			if rem <= 0 {
				removeFocus()
				fmt.Printf("\r\033[K") // clear the progress line
				summary := focusSummary(state, workingDir)
				fmt.Printf("Focus complete: %s (%dm).%s\n",
					state.Project, state.DurationMinutes, summary)
				return 0
			}
			// Render progress bar.
			elapsed := time.Since(state.Started)
			progress := elapsed.Seconds() / totalDur.Seconds()
			if progress > 1 {
				progress = 1
			}
			bar := renderProgressBar(progress, 20)
			fmt.Printf("\rFocus: %s [%s] %s remaining",
				state.Project, bar, formatDuration(rem))
		}
	}
}

// renderProgressBar builds a simple text progress bar of the given width.
func renderProgressBar(progress float64, width int) string {
	filled := int(progress * float64(width))
	if filled > width {
		filled = width
	}
	empty := width - filled
	return strings.Repeat("=", filled) + strings.Repeat("-", empty)
}

// focusSummary generates a short summary of git activity during the focus
// session. Returns an empty string if no activity or git is unavailable.
func focusSummary(state *FocusState, workingDir string) string {
	if workingDir == "" {
		return ""
	}

	sinceStr := state.Started.Format(time.RFC3339)

	// Count commits during session.
	commitOut, err := exec.Command("git", "-C", workingDir, "log",
		"--oneline", "--since="+sinceStr).Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(commitOut)), "\n")
	commits := 0
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			commits++
		}
	}

	// Count modified files (uncommitted).
	diffOut, err := exec.Command("git", "-C", workingDir,
		"diff", "--name-only", "HEAD").Output()
	if err != nil {
		diffOut = nil
	}
	files := 0
	for _, ln := range strings.Split(strings.TrimSpace(string(diffOut)), "\n") {
		if strings.TrimSpace(ln) != "" {
			files++
		}
	}

	var parts []string
	if commits > 0 {
		parts = append(parts, fmt.Sprintf("%d commit(s)", commits))
	}
	if files > 0 {
		parts = append(parts, fmt.Sprintf("%d file(s) modified", files))
	}
	if len(parts) == 0 {
		return ""
	}
	return " During this session: " + strings.Join(parts, ", ") + "."
}

// parseFocusDuration interprets a duration string for focus. Supports Go
// duration syntax. Exported for tests.
func parseFocusDuration(s string) (time.Duration, error) {
	return time.ParseDuration(s)
}
