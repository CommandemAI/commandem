import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient, ApiError } from "../api/client";
import { READ_FAILURE_WORDS } from "../api/readFailure";
import { classifyChatFailure, describeChatFailure } from "../state/dispatchGate";
import type { HealthResponse, PairDevicesResponse } from "../api/types";
import { PolledResource, type ResourceState } from "../state/resource";
import type { StatusResponse } from "../api/types";
import { ChatScreen } from "./ChatScreen";
import { FleetScreen } from "./FleetScreen";
import { SettingsScreen } from "./SettingsScreen";

// Mission m-10ee9e67: a server 503 must read as an error with its reason and
// a retry, never as "No other devices paired" / "No projects match".
const api = new ApiClient("fake-token");
const REASON = "Service Unavailable (503)";

function resource<T>(state: Partial<ResourceState<T>>): PolledResource<T> {
  const r = new PolledResource<T>(() => new Promise<T>(() => {}), { intervalMs: 999999 });
  r.stateSignal.set({ data: null, error: null, loading: false, stale: false, fetchedAt: null, ...state });
  return r;
}
function settings(health: PolledResource<HealthResponse>, devices: PolledResource<PairDevicesResponse>): string {
  return renderToStaticMarkup(
    React.createElement(SettingsScreen, { api, onSignOut: () => {}, healthResource: health, devicesResource: devices } as any),
  );
}
function chats(extra: Record<string, unknown>, projects: unknown[] = []): string {
  return renderToStaticMarkup(
    React.createElement(ChatScreen, { api, route: { screen: "chat" }, projects, deviceScope: "dispatch", ...extra } as any),
  );
}

test("Settings on a 503: error with reason and Try again, no false 'No other devices paired' or endless Checking", () => {
  const html = settings(resource<HealthResponse>({ error: REASON }), resource<PairDevicesResponse>({ error: REASON }));
  assert.equal((html.match(/role="alert"/g) ?? []).length, 2, "both sections show an error");
  assert.ok(html.includes(REASON));
  assert.equal((html.match(/Try again/g) ?? []).length, 2);
  assert.doesNotMatch(html, /No other devices paired/);
  assert.doesNotMatch(html, /Checking\.\.\./);
});

test("Settings control: a 200 with an empty device list still says no other devices paired", () => {
  const html = settings(
    resource<HealthResponse>({ data: { device_scope: "dispatch", allow_dispatch: true } as HealthResponse }),
    resource<PairDevicesResponse>({ data: { devices: [] } as unknown as PairDevicesResponse }),
  );
  assert.match(html, /No other devices paired/);
  assert.doesNotMatch(html, /role="alert"/);
});

test("Chats on a 503: error with reason and Try again, not 'No projects match'", () => {
  const html = chats({ projectsError: REASON, onRetryProjects: () => {} });
  assert.match(html, /role="alert"/);
  assert.ok(html.includes(REASON));
  assert.match(html, /Try again/);
  assert.doesNotMatch(html, /No projects match/);
});

test("Chats control: a true-empty list (no error) still says no projects match", () => {
  const html = chats({ projectsError: null });
  assert.match(html, /No projects match/);
  assert.doesNotMatch(html, /role="alert"/);
});

// Web audit item 2: the project picker must never show a Try again that does nothing.
test("Chats picker with an error and no retry handler offers no dead Try again button", () => {
  const html = chats({ projectsError: REASON });
  assert.match(html, /role="alert"/);
  assert.ok(html.includes(REASON));
  assert.doesNotMatch(html, /Try again/, "a Try again with no handler is a dead button");
});

// Web audit item 3: Fleet shows a failed read, and keeps the last good projects when it has them.
function fleet(state: Partial<ResourceState<StatusResponse>>): string {
  return renderToStaticMarkup(React.createElement(FleetScreen, { api, status: resource<StatusResponse>(state), gate: "ok" } as any));
}
const FLEET_DATA = {
  attention: [{ name: "alpha", bucket: "attention", summary: "s", tags: "" }],
  active: [],
  idle: [],
} as unknown as StatusResponse;

