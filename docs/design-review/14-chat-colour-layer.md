# Design review 14: chat colour and visual-interest layer (spec, not built)
Addendum to 11. Paths are under `menubar/Sources/CommandemMenuBar/` on main at f30ffea7f. Nothing here was built or rendered.
Grades: PROVEN = read in code or computed; INFERRED = follows from code, not run; UNKNOWN = not checked.
Trigger: owner, verbatim: "chat is super boring with its current mostly monochrome text." The look in 11 was written by a
snapshot harness; prefs are reported reset to Blue / System / 14 (no stored chat-look keys found; consistent, not proof).

## 0. What the document draws today (PROVEN), and why it reads as monochrome
| Element | Today | Where |
|---|---|---|
| Body, headings, bold, tables | all `labelColor`; headings 22/19/17/15 bold | ChatTranscriptDoc.swift:961-981, 1273-1283; MarkdownText.swift:772-781 |
| Sender | grey dot for the agent, bubble-colour dot for You; agent name `labelColor`, You accent | :614, :654-664 |
| Timestamp | `tertiaryLabelColor` (2.3:1 dark, 1.9:1 light: fails) | :671 |
| Tool row | `⚙ Name  file  ▾  ✓` in 10pt mono `secondaryLabelColor`; whole row red on a real failure | :445-470 |
| Folded steps | `⚙ 6 steps · Bash ×6 · 1 failed`; the WHOLE label turns red if anything failed | :2262-2277, :2330-2336 |
| List marker, quote text, quote bar | secondary; bar is secondary at 0.45 | :995, :1010, :3179 |
| Code card | grey 0.13 fill, 3pt accent stripe, language label, Copy chip, syntax colour | :1101-1108, :3126-3131 |
| Inline code | mono, grey 0.12 fill, label ink | :276-279 |
| Links, options, copy chip | `linkColor`; accent outline chips; accent pill | :283-289, :3153-3158, :1086 |
| Operator note | avatar ATTACHMENT with a role-colour ring; title label / accent / link | OperatorNoteCard.swift:176-186; OperatorNoteIdentity.swift:309 |

So colour exists only in code cards, links and option chips; a long answer of prose, headings, lists, tables and folded
tool lines is one ink. Five defects found while reading, which the layer must fix or inherit:
1. **Syntax colours ignore the theme.** `SyntaxHighlight` has two hard-coded palettes (SyntaxHighlight.swift:59-73).
   `ThemeStore.current?.syntax` is read only by the source editor (CommandemSourceEditor.swift:239), so an imported
   VS Code theme does not colour chat code. PROVEN by grep.
2. **Light syntax colours fail AA** on white: string 4.32, number 4.35, type 4.43 (computed), and lower on the grey card.
3. **Fragment cache is not keyed by appearance or theme.** `fragmentKey` (:313-337) has no dark/light or theme term, but the
   fragment bakes a dark-or-light palette at build time (:1101). I found no code that clears `fragCache`. INFERRED: after a
   light/dark or theme switch, cached code blocks keep the old palette. Not reproduced.
4. **Headings ignore chat zoom.** `headingSize(level, scale: 1)` is called with a fixed 1 (:971), so at 120% body the
   headings do not grow. PROVEN in code.
5. **No per-message sender.** `ChatMessage` has no agent or role field (CommandemChat.swift:2027-2070); the document gets ONE
   `style.agentName` from the pane (CommandemChatPane.swift:1690). A session that switched agents paints every old turn as
   the current agent. Role exists only on operator notes. Sender colour below is therefore per SESSION until that field exists.

