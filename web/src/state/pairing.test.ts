import assert from "node:assert/strict";
import { test } from "node:test";
import { clearPairingLocation, friendlyPairingError, pairedSummary, parsePairingCode } from "./pairing";

test("parsePairingCode: extracts the code from a /pair?c=... magic link", () => {
  assert.equal(parsePairingCode("/pair", "?c=123456789"), "123456789");
});

test("parsePairingCode: any other path is never a pairing link, even with a c= param", () => {
  assert.equal(parsePairingCode("/", "?c=123456789"), null);
  assert.equal(parsePairingCode("/status", "?c=123456789"), null);
});

test("parsePairingCode: /pair with no c= param is not a pairing link", () => {
  assert.equal(parsePairingCode("/pair", ""), null);
  assert.equal(parsePairingCode("/pair", "?name=iPhone"), null);
});

test("parsePairingCode: whitespace-only c= is treated as absent, not an empty-string code", () => {
  assert.equal(parsePairingCode("/pair", "?c=%20%20"), null);
});

test("parsePairingCode: surrounding whitespace in a real code is trimmed", () => {
  assert.equal(parsePairingCode("/pair", "?c=%20123456789%20"), "123456789");
});

test("parsePairingCode: other query params alongside c= don't interfere", () => {
  assert.equal(parsePairingCode("/pair", "?name=iPhone&c=000000001"), "000000001");
});

test("pairedSummary: dispatch scope reads 'can dispatch'", () => {
  assert.equal(pairedSummary("iPhone", "dispatch"), "Paired as iPhone (can dispatch).");
});

test("pairedSummary: read scope reads 'read-only'", () => {
  assert.equal(pairedSummary("iPhone", "read"), "Paired as iPhone (read-only).");
});

test("pairedSummary: an unrecognized scope degrades to read-only, never a raw/unknown value", () => {
  assert.equal(pairedSummary("iPhone", "weird-future-scope"), "Paired as iPhone (read-only).");
});

test("friendlyPairingError: rewrites the server's terse 'pairing failed' into a clear, actionable sentence", () => {
  assert.equal(friendlyPairingError("pairing failed"), "Pairing failed. Check the code and try again.");
});

test("friendlyPairingError: an unrecognized message passes through unchanged", () => {
  assert.equal(friendlyPairingError("rate limit exceeded"), "rate limit exceeded");
});

test("clearPairingLocation: replaces the URL with '/' via history.replaceState, never pushes a new entry", () => {
  const calls: Array<[unknown, string, string | URL | null | undefined]> = [];
  const fakeHistory = {
    replaceState(data: unknown, title: string, url?: string | URL | null) {
      calls.push([data, title, url]);
    },
  };
  const originalWindow = (globalThis as { window?: unknown }).window;
  (globalThis as { window?: unknown }).window = { history: fakeHistory };
  try {
    clearPairingLocation();
  } finally {
    (globalThis as { window?: unknown }).window = originalWindow;
  }
  assert.equal(calls.length, 1);
  assert.equal(calls[0][2], "/");
});
