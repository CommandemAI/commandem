// Parses the ` ```options ` / ` ```options-multi ` fenced blocks the
// CLAUDE.md standing directive ("Make the options machine-readable so the
// app can render them as chips") requires every agent reply to emit when
// offering the user a choice. The Mac menubar already honors this
// (ChatTierRouting.swift's optionBlocks); the web client is the SECOND
// client to (docs/design-web-client.md section 2.6), closing a gap iOS
// also still has.
//
// Parsing mirrors the menubar's logic: scan for a fenced code block whose
// info string is exactly "options" or "options-multi"; one option per
// line, blank lines dropped, each line trimmed verbatim (never
// markdown-interpreted -- the directive's "selectable options... never
// prose questions" intent means an option is sent exactly as written, not
// re-rendered as rich text).

export interface ParsedOptions {
  kind: "single" | "multi";
  options: string[];
  /** The index range [start, end) of the matched fence in the ORIGINAL
   * text, so a caller can render the prose before/after it unchanged and
   * substitute the fence itself with interactive chips. */
  start: number;
  end: number;
}

const FENCE_RE = /```(options-multi|options)\n([\s\S]*?)```/;

/** Finds the FIRST options/options-multi fence in `text`, or null if none.
 * Only one fence is parsed per message -- "a real choice" per the
 * directive is a single decision point; a second fence in the same
 * message (not something the directive asks for) is left as literal text
 * rather than guessed at. */
export function parseOptionsBlock(text: string): ParsedOptions | null {
  const match = FENCE_RE.exec(text);
  if (!match || match.index === undefined) return null;
  const kind = match[1] === "options-multi" ? "multi" : "single";
  const options = match[2]
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
  if (options.length === 0) return null;
  return { kind, options, start: match.index, end: match.index + match[0].length };
}

/** `text` with the matched fence's bytes removed (surrounding whitespace
 * collapsed to a single blank line), for rendering the prose that
 * introduced the choice without also rendering the raw fence markup. */
export function stripOptionsBlock(text: string, parsed: ParsedOptions): string {
  return (text.slice(0, parsed.start) + text.slice(parsed.end)).replace(/\n{3,}/g, "\n\n").trim();
}
