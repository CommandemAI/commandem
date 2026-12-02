import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { ErrorRetry } from "./ErrorRetry";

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
