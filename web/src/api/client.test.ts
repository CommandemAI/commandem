import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiClient, ApiError, pairExchange } from "./client";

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

test("ApiClient.getSwarms: GETs /api/swarms, with ?limit= only when a limit is given", async () => {
  const seen: string[] = [];
  const client = new ApiClient("tok");
  await withFetch(
    async (input) => {
      seen.push(String(input));
      return jsonResponse(200, { swarms: [], count: 0, total: 0 });
    },
    async () => {
      await client.getSwarms();
      await client.getSwarms(50);
    },
  );
  assert.deepEqual(seen, ["/api/swarms", "/api/swarms?limit=50"]);
});

test("ApiClient.getSwarm: GETs /api/swarm?id=<ref>, URL-encoding the ref", async () => {
  const seen: string[] = [];
  const client = new ApiClient("tok");
  await withFetch(
    async (input) => {
      seen.push(String(input));
      return jsonResponse(200, { swarm: { report: {}, workers_total: 0, events_total: 0, items_total: 0 } });
    },
    async () => {
      await client.getSwarm("nightly build");
    },
  );
  assert.deepEqual(seen, ["/api/swarm?id=nightly%20build"]);
});

test("ApiClient.dispatch: kill-by-swarm sends an empty project and the swarm flag (the web.go killBySwarm carve-out)", async () => {
  let seenBody: unknown;
  const client = new ApiClient("tok");
  await withFetch(
    async (input, init) => {
      assert.equal(input, "/api/dispatch");
      seenBody = JSON.parse(String(init?.body));
      return jsonResponse(200, { ok: true });
    },
    async () => {
      const resp = await client.dispatch("kill", "", { swarm: "nightly" });
      assert.equal(resp.ok, true);
    },
  );
  assert.deepEqual(seenBody, { action: "kill", project: "", flags: { swarm: "nightly" } });
});
