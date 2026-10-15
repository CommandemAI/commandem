import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { parseOptionsBlock } from "../format/options";
import { joinSelectedOptions, OptionChips } from "./OptionChips";

test("joinSelectedOptions: joins the checked indices verbatim, in option order", () => {
  const options = ["Add tests now", "Refactor first", "Both"];
  assert.equal(joinSelectedOptions(options, new Set([0, 2])), "Add tests now, Both");
});

test("joinSelectedOptions: an empty selection joins to an empty string", () => {
  assert.equal(joinSelectedOptions(["A", "B"], new Set()), "");
});

test("joinSelectedOptions: never reorders by selection order, only by option order", () => {
  // Selecting index 2 before index 0 (set insertion order) must not change
  // the joined output's order -- it always follows the ORIGINAL option list.
  const options = ["A", "B", "C"];
  assert.equal(joinSelectedOptions(options, new Set([2, 0])), "A, C");
});

test("OptionChips: single-select renders one button per option, none pre-selected", () => {
  const parsed = parseOptionsBlock("```options\nFirst\nSecond\n```")!;
  const html = renderToStaticMarkup(
    React.createElement(OptionChips, { parsed, onSend: () => {} }),
  );
  assert.match(html, /class="option-chip"[^>]*>First</);
  assert.match(html, /class="option-chip"[^>]*>Second</);
  assert.ok(!html.includes("checkbox"), `single-select rendered a checkbox: ${html}`);
});

test("OptionChips: multi-select renders a checkbox per option plus a disabled 'Use 0 selected' button", () => {
  const parsed = parseOptionsBlock("```options-multi\nFirst\nSecond\n```")!;
  const html = renderToStaticMarkup(
    React.createElement(OptionChips, { parsed, onSend: () => {} }),
  );
  assert.equal((html.match(/type="checkbox"/g) ?? []).length, 2);
  assert.match(html, /Use 0 selected/);
  assert.match(html, /class="btn btn-primary option-use-selected" disabled=""/);
});