## 1. Semantic colour system
One new file, `ChatTranscriptPalette.swift`: `enum TranscriptPalette` with one static accessor per token returning an
`NSColor(name:dynamicProvider:)` (resolves at DRAW time, so appearance flips need no cache key) plus a `Color` twin for the
tail. Every chromatic token passes through one pure function, `legible(_ c, on bg, min 4.6)`, which walks HLS lightness until
the ratio holds. This is what lets ANY accent, theme import or palette style stay AA without a hand table per theme.
Inputs: accent = `ThemePrefs` accent or `ThemeStore.current.accent`; status = `StatusPalette` (already theme- and
colour-blind-aware, AppTheme.swift:188-217); syntax = `ThemeStore.current.syntax` else today's defaults; tool families =
theme `ansi[4]`, `ansi[3]`, `ansi[5]` else the built-in ANSI values (internal/theme/builtins.go).
### What gets colour, and why
| Thing | Treatment | Why |
|---|---|---|
| Sender: You | header dot + name in `you`; user block tint/stripe from 11 | one hue means "mine" everywhere (links and chips share it) |
| Sender: agent | header dot + name in `agent.<id>`; rail (section 2) | who spoke, at scroll speed. Base hues exist: UsageDashboard.swift:22-30 |
| Role | ring on the avatar only (as operator notes do); role name in `role.<id>` in the header when a role is known | role is rarer than sender; a second body-level hue would compete |
| Headings | label ink, real scale (section 2); H1/H2 in `heading` at Vivid only | structure should come from size first |
| List marker | `you` (accent) at Balanced; today secondary (:995) | a cheap vertical rhythm of small dots/numbers |
| Blockquote | bar `you` at 0.55; text `meta` (fixes light 3.95 fail) | :1010, :3179 |
| Inline code | fill kept; ink `code.ink` (label mixed 35% toward accent) at Vivid, label otherwise | subtle, never a new hue |
| Code blocks | `syn.*` from the active theme through `legible` against the CARD fill | defects 1-2 |
| Tool row | 1-glyph family mark in `tool.look/change/act`; verb in label semibold; target in `meta`; outcome mark in `good`/`bad`/`info` | see below |
| Diffs | `+` lines `diff.add`, `-` lines `diff.del`, `@@` `meta`; file line as a pill | see below |
| Status words | `good` / `bad` / `warn` foreground on a strict match | see below |
| Numbers, paths, commands | Vivid only: `syn.number` for number+unit, mono + `code.ink` for paths | noisiest detector; off by default |
| Question / decision | callout band: `you` tint 0.08 + 3pt bar (new `BlockDecoration.Kind.callout`) | the one place the owner must look |
| Links; options chips | `link`; unchanged accent outline (:3153-3158) | exist, already the strongest affordances |
| Bold, italic; timestamps, metadata | no colour ever; `meta` | emphasis is typographic; metadata quiet but readable |
**Tool families, three hues not seven.** Look = Read, Grep, Glob, WebFetch, WebSearch (glyph `◇`, verb "Read"/"Searched"/
"Fetched"). Change = Edit, Write, MultiEdit, NotebookEdit (`✎`, "Edited"/"Wrote"). Act = Bash, Task and anything spawning
(`❯`, "Ran"/"Started"). Unknown names keep `⚙` and the raw name in `meta`. States: running `…` in `info`; ok `✓` in `good`;
real failure `✕` in `bad` with ONLY the mark and verb red; neutral exit stays `meta` "exit N" (existing rule, :429-436).
Change at :449-470: split `toolRun` into four runs with four colours; font stays 10pt mono. The mapping table covers
Claude tool names only. Codex, Gemini and local tool names were not read (UNKNOWN); they fall to `⚙` until added.
**Diffs.** `SyntaxHighlight` has no `diff` language (PROVEN by grep). Add a line-prefix colouriser in `appendMarkdown`
`.code` (:1101-1108) for `diff`/`patch`, and for an expanded Edit result (:470+): foreground only at Balanced; at Vivid add
a per-line band (`diff.add`/`diff.del` at 0.12) drawn in pass 2. The `+++ b/path` line becomes a pill: port
`DocDecor.pillAttr` drawing (DecoratedDoc.swift:50-68, :232) into `BubbleLayoutManager` as `BlockDecoration.Kind.pill`,
hugged with `bubblePath` like `.option`. Never `.backgroundColor` (the fragment-fill hazard, :2960-2975).
**Status words.** One compiled regex, prose and table cells only, never code. Match (a) the glyphs ✓ ✔ ✅ ✗ ✕ ❌ ⚠;
(b) upper-case `PASS|PASSED|FAIL|FAILED|ERROR|WARNING|BLOCKED|DONE|TODO|OK|SKIPPED` anywhere; (c) the lower/title-case
forms ONLY as the first word of a list item, a whole table cell, or directly after `:` at line end ("Tests: passed").
"error" in the middle of a sentence stays ink. Foreground only, no weight change. This is a heuristic: per the project's
"scored evals, not vibes" rule it needs a labelled corpus (real transcripts) with a precision floor before it is on by default.
**Callouts.** Deterministic triggers only at Calm/Balanced: the paragraph directly before an `options` fence (:1021);
`ChatTierRouting.escalationQuestion` (:700); an AskUserQuestion tool row (:428); GitHub alert quotes `> [!NOTE]`,
`[!WARNING]`, `[!IMPORTANT]`. The "last paragraph ends with ?" heuristic is Vivid only until scored.
### Token table (default dark pane #232428 as assumed in 11, and white). Ratio = token on pane, after `legible`.
The dark column was solved against the WORSE case #323232 (windowBackground), so real ratios are these or higher.
| Token | Source | Dark | ratio | Light | ratio |
|---|---|---|---|---|---|
| ink | labelColor | white .85 | 11.5 | black .85 | 15.1 |
| meta | secondaryLabel dark; label .62 light | white .55 | 5.7 | black .62 | 6.2 |
| you / link (Blue accent) | accent 0A84FF | 42A0FF | 5.7 | 0072E5 | 4.6 |
| agent.claude | 3987E5 | 62A0EA | 5.7 | 1C72D9 | 4.7 |
| agent.codex | D95926 | E3845E | 5.7 | C35022 | 4.7 |
| agent.gemini | 199E70 | 1CB07C | 5.6 | 15845D | 4.7 |
| agent.other | 898781 | 9D9B96 | 5.6 | 77756F | 4.6 |
| role.orchestrator / developer | FFC554 / FF8A3D | same | 9.9 / 6.6 | A06A00 / C74F00 | 4.6 / 4.6 |
| role.debugger / reviewer | FF4B6E / 47D6A0 | FF6A87 / same | 5.7 / 8.4 | E9002D / 1D815B | 4.7 / 4.8 |
| role.planner / tester | 4DA3FF / B8E636 | same | 5.9 / 10.6 | 006FE6 / 617E10 | 4.8 / 4.7 |
| good, diff.add | StatusPalette.good 30D158 | same | 7.7 | 1D8336 | 4.8 |
| bad, diff.del | StatusPalette.bad FF453A | FF6C63 | 5.6 | E70D00 | 4.7 |
| warn | StatusPalette.warn FF9F0A | same | 7.5 | A36300 | 4.8 |
| info (running) | StatusPalette.info | 42A0FF | 5.7 | 0072E5 | 4.6 |
| colour-blind good / bad | 0072B2 / D55E00 | 00A3FF / FF7304 | 5.7 / 5.7 | 0072B2 / BB5300 | 5.2 / 4.8 |
| colour-blind warn / info | E69F00 / 56B4E9 | same / same | 6.9 / 6.7 | 996A00 / 177AB2 | 4.8 / 4.7 |
| syn.keyword / string | C78FED / 8FD47D (dark set) | same | 6.3 / 8.8 | 8C33BF / 248424 | 6.3 / 4.8 |
| syn.number / type | D9A654 / 66C7C7 | same | 7.0 / 7.8 | AA6119 / 198181 | 4.7 / 4.7 |
| tool.look / change / act | ansi blue 6EA8FE / yellow E7C75F / magenta D782FF | via `legible` | not computed | via `legible` | not computed |
| callout fill | you at 0.08 | ink on it | 10.6 | ink on it | 13.9 |
| status tint fills 0.12 (Vivid bands) | good / bad / warn | ink on it | 9.4 / 10.3 / 9.4 | ink on it | 13.3 / 13.0 / 13.3 |

