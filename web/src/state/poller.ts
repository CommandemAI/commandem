// The disciplined poller (docs/design-web-client.md section 3.1). The
// entire measured P1 failure mode (~25s first paint, a fresh GET fired
// every tick regardless of whether the prior call had returned) traced to
// ONE missing guard: this class is that guard, made a reusable unit instead
// of ad-hoc per-screen booleans (the old `webDashboardHTML` had three
// separate `*InFlight` booleans, one per section -- this generalizes that
// pattern into something unit-tested once rather than re-proven per call
// site).
//
// Deliberately framework- and DOM-free so it is trivial to unit-test with
// node:test (see web/src/state/poller.test.ts): callers inject the clock
// (setTimeout/clearTimeout) only when they want deterministic tests;
// production code uses the real ones (the default).

export interface PollerClock {
  setTimeout: (fn: () => void, ms: number) => unknown;
  clearTimeout: (handle: unknown) => void;
}

const realClock: PollerClock = {
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
};

export interface PollerOptions {
  /** Base interval between ticks while healthy. */
  intervalMs: number;
  /** Backoff ceiling after repeated failures. Default 30000 (30s), matching
   * the design doc's reference implementation. */
  maxBackoffMs?: number;
  clock?: PollerClock;
}

/** One poller instance drives one async `fn`. A `Poller` never allows a
 * second `fn()` to start while the previous one is still in flight -- the
 * guard the original bug lacked -- and doubles its wait after each failure
 * up to `maxBackoffMs`, resetting to the base interval on the next success. */
export class Poller {
  private readonly fn: () => Promise<void>;
  private intervalMs: number;
  private readonly maxBackoffMs: number;
  private readonly clock: PollerClock;

  private inFlight = false;
  private rerun = false;
  private backoffMs = 0;
  private timer: unknown = null;
  private stopped = true;
  /** Exposed for tests/UI: true once at least one tick has run (success or
   * failure), so a caller can distinguish "never polled" from "polled and
   * is currently idle between ticks". */
  ran = false;

  constructor(fn: () => Promise<void>, opts: PollerOptions) {
    this.fn = fn;
    this.intervalMs = opts.intervalMs;
    this.maxBackoffMs = opts.maxBackoffMs ?? 30000;
    this.clock = opts.clock ?? realClock;
  }

  /** Runs one tick now (skipped silently if a tick is already in flight),
   * then schedules the next one at the current backoff-adjusted delay.
   * Safe to call directly (e.g. "refresh now" on pull-to-refresh); it
   * shares the same in-flight guard as the scheduled loop. */
  async tick(): Promise<void> {
    if (this.inFlight) return; // the guard the original bug lacked
    this.inFlight = true;
    try {
      await this.fn();
      this.backoffMs = 0; // success resets backoff
    } catch {
      this.backoffMs = Math.min(
        this.backoffMs ? this.backoffMs * 2 : 2000,
        this.maxBackoffMs,
      );
    } finally {
      this.inFlight = false;
      this.ran = true;
    }
    if (this.rerun) {
      this.rerun = false;
      await this.tick();
    }
  }

  /** A change-notification refetch. Idle: a tick now. In flight: the data
   * the notification announces may postdate what that fetch reads, so exactly
   * ONE follow-up runs after it completes (any number of notifications in the
   * meantime coalesce into it); dropping it would leave the screen stale
   * until the next poll. */
  refresh(): void {
    if (this.inFlight) {
      this.rerun = true;
      return;
    }
    void this.tick();
  }

  private scheduleNext(): void {
    if (this.stopped) return;
    const delay = Math.max(this.intervalMs, this.backoffMs);
    this.timer = this.clock.setTimeout(() => {
      void this.tick().then(() => this.scheduleNext());
    }, delay);
  }

  /** Starts the loop: runs an immediate tick, then re-arms on the backoff-
   * adjusted interval after each tick completes (never stacking a new tick
   * on top of a slow one). */
  start(): void {
    if (!this.stopped) return;
    this.stopped = false;
    void this.tick().then(() => this.scheduleNext());
  }

  /** Stops the loop. A pause (document.visibilitychange backgrounding the
   * tab, per the design doc) calls this; `start()` resumes it. The current
   * backoff state is preserved across pause/resume. */
  stop(): void {
    this.stopped = true;
    if (this.timer !== null) {
      this.clock.clearTimeout(this.timer);
      this.timer = null;
    }
  }

  /** Changes the base interval (the change-notification stream relaxes the
   * 8s polls to 60s while it is healthy and restores them when it is not).
   * A timer already waiting is re-armed at the new delay so a restore to the
   * fast cadence takes effect now, not after the old long wait. */
  setIntervalMs(ms: number): void {
    if (ms === this.intervalMs) return;
    this.intervalMs = ms;
    if (this.timer !== null && !this.stopped) {
      this.clock.clearTimeout(this.timer);
      this.timer = null;
      this.scheduleNext();
    }
  }

  isInFlight(): boolean {
    return this.inFlight;
  }

  currentBackoffMs(): number {
    return this.backoffMs;
  }
}

/** Wires `document.visibilitychange` so a backgrounded tab's poller pauses
 * entirely rather than letting its timer fire in a burst on resume (design
 * doc 3.1's "a PWA left open in a background tab should not keep polling").
 * No-op (and safely skippable) outside a DOM environment -- callers in
 * tests simply don't call this. Returns an unsubscribe function. */
export function pauseWhileHidden(
  poller: { start(): void; stop(): void },
  doc: Pick<Document, "addEventListener" | "removeEventListener"> & {
    visibilityState?: string;
  } = document,
): () => void {
  const handler = () => {
    if (doc.visibilityState === "hidden") {
      poller.stop();
    } else {
      poller.start();
    }
  };
  doc.addEventListener("visibilitychange", handler);
  return () => doc.removeEventListener("visibilitychange", handler);
}
