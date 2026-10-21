import assert from "node:assert/strict";
import { test } from "node:test";
import { composeShareDraft, hasSharedContent } from "./share";

test("composeShareDraft: joins title, text, and url with blank-line separators", () => {
  assert.equal(
    composeShareDraft("Cool repo", "check this out", "https://example.com"),
    "Cool repo\n\ncheck this out\n\nhttps://example.com",
  );
});

test("composeShareDraft: a missing field adds no stray separator", () => {
  assert.equal(composeShareDraft("", "", "https://example.com"), "https://example.com");
  assert.equal(composeShareDraft("Title only", "", ""), "Title only");
});

test("composeShareDraft: whitespace-only fields are treated as absent", () => {
  assert.equal(composeShareDraft("  ", "text", "   "), "text");
});

test("composeShareDraft: all fields empty composes to an empty string", () => {
  assert.equal(composeShareDraft("", "", ""), "");
});

test("hasSharedContent: true when any field carries real content", () => {
  assert.equal(hasSharedContent("", "", "https://example.com"), true);
  assert.equal(hasSharedContent("Title", "", ""), true);
});

test("hasSharedContent: false when every field is empty or whitespace-only", () => {
  assert.equal(hasSharedContent("", "", ""), false);
  assert.equal(hasSharedContent("  ", "\t", ""), false);
});
