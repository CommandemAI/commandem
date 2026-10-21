import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { PairScreen } from "./PairScreen";

// NOTE: like RoadmapScreen.test.tsx's board-view gap, react-dom/server's
// renderToStaticMarkup never runs effects, so this can only exercise
// PairScreen's INITIAL render (the "Pairing this device..." state) -- never
// the async exchange's success/error outcome, which only happens inside the
// useEffect this harness doesn't execute. Real coverage for the exchange
// itself lives in client.test.ts (pairExchange) and the Go e2e/HTTP tests
// (cmd/commandem/web_chat_test.go's TestPairingLoop and friends).

test("PairScreen: initial render shows a pairing-in-progress state, not a blank screen", () => {
  const html = renderToStaticMarkup(
    React.createElement(PairScreen, { code: "123456789", onPaired: () => {}, onDismiss: () => {} }),
  );
  assert.match(html, /Commandem/);
  assert.match(html, /Pairing this device/);
  assert.doesNotMatch(html, /Could not pair/);
});
