// Pure transcript-update logic for the Chat screen's live NDJSON stream,
// extracted out of ChatScreen.tsx so it is unit-testable without a DOM
// (this project has no jsdom dependency -- node:test + a pure reducer is
// the same pattern Poller's guard/backoff state machine already uses).
import type { ChatMessage } from "../api/types";

/** Client-only ownership: streaming belongs to one message, while a
 * request remains active across completed narration messages until the
 * result/error/EOF. Neither marker changes the wire contract. */
export type LiveChatMessage = ChatMessage & {
  streaming?: boolean; clientRequest?: string; id?: string;
  /** Finding kinds (never values) the privacy gate logged on this sent message. */
  personalData?: string[];
};

let messageIdCounter = 0;

/** Gives every message lacking one a unique, client-only id so a transcript
 * row's identity follows the message, not its array position. Reducers
 * spread the previous message, so an id survives delta -> finalize. */
export function ensureMessageIds(messages: readonly LiveChatMessage[]): LiveChatMessage[] {
  return messages.map((m) => (m.id ? m : { ...m, id: `m${++messageIdCounter}` }));
}

function ownsRequest(messages: readonly LiveChatMessage[], requestID: string): boolean {
  const last = messages[messages.length - 1];
  return !!requestID && last?.clientRequest === requestID &&
    (last.role === "user" || last.role === "assistant");
}

export function finishStreamingRequest(messages: readonly LiveChatMessage[], requestID: string): LiveChatMessage[] {
  return messages.map((message) => {
    if (message.clientRequest !== requestID) return message;
    const { clientRequest: _request, streaming: _streaming, ...finished } = message;
    return finished;
  });
}

/** Appends a `delta` event's text to the trailing streaming assistant
 * bubble, creating one if the last message isn't already a streaming
 * bubble (the first delta of a turn). `accumulated` is the FULL
 * concatenated text so far (the caller tracks this across calls, since a
 * delta is an append, not a replacement). */
