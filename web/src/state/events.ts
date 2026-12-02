// The change-notification stream's client state machine (Mission m-2eef1ff3).
//
// The server says THAT a topic changed, never what. This class turns each
// `changed` into a refetch of the existing REST-backed resource, relaxes the
// resources' own polls while the stream is provably alive, and gives the
// polls back the moment it is not. It owns no data and renders nothing; a
// `watch` function (state/eventsWatch.ts in production, a fake in tests)
// supplies the wire events.
//
// Failure model, each case answered with a test:
//   - 404/Unimplemented: the server runs without --events. Poll, silently,
//     and never try the stream again this session.
//   - disconnect: back off 1s up to 60s with jitter. The server limits each
//     IP to 60 requests a minute and the polls already spend about 22.
//   - silence: pings come every 20s; two missed (40s) mean the stream is dead
//     even though the socket looks open, so it is torn down and the polls
//     resume at their own cadence.
//   - seq gap or epoch change: there is no replay, so refetch everything.
import { Signal } from "./signal";

export type EventsTopic = "bridge" | "needs_you" | "lanes";

export type WireEvent =
  | { kind: "hello"; epoch: string }
  | { kind: "changed"; topic: EventsTopic; seq: number }
  | { kind: "ping" };

/** Thrown by a watch when the server does not offer the stream (404) or
 * refuses this credential: the client polls and does not retry this session. */
export class EventsUnavailableError extends Error {}

/** "off": no stream (never connected, 404, or stopped); nothing is shown.
 * "live": hello seen and pings arriving. "degraded": it was live and is not. */
export type EventsHealth = "off" | "live" | "degraded";

export type EventsWatch = (signal: AbortSignal) => AsyncIterable<WireEvent>;

export interface EventsClock {
  now: () => number;
  setTimeout: (fn: () => void, ms: number) => unknown;
  clearTimeout: (handle: unknown) => void;
}

export interface RefreshTarget {
  refreshIfRunning(): void;
  setPollInterval(ms: number | null): void;
}

/** Shared with the UI: StalenessLabel shows "Updating every 8s" only while
 * this reads "degraded". */
export const eventsHealthSignal = new Signal<EventsHealth>("off");

const PING_MS = 20000;
const RELAXED_POLL_MS = 60000;
const BACKOFF_MIN_MS = 1000;
const BACKOFF_MAX_MS = 60000;

/** 1s, 2s, 4s ... capped at 60s, plus up to 25% jitter, never above the cap. */
export function backoffDelay(attempt: number, random: () => number = Math.random): number {
  const base = Math.min(BACKOFF_MAX_MS, BACKOFF_MIN_MS * 2 ** Math.min(attempt, 10));
  return Math.min(BACKOFF_MAX_MS, base + random() * base * 0.25);
}

const realClock: EventsClock = {
  now: () => Date.now(),
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
};

export interface EventsStreamOptions {
  watch: EventsWatch;
  targets: Record<EventsTopic, RefreshTarget[]>;
  clock?: EventsClock;
  random?: () => number;
  pingMs?: number;
  /** Called on every health change (tests; the UI reads the signal). */
  onHealth?: (h: EventsHealth) => void;
}

export class EventsStream {
  private readonly o: EventsStreamOptions;
  private readonly clock: EventsClock;
  private readonly pingMs: number;
  private running = false;
  private unavailable = false;
  private generation = 0;
  private abort: AbortController | null = null;
  private sleepTimer: unknown = null;
  private wakeSleep: (() => void) | null = null;
  private health_: EventsHealth = "off";
  private lastSeq: number | null = null;

  constructor(o: EventsStreamOptions) {
    this.o = o;
    this.clock = o.clock ?? realClock;
    this.pingMs = o.pingMs ?? PING_MS;
  }

  get health(): EventsHealth {
    return this.health_;
  }

  start(): void {
    if (this.running || this.unavailable) return;
    this.running = true;
    void this.loop(++this.generation);
  }

  stop(): void {
    this.running = false;
    this.generation++;
    this.abort?.abort();
    this.abort = null;
    if (this.sleepTimer !== null) this.clock.clearTimeout(this.sleepTimer);
    this.sleepTimer = null;
    this.wakeSleep?.();
    this.wakeSleep = null;
    this.setHealth("off");
  }

  private setHealth(h: EventsHealth): void {
    if (h === this.health_) return;
    this.health_ = h;
    const relaxed = h === "live";
    for (const list of Object.values(this.o.targets)) {
      for (const t of list) t.setPollInterval(relaxed ? RELAXED_POLL_MS : null);
    }
    eventsHealthSignal.set(h);
    this.o.onHealth?.(h);
  }

  private refetch(topic: EventsTopic): void {
    for (const t of this.o.targets[topic]) t.refreshIfRunning();
  }

  private refetchAll(): void {
    for (const topic of Object.keys(this.o.targets) as EventsTopic[]) this.refetch(topic);
  }

  private sleep(ms: number): Promise<void> {
    return new Promise((resolve) => {
      this.wakeSleep = resolve;
      this.sleepTimer = this.clock.setTimeout(() => {
        this.sleepTimer = null;
        this.wakeSleep = null;
        resolve();
      }, ms);
    });
  }

  private async loop(gen: number): Promise<void> {
    let attempt = 0;
    while (this.running && gen === this.generation) {
      const startedAt = this.clock.now();
      let sawHello = false;
      const ac = new AbortController();
      this.abort = ac;
      const aborted = new Promise<"aborted">((resolve) =>
        ac.signal.addEventListener("abort", () => resolve("aborted")),
      );
      let watchdog: unknown = null;
      const arm = () => {
        if (watchdog !== null) this.clock.clearTimeout(watchdog);
        // Two missed pings: silence for two beats means the stream is dead.
        watchdog = this.clock.setTimeout(() => ac.abort(), this.pingMs * 2);
      };
      try {
        const it = this.o.watch(ac.signal)[Symbol.asyncIterator]();
        arm();
        for (;;) {
          const r = await Promise.race([it.next(), aborted]);
          if (r === "aborted" || r.done || gen !== this.generation) {
            void it.return?.();
            break;
          }
          arm();
          const ev = r.value;
          if (ev.kind === "hello") {
            sawHello = true;
            this.lastSeq = null;
            // No replay exists: every connect refetches everything, which
            // also covers an epoch change (a restarted server).
            this.setHealth("live");
            this.refetchAll();
          } else if (ev.kind === "changed") {
            const gap = this.lastSeq !== null && ev.seq !== this.lastSeq + 1;
            this.lastSeq = ev.seq;
            if (gap) this.refetchAll();
            else this.refetch(ev.topic);
          }
        }
      } catch (err) {
        if (err instanceof EventsUnavailableError) {
          this.unavailable = true;
          this.running = false;
          if (watchdog !== null) this.clock.clearTimeout(watchdog);
          this.setHealth("off");
          return;
        }
        // Any other failure is an ordinary disconnect.
      }
      if (watchdog !== null) this.clock.clearTimeout(watchdog);
      if (!this.running || gen !== this.generation) return;
      if (this.health_ === "live") this.setHealth("degraded");
      // A stream that held for at least one ping interval earned a fresh
      // backoff; one that died at once keeps climbing, so a server that
      // accepts and drops cannot be hammered at the limiter.
      attempt = sawHello && this.clock.now() - startedAt >= this.pingMs ? 0 : attempt + 1;
      await this.sleep(backoffDelay(attempt - 1 < 0 ? 0 : attempt - 1, this.o.random));
    }
  }
}
