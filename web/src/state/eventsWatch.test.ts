import assert from "node:assert/strict";
import { test } from "node:test";
import { EventsUnavailableError, type WireEvent } from "./events";
import { createEventsWatch } from "./eventsWatch";

function envelope(flags: number, payload: unknown): Uint8Array {
  const body = new TextEncoder().encode(JSON.stringify(payload));
  const out = new Uint8Array(5 + body.length);
  out[0] = flags;
  new DataView(out.buffer).setUint32(1, body.length);
  out.set(body, 5);
  return out;
}

function streamOf(...frames: Uint8Array[]): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(c) {
      for (const f of frames) c.enqueue(f);
      c.close();
    },
  });
}

test("the stream carries the bearer token and decodes hello, changed and ping", async () => {
  let seen: Headers | null = null;
  let url = "";
  const fetchImpl = (async (input: RequestInfo | URL, init?: RequestInit) => {
    url = String(input);
    seen = new Headers(init?.headers);
    return new Response(
      streamOf(
        envelope(0, { hello: { schemaVersion: 1, epoch: "abc" } }),
        envelope(0, { changed: { topic: "TOPIC_NEEDS_YOU", seq: "7" } }),
        envelope(0, { ping: {} }),
        envelope(2, {}),
      ),
      { status: 200, headers: { "content-type": "application/connect+json" } },
    );
  }) as typeof fetch;
  const watch = createEventsWatch("tok-123", { baseUrl: "http://commandem.test", fetch: fetchImpl });
  const got: WireEvent[] = [];
  for await (const ev of watch(new AbortController().signal)) got.push(ev);
  assert.match(url, /\/commandem\.events\.v1\.EventsService\/Watch$/);
  assert.equal(seen!.get("authorization"), "Bearer tok-123");
  assert.deepEqual(got, [
    { kind: "hello", epoch: "abc" },
    { kind: "changed", topic: "needs_you", seq: 7 },
    { kind: "ping" },
  ]);
});

test("an HTTP 404 (server without --events) becomes EventsUnavailableError", async () => {
  const fetchImpl = (async () => new Response("404 page not found\n", { status: 404 })) as typeof fetch;
  const watch = createEventsWatch("t", { baseUrl: "http://commandem.test", fetch: fetchImpl });
  await assert.rejects(
    async () => {
      for await (const _ of watch(new AbortController().signal)) void _;
    },
    (e) => e instanceof EventsUnavailableError,
  );
});

test("a 429 is an ordinary failure, not a permanent one", async () => {
  const fetchImpl = (async () => new Response("rate limit exceeded", { status: 429 })) as typeof fetch;
  const watch = createEventsWatch("t", { baseUrl: "http://commandem.test", fetch: fetchImpl });
  await assert.rejects(
    async () => {
      for await (const _ of watch(new AbortController().signal)) void _;
    },
    (e) => !(e instanceof EventsUnavailableError),
  );
});

test("frames split across arbitrary chunk boundaries still decode", async () => {
  const bytes = [envelope(0, { hello: { schemaVersion: 1, epoch: "e" } }), envelope(0, { changed: { topic: "TOPIC_LANES", seq: "2" } })];
  const all = new Uint8Array(bytes.reduce((n, b) => n + b.length, 0));
  let o = 0;
  for (const b of bytes) (all.set(b, o), (o += b.length));
  const chunks: Uint8Array[] = [];
  for (let i = 0; i < all.length; i += 3) chunks.push(all.slice(i, i + 3));
  const fetchImpl = (async () => new Response(streamOf(...chunks), { status: 200 })) as typeof fetch;
  const watch = createEventsWatch("t", { baseUrl: "http://commandem.test", fetch: fetchImpl });
  const got: WireEvent[] = [];
  for await (const ev of watch(new AbortController().signal)) got.push(ev);
  assert.deepEqual(got, [
    { kind: "hello", epoch: "e" },
    { kind: "changed", topic: "lanes", seq: 2 },
  ]);
});

test("an end-stream error frame: unauthenticated is permanent, unavailable is not", async () => {
  const run = async (code: string) => {
    const fetchImpl = (async () =>
      new Response(streamOf(envelope(2, { error: { code, message: "x" } })), { status: 200 })) as typeof fetch;
    const watch = createEventsWatch("t", { baseUrl: "http://commandem.test", fetch: fetchImpl });
    await assert.rejects(
      async () => {
        for await (const _ of watch(new AbortController().signal)) void _;
      },
      (e) => e instanceof EventsUnavailableError === (code === "unauthenticated"),
    );
  };
  await run("unauthenticated");
  await run("unavailable");
});
