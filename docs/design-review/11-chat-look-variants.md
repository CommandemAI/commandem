# Design review 11: chat transcript look variants (spec, not built)

Paths are under `menubar/Sources/CommandemMenuBar/` on main at f30ffea7f. Nothing here was built or rendered.
Grades: PROVEN = read in code, a capture or stored defaults; INFERRED = follows from code, not rendered; UNKNOWN = not checked.
Contrast uses WCAG 2.x relative luminance with Apple's published system colours, label alphas (0.85 / 0.55 / 0.25 dark;
0.85 / 0.50 / 0.26 light) and an ASSUMED pane background of #232428 dark (eyeballed from the capture) and #FFFFFF light.
Re-measure against real pixels before quoting any ratio.

## 1. Diagnosis

### 1a. The reviewed captures show the owner's Custom look, not a default (PROVEN)
`defaults read CommandemMenuBar` on this machine holds `chatBubbleColor=Green`, `chatFontDesign=Monospaced`,
`chatBubbleRadius=0`, `longUserBubbleStyle=document`, `chatFontSize=100`. Code defaults are Blue / System / 14 / block
(ChatStylePreset.swift:27-38; ChatPrefs.swift:255, 323-326). That set matches no preset (`vsCode` is colour None,
ChatStylePreset.swift:61-65), so Settings shows "Custom". LiveSnapshot runs on real prefs, so every /tmp/persona-live chat
frame inherits it. UNKNOWN: whether the owner chose these or a probe or test wrote them (a test once wrote real settings).
Ask before treating monospace as a preference.

### 1b. Every reviewed frame shows the SwiftUI tail, not the TextKit document (PROVEN in code, INFERRED per frame)
The newest 6 messages are SwiftUI `ChatMessageRow`s; only older ones are in the document (ChatTranscriptViews.swift:1418-1425,
1725-1733). The two renderers disagree today:

| | SwiftUI tail (what was reviewed) | TextKit document |
|---|---|---|
| Agent bubble | grey 0.22 fill (ChatTranscriptViews.swift:684) | none, fill `.clear` (ChatTranscriptDoc.swift:725, 3327) |
| Max width | fixed 560 (ChatTranscriptViews.swift:194, 709) | min(840, 78% of pane) (ChatTranscriptDoc.swift:4746-4748) |
| Sender label | 11pt semibold (:644) | bodySize-2 = 12pt semibold (ChatTranscriptDoc.swift:662) |
| Old history | whole row at 0.55 opacity (:713) | no equivalent found (UNKNOWN) |

