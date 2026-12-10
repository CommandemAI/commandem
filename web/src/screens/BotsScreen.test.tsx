import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { BotsResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { BotsScreen } from "./BotsScreen";

function seeded(data: BotsResponse): PolledResource<BotsResponse> {
  return new PolledResource<BotsResponse>(() => Promise.resolve(data), { intervalMs: 999999, initial: data });
}

function render(resource: PolledResource<BotsResponse>): string {
  return renderToStaticMarkup(React.createElement(BotsScreen, { resource }));
}

test("BotsScreen: lists templates with version, built-in vs yours, description, and Loadout names", () => {
  const html = render(
    seeded({
      templates: [
        { name: "review-pair", description: "Two reviewers", version: 1, builtin: true },
        { name: "nightly", description: "My nightly sweep", version: 3, builtin: false },
        { name: "audit", version: 2, builtin: false, shadows_builtin: true },
      ],
      loadouts: [
        { id: "l1", name: "Careful", agent: "claude" },
        { id: "l2", name: "Fast" },
      ],
    }),
  );
  assert.match(html, /<h1>Bots<\/h1>/);
  assert.match(html, /review-pair/);
  assert.match(html, /Version 1 · Built-in/);
  assert.match(html, /Version 3 · Yours/);
  assert.match(html, /My nightly sweep/);
  assert.match(html, /replaces the built-in/);
  assert.match(html, /Careful/);
  assert.match(html, /Fast/);
});

test("BotsScreen: empty lists show empty states, not a blank screen", () => {
  const html = render(seeded({ templates: [], loadouts: [] }));
  assert.match(html, /No squadron templates yet/);
  assert.match(html, /No Loadouts yet/);
});

test("BotsScreen: a fetch error with no data shows the error, not an empty list", () => {
  const resource = new PolledResource<BotsResponse>(() => Promise.reject(new Error("boom")), { intervalMs: 999999 });
  resource.stateSignal.set({ data: null, error: "boom", loading: false, stale: false, fetchedAt: null });
  const html = render(resource);
  assert.match(html, /could not be read: boom/);
  assert.match(html, />Try again</);
  assert.doesNotMatch(html, /No squadron templates yet/);
});

test("BotsScreen: an unreadable Loadouts file says so and keeps the templates", () => {
  const html = render(
    seeded({
      templates: [{ name: "review-pair", version: 1, builtin: true }],
      loadouts: [],
      loadouts_error: "loadouts file is unreadable",
    }),
  );
  assert.match(html, /review-pair/);
  assert.match(html, /Loadouts could not be read: loadouts file is unreadable/);
  assert.doesNotMatch(html, /No Loadouts yet/);
});

// Renaming web_screen_labels.bots in contract/vocab.json must fail here: the
// screen title and the Fleet link are asserted against the vocab, not a literal.
test("BotsScreen: the title is the vocab web_screen_labels.bots label", () => {
  const v = JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as { web_screen_labels: Record<string, string> };
  const label = v.web_screen_labels.bots;
  assert.ok(label, "vocab has no web_screen_labels.bots");
  const html = render(seeded({ templates: [], loadouts: [] }));
  assert.ok(html.includes(`<h1>${label}</h1>`), `Bots title is not the vocab label ${label}`);
});

// concept_labels in contract/vocab.json is the owner-approved vocabulary (2026-12-03).
test("vocab concept_labels are pinned", () => {
  const v = JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as {
    concept_labels: Record<string, { singular: string; plural: string }>;
  };
  const want: Record<string, [string, string]> = {
    account: ["Account", "Accounts"],
    profile: ["Profile", "Profiles"],
    persona: ["Persona", "Personas"],
    guardrails: ["Guardrails", "Guardrails"],
    member: ["Member", "Members"],
    squadron_template: ["Squadron template", "Squadron templates"],
    tier: ["Tier", "Tiers"],
    loadout: ["Loadout", "Loadouts"],
    standing_squadron: ["Admiral's Guard", "Admiral's Guards"],
  };
  assert.deepEqual(Object.keys(v.concept_labels).sort(), Object.keys(want).sort());
  for (const [id, [singular, plural]] of Object.entries(want)) {
    assert.deepEqual(v.concept_labels[id], { singular, plural }, id);
  }
});

// The Bots headings and messages show the vocab concept_labels, never a literal.
test("BotsScreen: Loadout and squadron template wording comes from vocab concept_labels", () => {
  const v = JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as {
    concept_labels: Record<string, { singular: string; plural: string }>;
  };
  const loadouts = v.concept_labels.loadout.plural;
  const templates = v.concept_labels.squadron_template.plural;
  const empty = render(seeded({ templates: [], loadouts: [] }));
  assert.ok(empty.includes(`<h2>${templates}</h2>`), `heading is not ${templates}`);
  assert.ok(empty.includes(`<h2>${loadouts}</h2>`), `heading is not ${loadouts}`);
  assert.ok(empty.includes(`No ${loadouts} yet.`), "empty Loadouts message");
  assert.ok(empty.includes(`No ${templates.toLowerCase()} yet.`), "empty templates message");
  const broken = render(seeded({ templates: [], loadouts: [], loadouts_error: "bad file" }));
  assert.ok(broken.includes(`${loadouts} could not be read: bad file`), "unreadable Loadouts message");
});
