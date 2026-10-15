import assert from "node:assert/strict";
import { test } from "node:test";
import { urlBase64ToUint8Array } from "./push";

test("urlBase64ToUint8Array: decodes a URL-safe base64 VAPID key to the expected bytes", () => {
  // "hello" base64-encoded is "aGVsbG8=" -- URL-safe form drops padding.
  const bytes = urlBase64ToUint8Array("aGVsbG8");
  assert.deepEqual(Array.from(bytes), [104, 101, 108, 108, 111]);
});

test("urlBase64ToUint8Array: handles '-'/'_' URL-safe substitutions for '+'/'/'", () => {
  // Base64 "+/" encodes to bytes 0xFB 0xFF; URL-safe form uses "-_" instead.
  const standard = Buffer.from([0xfb, 0xff]).toString("base64"); // "+/8="
  const urlSafe = standard.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const bytes = urlBase64ToUint8Array(urlSafe);
  assert.deepEqual(Array.from(bytes), [0xfb, 0xff]);
});

test("urlBase64ToUint8Array: a real-shaped 65-byte uncompressed P-256 key round-trips", () => {
  const original = new Uint8Array(65);
  for (let i = 0; i < 65; i++) original[i] = i;
  const asBase64Url = Buffer.from(original)
    .toString("base64")
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");
  assert.deepEqual(Array.from(urlBase64ToUint8Array(asBase64Url)), Array.from(original));
});
