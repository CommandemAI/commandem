import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { StatusResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { FleetScreen } from "./FleetScreen";

const api = new ApiClient("fake-token");

// Mission m-c47aba14 stage 4: Fleet is the project list; Plan, Review and
// Squadrons stay reachable from it as the fuller web views.
test("FleetScreen: titled Fleet, lists projects and links to the fuller views", () => {
  const data = {
    attention: [{ name: "alpha", bucket: "attention", summary: "s", tags: "" }],
    active: [],
    idle: [{ name: "omega", bucket: "idle", summary: "s", tags: "" }],
  } as unknown as StatusResponse;
  const resource = new PolledResource<StatusResponse>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
  const html = renderToStaticMarkup(React.createElement(FleetScreen, { api, status: resource, gate: "ok" }));
  assert.match(html, /<h1>Fleet<\/h1>/);
  assert.match(html, /alpha/);
  for (const label of ["Plan", "Review", "Bots", "Squadrons"]) {
    assert.match(html, new RegExp(`aria-label="${label}"`), `missing link to ${label}`);
  }
});
