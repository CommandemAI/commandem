import assert from "node:assert/strict";
import { test } from "node:test";
import { classifyChatFailure, describeChatFailure, dispatchGate } from "./dispatchGate";

test("dispatchGate: server ceiling wins over device scope", () => {
  assert.equal(dispatchGate(false, "dispatch"), "server_off");
  assert.equal(dispatchGate(false, "read"), "server_off");
  assert.equal(dispatchGate(true, "read"), "read_only");
  assert.equal(dispatchGate(true, "dispatch"), "ok");
});

// The two 403 sources differ only by message (web.go deviceScopeDeniedMessage
// vs web_chat.go "chat is disabled; start the server with --allow-dispatch").
test("classifyChatFailure: tells the two 403s apart and names 409 as a duplicate", () => {
  assert.equal(
    classifyChatFailure(403, "chat is disabled; start the server with --allow-dispatch"),
    "server_off",
  );
  assert.equal(
    classifyChatFailure(403, "this paired device is read-only (scope=read); re-pair with `commandem pair --scope dispatch`"),
    "read_only",
  );
  assert.equal(classifyChatFailure(409, "duplicate turn"), "duplicate");
  assert.equal(classifyChatFailure(401, ""), "unauthorized");
  assert.equal(classifyChatFailure(404, "project not found"), "not_found");
  assert.equal(classifyChatFailure(undefined, ""), "network");
  assert.equal(classifyChatFailure(500, "boom"), "other");
});

test("describeChatFailure: every kind yields plain words and never a raw status", () => {
  for (const kind of ["server_off", "read_only", "duplicate", "unauthorized", "not_found", "network", "other"] as const) {
    const text = describeChatFailure(kind, "");
    assert.ok(text.length > 10, kind);
    assert.doesNotMatch(text, /\b(40\d|50\d)\b/);
  }
  assert.equal(describeChatFailure("other", "disk full"), "disk full");
});
