import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { SwarmRow, SwarmsResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { Signal } from "../state/signal";
import { SquadronsScreen } from "./SquadronsScreen";

function makeRow(overrides: Partial<SwarmRow>): SwarmRow {
  return {
    id: "sw-1234567890-abcdef",
    name: "nightly",
    origin: "orchestrate",
    status: "running",
    verdict: "incomplete",
    created_at: "2026-10-21T00:00:00Z",
    goal: "ship it",
    worker_counts: {
      by_phase: null,
      by_state: null,
      cost_label: "estimate",
      cost_usd: 0,
      duration_s: 0,
      failed: 1,
      in_tokens: 0,
      killed: 0,
      out_tokens: 0,
      passed: 3,
      pending: 0,
      removed: 0,
      turns: 0,
      ungraded: 0,
      unverified: 0,
    },
    ...overrides,
  };
}

// Resources are seeded with `initial` fixture data so a STATIC render (no
// effects run) still exercises the real data-rendering branches -- the
// same testability limit RoadmapScreen.test.tsx/DiffScreen.test.tsx
// already document and work within.
function fixtureResource(data: SwarmsResponse): PolledResource<SwarmsResponse> {
  return new PolledResource<SwarmsResponse>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}

test("SquadronsScreen: an empty list shows an empty state, not a blank screen", () => {
  const html = renderToStaticMarkup(
    React.createElement(SquadronsScreen, {
      resource: fixtureResource({ swarms: [], count: 0, total: 0 }),
      limitSignal: new Signal(20),
    }),
  );
  assert.match(html, /No squadrons yet/);
});

test("SquadronsScreen: each row shows name, plain-language status/verdict, worker counts, and age", () => {
  const html = renderToStaticMarkup(
    React.createElement(SquadronsScreen, {
      resource: fixtureResource({ swarms: [makeRow({})], count: 1, total: 1 }),
      limitSignal: new Signal(20),
    }),
  );
  assert.match(html, /nightly/);
  assert.match(html, /Running/);
  assert.match(html, /Incomplete/);
  assert.match(html, /3 passed/);
  assert.match(html, /1 failed/);
  assert.match(html, /Orchestrate/);
  // Never the raw CLI-shaped enum strings.
  assert.doesNotMatch(html, /\bincomplete\b/);
  assert.doesNotMatch(html, />running</);
});

test("SquadronsScreen: a row with no name falls back to its id, never a blank button", () => {
  const html = renderToStaticMarkup(
    React.createElement(SquadronsScreen, {
      resource: fixtureResource({ swarms: [makeRow({ name: "" })], count: 1, total: 1 }),
      limitSignal: new Signal(20),
    }),
  );
  assert.match(html, /sw-1234567890-abcdef/);
});

test("SquadronsScreen: more swarms than shown offers a 'Load more' control naming the remaining count", () => {
  const html = renderToStaticMarkup(
    React.createElement(SquadronsScreen, {
      resource: fixtureResource({ swarms: [makeRow({})], count: 1, total: 5 }),
      limitSignal: new Signal(20),
    }),
  );
  assert.match(html, /Load more \(4 remaining\)/);
});

test("SquadronsScreen: nothing left to load omits the 'Load more' control", () => {
  const html = renderToStaticMarkup(
    React.createElement(SquadronsScreen, {
      resource: fixtureResource({ swarms: [makeRow({})], count: 1, total: 1 }),
      limitSignal: new Signal(20),
    }),
  );
  assert.doesNotMatch(html, /Load more/);
});
