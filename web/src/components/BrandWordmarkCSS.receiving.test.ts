import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import path from "node:path";
import { test } from "node:test";

function stylesheet(): string {
  const root = process.cwd().endsWith(path.sep + "web") ? process.cwd() : path.join(process.cwd(), "web");
  return readFileSync(path.join(root, "src/styles/index.css"), "utf8");
}
// Deliberately finite source rule/declaration receiver, not a general CSS parser.
function finiteRule(input: string, selector: string): Map<string, string> {
  const css = input.replace(/\/\*[\s\S]*?\*\//g, "");
  // Match independent brace-free declaration blocks so adjacent duplicate
  // selectors cannot hide behind a previous regex match's consumed brace.
  const found = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((match) => match[1].trim() === selector);
  assert.equal(found.length, 1, `WORDMARK_CSS_BINDING: exactly one actual ${selector} rule required`);
  const values = new Map<string, string>();
  for (const raw of found[0][2].split(";")) {
    if (!raw.trim()) continue;
    const colon = raw.indexOf(":");
    assert.ok(colon > 0, "WORDMARK_CSS_BINDING: malformed declaration");
    const name = raw.slice(0, colon).trim();
    assert.ok(!values.has(name), `WORDMARK_CSS_BINDING: duplicate ${name}`);
    values.set(name, raw.slice(colon + 1).trim().replace(/\s+/g, ""));
  }
  return values;
}
function rule(selector: string): Map<string, string> { return finiteRule(stylesheet(), selector); }
test("actual wordmark wrapper binds primary ink and inherits typography without wrapping", () => {
  const wrapper = rule(".brand-wordmark");
  assert.equal(wrapper.get("color"), "var(--cmd-fg)", "WORDMARK_CSS_BINDING: prefix must use primary ink");
  assert.equal(wrapper.get("font"), "inherit");
  assert.equal(wrapper.get("white-space"), "nowrap");
  for (const name of ["font-family", "font-size", "font-weight", "line-height"]) assert.ok(!wrapper.has(name), name);
});
test("actual suffix binds accent and never overrides inherited size or family", () => {
  const suffix = rule(".wordmark-suffix");
  assert.equal(suffix.get("color"), "var(--cmd-accent)", "WORDMARK_CSS_BINDING: suffix must use existing accent token");
  for (const name of ["font", "font-family", "font-size", "font-weight", "line-height"]) assert.ok(!suffix.has(name), name);
});
test("finite rule admission detects adjacent duplicate selectors and missing bindings", () => {
  assert.equal(finiteRule(".wordmark-suffix{color:var(--cmd-accent)}", ".wordmark-suffix").get("color"), "var(--cmd-accent)");
  assert.throws(() => finiteRule(".wordmark-suffix{color:red}.wordmark-suffix{color:blue}", ".wordmark-suffix"));
  assert.throws(() => finiteRule(".brand-wordmark{font:inherit}", ".wordmark-suffix"));
});
