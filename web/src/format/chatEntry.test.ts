import assert from "node:assert/strict";
import { test } from "node:test";
import type { ChatSession, ProjectRow } from "../api/types";
import { continueProjects, newestSession } from "./chatEntry";

// Mission m-c47aba14 stage 3: a tap on a conversation opens its newest
// session directly (iOS MobileChatEntryTests), so a reply is tap, type, Send.
function session(id: string, last?: string): ChatSession {
  return { id, title: id, provider: "claude", messages: 1, last_activity: last } as unknown as ChatSession;
}
function proj(name: string, bucket: string): ProjectRow {
  return { name, bucket } as unknown as ProjectRow;
}

test("newestSession picks the most recent last_activity", () => {
  const s = [session("a", "2026-12-01T10:00:00Z"), session("b", "2026-12-01T12:00:00Z"), session("c", "2026-12-01T11:00:00Z")];
  assert.equal(newestSession(s)?.id, "b");
});

test("newestSession keeps the server order on equal or missing times", () => {
  assert.equal(newestSession([session("a"), session("b")])?.id, "a");
  assert.equal(newestSession([session("a", "2026-12-01T10:00:00Z"), session("b", "2026-12-01T10:00:00Z")])?.id, "a");
  assert.equal(newestSession([session("a"), session("b", "2026-12-01T10:00:00Z")])?.id, "b");
});

test("newestSession is null for a project with no sessions", () => {
  assert.equal(newestSession([]), null);
});

test("continueProjects lists attention then active, capped, never idle", () => {
  const ps = [proj("i", "idle"), proj("a1", "attention"), proj("x", "active"), proj("a2", "attention")];
  assert.deepEqual(continueProjects(ps).map((p) => p.name), ["a1", "a2", "x"]);
  assert.deepEqual(continueProjects(ps, 2).map((p) => p.name), ["a1", "a2"]);
});
