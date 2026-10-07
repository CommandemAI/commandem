package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/screenshot"
)

// cmdScreenshots lists recent screenshots from the macOS screenshot save
// location, or (--watch) detects new ones as they're taken. Detection is
// OPT-IN by default: a new screenshot triggers a notification + the ready
// `commandem analyze` command, and nothing hits claude unless you run it (or
// pass --analyze to auto-analyze each new shot). The save dir is resolved
// from `com.apple.screencapture location` (default ~/Desktop).
func cmdScreenshots(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	watch, _ := cmd.Flags().GetBool("watch")
	autoAnalyze, _ := cmd.Flags().GetBool("analyze")
	model, _ := cmd.Flags().GetString("model")
	intervalStr, _ := cmd.Flags().GetString("interval")
	interval, err := time.ParseDuration(intervalStr)
	if err != nil || interval < time.Second {
		interval = 3 * time.Second
	}

	dir := screenshot.Location()

	if !watch {
		shots := screenshot.Recent(dir, 10)
		if jsonOut {
			return emitJSON(map[string]any{"location": dir, "screenshots": shots})
		}
		fmt.Printf("Screenshots in %s\n", dir)
		if len(shots) == 0 {
			fmt.Println("  (none found)")
			return 0
		}
		for _, s := range shots {
			fmt.Printf("  %s   %s\n",
				time.Unix(s.ModTime, 0).Format("Mon 01-02 3:04 PM"),
				filepath.Base(s.Path))
		}
		fmt.Println("\n  Analyze one with: commandem analyze \"<path>\"")
		return 0
	}

	// Watch: poll the dir, react to screenshots newer than startup.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Seed "last seen" from the newest existing shot so we only react to
	// screenshots taken AFTER the watcher starts (no backlog dump).
	var lastSeen int64
	if recent := screenshot.Recent(dir, 1); len(recent) > 0 {
		lastSeen = recent[0].ModTime
	}
	mode := "notify-only"
	if autoAnalyze {
		mode = "auto-analyze"
	}
	fmt.Printf("commandem: watching %s for new screenshots (%s, every %s). Ctrl-C to stop.\n",
		dir, mode, interval)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Println("\ncommandem: stopped watching.")
			return 0
		case <-ticker.C:
			for _, s := range newestFirstAfter(screenshot.Recent(dir, 5), lastSeen) {
				lastSeen = max64(lastSeen, s.ModTime)
				onNewScreenshot(ctx, s.Path, autoAnalyze, model)
			}
		}
	}
}

// newestFirstAfter returns the shots strictly newer than `after`, oldest
// first (so multiple new shots are processed in capture order).
func newestFirstAfter(shots []screenshot.Shot, after int64) []screenshot.Shot {
	var out []screenshot.Shot
	for _, s := range shots {
		if s.ModTime > after {
			out = append(out, s)
		}
	}
	// Recent() is newest-first; reverse to oldest-first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// onNewScreenshot is the opt-in affordance: always notify + print the
// analyze command; only spend claude quota when --analyze is set.
func onNewScreenshot(ctx context.Context, path string, auto bool, model string) {
	base := filepath.Base(path)
	err := sendNotification("screenshot", "new: "+base)
	interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "screenshot", notificationSurface(), err)
	fmt.Printf("\ncommandem: new screenshot %s\n", base)
	if !auto {
		fmt.Printf("  analyze: commandem analyze %q\n", path)
		return
	}
	fmt.Println("  analyzing...")
	if code := cmdAnalyzeRun(ctx, path, model); code != 0 {
		fmt.Fprintln(os.Stderr, "  (analyze failed)")
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
