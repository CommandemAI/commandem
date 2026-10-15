import assert from "node:assert/strict";
import { test } from "node:test";
import { parseOptionsBlock, stripOptionsBlock } from "./options";

test("parseOptionsBlock: a single-select fence parses into ordered options", () => {
  const text = [
    "Which approach do you want?",
    "",
    "```options",
    "Add tests now",
    "Refactor the tokenizer first",
    "Refactor, then tests",
    "```",
  ].join("\n");
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  assert.equal(parsed!.kind, "single");
  assert.deepEqual(parsed!.options, [
    "Add tests now",
    "Refactor the tokenizer first",
    "Refactor, then tests",
  ]);
});

test("parseOptionsBlock: an options-multi fence parses as multi", () => {
  const text = "Pick any:\n```options-multi\nRun the tests\nUpdate the docs\n```";
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  assert.equal(parsed!.kind, "multi");
  assert.deepEqual(parsed!.options, ["Run the tests", "Update the docs"]);
});

test("parseOptionsBlock: blank lines inside the fence are dropped, not kept as empty options", () => {
  const text = "```options\nOption A\n\nOption B\n\n```";
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  assert.deepEqual(parsed!.options, ["Option A", "Option B"]);
});

test("parseOptionsBlock: no fence present returns null", () => {
  assert.equal(parseOptionsBlock("Just an ordinary reply, no choice here."), null);
});

test("parseOptionsBlock: an empty fence (whitespace only) returns null rather than an empty-options block", () => {
  assert.equal(parseOptionsBlock("```options\n\n   \n```"), null);
});

test("parseOptionsBlock: only the FIRST fence in a message is parsed", () => {
  const text = "```options\nA\nB\n```\nsome text\n```options\nC\nD\n```";
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  assert.deepEqual(parsed!.options, ["A", "B"]);
});

test("parseOptionsBlock: option lines are NEVER markdown-interpreted -- returned verbatim", () => {
  const text = "```options\n**bold looking** option\n`code` option\n```";
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  assert.deepEqual(parsed!.options, ["**bold looking** option", "`code` option"]);
});

test("stripOptionsBlock: removes exactly the fenced block, keeping surrounding prose", () => {
  const text = "Choose one:\n```options\nA\nB\n```\nI'll wait.";
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  const stripped = stripOptionsBlock(text, parsed!);
  assert.equal(stripped, "Choose one:\n\nI'll wait.");
});

test("stripOptionsBlock: a message that is ONLY the fence strips to empty prose", () => {
  const text = "```options\nA\nB\n```";
  const parsed = parseOptionsBlock(text);
  assert.ok(parsed);
  assert.equal(stripOptionsBlock(text, parsed!), "");
});
