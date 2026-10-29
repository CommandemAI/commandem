import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { NavTabs } from "./NavTabs";

// Trigger: the 2026-10-29 pre-demo audit found the Mac menubar app's unified
// "what needs you" destination renamed to "Inbox" (NeedsYouView.swift),
// while the web client's tab bar still said "Needs You" -- the same
// surface, two different labels, depending which client you opened.
// This pins the web side of the fix: the tab must read "Inbox" and must
// never regress back to the old two-word label.
test("NavTabs: the inbox tab is labelled 'Inbox', matching the Mac menubar app's rename", () => {
  const html = renderToStaticMarkup(
    React.createElement(NavTabs, { current: { screen: "status" }, wide: false }),
  );
  assert.match(html, />Inbox</);
  assert.doesNotMatch(html, /Needs You/);
});

test("NavTabs: renders all six tabs including Status and Settings", () => {
  const html = renderToStaticMarkup(
    React.createElement(NavTabs, { current: { screen: "status" }, wide: false }),
  );
  for (const label of ["Status", "Inbox", "Chat", "Fleet", "Roadmap", "Settings"]) {
    assert.match(html, new RegExp(`>${label}<`), `missing tab label ${label}`);
  }
});
