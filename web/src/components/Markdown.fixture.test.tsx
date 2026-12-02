import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ChatMessageBubble } from "./ChatMessageBubble";

// Shared cross-client chat formatting fixture (contract/chat-format-fixture.*).
// Rendered through ChatMessageBubble so the options block is stripped and
// shown as chips exactly as in the app.
const md = readFileSync("../contract/chat-format-fixture.md", "utf8");
const fixture = JSON.parse(readFileSync("../contract/chat-format-fixture.json", "utf8")) as {
  elements: Array<Record<string, any>>;
  forbidden_in_rendered_text: string[];
};

const html = renderToStaticMarkup(
  React.createElement(ChatMessageBubble, {
    message: { role: "assistant", text: md } as any,
    onSendOption: () => {},
  }),
);
const text = html
  .replace(/<[^>]*>/g, " ")
  .replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");

function esc(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\\/]/g, "\\$&");
}
function el(kind: string): Record<string, any> {
  const e = fixture.elements.find((x) => x.kind === kind);
  assert.ok(e, `fixture has a ${kind} element`);
  return e!;
}

test("chat format fixture: heading, emphasis, inline code, code block, link", () => {
  const h = el("heading");
  assert.match(html, new RegExp(`<h${h.level}>${esc(h.text)}</h${h.level}>`));
  assert.match(html, new RegExp(`<strong>${esc(el("bold").text)}</strong>`));
  assert.match(html, new RegExp(`<em>${esc(el("italic").text)}</em>`));
  assert.match(html, new RegExp(`<code>${esc(el("inline_code").text)}</code>`));
  assert.match(html, new RegExp(`<pre class="md-code"><code>${esc(el("code_block").text)}</code></pre>`));
  const l = el("link");
  assert.match(html, new RegExp(`<a href="${esc(l.url)}"[^>]*>${esc(l.text)}</a>`));
});

test("chat format fixture: ordered and unordered lists", () => {
  for (const [kind, tag] of [["ordered_list", "ol"], ["unordered_list", "ul"]] as const) {
    const list = el(kind);
    const m = new RegExp(`<${tag}>([\\s\\S]*?)</${tag}>`).exec(html);
    assert.ok(m, `a <${tag}> renders`);
    const items = [...m![1].matchAll(/<li>([\s\S]*?)<\/li>/g)].map((x) => x[1]);
    assert.deepEqual(items, list.items);
  }
});

test("chat format fixture: the table renders as a real <table> with header and rows", () => {
  const t = el("table");
  const tableHtml = /<table\b[\s\S]*?<\/table>/.exec(html)?.[0];
  assert.ok(tableHtml, "a real <table> renders");
  const cells = (re: RegExp, src: string) => [...src.matchAll(re)].map((x) => x[1].replace(/<[^>]*>/g, ""));
  const thead = /<thead>([\s\S]*?)<\/thead>/.exec(tableHtml!)?.[1] ?? "";
  assert.deepEqual(cells(/<th\b[^>]*>([\s\S]*?)<\/th>/g, thead), t.header);
  const tbody = /<tbody>([\s\S]*?)<\/tbody>/.exec(tableHtml!)?.[1] ?? "";
  const rows = [...tbody.matchAll(/<tr>([\s\S]*?)<\/tr>/g)].map((r) => cells(/<td\b[^>]*>([\s\S]*?)<\/td>/g, r[1]));
  assert.deepEqual(rows, t.rows);
});

test("chat format fixture: options block renders as chips and no markup leaks", () => {
  const o = el("options");
  for (const item of o.items) assert.ok(text.includes(item), `option chip "${item}" renders`);
  assert.doesNotMatch(html, /```|options-multi/);
  for (const bad of fixture.forbidden_in_rendered_text) {
    assert.ok(!text.includes(bad), `forbidden text ${JSON.stringify(bad)} must not appear in rendered text`);
  }
});