Raw values that FAIL and must never be used as text: systemBlue dark 4.25; systemGreen light 2.22; systemOrange light 2.20;
every raw role tint on white (1.5 to 3.2); UsagePalette codex 3.99 dark / 3.20 light, gemini 2.82 light. The colour-blind
palette has good == info in dark after adjustment (both blue family): state must also carry a glyph (✓ … ✕), which it does.
On Paper (#F7F5EF) the light values need about one more lightness step (computed: e.g. good 1C7F35); `legible` does that
because it takes the real background. Under an imported theme, bg comes from `ThemeStore.current.surfaces.base`.

## 2. Visual rhythm beyond colour
All of these are paragraph attributes or paths in `drawBackground`. None adds a view.
1. **Turn separator.** Not a line. `headerPara.before` 20 on a sender change, 8 grouped (11 already proposes this at :649).
   A hairline (`separatorColor`, 1px, inset to the measure) is drawn only above a USER turn, i.e. once per exchange.
2. **Sender rail.** In pass 1 (:3082-3097) the bubble path is already computed for every message, including agents whose
   fill is `.clear` (:725). Draw a 3pt rounded bar at `path.bounds.minX - 8`, full bubble height, in the sender token, alpha
   0.9 for You and 0.55 for the agent. Zero extra enumeration. Tool rows and folded-step lines carry no `bubbleAttr`, so the
   rail breaks at tool activity, which is the rhythm: bar, dots, bar. Add `rail: NSColor?` to `BubbleDecoration` (:2880-2900).
3. **Folded steps summary.** Replace `⚙ 6 steps · Bash ×6 · 1 failed` (:2330-2336) with family counts in plain words:
   `◇ Read 4 files · ✎ Edited 2 · ❯ Ran 3 commands · ✕ 1 failed ▾`. Each glyph in its family token, words in `meta`,
   only the "1 failed" segment in `bad`. Change `toolRunLine` (:2262-2277) to take `[(text, colour)]` instead of one
   `failed: Bool` that reddens the whole label. Keep the saved-steps variant's wording (:2281-2301), recolour only.
4. **Headings.** Pass the real zoom: `headingSize(level, scale: style.bodySize / 14)` (:971). H1 22 bold with a 1px rule
   under (the underline-on-blank-line trick the table already uses, :1274-1281); H2 19 semibold; H3 17 semibold;
   H4+ 15 semibold in `meta`. `before` 18 / 14 / 10, `spacing` 4 (:977).
5. **Tables.** `tableDoc` already draws tab-stop columns, a bold header and a rule (:1190-1290; I read the colour lines,
   not the whole function). Add: header row in `meta` semibold with a neutral 0.06 band (new block kind, band = the header
   line only); status words coloured in cells; zebra bands (neutral 0.04) at Vivid only.
6. **Final answer vs working notes.** A turn is user → ... → next user. The LAST assistant message of a finished turn is
   the answer; earlier assistant messages between tool runs are notes. Treatment: notes keep ink but get a half-alpha rail
   and no header (they are grouped already); the answer gets the full rail and a header suffix in `meta`,
   "· answer · 9 steps", built from the same run counts as item 3. The body never changes, so nothing repaints at settle
   except one header run. Needs a `turnOpen` input so the in-flight last message is not labelled early. INFERRED buildable
   from message order; I did not verify a non-hot "turn finished" signal exists.
7. **Mascot and emoji.** The role robot appears only in the header avatar slot, 16pt, with its role ring, and only at
   Vivid. Precedent: the operator-note attachment (OperatorNoteCard.swift:176-181). Risk: an attachment in a
   `sizeThatFits`-measured document was CONVICTED of a height-collapse bug in the roadmap (DecoratedDoc.swift:71-80), and
   the transcript also has `sizeThatFits` (:4703). So Calm and Balanced use the coloured dot glyph (:654-659), not an
   attachment. No emoji is added by the renderer anywhere; agent-written emoji pass through.

## 3. With each variant in 11, and the default
| | Page (A) | Conversation (B) | Console (C) |
|---|---|---|---|
| Sender | rail in the left margin + coloured header | bubble tint carries You; agent header dot/name coloured; NO rail (a rail beside a bubble is two systems) | rail = the 3pt stripe C already has, for both speakers |
| Agent fill | none | grey 0.14 stays neutral; never agent-tinted (ink on a tinted bubble plus status colours inside it is the noisy case) | none |
| Callout, code, diff bands | full measure | clipped to the bubble band (`bandLead`/`bandTrail`, :2917-2925) | full measure |
| Headings | full scale | capped at H2 size inside a bubble (a 22pt heading in a bubble looks like a poster) | weight only: mono has one size, so H1 bold + rule, H2 bold, H3 `meta` bold |
| Status words, tool families | on | on | on, and it is where they look most at home |
**Recommended default: Page + Balanced.** (1) The content is long answers with headings, tables, code and tool steps,
which is a document, and Page is the only variant with a margin for the rail. (2) With no fills, every coloured run sits
on the pane background, so the token table holds without a second ink-on-bubble matrix. (3) Each hue has one job instead
of competing with bubble colour. Runner-up: Conversation + Calm. This predicts taste; it is not evidence, and the owner
picks from section 8. 11 said code defaults would not reach the owner; if the reset is real, a changed default now does.

## 4. Three levels: Calm, Balanced, Vivid
One pref, `commandem.chatColourLevel` (`calm|balanced|vivid`), read into `Style.colour` so it rides `fragmentKey` (:317) and
`docKey` (:2836). Settings label: "Colour in chat".
| Token group | Calm | Balanced | Vivid |
|---|---|---|---|
| Sender header dot + name; `meta` fix; link; options | on | on | on |
| Syntax in code (theme-aware, AA) | on | on | on |
| Tool outcome mark (✓ good, ✕ bad, … info) | on | on | on |
| Callout on deterministic triggers | on | on | on |
| Sender rail; exchange hairline | off | on | on |
| Tool family glyph hues; coloured step summary | off | on | on |
| Status words | off | on (after the corpus gate) | on |
| Diff foreground; file pill | off | on | on |
| Accent list markers and quote bar; table header band | off | on | on |
| Answer header suffix | off | on | on |
| Heading accent ink (H1/H2); inline-code tinted ink | off | off | on |
| Numbers and paths; "?" callout heuristic | off | off | on |
| Diff line bands; zebra tables | off | off | on |
| Role robot avatar in headers | off | off | on |
Calm is today plus identity and fixes; Balanced is the proposed default; Vivid is everything that passed contrast.

## 5. What must NOT get colour, and the rules
1. Body prose is never coloured: not bold, not italic, not "important" paragraphs. Metadata is always `meta`.
2. Red (`bad`) means failure and deletion only. Never a role, never an agent, never emphasis. The debugger role tint is
   pink-red (FF4B6E): keep it on the avatar ring and header only, never in the body or rail of a failing step.
3. Text-hue budget per screenful, outside code cards: sender (you), sender (agent), plus status hues only where a status
   occurs. Tool family hues are confined to one glyph each. Syntax hues are confined to code cards. If a fixture screen
   shows more than 5 distinct hues outside code, the level is wrong, not the fixture.
4. No colour without a second channel: state has a glyph, sender has a name, diff has `+`/`-`, callout has a bar.
5. No coloured fills behind running text except inline code (existing) and callouts at 0.08. Nothing above 0.16.
6. No gradients, shadows or animation on any of it (the shadow rule at :2946-2949 stands).
7. Every token goes through `legible`. A raw `NSColor.system*` used as text in the transcript is a review failure; add a
   repo scanner test like `AgentCopyGuardTests` for `ChatTranscriptDoc.swift` and `ChatTranscriptViews.swift`.

## 6. Streaming: the tail must match the document
Today (PROVEN): the newest 6 messages are SwiftUI rows (ChatTranscriptViews.swift:1418-1425) and the live text is
`ChatStreamingBubble` (StreamingTail.swift:33-41). They render through `MarkdownText` (SwiftUI) with their own colours.
| | Document needs | Tail needs |
|---|---|---|
| Tokens | `TranscriptPalette` NSColors in every site listed in section 0 | the `Color` twins: sender label (:645), tool row icon `gearshape.2` secondary (:471-472), file link (:491), list marker and quote (MarkdownText.swift:155-164) |
| Tool row | four coloured runs (:449-470) | same family glyph + verb + mark as `Text` runs in the existing row; no new views |
| Status words, diff lines | applied in `resolveInline` / `.code` | the SAME pure function, `TranscriptTint.runs(in:) -> [(NSRange, Token)]`, applied to the `AttributedString` in `inlineMarkdown` (:1022) and `CodeBlockView.codeBody` (:703) |
| Syntax | palette injected | shares `SyntaxHighlight`, so it follows for free once the palette is injected |
| Rail | drawn bar | one leading `Rectangle` overlay per row (six rows; within the existing budget) |
| Headings, tables | section 2 values | `headingSize` already shared; `TableBlockView` (:247) needs the header band |
Streaming rules: (a) a painted token never changes colour, except on the trailing unfinished line; so run `TranscriptTint`
only on completed paragraphs and cache by paragraph hash; (b) callouts and the answer suffix are header chrome added at
settle, so the body does not jump; (c) nothing in the streaming leaf may read a new hot property (RenderStormGuardTests).
How `MarkdownText` paints an unterminated fence mid-stream was not read (UNKNOWN). 11's cheaper route still applies: set
`liveTailCount` to 1 and probe. Add 11's both-renderers parity test with colour assertions (sender, tool mark, one status
word), and see it fail first.