test("Fleet with no data on a 503: error with Try again, no empty fleet", () => {
  const html = fleet({ error: REASON });
  assert.match(html, /role="alert"/);
  assert.match(html, /Try again/);
});

test("Fleet with data and a failed refresh keeps the projects and shows the failure with Try again", () => {
  const html = fleet({ data: FLEET_DATA, error: REASON, stale: true });
  assert.match(html, /alpha/, "the last good projects stay");
  assert.match(html, /role="alert"/, "the failed refresh is shown");
  assert.ok(html.includes(REASON));
  assert.match(html, /Try again/);
});

test("Fleet control: a healthy read shows no alert", () => {
  assert.doesNotMatch(fleet({ data: FLEET_DATA }), /role="alert"/);
});

// ---------------------------------------------------------------------------
// Recovery coverage (task t-4b87e364, Mission m-10ee9e67): a paired restart or
// reconnect after a disconnect or 503, and a denied (403) mutation. Each has a
// planted-bad control proving the check can go red: a resource that silently
// drops a failure, one that never clears it, and a client that reports success
// on a 403.
// ---------------------------------------------------------------------------

type Poll = { data: { n: number } | null; error: string | null; stale: boolean };
interface Pollable {
  refreshNow(): void;
  state(): Poll;
}

async function settle(): Promise<void> {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 0));
}

/** The real resource: PolledResource over a scripted fetch. */
function realResource(fetchFn: () => Promise<{ n: number }>): Pollable {
  const r = new PolledResource<{ n: number }>(fetchFn, { intervalMs: 999999 });
  return { refreshNow: () => r.refreshNow(), state: () => r.stateSignal.get() };
}

/** Planted bad #1: a failed poll is dropped silently (no error, no stale). */
function silentDropResource(fetchFn: () => Promise<{ n: number }>): Pollable {
  let s: Poll = { data: null, error: null, stale: false };
  return {
    refreshNow: () => void fetchFn().then((d) => (s = { data: d, error: null, stale: false }), () => {}),
    state: () => s,
  };
}

/** Planted bad #2: the error is shown but never clears after the server returns. */
function stickyErrorResource(fetchFn: () => Promise<{ n: number }>): Pollable {
  let s: Poll = { data: null, error: null, stale: false };
  return {
    refreshNow: () =>
      void fetchFn().then(
        (d) => (s = { data: d, error: s.error, stale: s.error !== null }),
        (e) => (s = { data: s.data, error: String(e), stale: s.data !== null }),
      ),
    state: () => s,
  };
}

/** Drives: ok, 503, dropped connection, restart (ok again). Throws on any
 * silent drop, any lost last-good data, or an error that never clears. */
async function runRestartScenario(make: (f: () => Promise<{ n: number }>) => Pollable): Promise<void> {
  const script: Array<() => Promise<{ n: number }>> = [
    () => Promise.resolve({ n: 1 }),
    () => Promise.reject(new ApiError(503, "Service Unavailable")),
    () => Promise.reject(new TypeError("Failed to fetch")),
    () => Promise.resolve({ n: 2 }),
  ];
  let i = 0;
  const p = make(() => script[Math.min(i++, script.length - 1)]());

  p.refreshNow();
  await settle();
  assert.deepEqual(p.state().data, { n: 1 });
  assert.equal(p.state().error, null);

  p.refreshNow();
  await settle();
  assert.equal(p.state().error, READ_FAILURE_WORDS.server, "a 503 must show an error, not vanish");
  assert.deepEqual(p.state().data, { n: 1 }, "the last good data stays while the server is down");
  assert.equal(p.state().stale, true);

  p.refreshNow();
  await settle();
  assert.equal(p.state().error, READ_FAILURE_WORDS.offline, "a dropped connection reads as offline");
  assert.deepEqual(p.state().data, { n: 1 });

  p.refreshNow();
  await settle();
  assert.equal(p.state().error, null, "after the restart the error clears without re-pairing");
  assert.equal(p.state().stale, false);
  assert.deepEqual(p.state().data, { n: 2 }, "and fresh data replaces the old");
}

