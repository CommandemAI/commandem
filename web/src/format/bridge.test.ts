import assert from "node:assert/strict";
import { test } from "node:test";
import type { BridgeResponse, BridgeTile } from "../api/types";
import { BRIDGE_TILES, bridgeNotes, bridgeTileViews, cardCountLabel, knownCount, tileView, UNKNOWN } from "./bridge";

// Mission m-92ecc379. Trigger: the shared dashboard rule (design brief
// 2026-11-24): "unknown is never drawn as zero, and a failed read never
// looks like an empty one." These fail if a tile shows 0 for a count the
// server could not vouch for.

const WAITING = BRIDGE_TILES[0];

function tile(over: Partial<BridgeTile>): BridgeTile {
  return { id: "waiting", label: "Decisions", state: "ok", value: 0, detail: "Nothing waiting", help: "help", ...over };
}

test("an unknown count is never drawn as 0", () => {
  // The server's honest shape for an unreadable source.
  const honest = tileView(WAITING, tile({ state: "unknown", value: null, detail: "Could not be read", reason: "Could not read: approvals." }), "ok");
  assert.equal(honest.value, UNKNOWN);
  assert.equal(honest.tone, "unknown");
  assert.match(honest.help, /Could not read: approvals\./);

  // Shapes a buggy or older server could send. None may become "0".
  const sloppy: Array<Partial<BridgeTile>> = [
    { state: "unknown", value: 0 }, // says unknown but carries a zero
    { state: "ok", value: null }, // says ok but carries nothing
    { state: "ok", value: undefined as unknown as number },
    { state: "ok", value: Number.NaN },
    { state: "ok", value: "0" as unknown as number },
    { state: "partial", value: null },
    { state: "something-new", value: 0 },
  ];
  for (const shape of sloppy) {
    const view = tileView(WAITING, tile(shape), "ok");
    assert.equal(view.value, UNKNOWN, `drew ${JSON.stringify(shape)} as ${view.value}`);
    assert.notEqual(view.value, "0");
    assert.equal(knownCount(tile(shape)), null);
  }
});

test("a read zero is a real 0, drawn quiet", () => {
  const view = tileView(WAITING, tile({ state: "ok", value: 0 }), "ok");
  assert.equal(view.value, "0");
  assert.equal(view.tone, "quiet");
  assert.equal(view.detail, "Nothing waiting");
});

test("a partial read is a lower bound, never an exact count or a quiet zero", () => {
  const some = tileView(WAITING, tile({ state: "partial", value: 3, detail: "At least 3; a source failed" }), "ok");
  assert.equal(some.value, "3+");
  const none = tileView(WAITING, tile({ state: "partial", value: 0 }), "ok");
  assert.equal(none.value, "0+");
  assert.notEqual(none.tone, "quiet");
});

test("known counts take the tile's tone", () => {
  assert.equal(tileView(WAITING, tile({ value: 2 }), "ok").tone, "needs");
  assert.equal(tileView(BRIDGE_TILES[3], tile({ id: "failed", value: 2 }), "ok").tone, "failed");
  assert.equal(tileView(BRIDGE_TILES[1], tile({ id: "running", value: 2 }), "ok").tone, "neutral");
});

test("not read yet, failed and empty are three different rows of tiles", () => {
  const loading = bridgeTileViews(null, "loading");
  const failed = bridgeTileViews(null, "failed", "503 Service Unavailable");
  const empty: BridgeResponse = {
    generated_at: "2026-11-24T12:00:00Z",
    tiles: BRIDGE_TILES.map((d) => tile({ id: d.id, label: d.label, value: 0 })),
    cards: [],
    cards_total: 0,
    card_cap: 6,
    row_cap: 3,
    sources: {},
  };
  const loaded = bridgeTileViews(empty, "ok");
  assert.equal(loading.length, 4);
  assert.deepEqual(loading.map((t) => t.value), ["...", "...", "...", "..."]);
  assert.deepEqual(failed.map((t) => t.value), [UNKNOWN, UNKNOWN, UNKNOWN, UNKNOWN]);
  assert.deepEqual(loaded.map((t) => t.value), ["0", "0", "0", "0"]);
  assert.match(failed[0].help, /503 Service Unavailable/);
  for (const t of [...loading, ...failed]) assert.notEqual(t.value, "0");
});

test("a tile the server left out is unknown, not zero", () => {
  const data: BridgeResponse = {
    generated_at: "",
    tiles: [tile({ id: "waiting", value: 1 })],
    cards: [],
    cards_total: 0,
    card_cap: 6,
    row_cap: 3,
    sources: {},
  };
  const views = bridgeTileViews(data, "ok");
  assert.deepEqual(views.map((t) => t.value), ["1", UNKNOWN, UNKNOWN, UNKNOWN]);
});

test("card chips: a null count says unknown, a zero is left off", () => {
  assert.equal(cardCountLabel("running", null), "running: unknown");
  assert.equal(cardCountLabel("running", undefined), "running: unknown");
  assert.equal(cardCountLabel("running", 0), null);
  assert.equal(cardCountLabel("running", 2), "2 running");
});

test("notes name each inexact tile once, and merge the two run tiles", () => {
  const data: BridgeResponse = {
    generated_at: "",
    tiles: [
      tile({ id: "waiting", state: "partial", value: 1, reason: "Could not read: approvals." }),
      tile({ id: "running", label: "Running", state: "unknown", value: null, reason: "agents.json is corrupt" }),
      tile({ id: "queued", label: "Queued", state: "unknown", value: null, reason: "agents.json is corrupt" }),
      tile({ id: "failed", label: "Failed, last 24h", value: 0 }),
    ],
    cards: [],
    cards_total: 0,
    card_cap: 6,
    row_cap: 3,
    sources: {},
  };
  assert.deepEqual(bridgeNotes(data), [
    "Decisions may be incomplete. Could not read: approvals.",
    "Running and Queued are unknown, not zero. agents.json is corrupt",
  ]);
  assert.deepEqual(bridgeNotes(null), []);
});

test("card chips: the decisions count is singular for one", () => {
  assert.equal(cardCountLabel("decisions", 1, "decision"), "1 decision");
  assert.equal(cardCountLabel("decisions", 2, "decision"), "2 decisions");
  assert.equal(cardCountLabel("decisions", null, "decision"), "decisions: unknown");
});
