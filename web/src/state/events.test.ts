import assert from "node:assert/strict";
import { test } from "node:test";
import {
  EventsStream,
  EventsUnavailableError,
  backoffDelay,
  type EventsClock,
  type EventsHealth,
  type RefreshTarget,
  type WireEvent,
} from "./events";

/** Virtual time: timers fire only when advance() passes them, so a 60 s
 * backoff or a 40 s ping watchdog is asserted without waiting. */
function fakeClock() {
  let now = 0;
  let next = 0;
  const timers = new Map<number, { at: number; fn: () => void }>();
  const clock: EventsClock = {
    now: () => now,
    setTimeout: (fn, ms) => {
      const id = next++;
      timers.set(id, { at: now + ms, fn });
      return id;
    },
    clearTimeout: (h) => void timers.delete(h as number),
  };
  const flush = async () => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
  };
  return {
    clock,
    now: () => now,
    async advance(ms: number) {
      const end = now + ms;
      for (;;) {
        await flush();
        let pick: [number, { at: number; fn: () => void }] | null = null;
        for (const e of timers) if (e[1].at <= end && (!pick || e[1].at < pick[1].at)) pick = e;
        if (!pick) break;
        timers.delete(pick[0]);
        now = Math.max(now, pick[1].at);
        pick[1].fn();
      }
      now = end;
      await flush();
    },
    flush,
  };
}

/** One fake connection: the test pushes wire events, ends or fails it. */
class Channel {
  private queue: WireEvent[] = [];
  private waiter: ((r: IteratorResult<WireEvent>) => void) | null = null;
  private failure: unknown = null;
  private done = false;
  aborted = false;
  push(ev: WireEvent) {
    if (this.waiter) {
      const w = this.waiter;
      this.waiter = null;
      w({ value: ev, done: false });
    } else this.queue.push(ev);
  }
  end() {
    this.done = true;
    this.waiter?.({ value: undefined, done: true });
  }
  iterable(): AsyncIterable<WireEvent> {
    const self = this;
    return {
      [Symbol.asyncIterator]: () => ({
        next(): Promise<IteratorResult<WireEvent>> {
          if (self.queue.length) return Promise.resolve({ value: self.queue.shift()!, done: false });
          if (self.failure) return Promise.reject(self.failure);
          if (self.done) return Promise.resolve({ value: undefined, done: true });
          return new Promise((resolve) => (self.waiter = resolve));
        },
        return(): Promise<IteratorResult<WireEvent>> {
          return Promise.resolve({ value: undefined, done: true });
        },
      }),
    };
  }
}

function fakeTarget() {
  const t = { refreshes: 0, interval: null as number | null, intervals: [] as Array<number | null> } satisfies Record<string, unknown>;
  const target: RefreshTarget = {
    refreshIfRunning: () => void t.refreshes++,
    setPollInterval: (ms) => {
      t.interval = ms;
      t.intervals.push(ms);
    },
  };
  return { t, target };
}

function setup(opts: { unavailable?: boolean } = {}) {
  const c = fakeClock();
  const bridge = fakeTarget();
  const inbox = fakeTarget();
  const status = fakeTarget();
  const queue = fakeTarget();
  const channels: Channel[] = [];
  const connectTimes: number[] = [];
  const healthLog: EventsHealth[] = [];
  const stream = new EventsStream({
    watch: (signal) => {
      connectTimes.push(c.now());
      if (opts.unavailable) throw new EventsUnavailableError("events stream is not served");
      const ch = new Channel();
      signal.addEventListener("abort", () => (ch.aborted = true));
      channels.push(ch);
      return ch.iterable();
    },
    targets: {
      bridge: [bridge.target],
      needs_you: [inbox.target, status.target],
      lanes: [queue.target],
    },
    clock: c.clock,
    random: () => 0,
    onHealth: (h) => healthLog.push(h),
  });
  const total = () => bridge.t.refreshes + inbox.t.refreshes + status.t.refreshes + queue.t.refreshes;
  return { c, stream, bridge, inbox, status, queue, channels, connectTimes, healthLog, total };
}

const hello = (epoch: string): WireEvent => ({ kind: "hello", epoch });
const changed = (topic: "bridge" | "needs_you" | "lanes", seq: number): WireEvent => ({ kind: "changed", topic, seq });

test("a changed event refetches only the matching resources", async () => {
  const s = setup();
  s.stream.start();
  await s.c.flush();
  s.channels[0].push(hello("e1"));
  await s.c.flush();
  const afterHello = s.total(); // hello refetches everything once
  s.channels[0].push(changed("bridge", 1));
  await s.c.flush();
  assert.equal(s.bridge.t.refreshes, 2);
  assert.equal(s.inbox.t.refreshes, 1);
  assert.equal(s.total(), afterHello + 1);
  s.channels[0].push(changed("needs_you", 2));
  await s.c.flush();
  assert.equal(s.inbox.t.refreshes, 2);
  assert.equal(s.status.t.refreshes, 2);
  assert.equal(s.queue.t.refreshes, 1);
  s.channels[0].push(changed("lanes", 3));
  await s.c.flush();
  assert.equal(s.queue.t.refreshes, 2);
  s.stream.stop();
});

test("while the stream is healthy the polls relax to 60s, and nothing is shown", async () => {
  const s = setup();
  s.stream.start();
  await s.c.flush();
  assert.equal(s.bridge.t.interval, null, "no relaxation before the first hello");
  s.channels[0].push(hello("e1"));
  await s.c.flush();
  assert.equal(s.bridge.t.interval, 60000);
  assert.equal(s.queue.t.interval, 60000);
  assert.equal(s.stream.health, "live");
  s.stream.stop();
  assert.equal(s.bridge.t.interval, null, "stop restores the normal polls");
});