## 7. Performance
- **Free at scroll time:** `.foregroundColor`, font, paragraph style. They are baked into the cached fragment (2,000
  entries, :300-357) and cost nothing per frame. Dynamic NSColors resolve at draw.
- **Paint only, viewport-bounded:** rail (reuses the pass-1 path), callout band, header band, hairline, pill. Diff line
  bands and zebra rows enumerate line fragments of the visible range: Vivid only, and probe them.
- **Build time, must be bounded:** status-word regex runs once per prose block at fragment build. Bound it: skip a block
  over 12,000 chars and stop at 60 matches per message. Folded messages only build the preview (6000-char fold,
  ChatTranscriptViews.swift:204), so the common case is small; an expanded message can reach the 48KB display cap
  (MarkdownText.swift:833), which is why the bound is needed.
- **Syntax highlighting** is already cached (500 entries; blocks over 32,768 chars are highlighted uncached,
  SyntaxHighlight.swift:23-35). Add the palette identity to `CacheKey` (:241). No change in cost.
- **Cache keys:** add `style.colour`, `StatusPalette.style`, the theme revision and the accent to `fragmentKey`. Colours
  that are dynamic need no appearance term; the baked syntax palette does (defect 3). Test: flip appearance and theme on a
  long fixture and assert a code block's colour changed. See it fail on today's code first.