export function appendStreamingDelta(
  messages: readonly LiveChatMessage[],
  accumulated: string,
  requestID?: string,
): LiveChatMessage[] {
  if (requestID !== undefined && !ownsRequest(messages, requestID)) return messages.slice();
  const next = messages.slice();
  const last = next[next.length - 1];
  if (last && last.role === "assistant" && last.streaming) {
    next[next.length - 1] = { ...last, text: accumulated };
  } else {
    next.push({ role: "assistant", text: accumulated, streaming: true,
      ...(requestID !== undefined ? { clientRequest: requestID } : {}) });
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
  requestID?: string,
): LiveChatMessage[] {
  if (requestID !== undefined && !ownsRequest(messages, requestID)) return messages.slice();
  const next = messages.slice();
  const last = next[next.length - 1];
  if (last && last.role === "assistant" && last.streaming) {
    const { streaming: _streaming, ...finished } = last;
    next[next.length - 1] = { ...finished, role: "assistant", text };
  } else {
    next.push({ role: "assistant", text,
      ...(requestID !== undefined ? { clientRequest: requestID } : {}) });
  }
  return next;
}


/** Map only the already documented thinking/tool/result events. The
 * active request owns correlation even after completed narration; stale results never rewrite
 * earlier turns and missing identities never guess a tool target. */
export function applyStreamingActivity(
  messages: readonly LiveChatMessage[],
  event: Record<string, unknown>,
  requestID: string,
): LiveChatMessage[] {
  if (!ownsRequest(messages, requestID)) return messages.slice();
  const earlierSteps = typeof event.earlierSteps === "number" &&
    Number.isInteger(event.earlierSteps) && event.earlierSteps > 0 ? event.earlierSteps : undefined;
  // Omission metadata is a supplied per-message total, including on the
  // completed message/result path. Replayed totals replace rather than add.
  let ownedMessages = messages;
  if (earlierSteps !== undefined) {
    const last = messages[messages.length - 1];
    const next = messages.slice();
    if (last.role === "assistant") next[next.length - 1] = { ...last, earlierSteps };
    else next.push({ role: "assistant", text: "", streaming: true, clientRequest: requestID, earlierSteps });
    ownedMessages = next;
  }
  const kind = event.event;
  if (kind !== "thinking" && kind !== "tool" && kind !== "tool_result") return ownedMessages.slice();
  const text = typeof event.text === "string" ? event.text : "";
  const tool = typeof event.tool === "string" ? event.tool : "";
  const toolId = typeof event.tool_id === "string" ? event.tool_id : "";
  const stepCount = typeof event.stepCount === "number" &&
    Number.isInteger(event.stepCount) && event.stepCount > 0 ? event.stepCount : undefined;
  if (kind === "thinking" && !text && stepCount === undefined) return ownedMessages.slice();
  if (kind === "tool" && !tool) return ownedMessages.slice();
  if (kind === "tool_result") {
    if (!toolId) return ownedMessages.slice();
    // A later completed narration does not move a call out of this
    // request. Search only this generation, never the older transcript.
    for (let row = ownedMessages.length - 1; row >= 0; row -= 1) {
      const message = ownedMessages[row];
      if (message.clientRequest !== requestID || message.role !== "assistant") continue;
      const index = message.details?.findIndex((d) => d.kind === "tool" && d.correlationID === toolId) ?? -1;
      if (index < 0) continue;
      const details = message.details!.slice();
      details[index] = { ...details[index], output: text, failed: event.tool_error === true };
      const next = ownedMessages.slice();
      next[row] = { ...message, details };
      return next;
    }
    return ownedMessages.slice();
  }
  const last = ownedMessages[ownedMessages.length - 1];
  const active = last?.role === "assistant" && last.clientRequest === requestID;
  // A turn starts with the existing user row. Do not invent an assistant
  // turn in an idle transcript when a late or unexpected event arrives.
  if (!active && last?.role !== "user") return ownedMessages.slice();
  const current: LiveChatMessage = active ? last : { role: "assistant", text: "", streaming: true, clientRequest: requestID };
  const details = (current.details ?? []).slice();
  if (kind === "thinking") {
    const previous = details[details.length - 1];
    // Thinking arrives as append deltas. Adjacent chunks are one source
    // activity; explicit counted summaries remain their own resident records.
    // Separated equal text stays separate, never global dedup.
    if (previous?.kind === "thinking" && stepCount === undefined) details[details.length - 1] = { ...previous, text: previous.text + text };
    else details.push({ kind: "thinking", title: "Thinking", text, failed: false,
      ...(stepCount !== undefined ? { stepCount } : {}) });
  } else if (kind === "tool") {
    const detail = { kind: "tool", title: tool,
      text: typeof event.tool_input === "string" ? event.tool_input : "",
      correlationID: toolId || undefined,
      filePath: typeof event.file_path === "string" ? event.file_path : undefined,
      failed: false };
    const prior = toolId ? details.findIndex((d) => d.kind === "tool" && d.correlationID === toolId) : -1;
    if (prior >= 0) details[prior] = { ...details[prior], ...detail };
    else details.push(detail);
  }
  const next = ownedMessages.slice();
  const updated = { ...current, details };
  if (active) next[next.length - 1] = updated;
  else next.push(updated);
  return next;
}

/** Finding kinds are short lowercase tokens from the gate (email_address).
 * Anything else is dropped, so a value can never reach the screen. */
const PRIVACY_KIND = /^[a-z0-9_]{1,48}$/;

/** A `notice` carrying `privacy_label`: the gate sent this request's message
 * and logged that it holds personal data. The web client used to drop every
 * notice, so a labelled send showed nothing at all. It now marks the SENT
 * message (the request's own user message) with the finding kinds, which the
 * bubble renders as one quiet chip. It never adds a transcript row, and a
 * second label for the same send merges into the first: no repeated notices.
 * Anything that is not a label for this request returns the input unchanged. */
export function applyPrivacyLabel(
  ownedMessages: readonly LiveChatMessage[],
  event: Record<string, unknown>,
  requestID: string,
): LiveChatMessage[] {
  const label = event.privacy_label;
  if (!requestID || typeof label !== "object" || label === null) return ownedMessages.slice();
  const raw = (label as { categories?: unknown }).categories;
  const kinds = Array.isArray(raw)
    ? raw.filter((k): k is string => typeof k === "string" && PRIVACY_KIND.test(k))
    : [];
  if (kinds.length === 0) return ownedMessages.slice();
  let index = -1;
  for (let i = ownedMessages.length - 1; i >= 0; i--) {
    if (ownedMessages[i].role === "user" && ownedMessages[i].clientRequest === requestID) { index = i; break; }
  }
  if (index < 0) return ownedMessages.slice();
  const next = ownedMessages.slice();
  const merged = Array.from(new Set([...(next[index].personalData ?? []), ...kinds])).sort();
  next[index] = { ...next[index], personalData: merged };
  return next;
}

/** "email_address" -> "email address", for the chip. */
export function privacyKindLabel(kind: string): string {
  return kind.replace(/_/g, " ");
}
