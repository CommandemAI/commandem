import assert from "node:assert/strict";
import { test } from "node:test";
import type { ChatEvent } from "../api/types";
import { groupChatActivity } from "../format/chatActivity";
import { applyStreamingActivity, finalizeAssistantMessage, finishStreamingRequest, type LiveChatMessage } from "./chatReducer";

const REQUEST = "synthetic-counted-request";
const laterTool: ChatEvent = {
  event: "tool", ts: "2026-11-01T00:00:00Z", tool: "Read",
  tool_id: "synthetic-retained-call", tool_input: "Synthetic retained input",
};

test("live count contract: legacy blank thinking stays ignored without inventing a source step", () => {
  const initial: LiveChatMessage[] = [
    { role: "user", text: "Synthetic request", clientRequest: REQUEST },
  ];
  const legacy: ChatEvent = { event: "thinking", ts: "2026-11-01T00:00:00Z", text: "" };
  const afterBlank = applyStreamingActivity(initial, legacy, REQUEST);
  assert.deepEqual(applyStreamingActivity(initial, { ...legacy, stepCount: 0, earlierSteps: 0 }, REQUEST), initial);
  assert.deepEqual(afterBlank, initial);
  const messages = applyStreamingActivity(afterBlank, laterTool, REQUEST);
  assert.equal(messages.length, 2);
  const details = messages[1].details ?? [];
  assert.equal(details.length, 1);
  assert.equal(details[0].kind, "tool");
  assert.equal(details[0].correlationID, "synthetic-retained-call");
  assert.equal(details[0].stepCount, undefined);
  const groups = groupChatActivity(details);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].steps, 1, "Only the actual later call counts");
});

test("live count contract: explicit counted thinking retains three unavailable steps and the later tool", () => {
  const initial: LiveChatMessage[] = [
    { role: "user", text: "Synthetic request", clientRequest: REQUEST },
  ];
  // Explicit schema-defined count metadata distinguishes this from a blank
  // token chunk. This does not assert that a native Claude producer emits it.
  const counted: ChatEvent = {
    event: "thinking", ts: "2026-11-01T00:00:00Z", text: "", stepCount: 3,
  };
  let messages = applyStreamingActivity(initial, counted, REQUEST);
  messages = applyStreamingActivity(messages, laterTool, REQUEST);
  messages = applyStreamingActivity(messages, {
    event: "tool_result", tool_id: "synthetic-retained-call", text: "Synthetic retained output",
  }, REQUEST);
  const details = messages[1].details ?? [];
  const tool = details.find((detail) => detail.kind === "tool");
  assert.equal(tool?.correlationID, "synthetic-retained-call");
  assert.equal(tool?.output, "Synthetic retained output");
  const groups = groupChatActivity(details);
  const reasoning = groups.filter((group) => group.kind === "reasoning");
  assert.equal(reasoning.length, 1, "Explicit counted reasoning must survive the actual live reducer");
  assert.equal(reasoning[0].steps, 3);
  assert.equal(reasoning[0].details.length, 1, "A logical count does not invent three resident rows");
  assert.equal(reasoning[0].details[0].stepCount, 3);
  assert.equal(reasoning[0].allEmpty, true);
  assert.equal(reasoning[0].expandable, false, "Unavailable text must not create a dead disclosure");
  assert.equal(details.length, 2);
  assert.equal(groups.filter((group) => group.kind !== "reasoning").length, 1);
  assert.doesNotMatch(JSON.stringify(details), /encrypt/i, "Empty text supplies no encryption provenance");
});


test("live count contract: explicit earlierSteps stays on its owned assistant message", () => {
  const initial: LiveChatMessage[] = [
    { role: "user", text: "Synthetic request", clientRequest: REQUEST },
  ];
  const event: ChatEvent = {
    event: "thinking", ts: "2026-11-02T00:00:00Z", text: "Synthetic readable thought", earlierSteps: 9,
  };
  const messages = applyStreamingActivity(initial, event, REQUEST);
  assert.equal(messages[1].earlierSteps, 9);
  assert.equal(messages[1].details?.[0].text, "Synthetic readable thought");
  assert.deepEqual(applyStreamingActivity(initial, event, "stale-request"), initial);
});


test("live omission: completed message metadata persists through request finalization", () => {
  const initial: LiveChatMessage[] = [
    { role: "user", text: "Synthetic request", clientRequest: REQUEST },
  ];
  let messages = applyStreamingActivity(initial, laterTool, REQUEST);
  messages = applyStreamingActivity(messages, {
    event: "message", role: "assistant", text: "Synthetic final answer", earlierSteps: 9,
  }, REQUEST);
  messages = finalizeAssistantMessage(messages, "Synthetic final answer", REQUEST);
  messages = applyStreamingActivity(messages, { event: "result", earlierSteps: 9 }, REQUEST);
  messages = finishStreamingRequest(messages, REQUEST);
  assert.equal(messages[1].text, "Synthetic final answer");
  assert.equal(messages[1].earlierSteps, 9, "Repeated omission totals must not be summed or lost");
  assert.equal(messages[1].details?.[0].correlationID, "synthetic-retained-call");
  assert.equal(messages[1].clientRequest, undefined);
  assert.equal(messages[1].streaming, undefined);
});
