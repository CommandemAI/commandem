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
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdScreenshots lists recent screenshots, or (--watch) detects new ones as
// they're taken. Two detectors run side by side: the configured save folder
// (fast path, polled) and Spotlight (kMDItemIsScreenCapture via mdfind, which
// finds captures in any folder under any name). Whichever sees a path first
// announces it; the other stays silent. Detection is OPT-IN by default: a new
// screenshot triggers a notification + the ready `commandem analyze` command,
// and nothing hits claude unless you run it (or pass --analyze).
// See docs/screenshot-detection.md.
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

	run := screenshot.DefaultRunner
	mode := screenshotMode()
	if watch && mode == screenshot.ModeOff {
		// Nothing is read, spawned or notified: refuse before any work.
		fmt.Println("commandem: screenshot detection is off (preference screenshot_sources = off). " +
			"Nothing is watched. Re-enable with: commandem prefs screenshot_sources folder+spotlight")
		return 0
	}
	settings := screenshot.ReadSettings(run)

	if !watch {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var lists [][]screenshot.Shot
		if screenshot.UseFolder(mode) || mode == screenshot.ModeOff { // a one-time folder list is cheap; off only stops watching
			lists = append(lists, screenshot.Tag(screenshot.Recent(settings.Dir, 50), screenshot.SourceFolder))
		}
		spotErr := ""
		spotOK := false
		if screenshot.UseSpotlight(mode) {
			if sp, err := screenshot.SpotlightSince(ctx, run, time.Time{}); err != nil {
				spotErr = err.Error()
			} else {
				spotOK = true
				lists = append(lists, sp)
			}
		}
		shots := screenshot.Merge(lists...)
		if len(shots) > 10 {
			shots = shots[:10]
		}
		if shots == nil {
			shots = []screenshot.Shot{}
		}
		if jsonOut {
			return emitJSON(map[string]any{
				"location":    settings.Dir,
				"screenshots": shots,
				"sources": map[string]any{
					"mode":                mode,
					"location_key":        settings.Key,
					"target":              settings.Target,
					"target_is_file":      settings.TargetIsFile,
					"warning":             settings.Warning,
					"spotlight_available": spotOK,
					"spotlight_error":     spotErr,
				},
			})
		}
		if mode == screenshot.ModeOff {
			fmt.Println("Screenshot detection is off (preference screenshot_sources = off); --watch will not run.")
			fmt.Println("  Re-enable with: commandem prefs screenshot_sources folder+spotlight")
			fmt.Printf("  Listing the folder only (%s):\n", settings.Dir)
		} else {
			fmt.Printf("Screenshots (folder %s, source: %s)\n", settings.Dir, mode)
		}
		if settings.Warning != "" {
			fmt.Printf("  note: %s\n", settings.Warning)
		}
		if spotErr != "" {
			fmt.Printf("  note: Spotlight not used (%s); showing the folder only\n", spotErr)
		}
		if len(shots) == 0 {
			fmt.Println("  (none found)")
			return 0
		}
		for _, s := range shots {
			fmt.Printf("  %s   %s   [%s]\n",
				time.Unix(s.ModTime, 0).Format("Mon 01-02 3:04 PM"),
				filepath.Base(s.Path), s.Source)
		}
		fmt.Println("\n  Analyze one with: commandem analyze \"<path>\"")
		return 0
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	start := time.Now()
	an := screenshot.NewAnnouncer(start)
	announce := func(shots []screenshot.Shot) {
		for _, s := range an.Observe(shots) {
			onNewScreenshot(ctx, s.Path, autoAnalyze, model)
		}
	}

	say := "notify-only"
	if autoAnalyze {
		say = "auto-analyze"
	}
	fmt.Printf("commandem: watching %s for new screenshots (%s, source: %s, every %s). Ctrl-C to stop.\n",
		settings.Dir, say, mode, interval)
	if settings.Warning != "" {
		fmt.Printf("commandem: note: %s\n", settings.Warning)
	}

	// Spotlight runs in its own goroutine so a slow mdfind can never delay the
	// folder path. exec.CommandContext kills the child when ctx is cancelled.
	spot := make(chan []screenshot.Shot, 1)
	if screenshot.UseSpotlight(mode) {
		go func() {
			t := time.NewTicker(spotlightPollInterval(interval))
			defer t.Stop()
			warned := false
			for {
				qctx, qcancel := context.WithTimeout(ctx, 6*time.Second)
				sp, err := screenshot.SpotlightSince(qctx, run, start.Add(-2*time.Second))
				qcancel()
				if err != nil && !warned && ctx.Err() == nil {
					warned = true
					fmt.Fprintln(os.Stderr, "commandem: Spotlight unavailable; watching the folder only.")
				}
				if err == nil {
					select {
					case spot <- sp:
					case <-ctx.Done():
						return
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	settingsTick := time.NewTicker(15 * time.Second)
	defer settingsTick.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Println("\ncommandem: stopped watching.")
			return 0
		case <-ticker.C:
			if screenshot.UseFolder(mode) {
				announce(screenshot.Recent(settings.Dir, 20))
			}
		case sp := <-spot:
			announce(sp)
		case <-settingsTick.C:
			// Cheap re-read: a change via the Cmd-Shift-5 Options menu
			// applies without restarting the watcher.
			if ns := screenshot.ReadSettings(run); ns.Dir != settings.Dir || ns.Warning != settings.Warning {
				if ns.Dir != settings.Dir {
					fmt.Printf("commandem: screenshot folder is now %s\n", ns.Dir)
				}
				if ns.Warning != "" && ns.Warning != settings.Warning {
					fmt.Printf("commandem: note: %s\n", ns.Warning)
				}
				settings = ns
			}
		}
	}
}

// screenshotMode resolves the screenshot_sources preference; an unreadable
// or invalid value degrades to the default.
func screenshotMode() string {
	prefs, err := support.LoadPreferences()
	if err != nil {
		return support.ScreenshotSourcesDefault
	}
	return support.ScreenshotSourcesOrDefault(prefs.ScreenshotSources)
}

// spotlightPollInterval is slower than the folder poll: Spotlight is the
// backstop, and each query is a process spawn.
func spotlightPollInterval(folder time.Duration) time.Duration {
	if folder < 5*time.Second {
		return 5 * time.Second
	}
	return folder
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