- **Avoid:** attachments below Vivid (2.7); `.backgroundColor` for new fills; measurement beyond `bodyBuf.size()` (:709).
- **Probe:** `AppKitTranscriptProbeTests` matched-scroll, Balanced and Vivid against today, 5 interleaved reps, quiet
  machine; cold-cache document build time on a 60-message fixture with and without the tint pass; `make soak` three times.

## 8. Snapshot set for the owner
One fixture, "long exchange", at least 14 messages so both renderers appear: user question; agent note; folded run
(4 reads, 2 edits, 3 commands, 1 real failure, 1 neutral exit); one expanded failed tool row; a `diff` fence with a file
line; a 5-column table with status cells; a 30-line Go fence and a one-line shell fence; H1/H2/H3, a nested list, a
quote, inline code, a link; a final answer; an `options` block preceded by a question; one operator note with a role.
- Matrix: variant (page, conversation, console) x level (calm, balanced, vivid) x theme (dark, light) = 18 frames at 1100
  wide. Names `35-colour-<variant>-<level>-<theme>`.
- Plus 6: Page + Balanced under Midnight, Paper, one imported VS Code theme, colour-blind-safe dark and light, and
  High Contrast dark. Plus 2 baselines: today's default, dark and light. Total 26.
- Plus 2 seam frames: Page + Balanced with `COMMANDEM_LIVE_TAIL=0` and `=6`, to show the tail matches.
- Each frame logs its measured pane background and worst text ratio, replacing section 1's computed numbers. Snapshots
  must not write real prefs (use `TestPrefsOverride`), given how this review started. After the pick: `make live-snapshots`.

## Not verified
- Nothing was rendered. All ratios use Apple's published hexes, the 0.85 / 0.55 label alphas and 11's eyeballed #232428.
- Tool family tokens were not computed (they depend on the theme's ANSI values); the light ANSI set was not read.
- Whether a chat tab has a role (I found one only on operator notes), and whether a per-message agent can be recovered.
- Whether `fragCache` staleness on appearance change is visible in practice (defect 3 is from reading, not a repro).
- Codex / Gemini / local tool names; the full body of `tableDoc`; `ChatHistoryDocument.fragment`; the thinking rows.
- Whether the attachment height bug applies to the chat document (the operator-note avatar already ships there): a probe
  item, not a finding. Status-word and "?"-callout precision: no corpus exists yet.
- That the owner's prefs are actually reset, and which theme the owner runs (I did not read `.active`).
