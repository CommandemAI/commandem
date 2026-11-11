import assert from "node:assert/strict";
import { test } from "node:test";
import { shouldLoadHistory } from "./chatSession";

// Trigger: a normal first turn in a NEW chat showed a red "file does not
// exist" banner. The `session` event updates the URL to the new session id,
// which re-ran the history effect: GET /api/session 404'd (the transcript
// is not on disk yet) and, when it succeeds, would overwrite live messages.
test("shouldLoadHistory: never for a new chat or for a session this view just created", () => {
  assert.equal(shouldLoadHistory("new", ""), false);
  assert.equal(shouldLoadHistory("abc", "abc"), false);
});

test("shouldLoadHistory: loads when the route points at an existing session this view did not create", () => {
  assert.equal(shouldLoadHistory("abc", ""), true);
  assert.equal(shouldLoadHistory("abc", "other"), true);
});
