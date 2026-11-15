import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { AuthScreen } from "../screens/AuthScreen";
import { PairScreen } from "../screens/PairScreen";

// ACTUAL screen SSR only: effects/exchanges never run, no owner/browser input.
function expectBrandHeading(html: string): void {
  const heading = html.match(/<h1[^>]*>([\s\S]*?)<\/h1>/)?.[1] ?? "";
  assert.match(heading, /class="brand-wordmark"/);
  assert.match(heading, /aria-label="Commandem"/);
  assert.match(heading, /Command/);
  assert.match(heading, /class="wordmark-suffix"[^>]*>em<\/span>/);
}
test("actual Auth brand heading preserves an accessible split suffix", () => {
  expectBrandHeading(renderToStaticMarkup(React.createElement(AuthScreen, { onAuthenticated: () => {} })));
});
test("actual Pair initial brand heading uses the same accessible split suffix", () => {
  expectBrandHeading(renderToStaticMarkup(React.createElement(PairScreen, {
    code: "synthetic-code", onPaired: () => {}, onDismiss: () => {},
  })));
});
