// The production `watch` for state/events.ts: a hand-written Connect
// server-stream reader over fetch. Fetch plus a custom header, not
// EventSource, because EventSource cannot send the bearer token (the same
// reason chat streams over fetch). No Connect or protobuf package is used:
// the wire is a 5-byte envelope (1 flag byte, 4-byte big-endian length) around
// a JSON message, the same framing the iOS and Android clients read.
//
//   POST {origin}/commandem.events.v1.EventsService/Watch
//   Content-Type: application/connect+json, body = envelope(0, {})
//   response  = envelope(0, Event)... then envelope(2, {error?}) (end-stream)
//
// Event JSON (proto3 JSON): {"hello":{"schemaVersion":1,"epoch":"..."}},
// {"changed":{"topic":"TOPIC_NEEDS_YOU","seq":"7"}} (uint64 as a string), {"ping":{}}.
import { EventsUnavailableError, type EventsTopic, type EventsWatch, type WireEvent } from "./events";

const WATCH_PATH = "/commandem.events.v1.EventsService/Watch";
const END_STREAM = 0x02;
const COMPRESSED = 0x01;
/** A frame larger than this is not a notification; refuse rather than buffer. */
const MAX_FRAME = 1 << 20;

const TOPICS: Record<string, EventsTopic> = {
  TOPIC_BRIDGE: "bridge",
  TOPIC_NEEDS_YOU: "needs_you",
  TOPIC_LANES: "lanes",
  "1": "bridge",
  "2": "needs_you",
  "3": "lanes",
};

/** Connect error codes (and the HTTP statuses that carry them) that retrying
 * cannot cure: no --events on the server (404/unimplemented) or a credential
 * that cannot watch (401/403). */
const PERMANENT_CODES = new Set(["unimplemented", "not_found", "unauthenticated", "permission_denied"]);
const PERMANENT_HTTP = new Set([401, 403, 404, 501]);

function encodeEnvelope(flags: number, payload: unknown): Uint8Array {
  const body = new TextEncoder().encode(JSON.stringify(payload));
  const out = new Uint8Array(5 + body.length);
  out[0] = flags;
  new DataView(out.buffer).setUint32(1, body.length);
  out.set(body, 5);
  return out;
}

function decodeEvent(msg: unknown): WireEvent | null {
  if (typeof msg !== "object" || msg === null) return null;
  const m = msg as Record<string, unknown>;
  if (m.hello && typeof m.hello === "object") {
    return { kind: "hello", epoch: String((m.hello as Record<string, unknown>).epoch ?? "") };
  }
  if (m.ping !== undefined) return { kind: "ping" };
  if (m.changed && typeof m.changed === "object") {
    const c = m.changed as Record<string, unknown>;
    const topic = TOPICS[String(c.topic)];
    const seq = Number(c.seq);
    if (topic && Number.isFinite(seq)) return { kind: "changed", topic, seq };
  }
  return null; // an unknown or future event kind is ignored, never fatal
}

export function createEventsWatch(
  token: string,
  opts: { baseUrl?: string; fetch?: typeof fetch } = {},
): EventsWatch {
  const doFetch = opts.fetch ?? ((input: RequestInfo | URL, init?: RequestInit) => fetch(input, init));
  return async function* watch(signal: AbortSignal): AsyncGenerator<WireEvent> {
    const base = opts.baseUrl ?? window.location.origin;
    const res = await doFetch(base + WATCH_PATH, {
      method: "POST",
      headers: {
        "Content-Type": "application/connect+json",
        "Connect-Protocol-Version": "1",
        Authorization: `Bearer ${token}`,
      },
      body: encodeEnvelope(0, {}) as BodyInit,
      signal,
    });
    if (PERMANENT_HTTP.has(res.status)) {
      void res.body?.cancel();
      throw new EventsUnavailableError(`events stream unavailable (HTTP ${res.status})`);
    }
    if (!res.ok || !res.body) {
      void res.body?.cancel();
      throw new Error(`events stream failed (HTTP ${res.status})`);
    }
    const reader = res.body.getReader();
    let buf = new Uint8Array(0);
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) return;
        const next = new Uint8Array(buf.length + value.length);
        next.set(buf);
        next.set(value, buf.length);
        buf = next;
        while (buf.length >= 5) {
          const flags = buf[0];
          const len = new DataView(buf.buffer, buf.byteOffset).getUint32(1);
          if (len > MAX_FRAME) throw new Error("events frame too large");
          if (buf.length < 5 + len) break;
          const payload = buf.slice(5, 5 + len);
          buf = buf.slice(5 + len);
          if (flags & COMPRESSED) throw new Error("compressed events frame not supported");
          const json = len === 0 ? {} : JSON.parse(new TextDecoder().decode(payload));
          if (flags & END_STREAM) {
            const err = (json as { error?: { code?: string; message?: string } }).error;
            if (!err) return;
            if (PERMANENT_CODES.has(String(err.code))) {
              throw new EventsUnavailableError(err.message ?? String(err.code));
            }
            throw new Error(err.message ?? String(err.code ?? "events stream error"));
          }
          const ev = decodeEvent(json);
          if (ev) yield ev;
        }
      }
    } finally {
      void reader.cancel().catch(() => {});
    }
  };
}
