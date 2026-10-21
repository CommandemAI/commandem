import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import { ShareScreen } from "./ShareScreen";

// Like PairScreen.test.tsx, renderToStaticMarkup never runs effects/state
// updates, so this only exercises the INITIAL render for each of the two
// shapes this screen can land in: nothing shared (direct #/share load) and
// a real share carrying content. The staging call itself (POST /api/dispatch
// {action:"enqueue"}) is exercised at the client.ts/webDispatchArgv layer
// (client.test.ts, cmd/commandem/web_test.go), not re-tested here.

test("ShareScreen: visiting #/share directly with no shared content shows the empty state, not a blank form", () => {
  const html = renderToStaticMarkup(
    React.createElement(ShareScreen, {
      api: new ApiClient("tok"),
      route: { screen: "share", title: "", text: "", url: "" },
      projects: [],
    }),
  );
  assert.match(html, /Nothing was shared/);
  assert.doesNotMatch(html, /Stage as a queued task/);
});

test("ShareScreen: a real share pre-fills the draft from title/text/url and lists projects to choose from", () => {
  const html = renderToStaticMarkup(
    React.createElement(ShareScreen, {
      api: new ApiClient("tok"),
      route: { screen: "share", title: "Cool repo", text: "check this out", url: "https://example.com" },
      projects: [{ name: "Commandem" } as never, { name: "Pathem" } as never],
    }),
  );
  assert.match(html, /Cool repo/);
  assert.match(html, /check this out/);
  assert.match(html, /https:\/\/example\.com/);
  assert.match(html, />Commandem</);
  assert.match(html, />Pathem</);
  assert.match(html, /Stage as a queued task/);
  // Nothing is staged on mere render -- there is no dispatch call wired to
  // an effect, only a click handler, so a render alone must never spend a
  // dispatch request.
});
