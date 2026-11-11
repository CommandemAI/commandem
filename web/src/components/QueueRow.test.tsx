import assert from "node:assert/strict";
import { test } from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { RunRow } from "../api/types";
import { RunQueueRow } from "./QueueRow";

const base: RunRow = {
  run_id: "r1",
  project: "alpha",
  task: "fix the build",
  phase: "executing",
  agent: "codex",
  mission_ref: "alpha@m-12345678",
  started_at: new Date(Date.now() - 5 * 60_000).toISOString(),
};

// Trigger: the Fleet row showed phase/project/task only. It must also name the
// engine, the Mission and when the run started, in plain words.
test("RunQueueRow: shows agent, Mission and start time", () => {
  const html = renderToStaticMarkup(<RunQueueRow run={base} onKill={() => {}} />);
  assert.match(html, />Codex</);
  assert.match(html, />Mission m-12345678</);
  assert.match(html, />Started 5m ago</);
});

test("RunQueueRow: a still-queued run says when it was staged", () => {
  const html = renderToStaticMarkup(
    <RunQueueRow run={{ ...base, phase: "queued", started_at: undefined, enqueued_at: new Date().toISOString() }} />,
  );
  assert.match(html, />Queued just now</);
});

test("RunQueueRow: a read-only device sees a disabled Stop with a visible reason", () => {
  const html = renderToStaticMarkup(
    <RunQueueRow run={base} onKill={() => {}} killDisabled killDisabledReason="Read-only device." />,
  );
  assert.match(html, /<button[^>]*disabled=""[^>]*aria-label="Stop"/);
  assert.match(html, />Read-only device\.</);
});

test("RunQueueRow: finished runs offer no Stop", () => {
  const html = renderToStaticMarkup(<RunQueueRow run={{ ...base, phase: "done" }} onKill={() => {}} />);
  assert.doesNotMatch(html, /Stop/);
});
