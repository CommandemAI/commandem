package screenshot

import (
	"context"
	"fmt"
	"io"
	"time"
)

// WatchConfig is everything the watch loop needs, injected so it can be
// tested without defaults, mdfind, notifications or real time.
type WatchConfig struct {
	Run  Runner
	Mode func() string // re-read on every settings tick; "off" stops the watch
	// Interval polls the folder; SettingsEvery re-reads settings and Mode;
	// SpotlightEvery polls Spotlight; SpotlightTimeout bounds one query.
	Interval, SettingsEvery, SpotlightEvery, SpotlightTimeout time.Duration
	Start                                                     time.Time
	OnNew                                                     func(Shot)
	Out                                                       io.Writer
	Label                                                     string // e.g. "notify-only"
}

type spotEvent struct {
	gen      int
	shots    []Shot
	err      error
	indexing string // set on the first event of a generation only
}

// OffMessage is printed when detection is switched off.
const OffMessage = "screenshot detection is off (preference screenshot_sources = off). " +
	"Nothing is watched. Re-enable with: commandem prefs screenshot_sources folder+spotlight"

// Watch announces new screenshots until ctx ends or the mode becomes "off".
// It returns the process exit code. With mode "off" at entry it touches
// nothing: no defaults read, no mdfind, no notification.
func Watch(ctx context.Context, c WatchConfig) int {
	mode := c.Mode()
	if mode == ModeOff {
		fmt.Fprintln(c.Out, "commandem: "+OffMessage)
		return 0
	}
	settings := ReadSettings(c.Run)
	an := NewAnnouncer(c.Start)
	announce := func(shots []Shot) {
		for _, s := range an.Observe(shots) {
			c.OnNew(s)
		}
	}
	banner := func() {
		if UseFolder(mode) {
			fmt.Fprintf(c.Out, "commandem: watching %s for new screenshots (%s, source: %s, every %s). Ctrl-C to stop.\n",
				settings.Dir, c.Label, mode, c.Interval)
		} else {
			fmt.Fprintf(c.Out, "commandem: watching Spotlight for new screenshots (%s, source: %s). Ctrl-C to stop.\n",
				c.Label, mode)
		}
	}
	banner()
	if settings.Warning != "" {
		fmt.Fprintf(c.Out, "commandem: note: %s\n", settings.Warning)
	}

	events := make(chan spotEvent, 1)
	gen := 0
	var stopSpot context.CancelFunc
	var spotDone chan struct{}
	lastKind := ""
	startSpot := func() {
		if stopSpot != nil {
			return
		}
		gen++
		sctx, cancel := context.WithCancel(ctx)
		stopSpot = cancel
		done := make(chan struct{})
		spotDone = done
		go func() {
			defer close(done)
			spotlightLoop(sctx, c, gen, settings.Dir, events)
		}()
	}
	// stop cancels the Spotlight loop and waits for it to exit, so no query
	// can start after Watch reports it stopped (a loop between its ticker and
	// its next query used to launch one more mdfind after cancel).
	stop := func() {
		if stopSpot != nil {
			stopSpot()
			stopSpot = nil
			<-spotDone
			spotDone = nil
		}
	}
	defer stop()
	if UseSpotlight(mode) {
		startSpot()
	}

	folder := time.NewTicker(c.Interval)
	defer folder.Stop()
	settingsTick := time.NewTicker(c.SettingsEvery)
	defer settingsTick.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Fprintln(c.Out, "\ncommandem: stopped watching.")
			return 0
		case <-folder.C:
			if UseFolder(mode) {
				announce(Recent(settings.Dir, 20))
			}
		case ev := <-events:
			if ev.gen != gen || stopSpot == nil {
				continue // from a loop that has since been stopped
			}
			if ev.indexing == IndexDisabled {
				fmt.Fprintf(c.Out, "commandem: note: Spotlight indexing is off for this volume; it will not see new captures.\n")
			}
			if ev.err != nil {
				k := ErrorKind(ev.err)
				if k != lastKind {
					lastKind = k
					if Permanent(ev.err) {
						fmt.Fprintf(c.Out, "commandem: Spotlight unavailable (%s); %s.\n", ev.err, fallbackHint(mode))
					} else {
						fmt.Fprintf(c.Out, "commandem: Spotlight query failed (%s); will keep retrying. %s\n", ev.err, fallbackHint(mode))
					}
				}
				continue
			}
			if lastKind != "" {
				lastKind = ""
				fmt.Fprintln(c.Out, "commandem: Spotlight recovered.")
			}
			announce(ev.shots)
		case <-settingsTick.C:
			nm := c.Mode()
			if nm == ModeOff {
				stop()
				fmt.Fprintln(c.Out, "commandem: screenshot detection was turned off (screenshot_sources = off); stopped watching.")
				return 0
			}
			if nm != mode {
				mode = nm
				fmt.Fprintf(c.Out, "commandem: screenshot source is now %s\n", mode)
				if UseSpotlight(mode) {
					startSpot()
				} else {
					stop()
				}
			}
			if ns := ReadSettings(c.Run); ns.Dir != settings.Dir || ns.Warning != settings.Warning {
				if ns.Dir != settings.Dir {
					fmt.Fprintf(c.Out, "commandem: screenshot folder is now %s\n", ns.Dir)
				}
				if ns.Warning != "" && ns.Warning != settings.Warning {
					fmt.Fprintf(c.Out, "commandem: note: %s\n", ns.Warning)
				}
				settings = ns
			}
		}
	}
}

func fallbackHint(mode string) string {
	if UseFolder(mode) {
		return "Watching the folder only."
	}
	return "Nothing is being watched until Spotlight works (set screenshot_sources to folder+spotlight to use the folder)."
}

func spotlightLoop(ctx context.Context, c WatchConfig, gen int, dir string, out chan<- spotEvent) {
	t := time.NewTicker(c.SpotlightEvery)
	defer t.Stop()
	first := true
	for {
		if ctx.Err() != nil {
			return
		}
		qctx, cancel := context.WithTimeout(ctx, c.SpotlightTimeout)
		shots, err := SpotlightSince(qctx, c.Run, c.Start.Add(-2*time.Second))
		ev := spotEvent{gen: gen, shots: shots, err: err}
		if first {
			first = false
			ev.indexing = ProbeIndexing(qctx, c.Run, dir)
		}
		cancel()
		if ctx.Err() != nil {
			return
		}
		select {
		case out <- ev:
		case <-ctx.Done():
			return
		}
		if err != nil && Permanent(err) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
