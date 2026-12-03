import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { InboxResponse, QueueResponse, StatusResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { InboxScreen } from "./InboxScreen";

const api = new ApiClient("fake-token");

function fixtureResource(data: InboxResponse): PolledResource<InboxResponse> {
  return new PolledResource<InboxResponse>(() => Promise.resolve(data), {
    intervalMs: 999999,
    initial: data,
  });
}

// Trigger: the 2026-10-29 pre-demo audit found the Mac menubar app's unified
// "what needs you" destination renamed to "Inbox" (NeedsYouView.swift),
// while this screen's own heading still said "Needs You". This pins the
// web-side half of that fix.
function res<T>(data: T): PolledResource<T> {
  return new PolledResource<T>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}
const NO_STATUS = { attention: [], active: [], idle: [] } as unknown as StatusResponse;
const NO_QUEUE = { runs: [], receipts: [], total: 0 } as unknown as QueueResponse;
function props(inbox: InboxResponse, over: Record<string, unknown> = {}) {
  return { api, resource: fixtureResource(inbox), status: res(NO_STATUS), queue: res(NO_QUEUE), ...over };
}
const EMPTY: InboxResponse = { items: [], by_kind: null, total: 0 };

test("InboxScreen: the screen heading reads 'Needs you', the shared vocabulary label", () => {
  const html = renderToStaticMarkup(React.createElement(InboxScreen, props(EMPTY)));
  assert.match(html, /<h1>Needs you<\/h1>/);
  assert.doesNotMatch(html, /<h1>Inbox/);
});

test("InboxScreen: an empty inbox still renders the heading and an empty-state message", () => {
  const html = renderToStaticMarkup(React.createElement(InboxScreen, props(EMPTY)));
  assert.match(html, /Nothing needs you right now\./);
});

// Mission m-92ecc379 (web dashboard audit 2026-11-24, "Gating"): the Bridge
// already disabled actions from the health scope while Inbox showed live
// Allow and Deny to a read-only device until the first refusal. One rule
// serves both now: a device known to be read-only sees disabled buttons and
// the reason before it taps anything.
test("InboxScreen: a read-only device sees disabled decisions and the reason up front", () => {
  const data: InboxResponse = {
    items: [{ kind: "plan", project: "alpha", title: "tidy the queue", ref: "run-1", urgency: 90 }],
    by_kind: null,
    total: 1,
  } as unknown as InboxResponse;
  const open = renderToStaticMarkup(React.createElement(InboxScreen, props(data, { gate: "ok" })));
  assert.doesNotMatch(open, /disabled=""/);
  const readOnly = renderToStaticMarkup(
    React.createElement(InboxScreen, props(data, { gate: "read_only" })),
  );
  assert.match(readOnly, /This device is read-only/);
  assert.ok((readOnly.match(/disabled=""/g) ?? []).length >= 1, "decision buttons must be disabled");
});

// Mission m-c47aba14 stage 2: the tab merges attention projects with the
// inbox and carries the decision inline (parity with the iOS Needs you tab).
function labelsOf(html: string): string[] {
  return [...html.matchAll(/<button[^>]*aria-label="([^"]+)"/g)].map((m) => m[1]);
}

test("InboxScreen: a tool approval shows Approve then Deny inline", () => {
  const data = {
    items: [{ kind: "approval", project: "alpha", title: "bash wants to run", ref: "a-1", urgency: 100, action: "", notify: true }],
    by_kind: null,
    total: 1,
  } as unknown as InboxResponse;
  const html = renderToStaticMarkup(React.createElement(InboxScreen, props(data)));
  assert.deepEqual(labelsOf(html), ["Approve", "Deny"]);
  assert.doesNotMatch(html, /Allow/);
});

test("InboxScreen: an attention project with live work shows Stop, Open, Ack, Snooze", () => {
  const status = {
    attention: [{ name: "beta", bucket: "attention", summary: "stalled", tags: "", urgency: 50, attention_reason: "stalled" }],
    active: [],
    idle: [],
  } as unknown as StatusResponse;
  const queue = { runs: [{ run_id: "r1", project: "beta", phase: "executing" }], receipts: [], total: 1 } as unknown as QueueResponse;
  const html = renderToStaticMarkup(
    React.createElement(InboxScreen, props(EMPTY, { status: res(status), queue: res(queue) })),
  );
  assert.deepEqual(labelsOf(html), ["Stop", "Open", "Ack", "Snooze"]);
  assert.doesNotMatch(html, /Nothing needs you/);
});

test("InboxScreen: a read-only device sees every inline action disabled", () => {
  const status = {
    attention: [{ name: "beta", bucket: "attention", summary: "stalled", tags: "", urgency: 50, attention_reason: "stalled" }],
    active: [],
    idle: [],
  } as unknown as StatusResponse;
  const html = renderToStaticMarkup(
    React.createElement(InboxScreen, props(EMPTY, { status: res(status), gate: "read_only" })),
  );
  assert.equal((html.match(/disabled=""/g) ?? []).length, 3);
});

// Mission m-10ee9e67 (screen audit): the list merges three reads. When the
// project-attention or runs read failed, "Nothing needs you right now." is a
// false all-clear, not an empty result.
function failed<T>(reason: string): PolledResource<T> {
  const r = new PolledResource<T>(() => new Promise<T>(() => {}), { intervalMs: 999999 });
  r.stateSignal.set({ data: null, error: reason, loading: false, stale: false, fetchedAt: null });
  return r;
}

test("InboxScreen: a failed attention read is an error, never 'Nothing needs you'", () => {
  const html = renderToStaticMarkup(
    React.createElement(InboxScreen, props(EMPTY, { status: failed<StatusResponse>("Service Unavailable (503)") })),
  );
  assert.match(html, /role="alert"/);
  assert.match(html, /Service Unavailable \(503\)/);
  assert.doesNotMatch(html, /Nothing needs you right now/);
});

test("InboxScreen: a failed runs read is an error, never 'Nothing needs you'", () => {
  const html = renderToStaticMarkup(
    React.createElement(InboxScreen, props(EMPTY, { queue: failed<QueueResponse>("Bad Gateway (502)") })),
  );
  assert.match(html, /role="alert"/);
  assert.doesNotMatch(html, /Nothing needs you right now/);
});

test("InboxScreen control: all three reads healthy and empty still says nothing needs you", () => {
  const html = renderToStaticMarkup(React.createElement(InboxScreen, props(EMPTY)));
  assert.match(html, /Nothing needs you right now\./);
  assert.doesNotMatch(html, /role="alert"/);
});
