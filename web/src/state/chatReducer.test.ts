import assert from "node:assert/strict";
import { test } from "node:test";
import { finishStreamingRequest, applyStreamingActivity, appendStreamingDelta, finalizeAssistantMessage, type LiveChatMessage } from "./chatReducer";

const REQUEST = "test-request";

test("appendStreamingDelta: the first delta of a turn creates a new streaming bubble", () => {
  const next = appendStreamingDelta([{ role: "user", text: "hi" }], "Hel");
  assert.equal(next.length, 2);
  assert.deepEqual(next[1], { role: "assistant", text: "Hel", streaming: true });
});

test("appendStreamingDelta: a later delta REPLACES the streaming bubble's text with the accumulated total, never appends twice", () => {
  const afterFirst = appendStreamingDelta([{ role: "user", text: "hi" }], "Hel");
  const afterSecond = appendStreamingDelta(afterFirst, "Hello");
  assert.equal(afterSecond.length, 2);
  assert.deepEqual(afterSecond[1], { role: "assistant", text: "Hello", streaming: true });
});

test("appendStreamingDelta: does not mutate the input array", () => {
  const input: LiveChatMessage[] = [{ role: "user", text: "hi" }];
  const next = appendStreamingDelta(input, "Hel");
  assert.equal(input.length, 1, "the original array was mutated");
  assert.notEqual(input, next);
});

test("finalizeAssistantMessage: replaces a streaming bubble with the final text and clears the marker", () => {
  const streaming = appendStreamingDelta([{ role: "user", text: "hi" }], "Hel");
  const final = finalizeAssistantMessage(streaming, "Hello there!");
  assert.equal(final.length, 2);
  assert.deepEqual(final[1], { role: "assistant", text: "Hello there!" });
  assert.equal("streaming" in final[1], false);
});

test("finalizeAssistantMessage: a turn with no prior delta (fast/cached reply) APPENDS instead of replacing", () => {
  const final = finalizeAssistantMessage([{ role: "user", text: "hi" }], "Quick reply");
  assert.equal(final.length, 2);
  assert.deepEqual(final[1], { role: "assistant", text: "Quick reply" });
});

test("finalizeAssistantMessage: never touches an EARLIER, already-finished assistant message", () => {
  const history: LiveChatMessage[] = [
    { role: "user", text: "first" },
    { role: "assistant", text: "first reply" },
    { role: "user", text: "second" },
  ];
  const streaming = appendStreamingDelta(history, "Sec");
  const final = finalizeAssistantMessage(streaming, "Second reply");
  assert.equal(final[1].text, "first reply", "an unrelated earlier message was altered");
  assert.equal(final[3].text, "Second reply");
});


test("finalizeAssistantMessage: preserves same-turn activity details when final text replaces streaming text", () => {
  const details = [{ kind: "tool", title: "Read", text: "synthetic input", correlationID: "same-turn", failed: false }];
  const final = finalizeAssistantMessage([{ role: "assistant", text: "draft", streaming: true, details }], "Final synthetic answer");
  assert.deepEqual(final[0].details, details);
  assert.equal("streaming" in final[0], false);
});


test("applyStreamingActivity: existing thinking/tool/result wire events retain one correlated call and visible reasoning", () => {
  let messages: LiveChatMessage[] = [{ role: "user", text: "Synthetic request", clientRequest: REQUEST }];
  messages = applyStreamingActivity(messages, { event: "thinking", text: "Synthetic reasoning" }, REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool", tool: "Read", tool_input: "synthetic file", tool_id: "call-1" }, REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool_result", text: "synthetic result", tool_id: "call-1", tool_error: true }, REQUEST);
  const details = messages[1].details ?? [];
  assert.equal(details.length, 2);
  assert.equal(details[0].text, "Synthetic reasoning");
  assert.equal(details[1].correlationID, "call-1");
  assert.equal(details[1].output, "synthetic result");
  assert.equal(details[1].failed, true);
  const finalized = finalizeAssistantMessage(messages, "Synthetic final answer", REQUEST);
  assert.deepEqual(finalized[1].details, details);
});

test("applyStreamingActivity: unknown or unmatched results never mutate completed history", () => {
  const previous: LiveChatMessage[] = [{ role: "assistant", text: "Old answer", details: [
    { kind: "tool", title: "Read", text: "old input", correlationID: "old-call", failed: false },
  ] }, { role: "user", text: "Next request" }];
  for (const event of [{ event: "future-event", text: "ignored" },
    { event: "tool_result", tool_id: "old-call", text: "stale result" },
    { event: "thinking", text: "" }]) {
    assert.deepEqual(applyStreamingActivity(previous, event, REQUEST), previous);
  }
});


