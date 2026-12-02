import assert from "node:assert/strict";
import { test } from "node:test";
import { Poller, type PollerClock } from "./poller";

/** A deterministic fake clock: setTimeout records the callback instead of
 * scheduling it; `advance()` fires it synchronously. Lets these tests
 * assert the Poller's scheduling/backoff logic without real wall-clock
 * waits or flakiness. */
function makeFakeClock() {
  let nextHandle = 0;
  const pending = new Map<number, { fn: () => void; ms: number }>();
  const clock: PollerClock = {
    setTimeout: (fn, ms) => {
      const handle = nextHandle++;
      pending.set(handle, { fn, ms });
      return handle;
    },
    clearTimeout: (handle) => {
      pending.delete(handle as number);
    },
  };
  return {
    clock,
    /** Fires the single pending timer (if any) and lets the Poller's
     * internal `.then()` chain (tick -> scheduleNext) settle, so a NEW
     * timer (if the tick re-armed) is visible to `peekDelay()` afterward. */
    fireNext: async (): Promise<void> => {
      const entries = [...pending.entries()];
      if (entries.length === 0) return;
      const [handle, { fn }] = entries[entries.length - 1];
      pending.delete(handle);
      fn();
      await Promise.resolve();
      await Promise.resolve();
    },
    /** The delay the CURRENTLY pending timer was scheduled with, without
     * firing it -- i.e. "what will the next tick wait for". */
    peekDelay: (): number | null => {
      const entries = [...pending.values()];
      return entries.length ? entries[entries.length - 1].ms : null;
    },
    pendingCount: () => pending.size,
  };
}

test("Poller.tick skips a second call while the first is still in flight (the guard the original bug lacked)", async () => {
  let calls = 0;
  const pendingResolvers: Array<() => void> = [];
  const poller = new Poller(
    () =>
      new Promise<void>((resolve) => {
        calls++;
        pendingResolvers.push(resolve);
      }),
    { intervalMs: 1000 },
  );

  const firstTick = poller.tick(); // starts, does not resolve yet
  await Promise.resolve();
  const secondTick = poller.tick(); // must be a no-op: fn must not run again
  await secondTick;
  assert.equal(calls, 1, "a tick while one is already in flight must not call fn a second time");

  pendingResolvers[0]();
  await firstTick;
  assert.equal(poller.isInFlight(), false);
});

test("Poller.tick resets backoff to 0 on success", async () => {
  let shouldFail = true;
  const poller = new Poller(
    async () => {
      if (shouldFail) throw new Error("boom");
    },
    { intervalMs: 1000 },
  );

  await poller.tick(); // fails -> backoff becomes 2000
  assert.equal(poller.currentBackoffMs(), 2000);

  shouldFail = false;
  await poller.tick(); // succeeds -> backoff resets
  assert.equal(poller.currentBackoffMs(), 0);
});

test("Poller.tick doubles backoff on repeated failure, capped at maxBackoffMs", async () => {
  const poller = new Poller(
    async () => {
      throw new Error("boom");
    },
    { intervalMs: 1000, maxBackoffMs: 9000 },
  );

  await poller.tick();
  assert.equal(poller.currentBackoffMs(), 2000);
  await poller.tick();
  assert.equal(poller.currentBackoffMs(), 4000);
  await poller.tick();
  assert.equal(poller.currentBackoffMs(), 8000);
  await poller.tick();
  // 16000 would exceed the 9000 cap, so it clamps instead of growing further.
  assert.equal(poller.currentBackoffMs(), 9000);
});

test("Poller.start runs an immediate tick, then re-arms using max(interval, backoff)", async () => {
  const { clock, fireNext, peekDelay } = makeFakeClock();
  let calls = 0;
  let fail = false;
  const poller = new Poller(
    async () => {
      calls++;
      if (fail) throw new Error("boom");
    },
    { intervalMs: 1000, clock },
  );

  poller.start();
  await Promise.resolve();
  await Promise.resolve();
  assert.equal(calls, 1, "start() should tick immediately, not wait a full interval first");
  assert.equal(peekDelay(), 1000, "a healthy tick re-arms at the base interval");

  // Fire the pending (healthy) timer -> tick #2 succeeds -> re-arms at the
  // base interval again (backoff is still 0).
  await fireNext();
  assert.equal(calls, 2);
  assert.equal(peekDelay(), 1000);

  // Fire the pending timer again, but this time the tick FAILS -> backoff
  // becomes 2000 -> the newly scheduled timer must use that backed-off
  // delay, not the base interval.
  fail = true;
  await fireNext();
  assert.equal(calls, 3);
  assert.equal(peekDelay(), 2000, "after a failure the next schedule should use the backoff delay");

  poller.stop();
});

test("Poller.stop cancels the pending timer and start() does not double-schedule", async () => {
  const { clock, pendingCount } = makeFakeClock();
  const poller = new Poller(async () => {}, { intervalMs: 1000, clock });

  poller.start();
  await Promise.resolve();
  await Promise.resolve();
  assert.equal(pendingCount(), 1, "exactly one timer should be pending after start()");

  poller.stop();
  assert.equal(pendingCount(), 0, "stop() must clear the pending timer");

  // Starting again after a stop must not leave stale timers around.
  poller.start();
  await Promise.resolve();
  await Promise.resolve();
  assert.equal(pendingCount(), 1);
  poller.stop();
});

test("Poller.refresh during an in-flight fetch triggers exactly one follow-up after it completes", async () => {
  let calls = 0;
  const resolvers: Array<() => void> = [];
  const poller = new Poller(
    () =>
      new Promise<void>((resolve) => {
        calls++;
        resolvers.push(resolve);
      }),
    { intervalMs: 8000, clock: makeFakeClock().clock },
  );
  poller.refresh(); // fetch #1 starts
  assert.equal(calls, 1);
  // Three `changed` frames land while #1 is still in flight: the data they
  // announce may postdate what #1 reads, so ONE follow-up is owed, not zero
  // (the lost-update bug) and not three.
  poller.refresh();
  poller.refresh();
  poller.refresh();
  assert.equal(calls, 1, "no second fetch may overlap the first");
  resolvers[0]();
  for (let i = 0; i < 10; i++) await Promise.resolve();
  assert.equal(calls, 2, "exactly one follow-up after the first completes");
  resolvers[1]();
  for (let i = 0; i < 10; i++) await Promise.resolve();
  assert.equal(calls, 2, "the follow-up does not breed another");
  poller.refresh(); // idle: an ordinary refresh runs at once
  assert.equal(calls, 3);
});
