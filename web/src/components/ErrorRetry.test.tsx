import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { ErrorRetry, ResourceError } from "./ErrorRetry";

test("ErrorRetry: Try again calls onRetry", () => {
  let calls = 0;
  const tree = ErrorRetry({ what: "The thing", reason: "boom", onRetry: () => (calls += 1) });
  const button = React.Children.toArray((tree.props as { children: React.ReactNode }).children).find(
    (c) => React.isValidElement(c) && c.type === "button",
  ) as React.ReactElement<{ onClick: () => void }>;
  assert.ok(button, "has a button");
  button.props.onClick();
  assert.equal(calls, 1);
});

test("ErrorRetry: the button says the shared Try again label and the reason ends in one period", () => {
  const tree = ErrorRetry({ what: "The thing", reason: "Commandem took too long to answer.", onRetry: () => {} });
  const kids = React.Children.toArray((tree.props as { children: React.ReactNode }).children) as React.ReactElement<{
    children: React.ReactNode;
  }>[];
  const button = kids.find((c) => c.type === "button")!;
  assert.equal(String(button.props.children), "Try again");
  const text = JSON.stringify(kids[0].props.children);
  assert.ok(!text.includes(".."), text);
});

test("ResourceError: Try again reloads the resource", () => {
  let reloads = 0;
  const tree = ResourceError({ what: "The inbox", reason: "boom", resource: { refreshNow: () => (reloads += 1) } });
  assert.equal(tree.type, ErrorRetry);
  const props = tree.props as { what: string; reason: string; onRetry: () => void };
  assert.equal(props.what, "The inbox");
  assert.equal(props.reason, "boom");
  props.onRetry();
  assert.equal(reloads, 1);
});
