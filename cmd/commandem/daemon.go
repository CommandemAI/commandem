package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/localgraph"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

// daemonLocalGraph is the immutable startup projection. Nil means the journal
// could not be admitted, so future consumers must not act on graph evidence.
var daemonLocalGraph atomic.Pointer[localgraph.Snapshot]

func loadDaemonLocalGraph(path string) error {
	snapshot, err := localgraph.Load(path)
	if err != nil {
		daemonLocalGraph.Store(nil)
		return err
	}
	daemonLocalGraph.Store(&snapshot)
	return nil
}

// cmdDaemon runs a long-lived process that executes each periodic
// project's check_command on its check_interval_minutes cadence.
// Results land in ~/Library/Application Support/commandem/check_state.json
// (read by the commandem-native status source) and state transitions
// append to history.jsonl.
//
// With --notify, the daemon also runs the attention notification
// watcher in-process. With --web (+ --web-token-file), it also
// serves the web dashboard. This lets a single `commandem daemon`
// process replace three separate long-lived processes.
//
// Foreground-only today; launchd or `commandem daemon &` is the path
// for keeping it alive across terminal sessions.
func cmdDaemon(cmd *cobra.Command, _ []string) int {
	tickStr, _ := cmd.Flags().GetString("tick")
	concurrencyStr, _ := cmd.Flags().GetString("concurrency")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	notify, _ := cmd.Flags().GetBool("notify")
	notifyIntervalStr, _ := cmd.Flags().GetString("notify-interval")
	deploymentEnforceIntervalStr, _ := cmd.Flags().GetString("deployment-enforce-interval")
	admiralOn, _ := cmd.Flags().GetBool("admiral")
	web, _ := cmd.Flags().GetBool("web")
	webListen, _ := cmd.Flags().GetString("web-listen")
	webListenLAN, _ := cmd.Flags().GetBool("web-listen-lan")
	webTokenFile, _ := cmd.Flags().GetString("web-token-file")
	webAllowDispatch, _ := cmd.Flags().GetBool("web-allow-dispatch")

	tick, err := time.ParseDuration(tickStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --tick %q: %v\n", tickStr, err)
		return 2
	}
	concurrency, err := strconv.Atoi(concurrencyStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --concurrency %q: %v\n", concurrencyStr, err)
		return 2
	}
	notifyInterval, err := time.ParseDuration(notifyIntervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --notify-interval %q: %v\n", notifyIntervalStr, err)
		return 2
	}
	deploymentEnforceInterval, err := time.ParseDuration(deploymentEnforceIntervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --deployment-enforce-interval %q: %v\n", deploymentEnforceIntervalStr, err)
		return 2
	}
	// Floored at the real API's own cron granularity (minute-level,
	// scheduled-deployments.md): polling faster than that can never catch
	// a trip any sooner, it only spends more of the Managed Agents rate
	// budget for no benefit.
	if deploymentEnforceInterval < time.Minute {
		deploymentEnforceInterval = time.Minute
	}

	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		if err := launchd.Install(bin); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.PlistPath()
		fmt.Printf("commandem: launchd agent installed and loaded (%s).\n", plist)
		fmt.Println("commandem: the daemon now runs at login and restarts if it dies.")
		fmt.Println("commandem: undo with `commandem daemon --uninstall`.")
		return 0
	}
	if uninstall {
		if err := launchd.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: launchd agent unloaded and removed.")
		return 0
	}

	// Validate web flags early.
	if web && webTokenFile == "" {
		fmt.Fprintln(os.Stderr,
			"commandem: --web-token-file is required when --web is set.")
		return 2
	}
	var webToken string
	if web {
		var err error
		webToken, err = readControlToken(webTokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if verr := validateWebToken(webToken, webAllowDispatch); verr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", verr)
			return 2
		}
	}

	if notifyInterval < 5*time.Second {
		notifyInterval = 5 * time.Second
	}

	// Single-instance guard: a launchd-installed daemon plus a manual
	// foreground `commandem daemon` (easy during debugging) would run two
	// schedulers -- duplicate check executions and whole-map
	// last-writer-wins on check_state.json. Decline the second. Held for
	// the daemon's lifetime via the deferred release. Best-effort: a
	// lock-file open error (lerr) doesn't block startup. This uses the
	// `store` package before the local `store` var below shadows it.
	if release, ok, lerr := store.TryLock(support.Path("daemon")); lerr == nil && !ok {
		fmt.Fprintln(os.Stderr,
			"commandem: another `commandem daemon` is already running; not starting a second.")
		return 1
	} else {
		defer release()
	}

	if err := loadDaemonLocalGraph(support.Path("local_graph", "graph.jsonl")); err != nil {
		// Continue unrelated daemon services and keep the graph unavailable.
		// Journal data and local paths are never emitted in the diagnostic.
		log.Warnf("daemon: local graph unavailable at startup")
	}
	defer daemonLocalGraph.Store(nil)

	store, err := checks.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	history, err := checks.OpenHistory()
	if err != nil {
		// Non-fatal: daemon still runs without history, just no
		// transition log. Print a warning and continue.
		fmt.Fprintf(os.Stderr, "commandem: warning: history disabled: %v\n", err)
		history = nil
	}

	sched := &checks.Scheduler{
		Store:       store,
		History:     history,
		TickEvery:   tick,
		Concurrency: concurrency,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Binary-swap watchdog (roadmap Mission m-95821360): the launchd-
	// installed daemon (KeepAlive=true) is exactly the long-lived process
	// the coordinator found running six days of stale code after repeated
	// `make install-native` runs -- it never noticed its own binary had
	// been replaced. Cancelling the shared ctx here propagates to gctx
	// (errgroup.WithContext(context.WithCancel(ctx)) in
	// runDaemonSubsystems), so every subsystem below sees the same clean
	// shutdown a SIGTERM would give it. swapped grants the web subsystem's
	// own shutdown goroutine extra grace so a maintenance exit doesn't cut
	// an in-flight /api/chat stream short the way a plain Ctrl-C would be
	// allowed to.
	var swapped atomic.Bool
	startBinaryWatch(ctx, cancel, "daemon", "", "", &swapped)

	return runDaemonSubsystems(ctx, func(g *errgroup.Group, gctx context.Context) int {
		// Subsystem 1: check scheduler (always runs).
		g.Go(func() error {
			return sched.Run(gctx, registry.Load)
		})

		// Subsystem 2: Local Markdown collaboration watcher supervisor. The
		// daemon's process lock makes this the single durable owner; with no
		// configured pull bindings it stays idle and creates no filesystem watch.
		watchManager := collabsync.NewLocalMarkdownWatchManager(
			collabsync.DefaultOperationsStore(), collabsync.DefaultLocalMarkdownWatchHealthStore())
		g.Go(func() error { return watchManager.Run(gctx) })

		// Subsystem 2b: Managed Deployments daily-cap enforcement (D5,
		// deploymentenforce.go). ALWAYS RUNS, never gated behind a flag --
		// `deployment create --execute`/`resume` refuse unless this daemon
		// is installed and running, so "the daemon is running" must
		// actually imply enforcement is live. A no-op when no Managed
		// Agents surface is registered.
		g.Go(func() error { return runDeploymentDailyCapEnforcement(gctx, deploymentEnforceInterval, time.Now) })

		// Subsystem 2c: the Admiral's Lookout watch (on by default; --admiral=false
		// turns it off, `admiral pause` stops its wakes). A
		// tick makes no model call; it writes state.json and wakes.jsonl.
		if admiralOn {
			g.Go(func() error {
				log.Infof("daemon: admiral lookout started (tick=%s)", admiral.TickEvery)
				err := admiralWatch().Run(gctx, admiral.TickEvery,
					func(r admiral.TickResult) {
						if r.Skipped || r.HeavySkip || r.Wake != nil {
							log.Infof("daemon: admiral %s", strings.TrimSpace(admiral.TickText(r)))
						}
					},
					func(err error) { log.Warnf("daemon: admiral tick failed: %v", err) })
				if err != nil {
					log.Warnf("daemon: admiral lookout stopped: %v", err)
				}
				return nil // a stuck watch must not take the other subsystems down
			})
		}

		// Subsystem 3: notification watcher (opt-in via --notify).
		if notify {
			interval := notifyInterval
			g.Go(func() error {
				runOwnedReminderWatcher(gctx, interval, agentreminders.Default(), ownedReminderOwnership, quietUnlessInterruptsAll(ownedReminderNotificationSender(gctx)), time.Now)
				return nil
			})
			g.Go(func() error {
				log.Infof("daemon: notification watcher started (interval=%s)", interval)
				code := runNotifyWatcherGated(gctx, interval, snapshot.Fetch, sendNotification, prefInterruptGate)
				if code != 0 {
					return fmt.Errorf("notify watcher exited with code %d", code)
				}
				return nil
			})
		}

		// Subsystem 4: web dashboard (opt-in via --web).
		var httpSrv *http.Server
		if web {
			binPath, binErr := os.Executable()
			if binErr != nil {
				fmt.Fprintf(os.Stderr, "commandem: locate self: %v\n", binErr)
				return 1
			}
			var buildErr error
			webPlan := planWebBinds(webListen, webListenLAN, webPort, net.InterfaceAddrs)
			httpSrv, buildErr = buildWebServer(webPlan.Addrs[0], webToken, binPath, 5*time.Second, webAllowDispatch)
			if buildErr != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", buildErr)
				return 1
			}
			webListeners, lerr := webPlan.Listen()
			if lerr != nil {
				fmt.Fprintf(os.Stderr, "commandem: web server: %v\n", lerr)
				return 1
			}

			// Graceful shutdown goroutine for the HTTP server. See
			// webShutdownTimeout: a binary-swap exit (swapped==true) gets a
			// longer grace window than an ordinary signal-triggered one.
			g.Go(func() error {
				<-gctx.Done()
				shutdownCtx, c2 := context.WithTimeout(context.Background(), webShutdownTimeout(&swapped))
				defer c2()
				return httpSrv.Shutdown(shutdownCtx)
			})

			g.Go(func() error {
				log.Infof("daemon: web dashboard %s", webPlan.Summary())
				if err := serveWebTransportBinds(httpSrv, webListeners); err != nil {
					return fmt.Errorf("web server: %w", err)
				}
				return nil
			})
		}

		// Log the consolidated mode summary.
		if notify && web {
			log.Infof("daemon: consolidated mode (checks + notify + web)")
		} else if notify {
			log.Infof("daemon: checks + notify")
		} else if web {
			log.Infof("daemon: checks + web")
		}

		return 0
	})
}

// runDaemonSubsystems preserves startup/error grading while joining its workers
// even when a late initializer fails. Cancellation is scoped to this group;
// filesystem work and legacy senders remain cooperative, not globally bounded.
func runDaemonSubsystems(ctx context.Context, start func(*errgroup.Group, context.Context) int) int {
	childCtx, cancel := context.WithCancel(ctx)
	g, gctx := errgroup.WithContext(childCtx)
	defer func() {
		cancel()
		_ = g.Wait()
	}()
	if code := start(g, gctx); code != 0 {
		return code
	}

	if err := g.Wait(); err != nil {
		// Context cancellation (SIGINT/SIGTERM) is a clean exit.
		if gctx.Err() != nil {
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

// ----- history -------------------------------------------------------
