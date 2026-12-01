import assert from "node:assert/strict";
import { test } from "node:test";
import type { InboxItem, ProjectRow, RunRow } from "../api/types";
import { buildNeedsYouRows, NEEDS_YOU_ACTION_LABELS } from "./needsYou";

// Mission m-c47aba14 stage 2: the web Needs you tab carries the same inline
// actions as iOS (MobileNeedsYouActionsTests): Approve then Deny on tool
// approvals and plans, Stop first on a project with live work, then Open,
// Ack, Snooze on a project, Open alone on other inbox items. Ranking is the
// server's urgency; this module only orders and picks actions.
function project(name: string, extra: Partial<ProjectRow> = {}): ProjectRow {
  return { name, bucket: "attention", summary: "s", tags: "", urgency: 50, attention_reason: "stalled", ...extra } as unknown as ProjectRow;
}
function inbox(kind: string, extra: Partial<InboxItem> = {}): InboxItem {
  return { kind, project: "p", title: "t", ref: `${kind}-1`, urgency: 60, action: "", notify: false, ...extra } as InboxItem;
}
function run(id: string, proj: string, phase: string): RunRow {
  return { run_id: id, project: proj, phase } as unknown as RunRow;
}

test("a tool approval is Approve then Deny", () => {
  const rows = buildNeedsYouRows([], [inbox("approval")], []);
  assert.deepEqual(rows[0].actions, ["approve", "deny"]);
});

test("a plan with no node is Approve then Deny; a plan with a node only opens", () => {
  assert.deepEqual(buildNeedsYouRows([], [inbox("plan")], [])[0].actions, ["approve", "deny"]);
  assert.deepEqual(buildNeedsYouRows([], [inbox("plan", { node: "n1" })], [])[0].actions, ["open"]);
});

test("a review item only opens", () => {
  assert.deepEqual(buildNeedsYouRows([], [inbox("review")], [])[0].actions, ["open"]);
});

test("a project row offers Open, Ack, Snooze", () => {
  assert.deepEqual(buildNeedsYouRows([project("a")], [], [])[0].actions, ["open", "ack", "snooze"]);
});

test("a project with a live run also offers Stop first, naming the run", () => {
  const rows = buildNeedsYouRows([project("a")], [], [run("r1", "a", "executing")]);
  assert.deepEqual(rows[0].actions, ["stop", "open", "ack", "snooze"]);
  assert.equal(rows[0].stopRunId, "r1");
});

test("finished runs and other projects' runs do not offer Stop", () => {
  const rows = buildNeedsYouRows([project("a")], [], [run("r1", "a", "done"), run("r2", "b", "executing")]);
  assert.deepEqual(rows[0].actions, ["open", "ack", "snooze"]);
  assert.equal(rows[0].stopRunId, undefined);
});

test("a project whose reason is approvals is not duplicated beside its approval row", () => {
  const rows = buildNeedsYouRows([project("p", { attention_reason: "approvals" })], [inbox("approval")], []);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].source, "inbox");
});

test("rows are ordered by urgency, then project name", () => {
  const rows = buildNeedsYouRows([project("b", { urgency: 50 }), project("a", { urgency: 50 })], [inbox("review", { urgency: 90 })], []);
  assert.deepEqual(rows.map((r) => r.project), ["p", "a", "b"]);
});

test("action labels match the phone apps and come from one table", () => {
  assert.deepEqual(NEEDS_YOU_ACTION_LABELS, {
    approve: "Approve", deny: "Deny", stop: "Stop", open: "Open", ack: "Ack", snooze: "Snooze",
  });
});
