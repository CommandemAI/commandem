import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError } from "../api/client";
import { READ_FAILURE_WORDS } from "../api/readFailure";
import { loadTranscript } from "./chatLoad";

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
