import React from "react";

// Hand-rolled, allowlist markdown-to-React renderer (docs/design-web-client.md
// section 4.5). This is XSS-safe BY CONSTRUCTION, not by sanitization: it
// never calls `innerHTML` or `dangerouslySetInnerHTML`, so there is no
// HTML-string-parsing step for untrusted agent output to escape from --
// every element below is built via React.createElement (JSX), the same
// structural guarantee `AttributedString(markdown:)` gives the iOS client
// without touching a WKWebView. Covers the subset agents actually produce
// (bold/italic/inline-code/fenced-code/links/lists/headers/blockquote);
// no raw HTML passthrough exists anywhere in this module, so there is no
// code path that could ever render a `<script>` tag an agent emits as an
// attack.

let keyCounter = 0;
function nextKey(): string {
  keyCounter += 1;
  return `md-${keyCounter}`;
}

/** Inline parse: bold/italic/inline-code/links within one line of text.
 * Processed left-to-right with one regex pass per inline construct,
 * recursing into the unmatched remainder -- deliberately simple (no
 * nested-emphasis backtracking) because agent replies don't rely on that. */
function renderInline(text: string): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  let rest = text;
  // Order matters: inline code first (so `**not bold**` inside backticks
  // isn't touched by the bold pass), then links, then bold, then italic.
  const patterns: Array<{ re: RegExp; render: (m: RegExpExecArray) => React.ReactNode }> = [
    { re: /`([^`]+)`/, render: (m) => <code key={nextKey()}>{m[1]}</code> },
    {
      re: /\[([^\]]+)\]\(([^)\s]+)\)/,
      render: (m) => (
        <a key={nextKey()} href={m[2]} target="_blank" rel="noreferrer noopener">
          {m[1]}
        </a>
      ),
    },
    { re: /\*\*([^*]+)\*\*/, render: (m) => <strong key={nextKey()}>{m[1]}</strong> },
    { re: /(?:\*([^*]+)\*|_([^_]+)_)/, render: (m) => <em key={nextKey()}>{m[1] ?? m[2]}</em> },
  ];
  while (rest.length > 0) {
    let earliest: { index: number; length: number; node: React.ReactNode } | null = null;
    for (const { re, render } of patterns) {
      const m = re.exec(rest);
      if (m && m.index !== undefined && (!earliest || m.index < earliest.index)) {
        earliest = { index: m.index, length: m[0].length, node: render(m) };
      }
    }
    if (!earliest) {
      out.push(rest);
      break;
    }
    if (earliest.index > 0) out.push(rest.slice(0, earliest.index));
    out.push(earliest.node);
    rest = rest.slice(earliest.index + earliest.length);
  }
  return out;
}

interface Block {
  kind: "code" | "header" | "blockquote" | "ul" | "ol" | "paragraph";
  text: string; // raw text (code) or joined lines (paragraph/blockquote)
  lines?: string[]; // list items
  level?: number; // header level
  lang?: string; // fenced code language (display only, no highlighting)
}

function splitBlocks(source: string): Block[] {
  const lines = source.replace(/\r\n/g, "\n").split("\n");
  const blocks: Block[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (line.trim() === "") {
      i++;
      continue;
    }
    const fence = /^```(\w*)\s*$/.exec(line);
    if (fence) {
      const lang = fence[1];
      const body: string[] = [];
      i++;
      while (i < lines.length && !/^```\s*$/.test(lines[i])) {
        body.push(lines[i]);
        i++;
      }
      i++; // consume closing fence (or EOF)
      blocks.push({ kind: "code", text: body.join("\n"), lang });
      continue;
    }
    const header = /^(#{1,6})\s+(.*)$/.exec(line);
    if (header) {
      blocks.push({ kind: "header", text: header[2], level: header[1].length });
      i++;
      continue;
    }
    if (/^>\s?/.test(line)) {
      const body: string[] = [];
      while (i < lines.length && /^>\s?/.test(lines[i])) {
        body.push(lines[i].replace(/^>\s?/, ""));
        i++;
      }
      blocks.push({ kind: "blockquote", text: body.join("\n") });
      continue;
    }
    if (/^[-*]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^[-*]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^[-*]\s+/, ""));
        i++;
      }
      blocks.push({ kind: "ul", text: "", lines: items });
      continue;
    }
    if (/^\d+[.)]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\d+[.)]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\d+[.)]\s+/, ""));
        i++;
      }
      blocks.push({ kind: "ol", text: "", lines: items });
      continue;
    }
    const paraLines: string[] = [];
    while (i < lines.length && lines[i].trim() !== "" && !/^```|^#{1,6}\s|^>\s?|^[-*]\s+|^\d+[.)]\s+/.test(lines[i])) {
      paraLines.push(lines[i]);
      i++;
    }
    blocks.push({ kind: "paragraph", text: paraLines.join(" ") });
  }
  return blocks;
}

/** Renders `text` as a sequence of React elements. Never touches
 * innerHTML; a fold/cap on the CALLER's side (see ChatMessageBubble's
 * contentFoldThreshold) bounds how much text ever reaches this -- a read
 * cap is not a render cap, but at chat-message scale (not a multi-MB
 * document) this hand-rolled parser's cost is negligible either way. */
export function Markdown(props: { text: string }): React.ReactElement {
  const blocks = splitBlocks(props.text);
  return (
    <>
      {blocks.map((b) => {
        const key = nextKey();
        switch (b.kind) {
          case "code":
            return (
              <pre key={key} className="md-code">
                <code>{b.text}</code>
              </pre>
            );
          case "header": {
            const Tag = `h${Math.min(b.level ?? 1, 6)}` as keyof React.JSX.IntrinsicElements;
            return <Tag key={key}>{renderInline(b.text)}</Tag>;
          }
          case "blockquote":
            return <blockquote key={key}>{renderInline(b.text)}</blockquote>;
          case "ul":
            return (
              <ul key={key}>
                {(b.lines ?? []).map((item) => (
                  <li key={nextKey()}>{renderInline(item)}</li>
                ))}
              </ul>
            );
          case "ol":
            return (
              <ol key={key}>
                {(b.lines ?? []).map((item) => (
                  <li key={nextKey()}>{renderInline(item)}</li>
                ))}
              </ol>
            );
          case "paragraph":
          default:
            return <p key={key}>{renderInline(b.text)}</p>;
        }
      })}
    </>
  );
}