test("a 404 falls back to polling silently and never retries the stream that session", async () => {
  const s = setup({ unavailable: true });
  s.stream.start();
  await s.c.advance(10 * 60 * 1000);
  assert.equal(s.connectTimes.length, 1, "exactly one attempt, no retries");
  assert.equal(s.stream.health, "off");
  assert.deepEqual(s.healthLog, [], "no health change is ever announced");
  assert.equal(s.bridge.t.interval, null);
  assert.equal(s.total(), 0);
  s.stream.stop();
  s.stream.start(); // even a tab switch must not retry
  await s.c.advance(10 * 60 * 1000);
  assert.equal(s.connectTimes.length, 1);
});

test("two missed pings mark the stream degraded and the normal polls resume", async () => {
  const s = setup();
  s.stream.start();
  await s.c.flush();
  s.channels[0].push(hello("e1"));
  await s.c.flush();
  await s.c.advance(25000); // one missed ping is tolerated
  assert.equal(s.stream.health, "live");
  s.channels[0].push({ kind: "ping" });
  await s.c.advance(35000); // pings keep arriving: 60s in, still live
  assert.equal(s.stream.health, "live");
  s.channels[0].push({ kind: "ping" });
  await s.c.advance(30000);
  assert.equal(s.stream.health, "live", "30s since the last ping is one missed beat");
  await s.c.advance(15000); // 45s of silence: two beats missed
  assert.equal(s.stream.health, "degraded");
  assert.equal(s.bridge.t.interval, null, "polls are back to their own cadence");
  assert.equal(s.queue.t.interval, null);
  assert.equal(s.channels[0].aborted, true);
  assert.deepEqual(s.healthLog, ["live", "degraded"]);
  // The stream reconnects after a backoff, and a fresh hello restores it.
  await s.c.advance(2000);
  assert.equal(s.channels.length, 2);
  s.channels[1].push(hello("e1"));
  await s.c.flush();
  assert.equal(s.stream.health, "live");
  assert.equal(s.bridge.t.interval, 60000);
  s.stream.stop();
});

test("a dropped socket is degraded too, then reconnects", async () => {
  const s = setup();
  s.stream.start();
  await s.c.flush();
  s.channels[0].push(hello("e1"));
  await s.c.flush();
  s.channels[0].end();
  await s.c.flush();
  assert.equal(s.stream.health, "degraded");
  assert.equal(s.bridge.t.interval, null);
  await s.c.advance(1500);
  assert.equal(s.channels.length, 2);
  s.stream.stop();
});

test("reconnect backoff is bounded between 1s and 60s and grows", async () => {
  const s = setup();
  s.stream.start();
  const endTimes: number[] = [];
  let ended = 0;
  for (let i = 0; i < 1500 && endTimes.length < 40; i++) {
    await s.c.advance(1000);
    while (ended < s.channels.length) {
      s.channels[ended++].end(); // every connection dies at once
      endTimes.push(s.c.now());
    }
    await s.c.flush();
  }
  const gaps = s.connectTimes.slice(1).map((t, i) => t - endTimes[i]);
  assert.ok(gaps.length >= 15, `expected many reconnects, got ${gaps.length}`);
  for (const g of gaps) assert.ok(g >= 1000 && g <= 61000, `gap ${g} out of bounds`);
  assert.ok(gaps[0] <= 2000 && gaps[gaps.length - 1] >= 59000, "starts near 1s and reaches the 60s cap");
  // Direct bound on the schedule, including the worst jitter.
  for (let a = 0; a < 50; a++) {
    for (const r of [0, 0.5, 0.999]) {
      const d = backoffDelay(a, () => r);
      assert.ok(d >= 1000 && d <= 60000, `attempt ${a} jitter ${r} gave ${d}`);
    }
  }
  assert.equal(backoffDelay(0, () => 0), 1000);
  assert.ok(backoffDelay(3, () => 0) > backoffDelay(1, () => 0));
  assert.equal(backoffDelay(30, () => 0), 60000);
  s.stream.stop();
});

test("a stream that says hello and dies at once does not hammer the server", async () => {
  const s = setup();
  s.stream.start();
  let handled = 0;
  for (let i = 0; i < 200; i++) {
    await s.c.advance(500);
    while (handled < s.channels.length) {
      s.channels[handled].push(hello("e1"));
      s.channels[handled++].end();
    }
  }
  // 100s of accept-then-drop. Backoff that resets on hello would reconnect
  // about every 1s (60/min), the exact storm the server's limiter punishes.
  assert.ok(s.connectTimes.length <= 9, `connected ${s.connectTimes.length} times in 100s`);
  s.stream.stop();
});

test("an epoch change and a seq gap refetch every resource", async () => {
  const s = setup();
  s.stream.start();
  await s.c.flush();
  s.channels[0].push(hello("e1"));
  await s.c.flush();
  const base = s.total();
  assert.equal(base, 4);
  s.channels[0].push(changed("bridge", 1));
  s.channels[0].push(changed("bridge", 2));
  await s.c.flush();
  assert.equal(s.total(), base + 2, "contiguous seq refetches only the topic");
  s.channels[0].push(changed("lanes", 9));
  await s.c.flush();
  assert.equal(s.total(), base + 2 + 4 + 0, "a gap refetches everything (the lanes refetch is part of it)");
  // Server restart: same stream id, new epoch.
  s.channels[0].end();
  await s.c.advance(2000);
  const beforeEpoch = s.total();
  s.channels[1].push(hello("e2"));
  await s.c.flush();
  assert.equal(s.total(), beforeEpoch + 4);
  s.stream.stop();
});
