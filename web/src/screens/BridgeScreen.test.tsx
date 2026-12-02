import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { BridgeResponse, BridgeTile, StatusResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { BridgeScreen, bridgeReadPhase } from "./BridgeScreen";

// Mission m-92ecc379: Bridge is the web client's default screen, a
// dashboard (command bar, four tiles, capped project cards). Static renders
// of the real component, seeded the way RoadmapScreen.test.tsx seeds its
// resource.

const api = new ApiClient("test");

function tile(id: string, label: string, value: number | null, over: Partial<BridgeTile> = {}): BridgeTile {
  return { id, label, state: value === null ? "unknown" : "ok", value, detail: value === null ? "Could not be read" : "detail", help: "help", ...over };
}

const BUSY: BridgeResponse = {
  generated_at: "2026-11-24T12:00:00Z",
  tiles: [
    tile("waiting", "Decisions", 2),
    tile("running", "Running", 1),
    tile("queued", "Queued", 0),
    tile("failed", "Failed, last 24h", 1),
  ],
  cards: [
    {
      project: "Commandem",
      waiting: 2,
      running: 1,
      queued: 0,
      failed: 1,
      rows: [
        { kind: "waiting", item_kind: "plan", title: "plan waiting for your approval: tidy the queue", age: "5m" },
        { kind: "running", title: "build the web bridge", detail: "executing", run_id: "r1" },
        { kind: "failed", title: "lint", detail: "verify-failed", age: "2h", run_id: "r0" },
      ],
      rows_total: 4,
    },
  ],
  cards_total: 9,
  card_cap: 6,
  row_cap: 3,
  sources: {},
};

const STATUS: StatusResponse = { attention: [], active: [], idle: [] } as unknown as StatusResponse;

function statusResource(): PolledResource<StatusResponse> {
  return new PolledResource<StatusResponse>(() => Promise.resolve(STATUS), { intervalMs: 999999, initial: STATUS });
}

function render(bridge: PolledResource<BridgeResponse>): string {
  return renderToStaticMarkup(
    React.createElement(BridgeScreen, { api, gate: "ok", bridge, status: statusResource() }),
  );
}

function seeded(data: BridgeResponse): PolledResource<BridgeResponse> {
  return new PolledResource<BridgeResponse>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}

/** A resource whose first read failed and that holds no data. */
function failedResource(message: string): PolledResource<BridgeResponse> {
  const r = new PolledResource<BridgeResponse>(() => Promise.reject(new Error("x")), { intervalMs: 999999 });
  r.stateSignal.set({ data: null, error: message, loading: false, stale: false, fetchedAt: null });
  return r;
}

function tileValue(html: string, id: string): string {
  const m = new RegExp(`data-tile="${id}"[^>]*>.*?<span class="dash-tile-value">([^<]*)</span>`).exec(html);
  assert.ok(m, `no ${id} tile in the render`);
  return m[1];
}

test("Bridge: command bar first, then four tiles, then capped project cards", () => {
  const html = render(seeded(BUSY));
  assert.match(html, /<h1>Bridge<\/h1>/);
  const order = ["command-bar", "dash-tiles", "dash-card", "All projects"].map((s) => html.indexOf(s));
  assert.ok(order.every((i) => i >= 0), `missing a region: ${order}`);
  assert.deepEqual([...order].sort((a, b) => a - b), order, "regions are out of order");
  assert.equal((html.match(/data-tile="/g) ?? []).length, 4);
  for (const label of ["Decisions", "Running", "Queued", "Failed, last 24h"]) {
    assert.ok(html.includes(`<span class="dash-tile-label">${label}</span>`), `missing tile ${label}`);
  }
  assert.equal(tileValue(html, "waiting"), "2");
  assert.equal(tileValue(html, "queued"), "0");
  assert.match(html, /data-project="Commandem"/);
  assert.match(html, /2 decisions/);
  assert.doesNotMatch(html, /waiting on you/);
  assert.match(html, />Decisions<\/span>[^]*?plan waiting for your approval/);
  assert.match(html, /1 more in this project/);
  assert.match(html, /Showing 1 of 9 active projects/);
  assert.match(html, /Decide in Inbox/);
});

test("Bridge: a tile never shows 0 for an unknown count", () => {
  const data: BridgeResponse = {
    ...BUSY,
    tiles: [
      tile("waiting", "Decisions", 2),
      tile("running", "Running", null, { reason: "agents.json is corrupt" }),
      // A server that says unknown but still sends a zero must not be believed.
      tile("queued", "Queued", 0, { state: "unknown", reason: "agents.json is corrupt" }),
      tile("failed", "Failed, last 24h", null, { reason: "receipt history gap" }),
    ],
    cards: [{ project: "Commandem", waiting: 2, running: null, queued: null, failed: null, rows: [], rows_total: 0 }],
  };
  const html = render(seeded(data));
  assert.equal(tileValue(html, "waiting"), "2");
  for (const id of ["running", "queued", "failed"]) {
    assert.equal(tileValue(html, id), "Unknown", `${id} tile`);
  }
  assert.match(html, /Running and Queued are unknown, not zero\. agents\.json is corrupt/);
  assert.match(html, /Failed, last 24h is unknown, not zero\. receipt history gap/);
  assert.match(html, /running: unknown/);
  assert.doesNotMatch(html, />0 running</);
});

test("Bridge: a failed read never looks like an empty one", () => {
  const failed = render(failedResource("503 Service Unavailable"));
  for (const id of ["waiting", "running", "queued", "failed"]) {
    assert.equal(tileValue(failed, id), "Unknown");
  }
  assert.match(failed, /The Bridge could not be read: 503 Service Unavailable/);
  assert.match(failed, /Try again/);
  assert.doesNotMatch(failed, /Nothing is running or waiting/);

  const empty = render(
    seeded({ ...BUSY, tiles: BUSY.tiles.map((t) => ({ ...t, value: 0 })), cards: [], cards_total: 0 }),
  );
  for (const id of ["waiting", "running", "queued", "failed"]) {
    assert.equal(tileValue(empty, id), "0");
  }
  assert.match(empty, /Nothing is running or waiting\./);
  assert.match(empty, /Start work/);
  assert.doesNotMatch(empty, /could not be read/);
});

test("Bridge: before the first read the tiles say so, not 0", () => {
  const loading = new PolledResource<BridgeResponse>(() => new Promise(() => {}), { intervalMs: 999999 });
  const html = render(loading);
  for (const id of ["waiting", "running", "queued", "failed"]) {
    assert.equal(tileValue(html, id), "...");
  }
  assert.doesNotMatch(html, /Nothing is running or waiting/);
});

test("Bridge: with an unreadable source and no cards, the empty line does not claim nothing is running", () => {
  const data: BridgeResponse = {
    ...BUSY,
    tiles: [
      tile("waiting", "Decisions", 0),
      tile("running", "Running", null, { reason: "agents.json is corrupt" }),
      tile("queued", "Queued", null, { reason: "agents.json is corrupt" }),
      tile("failed", "Failed, last 24h", 0),
    ],
    cards: [],
    cards_total: 0,
  };
  const html = render(seeded(data));
  assert.doesNotMatch(html, /Nothing is running or waiting/);
  assert.match(html, /No active project was found in what could be read/);
});

test("bridgeReadPhase: stale is a failed poll over older data", () => {
  const base = { loading: false, stale: false, fetchedAt: null };
  assert.equal(bridgeReadPhase({ ...base, data: null, error: null, loading: true }), "loading");
  assert.equal(bridgeReadPhase({ ...base, data: null, error: "x" }), "failed");
  assert.equal(bridgeReadPhase({ ...base, data: BUSY, error: null }), "ok");
  assert.equal(bridgeReadPhase({ ...base, data: BUSY, error: "x", stale: true }), "stale");
});
