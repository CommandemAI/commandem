import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError } from "../api/client";
import { READ_FAILURE_WORDS } from "../api/readFailure";
import { loadTranscript, RESYNC_WARNING, resyncMessages } from "./chatLoad";

const msg = { role: "user", text: "hi" } as any;

// Web audit item 5: a failed transcript load reads in the shared words and can be retried.
test("loadTranscript: a failure is reported in the shared plain words, then a retry loads the messages", async () => {
  let calls = 0;
  const api = {
    getSessionMessages: async () => {
      calls++;
      if (calls === 1) throw new ApiError(503, "upstream connect error");
      return { messages: [msg] } as any;
    },
  };
  const first = await loadTranscript(api, "p", "s");
  assert.deepEqual(first, { error: READ_FAILURE_WORDS.server });
  const second = await loadTranscript(api, "p", "s");
  assert.deepEqual(second, { messages: [msg] });
});

test("loadTranscript: a network failure reads as offline", async () => {
  const api = { getSessionMessages: async () => { throw new TypeError("Failed to fetch"); } };
  assert.deepEqual(await loadTranscript(api, "p", "s"), { error: READ_FAILURE_WORDS.offline });
});

// Web audit item 6: the resync after a failed send must not fail silently.
test("resyncMessages: a failed resync carries a warning", async () => {
  const api = { getSessionMessages: async () => { throw new TypeError("Failed to fetch"); } };
  assert.deepEqual(await resyncMessages(api, "p", "s"), { warning: RESYNC_WARNING });
});

test("resyncMessages control: a good resync returns the messages and no warning", async () => {
  const api = { getSessionMessages: async () => ({ messages: [msg] }) as any };
  assert.deepEqual(await resyncMessages(api, "p", "s"), { messages: [msg] });
});
