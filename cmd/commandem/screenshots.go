package main

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/outbox"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/screenshot"
	"github.com/CommandemAI/commandem/internal/support"
)

// screenshotRun and screenshotModeFn are the seams tests replace so nothing
// reaches the real `defaults`, `mdfind` or preference file.
var (
	screenshotRun    screenshot.Runner = screenshot.DefaultRunner
	screenshotModeFn                   = screenshotMode
)

// cmdScreenshots lists recent screenshots, or (--watch) detects new ones as
// they're taken. Two detectors run side by side: the configured save folder
// (fast path, polled) and Spotlight (kMDItemIsScreenCapture via mdfind, which
// finds captures in any folder under any name). Whichever sees a path first
// announces it; the other stays silent. Detection is OPT-IN by default: a new
// screenshot triggers a notification + the ready `commandem analyze` command,
// and nothing hits claude unless you run it (or pass --analyze).
// With screenshot_sources = off, nothing is read, spawned or listed.
// See the screenshot detection note (internal).
func cmdScreenshots(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	watch, _ := cmd.Flags().GetBool("watch")
	folderOnly, _ := cmd.Flags().GetBool("folder")
	autoAnalyze, _ := cmd.Flags().GetBool("analyze")
	model, _ := cmd.Flags().GetString("model")
	intervalStr, _ := cmd.Flags().GetString("interval")
	interval, err := time.ParseDuration(intervalStr)
	if err != nil || interval < time.Second {
		interval = 3 * time.Second
	}
	run := screenshotRun
	mode := screenshotModeFn()

	if watch {
		if folderOnly {
			fmt.Fprintln(os.Stderr, "commandem: --folder is for listing; choose watch sources with `prefs screenshot_sources`.")
			return 2
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		label := "notify-only"
		if autoAnalyze {
			label = "auto-analyze"
		}
		return screenshot.Watch(ctx, screenshot.WatchConfig{
			Run: run, Mode: screenshotModeFn,
			Interval: interval, SettingsEvery: 15 * time.Second,
			SpotlightEvery: spotlightPollInterval(interval), SpotlightTimeout: 6 * time.Second,
			Start: time.Now(), Label: label, Out: os.Stdout,
			OnNew: func(s screenshot.Shot) { onNewScreenshot(ctx, s.Path, autoAnalyze, model) },
		})
	}

	if mode == screenshot.ModeOff && !folderOnly {
		// Off means off: no defaults read, no folder listed, no mdfind.
		if jsonOut {
			return emitJSON(map[string]any{
				"location":    "",
				"screenshots": []screenshot.Shot{},
				"sources":     map[string]any{"mode": mode, "off": true},
			})
		}
		fmt.Println("Screenshot detection is off (preference screenshot_sources = off). Nothing was read.")
		fmt.Println("  Re-enable with: commandem prefs screenshot_sources folder+spotlight")
		fmt.Println("  To list the configured folder once anyway: commandem screenshots --folder")
		return 0
	}
	if folderOnly {
		mode = screenshot.SourceFolder
	}

	settings := screenshot.ReadSettings(run)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var lists [][]screenshot.Shot
	if screenshot.UseFolder(mode) {
		lists = append(lists, screenshot.Tag(screenshot.Recent(settings.Dir, 50), screenshot.SourceFolder))
	}
	var spotErr error
	spotOK, spotCount := false, 0
	indexing := ""
	if screenshot.UseSpotlight(mode) {
		sp, err := screenshot.SpotlightSince(ctx, run, time.Time{})
		if err != nil {
			spotErr = err
		} else {
			spotOK, spotCount = true, len(sp)
			lists = append(lists, sp)
			if spotCount == 0 {
				indexing = screenshot.ProbeIndexing(ctx, run, settings.Dir)
			}
		}
	}
	shots := screenshot.Merge(lists...)
	if len(shots) > 10 {
		shots = shots[:10]
	}
	if shots == nil {
		shots = []screenshot.Shot{}
	}
	// With only Spotlight in play, an empty answer is unknown, not "none".
	unknown := len(shots) == 0 && (spotErr != nil || (spotOK && spotCount == 0 && !screenshot.UseFolder(mode)))
	if jsonOut {
		src := map[string]any{
			"mode":                mode,
			"location_key":        settings.Key,
			"target":              settings.Target,
			"target_is_file":      settings.TargetIsFile,
			"warning":             settings.Warning,
			"spotlight_available": spotOK,
			"spotlight_error":     "",
			"result_unknown":      unknown,
		}
		if spotErr != nil {
			src["spotlight_error"] = spotErr.Error()
			src["spotlight_error_kind"] = screenshot.ErrorKind(spotErr)
		}
		if indexing != "" {
			src["spotlight_indexing"] = indexing
			src["spotlight_note"] = screenshot.EmptyNote(indexing)
		}
		return emitJSON(map[string]any{"location": settings.Dir, "screenshots": shots, "sources": src})
	}
	if screenshot.UseFolder(mode) {
		fmt.Printf("Screenshots (folder %s, source: %s)\n", settings.Dir, mode)
	} else {
		fmt.Printf("Screenshots (source: %s)\n", mode)
	}
	if settings.Warning != "" {
		fmt.Printf("  note: %s\n", settings.Warning)
	}
	if spotErr != nil {
		fmt.Printf("  note: Spotlight not used (%s)\n", spotErr)
	}
	if indexing != "" {
		fmt.Printf("  note: %s\n", screenshot.EmptyNote(indexing))
	}
	if len(shots) == 0 {
		if unknown {
			fmt.Println("  (unknown: no answer from Spotlight, so nothing can be said about screenshots)")
		} else {
			fmt.Println("  (none found)")
		}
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

// onNewScreenshot is the opt-in affordance: notify (through the outbox) and
// print the analyze command; only spend claude quota when --analyze is set.
// With `screenshot_sources = off` detection never runs, so nothing arrives here.
func onNewScreenshot(ctx context.Context, path string, auto bool, model string) {
	base := filepath.Base(path)
	_ = outboxSender(outbox.KindScreenshot, "")("screenshot", "new: "+base)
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
