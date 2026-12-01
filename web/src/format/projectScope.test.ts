import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import type { InboxItem, Receipt, RoadmapMission, RunRow } from "../api/types";
import { PROJECT_SECTIONS, scopeInbox, scopeMissions, scopeReceipts, scopeRuns } from "./projectScope";

// Mission m-c47aba14 stage 4: the Fleet project page carries Plan, Queue,
// Review, Diff in that order, each narrowed to the one project (iOS
// MobileProjectScope / MobileProjectPageTests).
test("the project page sections are Plan, Queue, Review, Diff in that order", () => {
  assert.deepEqual(PROJECT_SECTIONS.map((s) => s.label), ["Plan", "Queue", "Review", "Diff"]);
});

test("Plan and Review labels come from contract/vocab.json", () => {
  const v = JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as { web_extra_section_labels: Record<string, string> };
  const byId = Object.fromEntries(PROJECT_SECTIONS.map((s) => [s.id, s.label]));
  assert.equal(byId.plan, v.web_extra_section_labels.plan);
  assert.equal(byId.review, v.web_extra_section_labels.review);
});

test("scoping keeps only the named project's runs, receipts, inbox items and missions", () => {
  const runs = [{ run_id: "1", project: "a" }, { run_id: "2", project: "b" }, { run_id: "3", project: "a" }] as unknown as RunRow[];
  assert.deepEqual(scopeRuns(runs, "a").map((r) => r.run_id), ["1", "3"]);
  const receipts = [{ project: "a" }, { project: "b" }] as unknown as Receipt[];
  assert.equal(scopeReceipts(receipts, "b").length, 1);
  const items = [{ project: "a", ref: "x" }, { project: "b", ref: "y" }] as unknown as InboxItem[];
  assert.deepEqual(scopeInbox(items, "b").map((i) => i.ref), ["y"]);
  const missions = [{ project: "a", title: "t1" }, { project: "b", title: "t2" }] as unknown as RoadmapMission[];
  assert.deepEqual(scopeMissions(missions, "a").map((m) => m.title), ["t1"]);
});

test("scoping an unknown project yields nothing", () => {
  assert.deepEqual(scopeRuns([{ run_id: "1", project: "a" }] as unknown as RunRow[], "z"), []);
});
