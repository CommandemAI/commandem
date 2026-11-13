import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { applyPrivacyLabel, type LiveChatMessage } from "./chatReducer";
import { ChatMessageBubble } from "../components/ChatMessageBubble";

const REQUEST = "req-1";
const label = (categories: string[], extra: Record<string, unknown> = {}): Record<string, unknown> => ({
  event: "notice", ts: "2026-11-13T00:00:00Z",
  text: "Personal data detected (" + categories.join(", ") + "); sent, not blocked.",
  privacy_label: { message_id: "m-1", categories, ...extra },
});
const sent = (): LiveChatMessage[] => [
  { role: "user", text: "earlier" },
  { role: "assistant", text: "earlier reply" },
  { role: "user", text: "mail jane", clientRequest: REQUEST },
];

test("applyPrivacyLabel: one quiet chip on the sent message, never a transcript row", () => {
  const next = applyPrivacyLabel(sent(), label(["email_address"]), REQUEST);
  assert.equal(next.length, 3, "a label must not add a message");
  assert.deepEqual(next[2].personalData, ["email_address"]);
  assert.equal(next[0].personalData, undefined, "an earlier message must not be labelled");
  for (const m of next) assert.doesNotMatch(m.text ?? "", /Personal data detected/, "the notice text is never shown as a message");
});

test("applyPrivacyLabel: repeated labels for one send merge into the same chip", () => {
  let next = applyPrivacyLabel(sent(), label(["payment_card"]), REQUEST);
  next = applyPrivacyLabel(next, label(["email_address", "payment_card"]), REQUEST);
  next = applyPrivacyLabel(next, label(["email_address"]), REQUEST);
  assert.equal(next.length, 3);
  assert.deepEqual(next[2].personalData, ["email_address", "payment_card"]);
  const html = renderToStaticMarkup(React.createElement(ChatMessageBubble, { message: next[2] }));
  assert.equal((html.match(/chat-privacy-chip/g) ?? []).length, 1, "exactly one chip");
  assert.match(html, /Personal data sent: email address, payment card/);
  assert.doesNotMatch(html, /jane\.doe|4242/);
});

test("applyPrivacyLabel: the label follows the request's own user message after the reply starts", () => {
  const streaming: LiveChatMessage[] = [...sent(), { role: "assistant", text: "On it", streaming: true, clientRequest: REQUEST }];
  const next = applyPrivacyLabel(streaming, label(["us_ssn"]), REQUEST);
  assert.equal(next.length, 4);
  assert.deepEqual(next[2].personalData, ["us_ssn"]);
  assert.equal(next[3].personalData, undefined);
});

test("applyPrivacyLabel: ignores a notice with no label, a foreign request and unsafe kinds", () => {
  const input = sent();
  assert.deepEqual(applyPrivacyLabel(input, { event: "notice", text: "Reconnecting" }, REQUEST), input);
  assert.deepEqual(applyPrivacyLabel(input, label(["email_address"]), "other-request"), input);
  assert.deepEqual(applyPrivacyLabel(input, label([]), REQUEST), input);
  // A kind is a short lowercase token. Anything else never reaches the screen.
  const odd = applyPrivacyLabel(input, label(["jane.doe@gmail.com", "email_address", "<b>x</b>"]), REQUEST);
  assert.deepEqual(odd[2].personalData, ["email_address"]);
  assert.equal(input[2].personalData, undefined, "the input must not be mutated");
});

test("ChatMessageBubble: a message with no label renders no chip", () => {
  const html = renderToStaticMarkup(React.createElement(ChatMessageBubble, { message: { role: "user", text: "hello" } }));
  assert.doesNotMatch(html, /chat-privacy-chip|Personal data/);
});
