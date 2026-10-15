import assert from "node:assert/strict";
import { test } from "node:test";
import { appendStreamingDelta, finalizeAssistantMessage, type LiveChatMessage } from "./chatReducer";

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
