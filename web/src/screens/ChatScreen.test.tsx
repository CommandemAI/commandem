import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ApiClient } from "../api/client";
import type { ProjectRow } from "../api/types";
import { ChatScreen } from "./ChatScreen";

const api = new ApiClient("fake-token");
function proj(name: string, bucket: string): ProjectRow {
  return { name, bucket, summary: "", tags: "" } as unknown as ProjectRow;
}
function render(projects: ProjectRow[]): string {
  return renderToStaticMarkup(
    React.createElement(ChatScreen, { api, route: { screen: "chat" }, projects, deviceScope: "dispatch", onRetryProjects: () => {} }),
  );
}

// Mission m-c47aba14 stage 3: the tab is titled Chats (the shared vocabulary)
// and offers a Continue section whose rows open the newest conversation.
test("the Chats tab is titled Chats, not Chat", () => {
  const html = render([proj("a", "idle")]);
  assert.match(html, /<h1>Chats<\/h1>/);
});

test("the Continue section lists attention then active projects, not idle ones", () => {
  const html = render([proj("idle1", "idle"), proj("att1", "attention"), proj("act1", "active")]);
  const cont = html.slice(html.indexOf("Continue"), html.indexOf("All projects"));
  assert.ok(html.includes("Continue"), "no Continue section");
  assert.ok(cont.indexOf("att1") >= 0 && cont.indexOf("att1") < cont.indexOf("act1"));
  assert.ok(!cont.includes("idle1"));
  assert.ok(html.includes("All projects"));
});

test("with only idle projects there is no Continue section", () => {
  assert.doesNotMatch(render([proj("idle1", "idle")]), /Continue/);
});
