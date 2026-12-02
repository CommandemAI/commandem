import { useEffect, useSyncExternalStore } from "react";
import { ApiError } from "../api/client";
import { Poller, pauseWhileHidden } from "./poller";
import { Signal } from "./signal";

export interface ResourceState<T> {
  data: T | null;
  error: string | null;
  loading: boolean;
  stale: boolean;
  /** ISO timestamp of the last SUCCESSFUL fetch, or null before the first
   * one completes. Honest by construction: it is set only on success, so a
   * screen can show "updated Nm ago" / "showing cached data from Nm ago"
   * without a server-supplied timestamp (not every endpoint has one, e.g.
   * /api/inbox) -- the staleness discipline (design doc 3.5) applied
   * client-side instead of assumed from an endpoint-specific field. */
  fetchedAt: string | null;
}

/** One polled resource: wraps a Poller (guarded, backing-off, pauses while
 * the tab is hidden) around a fetch function and exposes the result as a
 * Signal a React hook can subscribe to. `onSuccess` lets a caller persist a
 * cached last-good snapshot (state/cache.ts) without this module knowing
 * about localStorage. Failed polls keep the last-good `data` and only flip
 * `error`/`stale` (design doc 3.5: "never clear the data signal on a failed
 * background poll"). */
export class PolledResource<T> {
  readonly stateSignal: Signal<ResourceState<T>>;
  private readonly poller: Poller;
  private unsubscribeVisibility: (() => void) | null = null;
  private readonly baseIntervalMs: number;
  private running = false;

  constructor(
    fetchFn: () => Promise<T>,
    opts: { intervalMs: number; initial?: T; onSuccess?: (data: T) => void },
  ) {
    this.baseIntervalMs = opts.intervalMs;
    this.stateSignal = new Signal<ResourceState<T>>({
      data: opts.initial ?? null,
      error: null,
      loading: !opts.initial,
      stale: false,
      fetchedAt: opts.initial ? new Date().toISOString() : null,
    });
    this.poller = new Poller(
      async () => {
        try {
          const data = await fetchFn();
          this.stateSignal.set({
            data,
            error: null,
            loading: false,
            stale: false,
            fetchedAt: new Date().toISOString(),
          });
          opts.onSuccess?.(data);
        } catch (err) {
          const message = err instanceof ApiError ? err.message : "Network error";
          this.stateSignal.update((prev) => ({
            data: prev.data,
            error: message,
            loading: false,
            // "stale" only means "we're showing data older than this failed
            // poll" -- never true when there is no data at all yet (that's
            // a plain error state, the loading spinner's failure case).
            stale: prev.data !== null,
            fetchedAt: prev.fetchedAt,
          }));
          throw err; // let the Poller's own backoff see the failure
        }
      },
      { intervalMs: opts.intervalMs },
    );
  }

  start(): void {
    this.running = true;
    this.poller.start();
    this.unsubscribeVisibility = pauseWhileHidden(this.poller);
  }

  stop(): void {
    this.running = false;
    this.poller.stop();
    this.unsubscribeVisibility?.();
    this.unsubscribeVisibility = null;
  }

  /** Forces an immediate refresh (e.g. after a dispatch action), sharing
   * the same in-flight guard as the scheduled loop. */
  refreshNow(): void {
    void this.poller.tick();
  }

  /** The change-notification stream's refetch: only a resource a screen has
   * started (and not stopped) is refreshed, so a change never wakes a
   * resource nobody is looking at. */
  refreshIfRunning(): void {
    if (this.running) void this.poller.tick();
  }

  /** Relaxes the poll to `ms` while the stream is healthy; null restores the
   * resource's own interval. */
  setPollInterval(ms: number | null): void {
    this.poller.setIntervalMs(ms ?? this.baseIntervalMs);
  }
}

export function useResource<T>(resource: PolledResource<T>): ResourceState<T> {
  // The third (server-snapshot) argument is identical to the client one --
  // this app has no server-rendering path, but react-dom/server's
  // renderToStaticMarkup (used by this project's screen unit tests, e.g.
  // RoadmapScreen.test.tsx) requires SOME value here or it throws
  // "Missing getServerSnapshot" and falls back to an empty render,
  // defeating a fixture-seeded static-render test. Passing the same
  // getter is correct either way: the resource's current snapshot IS the
  // right answer in both environments.
  return useSyncExternalStore(resource.stateSignal.subscribe, resource.stateSignal.get, resource.stateSignal.get);
}

/** Starts a resource's poller on mount, stops it on unmount -- the React
 * lifecycle glue for a screen that owns one resource's polling lifetime. */
export function useResourceLifecycle(resource: PolledResource<unknown>): void {
  useEffect(() => {
    resource.start();
    return () => resource.stop();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resource]);
}
