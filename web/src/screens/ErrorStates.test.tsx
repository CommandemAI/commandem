import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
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
