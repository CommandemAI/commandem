import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { AuthScreen } from "./AuthScreen";

// NOTE: like RoadmapScreen.test.tsx's board-view gap, this suite has no DOM/
// event harness (node:test + react-dom/server only -- no jsdom/testing-
// library), so it can only exercise AuthScreen's DEFAULT static render
// (the "Pairing code" tab, since that's the initial useState value), never
// the "Bearer token" tab after a click or a submitted value's error state.
// That's a real, disclosed gap, not a silent one.

test("AuthScreen: defaults to the pairing-code tab (the no-token-to-paste path), not the bearer-token field", () => {
  const html = renderToStaticMarkup(React.createElement(AuthScreen, { onAuthenticated: () => {} }));
  assert.match(html, /id="code-input"/);
  assert.doesNotMatch(html, /id="token-input"/);
  assert.match(html, />Pairing code</);
  assert.match(html, />Bearer token</);
  assert.match(html, /aria-pressed="true"[^>]*>\s*Pairing code</s);
});

test("AuthScreen: the pairing-code tab never mentions a token to paste", () => {
  const html = renderToStaticMarkup(React.createElement(AuthScreen, { onAuthenticated: () => {} }));
  assert.doesNotMatch(html, /paste/i);
});
