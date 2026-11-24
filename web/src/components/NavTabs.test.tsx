import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { NavTabs } from "./NavTabs";

function render(props: Partial<React.ComponentProps<typeof NavTabs>> = {}): string {
  return renderToStaticMarkup(
    React.createElement(NavTabs, { current: { screen: "status" }, wide: false, ...props }),
  );
}

// Trigger: the 2026-10-29 pre-demo audit found the Mac menubar app's unified
// "what needs you" destination renamed to "Inbox" while the web tab bar still
// said "Needs You". The tab must read "Inbox" and never regress.
test("NavTabs: the inbox tab is labelled 'Inbox', matching the Mac menubar app's rename", () => {
  const html = render();
  assert.match(html, />Inbox</);
  assert.doesNotMatch(html, /Needs You/);
});

// Trigger: design review. Six text-only 0.68rem tabs overflowed a phone; the
// bar is five icon+label tabs and Settings lives in the header. Web dashboard
// audit 2026-11-24: the tabs read Status, Inbox, Chat, Fleet, Roadmap while
// the Mac app follows Plan, Bridge, Review. Same names, same order.
test("NavTabs: Plan, Bridge, Review, then Chat and Inbox, each with an icon, and no Settings tab", () => {
  const html = render();
  const labels = [...html.matchAll(/<span class="nav-label"[^>]*>([^<]+)<\/span>/g)].map((m) => m[1]);
  assert.deepEqual(labels, ["Plan", "Bridge", "Review", "Chat", "Inbox"]);
  for (const old of ["Status", "Fleet", "Roadmap"]) {
    assert.doesNotMatch(html, new RegExp(`>${old}<`), `old tab name ${old} is back`);
  }
  assert.doesNotMatch(html, />Settings</);
  assert.equal((html.match(/<button/g) ?? []).length, 5);
  assert.equal((html.match(/<svg[^>]*aria-hidden="true"/g) ?? []).length, 5);
});

test("NavTabs: Bridge is the tab marked current on the default route", () => {
  const html = render();
  assert.match(html, /aria-current="page"[^>]*aria-label="Bridge"/);
});

test("NavTabs: an Inbox count badge appears only when something needs you, and names the count", () => {
  assert.doesNotMatch(render({ inboxCount: 0 }), /nav-badge/);
  const html = render({ inboxCount: 3 });
  assert.match(html, /class="nav-badge"[^>]*>3</);
  assert.match(html, /aria-label="Inbox, 3 items need you"/);
  assert.match(render({ inboxCount: 1 }), /aria-label="Inbox, 1 item needs you"/);
  assert.match(render({ inboxCount: 250 }), />99\+</);
});
