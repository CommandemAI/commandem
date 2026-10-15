import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { RoadmapResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { RoadmapScreen } from "./RoadmapScreen";

const FIXTURE: RoadmapResponse = {
  projects: [
    { project: "Commandem", now: "Ship the web client", missions_done: 3, missions_total: 10 },
    { project: "Beacon", missions_done: 2, missions_total: 2 },
  ],
  active: 1,
  missions_done: 5,
  missions_total: 12,
  missions: [
    {
      project: "Commandem",
      working_dir: "/repo",
      index: 1,
      title: "Ship the web client",
      status: "now",
      tasks_done: 2,
      tasks_total: 4,
      due: "2026-11-01",
    },
    { project: "Commandem", working_dir: "/repo", index: 2, title: "Ship Android", status: "next" },
    { project: "Beacon", working_dir: "/repo2", index: 1, title: "Already done", status: "done" },
  ],
  campaigns: [],
};

// Resources are seeded with `initial` fixture data so a STATIC render (no
// effects run, matching every other screen's existing testability limit --
// useResourceLifecycle's start()/stop() never fire outside a real DOM/React
// render) still exercises the real data-rendering branches rather than only
// ever hitting the loading placeholder.
function fixtureResource(): PolledResource<RoadmapResponse> {
  return new PolledResource<RoadmapResponse>(() => Promise.resolve(FIXTURE), {
    intervalMs: 999999,
    initial: FIXTURE,
  });
}

test("RoadmapScreen: list view (the default) shows each project's progress and current Mission", () => {
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource: fixtureResource() }));
  assert.match(html, /Commandem/);
  assert.match(html, /3\/10 done/);
  assert.match(html, /Ship the web client/);
  assert.match(html, /5 of 12 Missions done across 1 active project/);
});

test("RoadmapScreen: the summary line pluralizes 'projects' correctly for a non-1 active count", () => {
  const multi: RoadmapResponse = { ...FIXTURE, active: 3 };
  const resource = new PolledResource<RoadmapResponse>(() => Promise.resolve(multi), {
    intervalMs: 999999,
    initial: multi,
  });
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource }));
  assert.match(html, /3 active projects\b/);
});

test("RoadmapScreen: an empty roadmap shows an empty state, not a blank screen", () => {
  const empty: RoadmapResponse = { projects: [], active: 0, missions_done: 0, missions_total: 0, missions: [], campaigns: [] };
  const resource = new PolledResource<RoadmapResponse>(() => Promise.resolve(empty), {
    intervalMs: 999999,
    initial: empty,
  });
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource }));
  assert.match(html, /No roadmap data yet\./);
});