test("recovery: a 503 then a dropped connection then a restart ends in fresh data with no error", async () => {
  await runRestartScenario(realResource);
});

test("recovery control: a resource that silently drops a failed poll fails the scenario", async () => {
  await assert.rejects(() => runRestartScenario(silentDropResource));
});

test("recovery control: a resource whose error never clears after the restart fails the scenario", async () => {
  await assert.rejects(() => runRestartScenario(stickyErrorResource));
});

test("recovery: after a restart the same stored token is used again (no re-pair, no sign-out)", async () => {
  const seen: Array<string | null> = [];
  const replies = [503, 200];
  const original = globalThis.fetch;
  (globalThis as { fetch: typeof fetch }).fetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    seen.push(new Headers(init?.headers).get("Authorization"));
    const status = replies.shift() ?? 200;
    return new Response(JSON.stringify(status === 200 ? { attention: [], active: [], idle: [] } : { error: "starting" }), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }) as typeof fetch;
  try {
    const client = new ApiClient("paired-token");
    await assert.rejects(() => client.getStatus(), (e: unknown) => e instanceof ApiError && e.status === 503);
    await client.getStatus();
  } finally {
    (globalThis as { fetch: typeof fetch }).fetch = original;
  }
  assert.deepEqual(seen, ["Bearer paired-token", "Bearer paired-token"]);
});

// A denied mutation: the 403 must reach the caller as an error with plain
// words, never as a success, and it must not read as a sign-out.
async function mutationWasDenied(call: () => Promise<unknown>): Promise<boolean> {
  try {
    await call();
    return false; // returned normally: a silent drop or false success
  } catch (e) {
    return e instanceof ApiError && e.status === 403;
  }
}

async function with403<T>(message: string, fn: () => Promise<T>): Promise<T> {
  const original = globalThis.fetch;
  (globalThis as { fetch: typeof fetch }).fetch = (async () =>
    new Response(JSON.stringify({ error: message }), {
      status: 403,
      headers: { "Content-Type": "application/json" },
    })) as typeof fetch;
  try {
    return await fn();
  } finally {
    (globalThis as { fetch: typeof fetch }).fetch = original;
  }
}

test("denied mutation: a 403 on dispatch, a plan decision and an approval is an error, never a success", async () => {
  const msg = "this paired device is read-only";
  await with403(msg, async () => {
    const client = new ApiClient("t");
    assert.equal(await mutationWasDenied(() => client.dispatch("ack", "aurora")), true);
    assert.equal(await mutationWasDenied(() => client.inboxDecision("plan", "r1", "approve")), true);
    assert.equal(await mutationWasDenied(() => client.approvalDecision("a1", "allow")), true);
  });
});

test("denied mutation control: a client that swallows the 403 and reports success is caught", async () => {
  assert.equal(await mutationWasDenied(async () => ({ ok: true })), false, "a false success must read as not denied");
  assert.equal(await mutationWasDenied(async () => { throw new ApiError(500, "boom"); }), false, "a 500 is not a denial");
});

test("denied mutation: the 403 is told in plain words and is not a sign-out", () => {
  const readOnly = classifyChatFailure(403, "this paired device is read-only");
  const serverOff = classifyChatFailure(403, "dispatch is disabled; start with --allow-dispatch");
  assert.equal(readOnly, "read_only");
  assert.equal(serverOff, "server_off");
  assert.notEqual(readOnly, "unauthorized");
  assert.match(describeChatFailure(readOnly, ""), /read-only/);
  assert.match(describeChatFailure(serverOff, ""), /turned off/);
  assert.doesNotMatch(describeChatFailure(readOnly, ""), /\b403\b/);
});
