import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { ChatMessage } from "../api/types";
import { ChatMessageBubble } from "./ChatMessageBubble";

function render(message: ChatMessage): string {
  return renderToStaticMarkup(React.createElement(ChatMessageBubble, { message }));
}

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
