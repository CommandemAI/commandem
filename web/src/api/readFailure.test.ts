import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { ApiError } from "./client";
import { READ_FAILURE_LABELS, READ_FAILURE_WORDS, classifyReadFailure, readFailureReason } from "./readFailure";

const vocab = JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as {
  read_failure_kinds: string[];
  read_failure_words: Record<string, string>;
  read_failure_labels: Record<string, string>;
};

// Renaming or rewording contract/vocab.json read_failure_* must fail here.
test("readFailure: words and labels equal the shared vocab", () => {
  assert.deepEqual(Object.keys(READ_FAILURE_WORDS), vocab.read_failure_kinds);
  assert.deepEqual(READ_FAILURE_WORDS, vocab.read_failure_words);
  assert.deepEqual(READ_FAILURE_LABELS, vocab.read_failure_labels);
});

test("readFailure: a fetch TypeError is offline", () => {
  assert.equal(classifyReadFailure(new TypeError("Failed to fetch")), "offline");
  assert.equal(readFailureReason(new TypeError("Failed to fetch")), vocab.read_failure_words.offline);
});

test("readFailure: HTTP statuses map to kinds", () => {
  assert.equal(classifyReadFailure(new ApiError(401, "nope")), "unauthorized");
  assert.equal(classifyReadFailure(new ApiError(500, "x")), "server");
  assert.equal(classifyReadFailure(new ApiError(503, "x")), "server");
  assert.equal(classifyReadFailure(new ApiError(504, "x")), "timeout");
  assert.equal(classifyReadFailure(new ApiError(408, "x")), "timeout");
  assert.equal(classifyReadFailure(new ApiError(404, "x")), "unknown");
});

test("readFailure: a timeout abort and a stray value", () => {
  const abort = new Error("t");
  abort.name = "TimeoutError";
  assert.equal(classifyReadFailure(abort), "timeout");
  assert.equal(classifyReadFailure("what"), "unknown");
});

test("readFailure: a server's own 4xx message is kept, others use plain words", () => {
  assert.equal(readFailureReason(new ApiError(404, "no such project")), "no such project");
  assert.equal(readFailureReason(new ApiError(401, "bad token")), vocab.read_failure_words.unauthorized);
  assert.equal(readFailureReason(new ApiError(502, "<html>")), vocab.read_failure_words.server);
});
