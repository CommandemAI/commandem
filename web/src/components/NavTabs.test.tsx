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
  web_screen_labels: Record<string, string>;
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
  for (const id of ["needs_you", "chats", "fleet"]) {
    assert.ok(v.app_tabs.includes(id), `vocab lost app tab ${id}`);
    assert.ok(labels.includes(v.app_tab_labels[id]), `web nav lacks the vocab label for ${id}: ${v.app_tab_labels[id]}`);
  }
  // Web-only sections keep the vocab labels too (Plan and Review show on
  // the wide sidebar only).
  assert.ok(labels.includes(v.web_extra_section_labels.bridge), "web nav lacks the vocab label for bridge");
  const wide = [...render({ wide: true }).matchAll(/<span class="nav-label"[^>]*>([^<]+)<\/span>/g)].map((m) => m[1]);
  for (const id of ["plan", "bridge", "review"]) {
    assert.ok(wide.includes(v.web_extra_section_labels[id]), `wide web nav lacks the vocab label for ${id}`);
  }
  // Every label in the nav is a vocab label: no private web-only names.
  const known = new Set([...Object.values(v.app_tab_labels), ...Object.values(v.web_extra_section_labels)]);
  for (const l of labels) assert.ok(known.has(l), `nav label ${l} is not in contract/vocab.json`);
});

// Screens reached from another screen (Bots, from Fleet) are not nav
// sections, so their label lives in web_screen_labels and never in the nav.
test("vocab: Bots has a screen label and is not a nav section", () => {
  const v = vocab();
  assert.equal(v.web_screen_labels?.bots, "Bots");
  assert.ok(!v.web_extra_sections.includes("bots"), "bots must not be a nav section");
  assert.ok(!navLabels().includes("Bots") && !v.app_tabs.includes("bots"));
});

// Mission m-c47aba14 stage 4: the phone bar is the shared three tabs in the
// shared order (Needs you, Chats, Fleet) plus the Bridge, the live screen.
// Wide layouts add Plan and Review as fuller views (the web family may be
// richer than the phones); on a phone they stay reachable from Fleet.
test("NavTabs: phone bar is Needs you, Chats, Fleet, Bridge, each with an icon, and no Settings tab", () => {
  const html = render();
  assert.deepEqual(navLabels(), ["Needs you", "Chats", "Fleet", "Bridge"]);
  for (const old of ["Status", "Roadmap", "Inbox"]) {
    assert.doesNotMatch(html, new RegExp(`>${old}<`), `old tab name ${old} is back`);
  }
  assert.doesNotMatch(html, />Settings</);
  assert.equal((html.match(/<button/g) ?? []).length, 4);
  assert.equal((html.match(/<svg[^>]*aria-hidden="true"/g) ?? []).length, 4);
});

test("NavTabs: the wide sidebar keeps Plan and Review after the shared tabs", () => {
  const html = render({ wide: true });
  const labels = [...html.matchAll(/<span class="nav-label"[^>]*>([^<]+)<\/span>/g)].map((m) => m[1]);
  assert.deepEqual(labels, ["Needs you", "Chats", "Fleet", "Bridge", "Plan", "Review"]);
});

test("NavTabs: the shared tab ids and order match contract/vocab.json", () => {
  const v = vocab();
  assert.deepEqual(navLabels().slice(0, v.app_tabs.length), v.app_tabs.map((id) => v.app_tab_labels[id]));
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

// Owner decision 2026-12-01: Bridge is the 4th shared tab (Needs you, Chats,
// Fleet, Bridge) on iOS, Android and web. The vocabulary pins ids, order and labels.
test("vocab: app_tabs pins the four shared tabs in order, Bridge fourth", () => {
  const v = vocab();
  assert.deepEqual(v.app_tabs, ["needs_you", "chats", "fleet", "bridge"]);
  assert.deepEqual(v.app_tabs.map((id) => v.app_tab_labels[id]), ["Needs you", "Chats", "Fleet", "Bridge"]);
});
