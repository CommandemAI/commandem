import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { readFileSync } from "node:fs";
import { NavTabs } from "./NavTabs";

function render(props: Partial<React.ComponentProps<typeof NavTabs>> = {}): string {
  return renderToStaticMarkup(
    React.createElement(NavTabs, { current: { screen: "status" }, wide: false, ...props }),
  );
}

// Mission m-c47aba14 stage 1: the phone and web shells share one tab
// vocabulary (contract/vocab.json). The old 2026-10-29 rule (Inbox, never
// "Needs You") is superseded: the shared label is "Needs you".
test("NavTabs: the needs-you tab is labelled 'Needs you', the shared vocabulary label", () => {
  const html = render();
  assert.match(html, />Needs you</);
  assert.doesNotMatch(html, />Inbox</);
});

type Vocab = {
  app_tabs: string[];
  app_tab_labels: Record<string, string>;
  web_extra_sections: string[];
  web_extra_section_labels: Record<string, string>;
};

function vocab(): Vocab {
  // `npm test` runs from web/, so the contract is one level up.
  return JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as Vocab;
}

function navLabels(): string[] {
  const html = render();
  return [...html.matchAll(/<span class="nav-label"[^>]*>([^<]+)<\/span>/g)].map((m) => m[1]);
}

test("NavTabs: the tab labels come from contract/vocab.json (shared tabs and web-only sections)", () => {
  const v = vocab();
  const labels = navLabels();
  // Shared phone tabs the web already has as one surface. "fleet" has no 1:1
  // web tab yet (stages 2-4), so it is not asserted present or absent here.
  for (const id of ["needs_you", "chats"]) {
    assert.ok(v.app_tabs.includes(id), `vocab lost app tab ${id}`);
    assert.ok(labels.includes(v.app_tab_labels[id]), `web nav lacks the vocab label for ${id}: ${v.app_tab_labels[id]}`);
  }
  // Web-only sections keep the vocab labels too.
  for (const id of ["plan", "bridge", "review"]) {
    assert.ok(labels.includes(v.web_extra_section_labels[id]), `web nav lacks the vocab label for ${id}`);
  }
  // Every label in the nav is a vocab label: no private web-only names.
  const known = new Set([...Object.values(v.app_tab_labels), ...Object.values(v.web_extra_section_labels)]);
  for (const l of labels) assert.ok(known.has(l), `nav label ${l} is not in contract/vocab.json`);
});

// Trigger: design review. Six text-only 0.68rem tabs overflowed a phone; the
// bar is five icon+label tabs and Settings lives in the header. Web dashboard
// audit 2026-11-24: the tabs read Status, Inbox, Chat, Fleet, Roadmap while
// the Mac app follows Plan, Bridge, Review. Same names, same order.
test("NavTabs: Plan, Bridge, Review, then Chats and Needs you, each with an icon, and no Settings tab", () => {
  const html = render();
  const labels = [...html.matchAll(/<span class="nav-label"[^>]*>([^<]+)<\/span>/g)].map((m) => m[1]);
  assert.deepEqual(labels, ["Plan", "Bridge", "Review", "Chats", "Needs you"]);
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

test("NavTabs: a Needs you count badge appears only when something needs you, and names the count", () => {
  assert.doesNotMatch(render({ inboxCount: 0 }), /nav-badge/);
  const html = render({ inboxCount: 3 });
  assert.match(html, /class="nav-badge"[^>]*>3</);
  assert.match(html, /aria-label="Needs you, 3 items need you"/);
  assert.match(render({ inboxCount: 1 }), /aria-label="Needs you, 1 item needs you"/);
  assert.match(render({ inboxCount: 250 }), />99\+</);
});
