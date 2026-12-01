import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { SwarmDetailResponse, SwarmReport } from "../api/types";
import { PolledResource } from "../state/resource";
import { SquadronDetailScreen } from "./SquadronDetailScreen";

function makeReport(overrides: Partial<SwarmReport>): SwarmReport {
  return {
    id: "sw-1234567890-abcdef",
    name: "nightly",
    origin: "orchestrate",
    goal: "ship it",
    status: "running",
    verdict: "incomplete",
    created_at: "2026-10-21T00:00:00Z",
    wall_time_s: 120,
    notes: [],
    totals: {
      by_phase: null,
      by_state: null,
      cost_label: "estimate",
      cost_usd: 1.5,
      duration_s: 90,
      failed: 0,
      in_tokens: 0,
      killed: 0,
      out_tokens: 0,
      passed: 1,
      pending: 1,
      removed: 0,
      turns: 4,
      ungraded: 0,
      unverified: 0,
    },
    workers: [
      {
        id: "w1",
        project: "alpha",
        surface: "local",
        task: "fix the thing",
        state: "launched",
        phase: "done",
        agent: "claude",
        model: "sonnet",
        passed: true,
        ungraded: false,
        unverified: false,
        turns: 4,
        cost_usd: 1.5,
        duration_s: 90,
        added_at: "2026-10-21T00:00:00Z",
        finished_at: "2026-10-21T00:02:00Z",
      },
    ],
    items: [],
    events: [],
    ...overrides,
  };
}

function fixtureResource(swarm: { report: SwarmReport; workers_total: number; events_total: number; items_total: number }): PolledResource<SwarmDetailResponse> {
  const data: SwarmDetailResponse = { swarm };
  return new PolledResource<SwarmDetailResponse>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}

const api = new ApiClient("fake-token");

test("SquadronDetailScreen: shows name, plain-language status/verdict/worker counts, and each worker's route/status/stats", () => {
  const report = makeReport({});
  const html = renderToStaticMarkup(
    React.createElement(SquadronDetailScreen, {
      api,
      id: report.id,
      resource: fixtureResource({ report, workers_total: 1, events_total: 0, items_total: 0 }),
      allowDispatch: true,
      deviceScope: "dispatch",
    }),
  );
  assert.match(html, /nightly/);
  assert.match(html, /Running/);
  assert.match(html, /Incomplete/);
  assert.match(html, /1 passed/);
  assert.match(html, /1 waiting to start/);
  assert.match(html, /claude\/sonnet/);
  assert.match(html, /Passed/);
  assert.match(html, /fix the thing/);
  assert.match(html, /4 turns/);
  assert.match(html, /\$1\.50/);
});

test("SquadronDetailScreen: 'Needs owner' notes render as plain prose, each its own line", () => {
  const report = makeReport({ items: ["w1: unverified: run finished with no recorded acceptance"] });
  const html = renderToStaticMarkup(
    React.createElement(SquadronDetailScreen, {
      api,
      id: report.id,
      resource: fixtureResource({ report, workers_total: 1, events_total: 0, items_total: 1 }),
      allowDispatch: true,
      deviceScope: "dispatch",
    }),
  );
  assert.match(html, /Needs owner \(1\)/);
  assert.match(html, /unverified: run finished with no recorded acceptance/);
});

test("SquadronDetailScreen: Stop swarm is shown only when the server allows dispatch AND this device is dispatch-scoped", () => {
  const report = makeReport({});
  const resourceFor = () => fixtureResource({ report, workers_total: 1, events_total: 0, items_total: 0 });

  const bothAllowed = renderToStaticMarkup(
    React.createElement(SquadronDetailScreen, {
      api,
      id: report.id,
      resource: resourceFor(),
      allowDispatch: true,
      deviceScope: "dispatch",
    }),
  );
  assert.match(bothAllowed, /Stop squadron/);

  const serverDisallows = renderToStaticMarkup(
    React.createElement(SquadronDetailScreen, {
      api,
      id: report.id,
      resource: resourceFor(),
      allowDispatch: false,
      deviceScope: "dispatch",
    }),
  );
  assert.doesNotMatch(serverDisallows, /Stop squadron/);

  const deviceReadOnly = renderToStaticMarkup(
    React.createElement(SquadronDetailScreen, {
      api,
      id: report.id,
      resource: resourceFor(),
      allowDispatch: true,
      deviceScope: "read",
    }),
  );
  assert.doesNotMatch(deviceReadOnly, /Stop squadron/);
});

test("SquadronDetailScreen: a swarm already finished/stopped/abandoned never offers Stop (nothing left to stop)", () => {
  for (const status of ["finished", "stopped", "abandoned"]) {
    const report = makeReport({ status });
    const html = renderToStaticMarkup(
      React.createElement(SquadronDetailScreen, {
        api,
        id: report.id,
        resource: fixtureResource({ report, workers_total: 1, events_total: 0, items_total: 0 }),
        allowDispatch: true,
        deviceScope: "dispatch",
      }),
    );
    assert.doesNotMatch(html, /Stop squadron/, `status=${status} should not offer Stop`);
  }
});
