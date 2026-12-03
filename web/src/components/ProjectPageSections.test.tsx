import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { PolledResource, type ResourceState } from "../state/resource";
import { ProjectPageSections } from "./ProjectPageSections";

// Mission m-10ee9e67 (screen audit, Project detail): a failed read must not
// render as that section's empty state ("No runs for this project").
function res<T>(state: Partial<ResourceState<T>>): PolledResource<T> {
  const r = new PolledResource<T>(() => new Promise<T>(() => {}), { intervalMs: 999999 });
  r.stateSignal.set({ data: null, error: null, loading: false, stale: false, fetchedAt: null, ...state });
  return r;
}
function render(over: Record<string, PolledResource<any>>): string {
  const ok = {
    roadmap: res<any>({ data: { missions: [] } }),
    queue: res<any>({ data: { runs: [], receipts: [], total: 0 } }),
    inbox: res<any>({ data: { items: [], by_kind: null, total: 0 } }),
    diff: res<any>({ data: { dirty: false, files: [] } }),
  };
  return renderToStaticMarkup(
    React.createElement(ProjectPageSections, { project: "alpha", ...ok, ...over } as any),
  );
}

test("every read failing shows four errors and no false empty states", () => {
  const e = { data: null, error: "Service Unavailable (503)" };
  const html = render({ roadmap: res<any>(e), queue: res<any>(e), inbox: res<any>(e), diff: res<any>(e) });
  assert.equal((html.match(/role="alert"/g) ?? []).length, 4);
  assert.doesNotMatch(html, /No Missions for this project|No runs for this project|Nothing to review here|No uncommitted changes/);
});

test("one failing read errors only its own section", () => {
  const html = render({ queue: res<any>({ data: null, error: "Bad Gateway (502)" }) });
  assert.equal((html.match(/role="alert"/g) ?? []).length, 1);
  assert.doesNotMatch(html, /No runs for this project/);
  assert.match(html, /No Missions for this project/);
});

test("control: healthy empty reads keep the four empty states", () => {
  const html = render({});
  assert.doesNotMatch(html, /role="alert"/);
  assert.match(html, /No Missions for this project/);
  assert.match(html, /No runs for this project/);
  assert.match(html, /Nothing to review here/);
  assert.match(html, /No uncommitted changes/);
});
