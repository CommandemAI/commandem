import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { ChatMessage, ChatMessageDetail } from "../api/types";
import { ChatMessageBubble } from "./ChatMessageBubble";

function render(message: ChatMessage): string {
  return renderToStaticMarkup(React.createElement(ChatMessageBubble, { message }));
}

type CountedDetail = ChatMessageDetail & { stepCount?: number };
type CountedMessage = ChatMessage & { earlierSteps?: number; details?: CountedDetail[] };

test("ChatMessageBubble: counted empty reasoning and earlier omissions preserve the retained tool and answer", () => {
  const message: CountedMessage = {
    role: "assistant", text: "Synthetic retained answer", earlierSteps: 7,
    details: [
      { kind: "thinking", title: "Thinking", text: "", failed: false, stepCount: 121 },
      { kind: "tool", title: "Synthetic retained tool", text: "Synthetic retained input", output: "Synthetic retained output", failed: false },
    ],
  };
  const html = render(message);
  assert.match(html, /121 reasoning steps \(Reasoning text unavailable\)/);
  assert.match(html, /7 earlier steps not shown/);
  assert.doesNotMatch(html, /encrypted/i);
  assert.equal((html.match(/<details\b/g) ?? []).length, 1, "Only the retained tool has a disclosure");
  const outsideDisclosures = html.replace(/<details\b[^>]*>[\s\S]*?<\/details>/g, "");
  assert.match(outsideDisclosures, /7 earlier steps not shown/);
  assert.match(outsideDisclosures, /Synthetic retained answer/);
  assert.match(outsideDisclosures, /121 reasoning steps/);
  assert.match(html, /<summary>Synthetic retained tool<\/summary>/);
  assert.match(html, /Synthetic retained input/);
  assert.match(html, /Synthetic retained output/);
});

test("ChatMessageBubble: mixed reasoning sums logical counts and names unavailable counted members", () => {
  const message: CountedMessage = { role: "assistant", text: "Synthetic answer", details: [
    { kind: "thinking", title: "Thinking", text: "Synthetic readable reasoning", failed: false },
    { kind: "thinking", title: "Thinking", text: "", failed: false, stepCount: 8 },
  ] };
  const html = render(message);
  assert.match(html, /<summary>9 reasoning steps<\/summary>/);
  assert.match(html, /8 reasoning steps \(Reasoning text unavailable\)/);
  assert.match(html, /Synthetic readable reasoning/);
  assert.doesNotMatch(html, /encrypted/i);
});

test("ChatMessageBubble: explicit zero reasoning count renders the legacy single step", () => {
  const message: CountedMessage = { role: "assistant", text: "Synthetic answer", details: [
    { kind: "thinking", title: "Thinking", text: "Synthetic readable reasoning", failed: false },
    { kind: "thinking", title: "Thinking", text: "", failed: false, stepCount: 0 },
  ] };
  const html = render(message);
  assert.match(html, /<summary>2 reasoning steps<\/summary>/);
  assert.match(html, /1 reasoning step \(Reasoning text unavailable\)/);
  assert.doesNotMatch(html, /0 reasoning steps/);
  assert.match(html, /Synthetic readable reasoning/);
});

test("ChatMessageBubble: omissions remain visible without details and absent or zero metadata stays quiet", () => {
  const omitted: CountedMessage = { role: "assistant", text: "Synthetic answer", earlierSteps: 2 };
  assert.match(render(omitted), /2 earlier steps not shown/);
  const zero: CountedMessage = { role: "assistant", text: "Synthetic answer", earlierSteps: 0 };
  for (const message of [zero, { role: "assistant", text: "Synthetic answer" }]) {
    const html = render(message);
    assert.doesNotMatch(html, /earlier steps not shown/);
    assert.match(html, /Synthetic answer/);
  }
});

