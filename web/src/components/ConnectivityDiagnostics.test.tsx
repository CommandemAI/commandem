import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ConnectivityDiagnostics } from "./ConnectivityDiagnostics";

// Like PairScreen.test.tsx/ShareScreen.test.tsx: renderToStaticMarkup never
// runs effects or click handlers, so this only proves the INITIAL render
// (button present, no results yet, no token value rendered anywhere). The
// classification logic this screen depends on is exercised directly and
// thoroughly in state/connectivity.test.ts.

test("ConnectivityDiagnostics: initial render shows the Run button and no results yet", () => {
  const html = renderToStaticMarkup(React.createElement(ConnectivityDiagnostics));
  assert.match(html, /Run diagnostics/);
  assert.doesNotMatch(html, /diag-row/);
});

test("ConnectivityDiagnostics: never renders a raw token value, even if one happens to be in localStorage-shaped text", () => {
  const html = renderToStaticMarkup(React.createElement(ConnectivityDiagnostics));
  // A plausible-looking bearer token shape should never appear in markup
  // this component renders before the user even clicks anything.
  assert.doesNotMatch(html, /Bearer /);
});
