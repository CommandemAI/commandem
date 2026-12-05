import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Markdown } from "./Markdown";

function render(text: string): string {
  return renderToStaticMarkup(React.createElement(Markdown, { text }));
}

test("Markdown: bold/italic/inline-code render as real elements, not raw asterisks/backticks", () => {
  const html = render("**bold** and *italic* and `code`");
  assert.match(html, /<strong>bold<\/strong>/);
  assert.match(html, /<em>italic<\/em>/);
  assert.match(html, /<code>code<\/code>/);
});

test("Markdown: a link becomes a real <a> with target=_blank/rel=noreferrer", () => {
  const html = render("see [the docs](https://example.com/docs)");
  assert.match(html, /<a href="https:\/\/example\.com\/docs"/);
  assert.match(html, /target="_blank"/);
  assert.match(html, /rel="noreferrer noopener"/);
});

test("Markdown: a fenced code block renders as <pre><code>, preserving newlines literally", () => {
  const html = render("```\nline one\nline two\n```");
  assert.match(html, /<pre class="md-code"><code>line one\nline two<\/code><\/pre>/);
});

test("Markdown: headers render at the right level", () => {
  assert.match(render("# Title"), /<h1>Title<\/h1>/);
  assert.match(render("### Subheading"), /<h3>Subheading<\/h3>/);
});

test("Markdown: a blockquote renders as <blockquote>", () => {
  assert.match(render("> quoted text"), /<blockquote>quoted text<\/blockquote>/);
});

test("Markdown: an unordered list renders as <ul><li>...", () => {
  const html = render("- first\n- second");
  assert.match(html, /<ul><li>first<\/li><li>second<\/li><\/ul>/);
});

test("Markdown: an ordered list renders as <ol><li>...", () => {
  const html = render("1. first\n2. second");
  assert.match(html, /<ol><li>first<\/li><li>second<\/li><\/ol>/);
});

test("Markdown: plain prose renders as a <p>", () => {
  assert.match(render("just a sentence"), /<p>just a sentence<\/p>/);
});

// ---- The security-relevant case this module exists to pass: an agent's
// text content is NEVER interpreted as HTML, no matter how it looks.
test("Markdown: literal angle-bracket text is escaped, never rendered as a real element (XSS safety)", () => {
  const html = render('a tool said <script>alert(1)</script> as plain text');
  assert.ok(!html.includes("<script>"), `raw <script> tag leaked into output: ${html}`);
  assert.match(html, /&lt;script&gt;/);
});

test("Markdown: an image-onerror-style payload inside inline code stays inert text", () => {
  const html = render('`<img src=x onerror=alert(1)>`');
  assert.ok(!/<img\s/.test(html), `a real <img> element was rendered from agent text: ${html}`);
  assert.match(html, /&lt;img/);
});

test("Markdown: a markdown link whose URL itself contains a quote cannot break out of the href attribute", () => {
  // React's JSX attribute serialization HTML-escapes the value; this
  // proves that holds through OUR renderer's own link construction, not
  // just in the abstract.
  const html = render('[text](https://example.com/"onmouseover="alert(1))');
  assert.ok(!html.includes('onmouseover="alert'), `attribute injection escaped the href: ${html}`);
});

test("Markdown: a table without a separator row stays a paragraph, and cells keep inline markup", () => {
  assert.doesNotMatch(render("a | b\nc | d"), /<table/);
  const html = render("| H |\n|:-:|\n| **x** |");
  assert.match(html, /<th style="text-align:center">H<\/th>/);
  assert.match(html, /<td style="text-align:center"><strong>x<\/strong><\/td>/);
});
