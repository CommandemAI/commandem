import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { RoadmapMission, RoadmapProject, RoadmapResponse } from "../api/types";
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

function fixtureResourceFor(data: RoadmapResponse): PolledResource<RoadmapResponse> {
  return new PolledResource<RoadmapResponse>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}

test("RoadmapScreen: list view's per-project Mission list shows title, plain-language status, task progress and due/overdue -- never a raw CLI string or color-only overdue flag", () => {
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource: fixtureResource() }));
  // Commandem's "now" Mission: plain-language status, task progress, a due
  // date far enough out to render as a plain short date (not overdue/soon).
  assert.match(html, /roadmap-mission-status-now">Now</);
  assert.match(html, /2\/4 tasks/);
  // Beacon's done Mission still renders in its own project's list.
  assert.match(html, /Already done/);
  assert.match(html, /roadmap-mission-status-done">Done</);
  // Cross-project rollup: Commandem has one "now" and one "next" Mission.
  assert.match(html, /roadmap-project-counts/);
  assert.match(html, />1 now</);
  assert.match(html, />1 next</);
});

test("RoadmapScreen: an overdue Mission is labelled in text, not only by color", () => {
  const withOverdue: RoadmapResponse = {
    ...FIXTURE,
    missions: [
      { ...FIXTURE.missions![0], due: "2020-01-01" }, // long past, deliberately not "today"
      ...FIXTURE.missions!.slice(1),
    ],
  };
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource: fixtureResourceFor(withOverdue) }));
  assert.match(html, /roadmap-due-overdue">Overdue, was due/);
});

function makeMission(overrides: Partial<RoadmapMission>): RoadmapMission {
  return { project: "Big", working_dir: "/repo", index: 1, title: "M", status: "later", ...overrides };
}

test("RoadmapScreen: a project with many Missions renders only the preview and offers 'Show more' rather than dumping every row", () => {
  const missions: RoadmapMission[] = Array.from({ length: 20 }, (_, i) =>
    makeMission({ index: i + 1, title: `Mission ${i + 1}`, status: "later" }),
  );
  const big: RoadmapResponse = {
    projects: [{ project: "Big", missions_done: 0, missions_total: 20 } as RoadmapProject],
    active: 0,
    missions_done: 0,
    missions_total: 20,
    missions,
    campaigns: [],
  };
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource: fixtureResourceFor(big) }));
  // Only the first 5 (MISSIONS_PER_PROJECT_PREVIEW) are rendered up front.
  assert.match(html, /Mission 1</);
  assert.match(html, /Mission 5</);
  assert.doesNotMatch(html, /Mission 6</);
  assert.doesNotMatch(html, /Mission 20</);
  assert.match(html, /Show more \(15 remaining\)/);
  assert.match(html, /aria-label="Show 15 more Missions for Big"/);
});

test("RoadmapScreen: many registered projects also page -- 'Show more projects' rather than an unbounded list", () => {
  const projects: RoadmapProject[] = Array.from({ length: 18 }, (_, i) => ({
    project: `Project ${i + 1}`,
    missions_done: 0,
    missions_total: 0,
  }));
  const many: RoadmapResponse = {
    projects,
    active: 0,
    missions_done: 0,
    missions_total: 0,
    missions: [],
    campaigns: [],
  };
  const html = renderToStaticMarkup(React.createElement(RoadmapScreen, { resource: fixtureResourceFor(many) }));
  assert.match(html, /Project 1</);
  assert.match(html, /Project 15</);
  assert.doesNotMatch(html, /Project 16</);
  assert.match(html, /Show more projects \(3 remaining\)/);
});

// NOTE: the board view's own per-column "Show more" cap (CARDS_PER_COLUMN_
// PREVIEW) shares the exact same reveal-count mechanism exercised above for
// the list view's per-project Mission cap, but isn't independently covered
// by a static-markup test here: `view` defaults to "list" with no test seam
// to render it pre-toggled to "board", and this suite has no DOM/event
// harness (no jsdom/testing-library -- node:test + react-dom/server only,
// matching every other screen's existing testability limit noted above).
// That gap predates this change -- the board view had zero test coverage
// before it too -- so it is disclosed here rather than silently assumed.