test("ChatMessageBubble: a user message is labeled 'You', an assistant message 'Agent'", () => {
  assert.match(render({ role: "user", text: "hi" }), /chat-bubble-role">You</);
  assert.match(render({ role: "assistant", text: "hello" }), /chat-bubble-role">Agent</);
});

test("ChatMessageBubble: a short message renders in full, no fold toggle", () => {
  const html = render({ role: "assistant", text: "a short reply" });
  assert.match(html, /a short reply/);
  assert.ok(!html.includes("Show full message"));
});

test("ChatMessageBubble: a message over the fold threshold shows a truncated preview plus a 'Show full message' toggle", () => {
  const long = "x".repeat(3000);
  const html = render({ role: "assistant", text: long });
  assert.match(html, /Show full message/);
  assert.ok(!html.includes("x".repeat(3000)), "the full 3000-char text rendered despite the fold");
});

test("ChatMessageBubble: an options fence is stripped from the prose and rendered as chips, with a send handler wired", () => {
  const message: ChatMessage = {
    role: "assistant",
    text: "Pick one:\n```options\nFirst\nSecond\n```",
  };
  let sent = "";
  const html = renderToStaticMarkup(
    React.createElement(ChatMessageBubble, { message, onSendOption: (t) => (sent = t) }),
  );
  assert.match(html, /Pick one:/);
  assert.ok(!html.includes("```options"), "the raw fence markup leaked into the rendered prose");
  assert.match(html, /option-chip/);
  void sent; // onSendOption isn't invoked by a static render; wiring is asserted via OptionChips' own tests
});

test("ChatMessageBubble: thinking/tool details render as collapsible <details>", () => {
  const message: ChatMessage = {
    role: "assistant",
    text: "done",
    details: [{ kind: "tool", title: "Ran a search", text: "query", failed: false }],
  };
  const html = render(message);
  assert.match(html, /<details class="chat-detail ">/);
  assert.match(html, /<summary>Ran a search<\/summary>/);
});

test("ChatMessageBubble: a failed tool detail gets the chat-detail-failed class", () => {
  const message: ChatMessage = {
    role: "assistant",
    text: "done",
    details: [{ kind: "tool", title: "Ran a command", failed: true, text: "" }],
  };
  assert.match(render(message), /class="chat-detail chat-detail-failed"/);
});


test("ChatMessageBubble: interleaved reasoning and tools each consolidate while the final answer stays visible", () => {
  const details = Array.from({ length: 5 }, (_, i) => [
    { kind: "thinking", title: "Thinking", text: `Synthetic reasoning ${i}`, failed: false },
    { kind: "tool", title: "Synthetic command", text: `input ${i}`, output: `result ${i}`, failed: false },
  ]).flat();
  const html = render({ role: "assistant", text: "Synthetic final answer", details });
  assert.match(html, /5 reasoning steps/);
  assert.match(html, /5 steps/);
  assert.equal((html.match(/<details\b/g) ?? []).length, 2);
  assert.match(html, /Synthetic final answer/);
});

test("ChatMessageBubble: one readable reasoning record is visible without a disclosure", () => {
  const html = render({ role: "assistant", text: "Answer", details: [
    { kind: "thinking", title: "Thinking", text: "Synthetic readable reason", failed: false },
  ] });
  assert.match(html, /Synthetic readable reason/);
  assert.equal((html.match(/<details\b/g) ?? []).length, 0);
});

test("ChatMessageBubble: empty-only reasoning is honestly unreadable without a dead disclosure", () => {
  const html = render({ role: "assistant", text: "Answer", details: [
    { kind: "thinking", title: "Thinking", text: "", failed: false },
  ] });
  assert.match(html, /Reasoning text unavailable/);
  assert.equal((html.match(/<details\b/g) ?? []).length, 0);
});


test("ChatMessageBubble: the consolidated tool header has the owner's gear and exact call count", () => {
  const html = render({ role: "assistant", text: "Answer", details: [
    { kind: "tool", title: "Read", text: "one", failed: false },
    { kind: "tool", title: "Read", text: "two", failed: false },
  ] });
  assert.match(html, /<summary><span aria-hidden="true">⚙ <\/span>2 steps<\/summary>/);
});


test("ChatMessageBubble: missing reasoning text does not claim encryption without provenance", () => {
  const empty = render({ role: "assistant", text: "Synthetic answer", details: [
    { kind: "thinking", title: "Thinking", text: "", failed: false },
  ] });
  assert.match(empty, /Reasoning text unavailable/);
  assert.match(empty, /1 reasoning step/);
  assert.doesNotMatch(empty, /encrypted/i);
  assert.equal((empty.match(/<details\b/g) ?? []).length, 0, "Unavailable text has no dead disclosure");
  assert.match(empty, /Synthetic answer/);

  const mixed = render({ role: "assistant", text: "Synthetic answer", details: [
    { kind: "thinking", title: "Thinking", text: "Synthetic readable reason", failed: false },
    { kind: "thinking", title: "Thinking", text: "", failed: false },
  ] });
  assert.match(mixed, /2 reasoning steps/);
  assert.match(mixed, /Synthetic readable reason/);
  assert.match(mixed, /Reasoning text unavailable/);
  assert.doesNotMatch(mixed, /encrypted/i);
  assert.equal((mixed.match(/<details\b/g) ?? []).length, 1, "Readable run keeps its working disclosure");
});