test("applyStreamingActivity: thinking chunks append once and separated equal records stay separate", () => {
  let messages: LiveChatMessage[] = [{ role: "user", text: "Synthetic request", clientRequest: REQUEST }];
  messages = applyStreamingActivity(messages, { event: "thinking", text: "Synthetic " }, REQUEST);
  messages = applyStreamingActivity(messages, { event: "thinking", text: "reason" }, REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool", tool: "Read", tool_id: "one" }, REQUEST);
  messages = applyStreamingActivity(messages, { event: "thinking", text: "Synthetic reason" }, REQUEST);
  assert.deepEqual(messages[1].details?.filter((d) => d.kind === "thinking").map((d) => d.text), ["Synthetic reason", "Synthetic reason"]);
});

test("applyStreamingActivity: late or unbound events cannot open an idle turn or guess a result target", () => {
  const idle: LiveChatMessage[] = [{ role: "assistant", text: "Completed" }];
  assert.deepEqual(applyStreamingActivity(idle, { event: "thinking", text: "Late" }, REQUEST), idle);
  const active = applyStreamingActivity([{ role: "user", text: "Current", clientRequest: REQUEST }], { event: "tool", tool: "Read", tool_id: "owned" }, REQUEST);
  assert.deepEqual(applyStreamingActivity(active, { event: "tool_result", tool_id: "foreign", text: "Wrong" }, REQUEST), active);
  assert.deepEqual(applyStreamingActivity(active, { event: "tool_result", text: "Unbound" }, REQUEST), active);
});


test("applyStreamingActivity: a completed same-request narration does not end later tool/result activity", () => {
  let messages: LiveChatMessage[] = [{ role: "user", text: "Synthetic request", clientRequest: REQUEST }];
  messages = finalizeAssistantMessage(messages, "Synthetic narration before a tool", REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool", tool: "Read", tool_id: "after-narration", tool_input: "synthetic file" }, REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool_result", tool_id: "after-narration", text: "synthetic result" }, REQUEST);
  assert.equal(messages[1].text, "Synthetic narration before a tool");
  assert.equal(messages[1].details?.[0]?.output, "synthetic result");
});


test("active request: result/error/EOF completion closes ownership; stale generations cannot modify a new turn", () => {
  let messages: LiveChatMessage[] = [{ role: "user", text: "Current request", clientRequest: REQUEST }];
  messages = finalizeAssistantMessage(messages, "First narration", REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool", tool: "Read", tool_id: "same" }, REQUEST);
  messages = finalizeAssistantMessage(messages, "Second narration", REQUEST);
  assert.equal(messages.length, 3, "completed narration was overwritten");
  assert.equal(messages[1].text, "First narration");
  assert.equal(messages[2].text, "Second narration");
  assert.deepEqual(applyStreamingActivity(messages, { event: "thinking", text: "Wrong request" }, "old-request"), messages);
  for (const terminal of ["result", "error", "EOF"]) {
    const finished = finishStreamingRequest(messages, REQUEST);
    assert.ok(finished.every((m) => m.clientRequest === undefined), terminal);
    assert.deepEqual(applyStreamingActivity(finished, { event: "thinking", text: "Late" }, REQUEST), finished);
    assert.deepEqual(appendStreamingDelta(finished, "Late delta", REQUEST), finished);
    assert.deepEqual(finalizeAssistantMessage(finished, "Late final", REQUEST), finished);
  }
  const next = [...finishStreamingRequest(messages, REQUEST), { role: "user", text: "Next", clientRequest: "next-request" }];
  assert.deepEqual(applyStreamingActivity(next, { event: "tool_result", tool_id: "same", text: "Old result" }, REQUEST), next);
  assert.deepEqual(finishStreamingRequest(next, REQUEST), next, "old cleanup stripped a new generation");
});


test("active request: a tool result pairs across later narration within its own generation", () => {
  let messages: LiveChatMessage[] = [{ role: "user", text: "Synthetic request", clientRequest: REQUEST }];
  messages = applyStreamingActivity(messages, { event: "tool", tool: "Read", tool_id: "across-narration" }, REQUEST);
  messages = finalizeAssistantMessage(messages, "First narration", REQUEST);
  messages = finalizeAssistantMessage(messages, "Second narration", REQUEST);
  messages = applyStreamingActivity(messages, { event: "tool_result", tool_id: "across-narration", text: "Synthetic result" }, REQUEST);
  assert.equal(messages[1].details?.[0]?.output, "Synthetic result");
  assert.equal(messages[2].text, "Second narration");
});

import { ensureMessageIds } from "./chatReducer";

// Trigger: the transcript keyed rows by array index, so a bubble's identity
// (fold state, expanded details) was tied to its position, not itself.
test("ensureMessageIds: gives every message a unique id and never re-ids one that has it", () => {
  const first = ensureMessageIds([{ role: "user", text: "a" }, { role: "assistant", text: "b" }]);
  assert.equal(new Set(first.map((m) => m.id)).size, 2);
  const again = ensureMessageIds(first);
  assert.deepEqual(again.map((m) => m.id), first.map((m) => m.id));
});

test("ensureMessageIds: a streaming bubble keeps its id through deltas and finalize", () => {
  const start = ensureMessageIds([{ role: "user", text: "hi", clientRequest: REQUEST }]);
  const streaming = ensureMessageIds(appendStreamingDelta(start, "Hel", REQUEST));
  const id = streaming[1].id;
  assert.ok(id);
  const more = ensureMessageIds(appendStreamingDelta(streaming, "Hello", REQUEST));
  assert.equal(more[1].id, id);
  const done = ensureMessageIds(finalizeAssistantMessage(more, "Hello!", REQUEST));
  assert.equal(done[1].id, id);
  assert.equal(done.length, 2);
});
