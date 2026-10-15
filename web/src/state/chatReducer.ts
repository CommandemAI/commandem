// Pure transcript-update logic for the Chat screen's live NDJSON stream,
// extracted out of ChatScreen.tsx so it is unit-testable without a DOM
// (this project has no jsdom dependency -- node:test + a pure reducer is
// the same pattern Poller's guard/backoff state machine already uses).
import type { ChatMessage } from "../api/types";

/** A transcript message with one CLIENT-ONLY marker (`streaming`) for the
 * in-progress assistant bubble deltas accumulate into -- never part of the
 * wire contract, stripped the moment a `message`/`assistant` event
 * finalizes it. */
export type LiveChatMessage = ChatMessage & { streaming?: boolean };

/** Appends a `delta` event's text to the trailing streaming assistant
 * bubble, creating one if the last message isn't already a streaming
 * bubble (the first delta of a turn). `accumulated` is the FULL
 * concatenated text so far (the caller tracks this across calls, since a
 * delta is an append, not a replacement). */
export function appendStreamingDelta(
  messages: readonly LiveChatMessage[],
  accumulated: string,
): LiveChatMessage[] {
  const next = messages.slice();
  const last = next[next.length - 1];
  if (last && last.role === "assistant" && last.streaming) {
    next[next.length - 1] = { ...last, text: accumulated };
  } else {
    next.push({ role: "assistant", text: accumulated, streaming: true });
  }
  return next;
}

/** Replaces the trailing streaming bubble (if any) with the FINAL message
 * text from a `message`/`assistant` event, clearing the `streaming`
 * marker. Appends a new finished message if there was no streaming bubble
 * to replace (a turn that never emitted a `delta`, e.g. a very fast or
 * cached response). */
export function finalizeAssistantMessage(
  messages: readonly LiveChatMessage[],
  text: string,
): LiveChatMessage[] {
  const next = messages.slice();
  const last = next[next.length - 1];
  if (last && last.role === "assistant" && last.streaming) {
    next[next.length - 1] = { role: "assistant", text };
  } else {
    next.push({ role: "assistant", text });
  }
  return next;
}
