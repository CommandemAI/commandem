import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { InboxResponse, ProjectDetail, ProjectDiffResponse, QueueResponse, RoadmapResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { ProjectDetailScreen } from "./ProjectDetailScreen";

const api = new ApiClient("fake-token");
function res<T>(data: T): PolledResource<T> {
  return new PolledResource<T>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}

const detail = { name: "alpha", working_dir: "/x", bucket: "attention", summary: "s", suggest: "", git_branch: "main", checks: [] } as unknown as ProjectDetail;
const roadmap = {
  projects: [],
  missions: [
    { project: "alpha", title: "Alpha mission", status: "now" },
    { project: "beta", title: "Beta mission", status: "now" },
  ],
} as unknown as RoadmapResponse;
const queue = {
  runs: [
    { run_id: "r1", project: "alpha", phase: "executing", task: "alpha task" },
    { run_id: "r2", project: "beta", phase: "executing", task: "beta task" },
  ],
  receipts: [],
  total: 2,
} as unknown as QueueResponse;
const inbox = {
  items: [
    { kind: "review", project: "alpha", title: "alpha review item", ref: "x", urgency: 60, action: "", notify: false },
    { kind: "review", project: "beta", title: "beta review item", ref: "y", urgency: 60, action: "", notify: false },
  ],
  by_kind: null,
  total: 2,
} as unknown as InboxResponse;
const diff = { project: "alpha", working_dir: "/x", dirty: true, files: [{ path: "a.txt", status: "modified", staged: false, additions: 2, deletions: 1, patch: "" }] } as unknown as ProjectDiffResponse;

function render(): string {
  return renderToStaticMarkup(
    React.createElement(ProjectDetailScreen, {
      api,
      name: "alpha",
      resource: res(detail),
      gate: "ok",
      roadmap: res(roadmap),
      queue: res(queue),
      inbox: res(inbox),
      diff: res(diff),
    }),
  );
}

// Mission m-c47aba14 stage 4: the page carries Plan, Queue, Review, Diff in
// that order, each scoped to this project (iOS MobileProjectPageTests).
test("ProjectDetailScreen: sections run Plan, Queue, Review, Diff in order", () => {
  const html = render();
  const heads = [...html.matchAll(/<h2 class="subsection-header project-section">([^<]+)<\/h2>/g)].map((m) => m[1]);
  assert.deepEqual(heads, ["Plan", "Queue", "Review", "Diff"]);
});

test("ProjectDetailScreen: each section shows only this project's data", () => {
  const html = render();
  assert.match(html, /Alpha mission/);
  assert.match(html, /alpha task/);
  assert.match(html, /alpha review item/);
  assert.match(html, /a\.txt/);
  for (const other of ["Beta mission", "beta task", "beta review item"]) assert.doesNotMatch(html, new RegExp(other));
});
