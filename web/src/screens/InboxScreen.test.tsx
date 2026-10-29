import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { InboxResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { InboxScreen } from "./InboxScreen";

const api = new ApiClient("fake-token");

function fixtureResource(data: InboxResponse): PolledResource<InboxResponse> {
  return new PolledResource<InboxResponse>(() => Promise.resolve(data), {
    intervalMs: 999999,
    initial: data,
  });
}

// Trigger: the 2026-10-29 pre-demo audit found the Mac menubar app's unified
// "what needs you" destination renamed to "Inbox" (NeedsYouView.swift),
// while this screen's own heading still said "Needs You". This pins the
// web-side half of that fix.
const EMPTY: InboxResponse = { items: [], by_kind: null, total: 0 };

test("InboxScreen: the screen heading reads 'Inbox', matching the Mac menubar app's rename", () => {
  const resource = fixtureResource(EMPTY);
  const html = renderToStaticMarkup(React.createElement(InboxScreen, { api, resource }));
  assert.match(html, /<h1>Inbox<\/h1>/);
  assert.doesNotMatch(html, /Needs You/);
});

test("InboxScreen: an empty inbox still renders the heading and an empty-state message", () => {
  const resource = fixtureResource(EMPTY);
  const html = renderToStaticMarkup(React.createElement(InboxScreen, { api, resource }));
  assert.match(html, /Nothing needs you right now\./);
});
