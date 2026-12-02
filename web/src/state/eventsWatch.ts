// The production `watch` for state/events.ts: a ConnectRPC server stream over
// fetch. Fetch plus a custom header, not EventSource, because EventSource
// cannot send the bearer token (the same reason chat streams over fetch).
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { EventsService, Topic } from "../gen/commandem/events/v1/events_pb";
import { EventsUnavailableError, type EventsTopic, type EventsWatch, type WireEvent } from "./events";

const TOPICS: Partial<Record<Topic, EventsTopic>> = {
  [Topic.BRIDGE]: "bridge",
  [Topic.NEEDS_YOU]: "needs_you",
  [Topic.LANES]: "lanes",
};

export function createEventsWatch(
  token: string,
  opts: { baseUrl?: string; fetch?: typeof fetch } = {},
): EventsWatch {
  const base = opts.fetch ?? ((input: RequestInfo | URL, init?: RequestInit) => fetch(input, init));
  const transport = createConnectTransport({
    baseUrl: opts.baseUrl ?? window.location.origin,
    fetch: (input, init) => {
      const headers = new Headers(init?.headers);
      headers.set("Authorization", `Bearer ${token}`);
      return base(input, { ...init, headers });
    },
  });
  const client = createClient(EventsService, transport);
  return async function* watch(signal: AbortSignal): AsyncGenerator<WireEvent> {
    try {
      for await (const ev of client.watch({}, { signal })) {
        const e = ev.event;
        if (e.case === "hello") yield { kind: "hello", epoch: e.value.epoch };
        else if (e.case === "ping") yield { kind: "ping" };
        else if (e.case === "changed") {
          const topic = TOPICS[e.value.topic];
          if (topic) yield { kind: "changed", topic, seq: Number(e.value.seq) };
        }
      }
    } catch (err) {
      const code = ConnectError.from(err).code;
      // 404 means the server runs without --events; 401/403 mean this
      // credential cannot watch. Neither is cured by retrying.
      if (code === Code.Unimplemented || code === Code.NotFound || code === Code.Unauthenticated || code === Code.PermissionDenied) {
        throw new EventsUnavailableError(ConnectError.from(err).message);
      }
      throw err;
    }
  };
}
