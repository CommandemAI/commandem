import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError, pairExchange } from "./client";

/** Stubs globalThis.fetch for the duration of fn, recording every call and
 * restoring the original afterward (even on throw) -- this module has no
 * fetch-mocking dependency, matching the stdlib-first/zero-test-framework
 * doctrine (docs/design-web-client.md section 6.4's node:test decision). */
async function withFetch<T>(
  impl: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>,
  fn: () => Promise<T>,
): Promise<T> {
  const calls: Array<[RequestInfo | URL, RequestInit | undefined]> = [];
  const wrapped = async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push([input, init]);
    return impl(input, init);
  };
  const original = globalThis.fetch;
  (globalThis as { fetch: typeof fetch }).fetch = wrapped as typeof fetch;
  try {
    return await fn();
  } finally {
    (globalThis as { fetch: typeof fetch }).fetch = original;
  }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

test("pairExchange: posts {code,name} to /api/pair and resolves the device token on success", async () => {
  let seenInit: RequestInit | undefined;
  await withFetch(
    async (input, init) => {
      seenInit = init;
      assert.equal(input, "/api/pair");
      return jsonResponse(200, { token: "abc123", name: "iPhone", scope: "read", allow_dispatch: true });
    },
    async () => {
      const resp = await pairExchange("123456789");
      assert.equal(resp.token, "abc123");
      assert.equal(resp.name, "iPhone");
      assert.equal(resp.scope, "read");
    },
  );
  assert.equal(seenInit?.method, "POST");
  // The exchange is UNAUTHENTICATED by design (the code itself is the
  // credential -- see client.ts's doc comment): no Authorization header.
  const headers = new Headers(seenInit?.headers);
  assert.equal(headers.has("Authorization"), false);
  assert.equal(JSON.parse(String(seenInit?.body)).code, "123456789");
});

test("pairExchange: a non-2xx response throws ApiError with the server's error detail", async () => {
  await withFetch(
    async () => jsonResponse(403, { error: "pairing failed" }),
    async () => {
      await assert.rejects(
        () => pairExchange("000000000"),
        (err: unknown) => {
          assert.ok(err instanceof ApiError);
          assert.equal((err as ApiError).status, 403);
          assert.equal((err as ApiError).message, "pairing failed");
          return true;
        },
      );
    },
  );
});

test("pairExchange: a non-JSON error body still throws ApiError with the bare status", async () => {
  await withFetch(
    async () => new Response("rate limit exceeded", { status: 429 }),
    async () => {
      await assert.rejects(
        () => pairExchange("000000000"),
        (err: unknown) => {
          assert.ok(err instanceof ApiError);
          assert.equal((err as ApiError).status, 429);
          return true;
        },
      );
    },
  );
});