So a message changes shape when it ages from row 6 into the document. Commit 162fea69b ("size and anchor transcript bubbles
to their pane") touched only the document container. The Harbor capture shows 4 messages, all tail rows, in a ~570pt pane, so
it cannot show that fix either. I found no capture that shows the pane-sized document bubbles.

### 1c. Complaint by complaint
| Review complaint | Verdict | Evidence |
|---|---|---|
| Prose in monospace | Owner pref (1a). Default is System 14. | ChatTranscriptDoc.swift:204-206, 228-233; Harbor capture is proportional |
| ~550px slab in a 1400 pane | REAL DEFAULT, not fixed in the tail. | 560 cap, ChatTranscriptViews.swift:194. Doc path fixed by 162fea69b but unseen |
| Flat grey agent slab | Tail default (grey 0.22); square corners are the owner's radius 0. | :684; ChatPrefs.swift:323 |
| Saturated green bubble | Colour is the owner's pref; solid saturated fill with white text is the DEFAULT treatment. | ChatTranscriptDoc.swift:715-721, 3313-3318 |
| Pale low-contrast text | REAL DEFECT in every colour. White on green is 2.0:1; the 0.55 history dim takes it to about 1.7:1. | ChatTranscriptViews.swift:713; section 2 table |
| "Reasoning step" on a final answer | REAL, all looks. Section 4.1. | ChatHistoryRows.swift:274-279 |
| Three empty states | REAL, all looks. One view, three branches. | StreamingTail.swift:256-300 |
| "Chat with First" | Not a placeholder: `AgentIdentityPrefs.name` (default "Commander", ChatPrefs.swift:223). "First" is a stored or harness-set value. UNKNOWN which. | StreamingTail.swift:284-285 |
| "Set up" says nothing | REAL. | CommandemChatPane.swift:1275-1279 |
| Three unlabeled icons | PARTLY. Chat options has `.help` (CommandemChatPane.swift:676-680); notice menu has an accessibility label but no tooltip (ChatNoticeRow.swift:105-106); new-tab `+` not located (UNKNOWN). | |
| Green glow under Inbox | Bubble colour seen through the overlay material. INFERRED; overlay code not read. | review issue 5 |

### 1d. The default "Bubbles" preset fails AA too (PROVEN arithmetic, assumed background)
White on systemBlue is 3.65:1 dark and 4.02:1 light; the gradient's lighter top (12% white blend, ChatTranscriptDoc.swift:3316)
is 3.14 / 3.42. 14pt regular needs 4.5. Blue only hides what green exposes.

## 2. Three variants

Shared by all three: body 14pt at 100% zoom (ChatPrefs.swift:255); code is `Style.mono` = SF Mono bodySize-1 = 13pt
(ChatTranscriptDoc.swift:214, 1108); inline code keeps its 0.12 fill (:279). Body text is `labelColor`. Timestamps move from
`tertiaryLabelColor` (2.28:1 dark, 1.88:1 light, fails) to `secondaryLabelColor` (5.68 dark; 3.98 light, which still fails
AA for small text, so light needs `labelColor` at 0.62 alpha or darker, and that needs measuring).

Contrast (computed; ratios for a tint assume label text on the tint over the pane background):

| Pair | Dark | Light | AA body (4.5) |
|---|---|---|---|
| label on pane | 11.5 | 15.1 | pass |
| label on accent-blue tint 0.18 | 9.5 | 12.5 | pass |
| label on green tint 0.18 | 8.4 | 13.5 | pass |
| label on grey 0.14 agent bubble | 9.6 | 13.6 | pass |
| label on code card (secondary 0.13) | 9.5 | 13.5 | pass |
| secondary on pane | 5.7 | 4.0 | dark pass, light FAIL |
| tertiary on pane | 2.3 | 1.9 | FAIL |
| white on solid systemBlue (today) | 3.65 | 4.02 | FAIL |
| white on solid systemGreen (owner today) | 2.02 | 2.22 | FAIL |
| systemGreen text on pane | 7.7 | 2.2 | dark only |

### A. "Page": no bubbles, reads like a document
- Type: SF Pro 14 regular; line spacing 4 (`LineSpacing.comfortable`, TranscriptLookPrefs.swift:43-45), about 21pt lines.
- Measure: 640pt text column (about 85 characters). Column CENTRED once the pane exceeds 640 + 2x48; below that, 22pt side insets.
- Agent: no fill. User: full-column block, accent tint 0.08 plus a 3pt accent left stripe, label text, left-aligned. This is
  the existing long-message `.document` drawing (ChatTranscriptDoc.swift:3295-3302) applied to every user turn.
- Sender: 12pt semibold `labelColor` for both speakers, accent dot for You, on the left. Timestamp on the same line, secondary.
- Turn spacing: 20pt before a headered turn, 8pt grouped (today 16 / 8, :649).
- Tool calls: one 11pt mono secondary line, as today (:445-470), indented 0. Notes: existing operator-note card, column width.
- Action row: hover bar only (default, :187). Code: existing card (secondary 0.13 fill, 6pt radius, 3pt accent stripe, :3126-3131), full column.

### B. "Conversation": soft bubbles, proportional
- Type: SF Pro 14 regular; line spacing 2 (standard), about 19pt lines.
- Measure: bubble text lane min(680, 78% of pane). Whole column capped at 920pt and centred beyond that.
- User: right side, accent tint 0.18, label text (9.5 / 12.5), radius 14, one rounded rect, no gradient.
- Agent: left side, grey 0.14, label text (9.6 / 13.6), radius 14. This ADDS a document fill where there is none today.
- Sender: 12pt semibold above the bubble on its own side; You in `labelColor`, not accent (the tint already says whose it is).
- Turn spacing: 16 / 8 as today, with the 11pt grouped gap (:765). Tool calls: left, same line as A. Notes: card, left lane.
- Action row: hover bar. Code: card clipped to the bubble band (existing `bandLead`/`bandTrail`, :749-759).

### C. "Console": the log look, as an explicit opt-in preset
- Type: SF Mono 13 regular for prose and code; line spacing 2; density `compact` (0.75, TranscriptLookPrefs.swift:28).
- Measure: 100 characters (about 780pt at 13pt mono), LEFT-anchored with a 22pt gutter. A log does not centre.
- No fills at all. User turn: 3pt stripe in the chosen bubble colour plus label text. Colour is used for the stripe and dot
  only, never for text (green text is 2.2:1 on light).
- Sender: "You" / agent name at 11pt mono semibold on the same baseline as the timestamp. Turn spacing 12 / 4.
- Tool calls and code: as today; the code card keeps its fill so fenced code still separates from mono prose.
- This is today's `vsCode` preset (ChatStylePreset.swift:61-65) plus the measure cap and the stripe. It keeps what the owner
  appears to have, minus the solid green block.

## 3. Builder changes

The preset mechanism is a bundle of stored prefs (ChatStylePreset.swift:26-103), and no existing pref can express "tinted
user fill", "agent fill" or "measure". Honest scope: three new pref keys riding `Style`, the route `TranscriptLookPrefs`
already took (ChatTranscriptDoc.swift:196-213). No new types, views or layout classes.

1. `ChatAppearancePrefs`: add `userFillKey` (`solid|tint|stripe`, default `solid` so nothing changes until a preset is
   applied), `agentFillKey` (`none|soft`), `measureKey` (points; 0 = today's 78% rule), `columnKey` (`leading|centered`).
2. `ChatStylePreset.Values`: add the four fields to `read(from:)`, `apply(to:)` and `managedKeys` (:40-103), or `current()`
   will misreport Custom. Add cases `page`, `conversation`, `console`. Keep `bubbles`, `vsCode`, `compact` byte-identical.
   Presets also set `TranscriptLookPrefs.lineSpacingKey` / `densityKey` (TranscriptLookPrefs.swift:17-19), which are NOT in
   `managedKeys` today. Decide whether presets own them.
3. `TranscriptDoc.Style` (:168-216): add `userFill`, `agentFill`, `measure`, `centered`. Add all four to the fragment cache
   key string (:317), or cached fragments will survive a preset switch.
4. `buildFragmentRaw` (:412):
   - user text colour (:721): `.labelColor` unless `userFill == .solid`.
   - `constrained` (:708) and the three `style.flat || (isLongUser && ...document)` tests (:647, :749, :788, :798): add
     `userFill == .stripe` so Page and Console take the existing document branch.
   - agent decoration (:724-729): `fill: agentFill == .soft ? systemGray@0.14 : .clear`.
   - `nameColor` (:614) and header sizes (:656-673): take from style, and move the timestamp to `secondaryLabelColor`.
   - `headerPara` (:649): `before` 20 / 16 / 12 per variant.
5. `BubbleLayoutManager.drawBubble` (:3273-3332): branch on the decoration. `tint` = `fill.withAlphaComponent(0.18)` on
   `path.bounds`, no gradient. `stripe` = the existing `.document` branch (:3295-3302). Add an agent branch that fills
   `path.bounds`; today non-user decorations fall through and draw nothing. `BubbleDecoration` needs the treatment field.
6. Measure and centring, one number per layout, never per message:
   - `TranscriptBubbleTextContainer.maximumTextWidth(for:)` (:4746-4748): `min(pane - 24, measure > 0 ? measure : today's rule)`.
   - For Page and Console, where text has no `intrinsicTextWidth`, cap the column in the same `lineFragmentRect` override
     (:4750-4768) by intersecting the proposed rect with a lane of width `measure`, at x = 0 (leading) or
     (width - measure)/2 (centred).
   - Do not centre by changing `textContainerInset` (AppKitTranscript.swift:759) on resize unless a probe shows it is no worse.
   - `bubblePath`'s trailing edge (:3246) assumes the lane ends at the container edge. With a centred column it must use the lane's maxX.
7. `ChatMessageRow` (ChatTranscriptViews.swift:612-713): mirror items 4-6 with the same values: `bubbleMaxWidth` (:194)
   from the measure, agent fill at :684, user fill and text colour at :669-674, label at :644. Or set the tail to the
   newest message only (`liveTailCount`, :1418) and probe that instead. Pick one; shipping a variant in the document alone
   changes nothing the owner sees in a short chat.
8. Settings: `ChatStylePresetControls` (ChatStylePreset.swift:132-145) lays presets out in one HStack; six buttons will not fit. Wrap or use a picker.

The owner has explicit stored values, so changing code defaults will NOT change the owner's chat. A preset must be applied.

## 4. Fixes for every variant

1. **"Reasoning step" mislabel.** Cause (PROVEN in code, INFERRED for this capture): a saved `history_activity` record of
   kind `thinking` with empty text renders as a standalone heading, "Reasoning step" (ChatHistoryRows.swift:274-279), with
   no body, directly above the next message's sender header (ChatHistoricalActivityRow.swift:18 in the tail;
   ChatHistoryDocument.swift:24 in the document). It belongs to no bubble, so it reads as that answer's caption. The
   document folds empty runs to a dim "N reasoning steps" line (ChatTranscriptDoc.swift:2466-2485); the tail row does not.
   Fix: do not render an empty-thinking record on its own in either renderer. If the owner wants the trace, append
   " · reasoning not saved" to the following agent header in secondary text. Cover with a fixture of [empty thinking, answer].
2. **One empty state** (StreamingTail.swift:256-300). Same layout for all three branches: icon, title, one hint, at most one button.
   - Title: "Claude · Cardem" (agent label from `ChatAgentPrefs.label`, then project). Drop the identity name from this line.
   - Hint, `secondary` not `tertiary`: "Type below to start. / for commands, drop an image to attach."
   - Button when a session exists: "Resume latest session".
   - Loading: same layout, hint "Loading conversation…" with the spinner in place of the icon.
   - Resumed but empty: hint "This session has no saved messages. Send one to continue it."
3. **"Set up" button** (CommandemChatPane.swift:1275-1279). I did not read what the action opens. If it opens the agent setup
   sheet (AgentSetupView.swift:42), title it "Claude is not signed in or configured for this chat" only when that is true,
   and label the button with the action ("Sign in to Claude" or "Choose model and permissions"). If defaults already work,
   do not show the row.
4. **Right-edge controls.** Add `.help("Notice options")` beside ChatNoticeRow.swift:106; confirm the new-tab `+` has
   `.help("New chat tab")`; align all three on one trailing inset. Merging them into one menu is a larger change the review
   suggested; I do not recommend it without checking what each one holds.
5. **Green glow.** Tinted fills (A, B) and no fills (C) remove most of the source. The actual fix is an opaque background on
   the Inbox super-pane; that code was not read here.
6. **History dimming** (ChatTranscriptViews.swift:713). Replace whole-row 0.55 opacity with a dimmed header only, or 0.8 at
   most. The existing "resumed session" divider already marks the boundary (:1795-1800).
7. **Solid fills, if kept in `bubbles`.** Drop the lighter gradient top and gate the palette with a test: any colour whose
   white-text ratio is under 4.5 renders as a tint. Green, Teal, Orange and Gray likely fail; Indigo and Purple not computed.

## 5. Snapshot matrix

Extend the existing preset loop (Snapshot.swift:6132-6146, `stylePresetFixtureView`). Names: `34-look-<variant>-<theme>-<fixture>-<width>`.

- Variants: page, conversation, console, plus two baselines: `bubbles` (today's default) and `owner-custom` (Green / Monospaced / radius 0).
- Themes: dark, light.
- Fixtures: (1) short exchange, 4 turns; (2) long answer with headings, a list, a 30-line fence and a one-line fence;
  (3) tool calls: a folded run, one expanded result, one failed; (4) operator-note card plus a `options` block.
- Widths: 900 and 1400, height 900.
- Count: 5 x 2 x 4 x 2 = 80 PNGs. The owner chooses from the 48 variant frames; the 32 baselines are the comparison.
- Every fixture must hold at least 10 messages so rows 1-4 are in the DOCUMENT and the last 6 are tail rows. Add one extra
  pair per variant with `COMMANDEM_LIVE_TAIL=0` and `=6` on fixture 1 to show the seam. Without this the matrix repeats 1b.
- Add fixture 5 for section 4.1 (empty thinking + answer) and the three empty states, one variant, both themes: 8 more.
- Off-screen snapshots cannot show the assembled window. After the owner picks, run `make live-snapshots` with the preset applied.

## 6. Risks and what to probe

- **Document rule.** All three variants are attributes, paragraph styles and drawn paths in `drawBackground`. None adds a
  per-row view to the document. The tail remains 6 SwiftUI rows as today; item 7 must not raise that count.
- **Agent fill in B** adds one `bubblePath` call per visible agent message per draw batch (:3082-3097). It enumerates line
  fragments, so a 6000-char agent answer costs more to paint than a short user bubble. Draw-time only, no layout. Probe:
  `AppKitTranscriptProbeTests` matched-scroll, B against `bubbles`, 5 interleaved reps on a quiet machine.
- **Lane clamp for unbubbled text (A, C)** runs `lineFragmentRect` for every line with an attribute lookup. Today the
  override exits early for text without a bubble (:4753-4760). Probe layout time on a 60-message transcript before and after.
- **Centred column and resize.** Width tracking already relays out on resize. Confirm that a centred lane does not
  invalidate more than today, and that the hover bar (`bubbleTightRect`, :3756) and find flash (:3187-3190) still land on
  the text.
- **Line spacing 4 in A** makes the document about 10% taller. `layoutBudget` and the 60-message clamp are unaffected, but
  check scroll-to-bottom on load.
- **Fragment cache.** A missed key field (item 3) shows as stale bubbles after a preset switch, and only on long sessions.
- **Tail and document drift** is the standing risk. Add a test that renders one message through both renderers per variant
  and compares fill, width and label size, and see it fail on today's code first.
- **Gate.** This is a chat UI change: `make soak` three times before it ships, per the project rule.

## Not verified
- No variant was rendered; every visual claim about A, B and C is a specification.
- Pane background hex is eyeballed, so all ratios against the pane are approximate. System colour hexes are Apple's published values, not sampled.
- Whether the owner chose Green / Monospaced / radius 0, and where the name "First" comes from.
- Whether the document dims historical messages; what "Set up" opens; the new-tab `+` tooltip; the Inbox overlay material.
- ChatComposerViews.swift was only skimmed (placeholder at :395, send help at :958). No composer change is specified.
- contract/tokens.json has status, bucket, neutral, accent and text groups only; there are no chat or type tokens to cite.
