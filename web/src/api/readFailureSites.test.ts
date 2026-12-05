import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { test } from "node:test";

// A failed read or action shows the shared plain words (readFailureReason),
// never the raw ApiError text or a bare "Network error", and a failed screen
// load is ErrorRetry (Try again), never a dead-end empty-state. ChatScreen has
// its own describeChatFailure and belongs to the chat lane; the pairing
// screens keep friendlyPairingError.
const SKIP = new Set(["ChatScreen.tsx", "PairScreen.tsx", "AuthScreen.tsx"]);

function sources(dir: string): { name: string; text: string }[] {
  return readdirSync(dir)
    .filter((n) => n.endsWith(".tsx") && !n.endsWith(".test.tsx") && !SKIP.has(n))
    .map((n) => ({ name: `${dir}/${n}`, text: readFileSync(`${dir}/${n}`, "utf8") }));
}

test("no screen or component shows raw ApiError text or a bare Network error", () => {
  const offenders = [...sources("src/screens"), ...sources("src/components")]
    .filter((s) => /ApiError \? \w+\.message|"Network error"/.test(s.text))
    .map((s) => s.name);
  assert.deepEqual(offenders, []);
});

test("no screen renders a dead-end 'Could not ...' empty-state on a failed load", () => {
  const offenders = sources("src/screens")
    .filter((s) => /empty-state">Could not (reach|load)/.test(s.text))
    .map((s) => s.name);
  assert.deepEqual(offenders, []);
});
