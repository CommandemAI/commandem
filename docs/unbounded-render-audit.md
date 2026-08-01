# Unbounded-render audit (the freeze class, mapped wholesale)

Produced 2026-07-27 by a 4-finder + adversarial-verify sweep (8 agents)
after freeze #5 proved leaf-by-leaf fixing too slow. 20 CONFIRMED sites,
each with evidence + a one-line fix. This doc is the WORKLIST; strike
items as they ship. MarkdownText internal cap (#13) shipped first (covers
2, 14-partial, 17, 18, 20).

All candidates verified against the actual code. Every one CONFIRMED (none refuted); severity ordering and evidence below, each with the one-line fix.

## CONFIRMED — HIGH (single unbounded Text/MarkdownText in one layout pass)

1. **SidebarFileBrowser.swift:332 (FilePaneView read-only/oversize path)** — CONFIRMED. `inlineEditCap = 2MB` (line 240); `load()` reads `cap + 1` bytes (line 375); the oversize branch (323-337) renders the entire `editBuffer` as one `Text(SyntaxHighlight.highlight(...))` with no display cap — the banner at 326 is informational only. Worst: 2MB/~40k lines, 8x the shipped 5-20s incident. **Fix:** apply the `FilesPaneView.previewDisplayCap` pattern (48KB line-boundary slice + open-in-editor banner; highlight the slice).

2. **SidebarFileBrowser.swift:319 (same pane, markdown path)** — CONFIRMED. Condition at 317 (`fileIsMarkdown && !showMarkdownSource`) catches both editable AND oversize markdown, so up to the full 2MB buffer flows into `MarkdownText`, whose body is a non-lazy `VStack`/`ForEach` over ALL blocks (MarkdownText.swift:47-48). **Fix:** same 48KB slice before `MarkdownText` (or the MarkdownText-internal cap in #13).

3. **CommandemPanes.swift:528 (Config tab viewer)** — CONFIRMED. `Text(contents)` = whole file; `CommandemConfig.show` returns raw `r.output` (CommandemConfig.swift:32) and Go `config --show` is a bare `os.ReadFile` (cmd/commandem/config.go:58) — no cap on either side. This repo's CLAUDE.md (~180KB) hits it on first open. **Fix:** 48KB line-boundary display slice + "open in VS Code" banner (previewDisplayCap pattern).

4. **DiscoverView.swift:545 (plugin review sheet)** — CONFIRMED. `Text(d.script)` = full plugin source as one Text; format allows 512KB. Showing full source is the security contract, so the cap needs an in-pane continuation path, not truncation of review. **Fix:** line-boundary slice (~48KB) + "Show remainder" expansion in chunks, or route through a paged monospaced viewer; never one Text.

5. **CommandemPanes.swift:760 (Sessions turn viewer)** — CONFIRMED. `Text(t.text)` per turn; Go `parseTurns` caps turn COUNT only (claude.go:648, `n: 200` at line 802) — per-turn text uncapped Go- and Swift-side (no `prefix` in CommandemSessions.swift turns path). LazyVStack, but 200 rows × a pasted-file-sized turn is the chat-freeze class chat fixed with `historicalTextCap`. **Fix:** per-turn display cap (chat's 6000-char `contentFoldThreshold` constant + "Resume in Chat to see full turn").

6. **BranchReviewDialog.swift:114** — CONFIRMED. `diffText[row.id]` = full `git show --stat --patch` output (line 187, uncapped), one Text; `.frame(maxHeight: 220)` (120) clips only the viewport. An autopilot branch commit is routinely thousands of patch lines. **Fix:** route through `DiffText` (maxLines 600), like ReviewsDialog already does.

7. **CommandCenterDialog.swift:165 + HomeCommandCenter.swift:209 (fleet exec output)** — CONFIRMED. `displayText` joins full stdout+stderr uncapped (CommandCenterDialog.swift:475-481), one Text per project, both `ForEach`es non-lazy inside plain VStacks (151 / 199). `exec --all` over 40+ repos = MBs in one pass. **Fix:** cap each result to a tail slice (~200 lines / 16KB, `LiveTextCap`-style constant, e.g. `execDisplayCap`) with "copy full output".

8. **RunnerDialog.swift:41** — CONFIRMED. `status = r.combined` of `queue --json` (line 108), one monospaced Text, uncapped; queue JSON is routinely 100s of KB. **Fix:** don't render raw JSON at all (summarize counts), or cap to a head slice (~16KB).

9. **RunnerDialog.swift:88** — CONFIRMED. `lastOutput = r.combined` from runner/kill/approve/install (120/129/139/151), one Text, uncapped. **Fix:** tail-slice cap (~8KB) + copy button.

10. **CommandemPanes.swift:974 and 1080 (Actions tab)** — CONFIRMED. `agentOutput = r.combined` (1144/1161) and `geminiOutput = r.combined` (1176), each one uncapped Text; `.frame(maxHeight: 220/280)` clips viewport only. A full `ask` plan or `eval-codebase` report can be 100s of KB. **Fix:** same tail-slice display cap (~16KB) + copy.

11. **CommandemShell.swift:227-231 (laziness defeat)** — CONFIRMED. `scrollTo(last)` fires on every `lines.count` change; lines capped at 8000 (CommandemShell.swift:151), so a chatty command forces repeated full 8000-row materialization of the LazyVStack. **Fix:** throttle the scrollTo (coalesce via a ~100ms debounce, the `flushRender` pattern), and/or use `defaultScrollAnchor(.bottom)`.

12. **CommandemPanes.swift:274-276 (Log tab, same defeat)** — CONFIRMED. `scrollTo("logEnd")` on every count change; 4000-line cap (CommandemLog.swift:80); in `--follow` this fires per append, and `ForEach(id: \.offset)` (264) means post-trim `removeFirst` shifts all identities, defeating reuse. **Fix:** debounce the scrollTo + key rows by a stable line id, not `\.offset`.

## CONFIRMED — MEDIUM (unbounded model/agent output, no fold)

13. **MarkdownText.swift:47-48 (cross-cutting sink)** — CONFIRMED. Body is a plain non-lazy `VStack` + `ForEach` over all parsed blocks. **Fix:** an internal `displayCharCap` (~48KB, line-boundary, "content truncated" trailer) fixes findings 2, 14, 16, 17, 18 at one seam.

14. **CommandemChatPane.swift:441 (plan-ready card)** — CONFIRMED. Go emits the `plan` event with NO `capText` (chat.go ~999: `ChatEvent{Event: "plan", Ts: ts, Text: pin.Plan}` — contrast tool_result's cap at 1009); the in-code "layout bounded" comment (439-440) is wrong on the layout axis — `.frame(maxHeight: 200)` (445) clips viewport only. **Fix:** capText the plan Go-side (toolResultCap 8000) or fold Swift-side at `contentFoldThreshold`.

15. **ChatTranscriptViews.swift:171 + 185 (sidecar row)** — CONFIRMED. Both the question `Text(message.text)` and the answer `MarkdownText(text: answer)` bypass `contentFoldThreshold` (fold lives only in bubbleRow), and `sidecar_result` is emitted with no capText Go-side (chat.go:620). Question is user-typed (paste-sized worst case); the answer is the real risk (~50-100KB code dump). **Fix:** apply `contentFoldThreshold` (6000) to sidecar answer + question.

16. **AgentsDialog.swift:217** — CONFIRMED. `Text(plan)` in DisclosureGroup, stored run plan uncapped. **Fix:** contentFoldThreshold-style preview + "copy full plan".

17. **RoadmapView.swift:265** — CONFIRMED (gated). Built only when `docExpanded` (264), but the whole ROADMAP.md (33KB today, grows monotonically) renders unbounded once expanded, through non-lazy MarkdownText. **Fix:** covered by the MarkdownText internal cap (#13).

18. **ChangelogView.swift:28** — CONFIRMED, two defects: whole bundled CHANGELOG.md through non-lazy MarkdownText (15.5KB, grows every release), AND `text` is a computed property doing a file read (Bundle lookup + `String(contentsOf:)`) evaluated from body — a render-path IO violation of the doctrine. **Fix:** load in `.task` into @State; cap covered by #13.

19. **BriefDialog.swift:68** — CONFIRMED. `dryRunOutput` = full `brief` dry-run across ~44 projects, one Text; maxHeight 200 (74) is viewport-only. **Fix:** tail-slice cap (~16KB).

20. **RoadmapView.swift:336, AllSessionsGraphView.swift:88, ImagePaneView.swift:63** — CONFIRMED, lowest severity. LLM outputs (`--suggest`, `--analyze`, `analyze`) rendered uncapped (ImagePane's maxHeight 180 is viewport-only); bounded in practice by model max output (~tens of KB), which is at the fold threshold, not the freeze threshold. **Fix:** covered by #13 for the two MarkdownText sites; ImagePane gets a 16KB slice.

## Cross-cutting (verified)

- `.frame(maxHeight:)` on a ScrollView bounds the viewport, never the internal layout pass — leaned on at findings 6, 8, 10, 14, 19.
- The finder's "verified bounded" list stands: chat tool results are capped Go-side (`capText`/toolResultCap 8000, chat.go:759/1009); log/shell line-count caps exist (4000/4008000) — their defect is the scrollTo defeat, not the cap.
- Highest-leverage single fixes: (a) MarkdownText internal `displayCharCap` (5 sites), (b) a shared `SlicedMonoText` view implementing the previewDisplayCap pattern (would serve findings 1, 3, 4, 7, 8, 9, 10, 19).

---

All 15 candidates verified against source. Final verdicts:

## CONFIRMED (most severe first)

1. **RoadmapView.swift:356 (`phaseList`) — CONFIRMED.** Chain verified: `content` (:122) `ScrollView { body_ }` → `body_` (:137) plain `VStack` → LazyVStack (:356) → `ForEach(displayOrder)`. The :347-355 comment credits LazyVStack with fixing the measured pane=detail:Roadmap hang (684 sizeThatFits frames @ 61 phases), but the plain-VStack parent demands full intrinsic height, so every Menu-carrying phase row (statusBadge Menu at phaseRow, milestone Menu :212) still materializes per pass — the documented fix is structurally inert and the freeze returns as phases grow unbounded. **Fix:** make the LazyVStack the direct ScrollView child — restructure `content` to `ScrollView { LazyVStack { nextActionBanner; healthStrip; suggestionPanel; milestonesSection; phaseRows...; docCompanion } }` (one lazy container hosting all sections).

2. **CommandemDiff.swift:1056 (`SplitDiffView.splitPanel`) — CONFIRMED.** Chain verified: `ScrollView([.horizontal, .vertical])` (:974) → plain `VStack` (:975) → HStack (:1030) → plain `VStack` (:1044) → LazyVStack (:1056), ×2 panels. Laziness is triply defeated (plain-VStack ancestors, HStack row alignment coupling, horizontal scroll axis), so `maxRows` 1500 (:964) × 2 = 3000 monospaced rows lay out in one pass — 5× the DiffText 600 budget, re-proposed per split-width change. **Fix:** cut `maxRows` to 600 (DiffText parity) — laziness cannot work in this two-panel shape, so the cap must be sized for eager layout.

3. **SidebarFileBrowser.swift:110-121 (`treeRows`) — CONFIRMED.** `AnyView(ForEach { ... treeRows(children) ... })` — recursive, type-erased, non-direct ForEach under the LazyVStack (:35); exactly the pattern CommandemFiles fixed after its measured 6.4s hang (its `flatVisibleRows` comment: LazyVStack only virtualizes a direct ForEach). `showIgnored` defaults **true** (:20), so `.build`-class trees are in the node set; bounded only by the loader's 3000-entry cap. **Fix:** port CommandemFiles' `flatVisibleRows` flattening — one direct `ForEach(flattenedVisible)` keyed on `expandedDirs`.

4. **CommandemPanes.swift:527-533 (`ConfigPaneView` read-only viewer) — CONFIRMED.** `Text(contents)` renders `CommandemConfig.show` output raw; verified no cap Swift-side (CommandemConfig.swift:25-33 returns `r.output` whole) and no cap in cmd/commandem/config.go. This repo's own CLAUDE.md (~65KB) exceeds the empirically-established 48KB single-Text budget; deterministic wedge on tab open, re-measured per split proposal. **Fix:** apply the FilesPaneView pattern — a `configDisplayCap` (48KB, line-boundary slice) + truncation banner + "Open in VS Code" escape.

5. **CommandemShell.swift:212-232 (quick-runner output) — CONFIRMED.** `onChange(of: shell.lines.count)` (:227) → `proxy.scrollTo(last)` on every streamed chunk forces full top-to-bottom layout of the LazyVStack; cap is 8000 lines (:151, a memory cap doing render-cap duty) and each line is one uncapped `Text` (reader splits on `\n` only at :112 — a newline-free minified/base64 line can be MB-scale). **Fix:** slice per-line display (e.g. 4000-char `prefix` at :216) and drop the render cap to ~2000 lines; debounce the scrollTo (only when a scroll-to-bottom is pending, not per chunk).

6. **CommandemPanes.swift:261-277 (`LogPaneView`) — CONFIRMED.** `proxy.scrollTo("logEnd")` (:274-275) on every `lines.count` change — in follow mode, every arriving line — full-list layout of up to 4000 lines (CommandemLog.swift:80), each an uncapped `Text` (:265; JSONL records can be hundreds of KB on one line). **Fix:** same pair as the shell — per-line display slice + debounced/conditional scrollTo.

7. **internal/agents/agentproxy.go (tool_result case) feeding ChatTranscriptViews.swift:298-305 — CONFIRMED.** Verified: agentproxy.go emits `Text: e.Output` raw (no `capText`/8000 anywhere in the file), while the claude proxy caps at `toolResultCap` 8000 (chat.go:73, :1009); the Swift toolRow renders `message.toolResult` whole inside a `ScrollView.frame(maxHeight: 220)` — viewport bound, not layout bound. A codex `cat`/test-run result of several MB lays out as one monospaced Text on expand. **Fix:** call `capText(e.Output)` in agentproxy.go's `tool_result` case (one line, fixes codex + gemini together).

8. **BranchReviewDialog.swift:112-120 (expanded branch diff) — CONFIRMED.** `diffText[row.id] = r.output` (:187) is uncapped `git show --stat --patch`; rendered as ONE `Text(d)` (:114) — the inner ScrollView proposes unbounded height so the whole string lays out; `.frame(maxHeight: 220)` bounds only the viewport. Agent-branch diffs (lockfiles, generated files) are routinely huge. **Fix:** replace the raw `Text` with `DiffText` (600-line cap) as ReviewsDialog already does, or `prefix` the stored output to ~64KB at :187.

9. **CommandemPanes.swift:760 (`SessionsPaneView` turn text) — CONFIRMED.** Turn count capped (n: 200 at :802) but `Text(t.text)` is uncapped per turn; a pasted-file or giant assistant turn arrives whole from the Go side and SwiftUI cannot virtualize within a row. Laziness holds until the big turn scrolls into view, then it's the FilesPane-class wedge. **Fix:** apply the `contentFoldThreshold` pattern (6000-char fold + expand), or a hard display slice (48KB) per turn.

10. **CommandCenterDialog.swift:163-171 (`resultRow`) — CONFIRMED.** `Text(r.displayText)` = error+stdout+stderr joined uncapped (:475-481), one per project, inside `ScrollView` → plain `VStack` (:59-60) → `ForEach(results)` (:151) — all rows materialize in one pass. `exec --all "git log"` across 44 projects = 44 unbounded monospaced Texts. **Fix:** slice `displayText` for display (e.g. `prefix(4000)` + "…truncated" line), matching the redaction pipeline's spirit.

11. **ActivityDetailView.swift:40-44 (commit header) — CONFIRMED.** `header = h.output` (:97) from `git show --stat --format=%an %ad%n%n%B` is uncapped while the patch below is diffCap-600-capped (:103); a mega-commit's `--stat` file list (10k generated files) makes one several-hundred-KB Text. **Fix:** cap the header to its first ~200 lines (same prefix+banner pattern as the diff below it).

12. **CommandemSearch.swift:143-165 + :392 (single-project grep path) — CONFIRMED (moderate).** Verified: no match cap (`truncated: false` hardcoded at :163; the cross-project path defaults 50/project) and `highlightedText(match.text)` measures the full matched line — `lineLimit(1)` truncates display, not measurement — so a minified-JS line is an MB-scale single-line Text per visible row. Laziness itself holds (direct/nested plain ForEach under the LazyVStack at :290, no AnyView). **Fix:** cap parsed matches (~500, set `truncated`) and slice `match.text` to ~300 chars around the match at parse time (:152).

13. **ChatTranscriptViews.swift:337-338 (bubble expand path) — CONFIRMED (low; user-invoked).** `shown = text` when `toolExpanded`: a 500KB paste lays out as one MarkdownText on tap; the 6000 fold is only the default state. **Fix:** expand to a ceiling (48KB slice + "Open full text" escape), the FilesPane precedent.

14. **RoadmapView.swift:265 (`docCompanion`) — CONFIRMED (low).** `MarkdownText(doc.content)` under a 64KB Go read cap (read-cap-as-render-cap, above the 48KB budget); expand-gated, but it lands inside finding 1's defeated-laziness chain so one expand lays out doc + all phases together. **Fix:** 48KB line-boundary display slice in the view (keep the Go cap as IO bound).

15. **RunMonitorDialog.swift:55-73 — CONFIRMED (mildest).** `ScrollView` → plain `VStack` → `ForEach(inFlight)/ForEach(pending)`, no lazy container; run count unbounded (fleet broadcasts + remote node folds), rows individually bounded so this is eager-but-cheap-per-row. **Fix:** mechanical `VStack` → `LazyVStack`.

## REFUTED

None — all 15 candidates held up under source verification. The finder's "checked and clean" list was spot-checked consistent (ActivityDetailView's diff portion is correctly capped at 600; RunMonitorDialog rows are Equatable-wrapped per the row doctrine).

Cross-cutting note for the fix pass: findings 1, 2, 3 are the same disease as the shipped freezes (defeated laziness under the split's proposal fan-out) and are the ones that can reach 5-30s wedges; findings 4, 7, 8, 9 are the "read/IO cap is not a render cap" class and are one-constant fixes; 5 and 6 need the scrollTo debounce in addition to content slicing or the cap does nothing during streaming.

---

All nine candidates verified against source. All CONFIRMED (two with corrected scope/severity). Most severe first:

1. **CONFIRMED — `SidebarFileBrowser.swift:317-322` (FilePaneView markdown path).** `load()` reads up to `inlineEditCap` = 2MB+1 bytes (lines 240, 375) into `editBuffer`; for any markdown file the rendered branch is the DEFAULT (`showingEditor` is false until the source toggle) and passes the whole buffer to one `MarkdownText` in a plain ScrollView — MarkdownText has no internal size cap and builds its blocks in a non-lazy VStack. Oversize (>2MB) markdown also lands here (branch order: line 317 precedes the oversize Text branch). Opening a big README/CHANGELOG in the split pane is a guaranteed one-pass layout of up to 2MB under the DraggableSplit GeometryReader fan-out. **Fix: apply the `FilesPaneView.previewDisplayCap` pattern (48KB line-boundary slice + banner + open-in-editor) before `MarkdownText`; keep the full buffer only for the TextKit editor toggle.**

2. **CONFIRMED — `SidebarFileBrowser.swift:331-336` (FilePaneView read-only code branch), scope narrower than reported but worst-case guaranteed.** This branch is reachable ONLY for oversize files (any ≤2MB non-markdown text file has `editable=true` → the TextKit `CommandemSourceEditor`, which is fine) — so when it fires it ALWAYS renders the 2MB+1-byte truncated read as ONE `SyntaxHighlight.highlight` Text inside `ScrollView([.horizontal, .vertical])`: unbounded intrinsic width (no wrapping), re-measured on every width proposal of the split chain, plus a 2MB highlight pass. **Fix: same `previewDisplayCap` 48KB slice (highlight the slice), keep the "open in VS Code" banner it already shows.**

3. **CONFIRMED — `CommandemPanes.swift:527-533` (ConfigPaneView read-only view).** Go `config --show` is a raw `os.ReadFile` + `Stdout.Write` with no cap (`cmd/commandem/config.go:57-64`); `CommandemConfig.show` (CommandemConfig.swift:25-33) and `CommandemExec.capture` add none; the whole file renders as one monospaced `Text`. Worst case is real today: this repo's CLAUDE.md is ~100KB, laid out in one pass whenever the Config tab selects it. **Fix: `previewDisplayCap`-style 48KB slice + "open in VS Code" banner on the non-editable branch.**

4. **CONFIRMED — `CommandemPanes.swift:760` (HistoryPaneView turn text).** Turn count is capped (`n: 200`, line 802) and the LazyVStack has no ScrollViewReader/scrollTo (laziness holds), but per-turn text is uncapped end to end: Go `parseTurns` flattens content with no length cap under an 8MB scanner buffer (`internal/sources/claude/claude.go:649-670`), and Swift renders `Text(t.text)` with no fold. One pasted-file turn (100KB–8MB) is an unvirtualizable single-Text layout the moment it scrolls into view. **Fix: port `contentFoldThreshold` (6000 chars) folding from ChatMessageRow — preview + "Show full".**

5. **CONFIRMED — `CommandemShell.swift:227-231` (ShellPaneView scrollTo-per-line).** `onChange(of: shell.lines.count)` fires per appended line (the reader hops to main per line, 115-118) and `scrollTo(last, anchor: .bottom)` resolves a bottom anchor — forcing the LazyVStack to lay out top-to-bottom over up to 8000 rows (`boundLines`, line 151) at line-arrival rate. Per-line text has no char cap (line 113), so a long single line WITH a trailing newline (minified JSON via `cat`) renders as one multi-MB Text. **Fix: cap line text on append (~4KB, note truncation) + coalesce autoscroll (debounce to ~10Hz or scroll only when a flag says "pinned to bottom").**

6. **CONFIRMED — `CommandemPanes.swift:274-276` (LogPaneView).** Identical defeat: `scrollTo("logEnd", .bottom)` on every `lines.count` change during `--follow`, over up to 4000 rows (`CommandemLog.swift:80`), per-line uncapped (structured logs emit multi-KB..MB lines). Aggravator confirmed: `ForEach(enumerated(), id: \.offset)` (line 264) — once the 4000 cap trims the front, every offset shifts, churning full list identity per append. **Fix: same per-line cap + coalesced scrollTo; give lines stable ids (monotonic counter).**

7. **CONFIRMED — `CommandemPanes.swift:972-983, 1078-1089` (ActionsPaneView agentOutput/geminiOutput).** `CommandemExec.captureRaw` reads to EOF with no cap (CommandemExec.swift:135); `approve` even APPENDS the full execution transcript to the stored plan/output (`agentq.go:118`). The `.frame(maxHeight: 220/280)` bounds only the viewport — the `Text` inside the nested ScrollView lays out its full intrinsic height in one pass. Worst realistic: tens–hundreds of KB of plan/review/eval output. **Fix: display-slice to the last ~48KB (tail is what matters) or fold at 6000 chars with copy-full.**

8. **CONFIRMED — `AgentsDialog.swift:215-224` (plan preview).** Container verified as `List` (line 101); a List virtualizes BETWEEN rows but a row sizes to content — expanding the DisclosureGroup lays the entire plan out as one `Text`. Plan is uncapped Go-side (`agents.go:71`) and grows further via the `--- executed ---` append (`agentq.go:118`). **Fix: fold at 6000 chars ("Show full plan" → copy or open in a sheet with the TextKit editor).**

9. **CONFIRMED (reduced severity) — `CommandemSearch.swift:119-166` (searchLocal).** Two real hazards, one refuted sub-claim: (a) match count is truly unbounded — raw `git grep -n` with no `-m`, every match materialized; and the parse loop (lines 144-156) runs ON THE MAIN ACTOR (the class is `@MainActor`; only `runGitGrep` hops off), so a 100k-match/multi-MB output stalls main in `split`+parse before any layout. (b) per-match `match.text` is uncapped — a hit in a minified bundle is a multi-MB single line, and `lineLimit(1)` (line 394) truncates display but `highlightedText`'s `trimmingCharacters`/`range(of:)` plus Text measurement still traverse the full string per visible row. Rendering laziness itself HOLDS (LazyVStack line 290, nested ForEach flatten lazily, no scrollTo) — the finder's "full identity churn" is per-search, not per-frame. **Fix: cap matches at parse (~500, set `truncated`), clamp `match.text` to ~500 chars when building `SearchResult`, and move the parse into the detached continuation.**

Cross-cutting note: items 1-3 and 7-8 are the single-Text disease (fix = display cap before the Text/MarkdownText); items 5-6 are the scrollTo-defeat disease (fix = per-line cap + coalesced autoscroll); items 4 and 9 are per-row content bombs under working laziness (fix = fold/clamp per row). The finder's "clean" list (ReceiptsView, ActivityPaneView, StatsPaneView, TerminalPane, sidebar tree, session List) was spot-checked via the Go caps it cited and not contradicted.

---

All candidates verified against the actual code. Every one held up; none refuted. Bounding claims I independently re-checked: `CommandemExec.captureRaw/capture` has NO output cap (CommandemExec.swift — only a 3-arg label prefix); `ExecResult.displayText` joins full stdout+stderr uncapped (CommandCenterDialog.swift:475-481); `AgentRun.Plan` marshals into `queue --json` (internal/agents/runs.go:94 `json:"plan,omitempty"`); roadmap doc IS Go-capped at 64KB (cmd/commandem/roadmap.go:49-51); `MarkdownText` has no internal size cap (grep: no cap/truncation in MarkdownText.swift).

## VERIFIED FINDINGS (most severe first)

**1. CONFIRMED — BranchReviewDialog.swift:114 (expanded branch diff).** `Text(d.isEmpty ? "(no diff)" : d)` renders `diffText[row.id]`, set at line 187 to the raw output of `git show --stat --patch <branch>` (line 185-186, `captureRaw`, no cap anywhere in the chain). The `frame(maxHeight: 220)` at line 120 clips the ScrollView's display, not the Text's intrinsic layout. Worst realistic: multi-MB patch from an agent branch touching generated/vendored files. Fix: the FilesPane pattern — line-boundary slice at 48KB (`previewDisplayCap`) + truncation banner; or better, render via the existing `DiffText` (maxLines 600).

**2. CONFIRMED — DiscoverView.swift:545 (PluginReviewSheet full source).** `Text(d.script)` is one monospaced Text of the entire plugin script; the marketplace cap is 512KB — 10x the 48KB single-Text budget. Full source is load-bearing for security review, so: line-boundary slice at 48KB + "showing first N of M lines — open full source" escape (write to a temp file + open-in-editor), never removal.

**3. CONFIRMED — HomeCommandCenter.swift:209 (home exec results).** `Text(out)` where `out = r.displayText` (verified uncapped, line 207) — one uncapped monospaced Text PER PROJECT in a plain `ForEach` (line 199) in a non-lazy VStack, hosted in OverviewDialog's `ScrollView > plain VStack` (OverviewDialog.swift:25, HomeCommandBar at :91) — all results lay out in one pass on HOME, which re-renders on stream activity. Arbitrary command (`git log`, test run) × up to ~44 projects. Fix: cap `displayText` rendering at `contentFoldThreshold` (6000 chars) per result with a "show full output" fold.

**4. CONFIRMED — CommandCenterDialog.swift:165 (Broadcast console, same bug, second copy).** `resultRow`'s `Text(body)` renders the same uncapped `displayText`; `ForEach(results)` at line 151 in a plain VStack inside the dialog's ScrollView (line 59). Same fix — extract one shared capped exec-result view for both call sites.

**5. CONFIRMED — RoadmapView.swift:265 (docCompanion ROADMAP.md).** `MarkdownText(text: doc.content)` on expansion; Go caps content at 64KB — still above the 48KB plain-Text budget, and MarkdownText is heavier (block parse, one child per block, no internal cap — verified). RoadmapView is the default companion pane under DraggableSplit's GeometryReader — the exact 2026-07-25 hang topology. Commandem's own ROADMAP.md is already 33KB. Fix: line-boundary slice at ~24KB before MarkdownText + "open in editor" escape (the doc is read-only here by design).

**6. CONFIRMED — RunnerDialog.swift:41 + 88 (raw queue JSON / action output).** Line 108: `status = r.combined` of `commandem queue --json` — pretty JSON including every run's full `plan` field — rendered as one monospaced Text; line 88 `Text(lastOutput)` = uncapped `runner`/`approve --all` output. Worst realistic: dozens of runs × multi-KB plans → 100s of KB. Fix: 6000-char cap on both (this dialog is a control surface, not a JSON viewer — a head-slice + "…truncated" is fine).

**7. CONFIRMED — AgentsDialog.swift:217 (plan preview).** `Text(plan)` inside a DisclosureGroup in a row of the `List` at line 101. List virtualizes ROWS; SwiftUI cannot virtualize within a row, so expanding lays out the whole stored plan (plan-mode LLM output, 10-50KB realistic) in one pass. Fix: `contentFoldThreshold` (6000) fold like ChatMessageRow.

**8. CONFIRMED — ActivityDetailView.swift:41 (commit header/stat).** The patch IS capped (`diffCap = 600`, line 103) but `header` (line 97) is the full `git show --stat` output: commit body + one stat line per changed file — a vendoring commit produces thousands of lines in one Text. Fix: cap header at ~200 lines with a "… N more files" line (same `prefix` treatment the diff already gets).

**9. CONFIRMED — DiscoverView.swift:277 (library recipe template).** Container laziness is fine (LazyVStack:219 directly in ScrollView:218), but the expanded `Text(r.template)` is uncapped within its row; user-imported recipes unbounded in principle. Worst realistic tens of KB. Fix: 6000-char fold.

**10. CONFIRMED — BriefDialog.swift:68 (dry-run output).** `Text(dryRunOutput)` one monospaced Text; `frame(maxHeight: 200)` clips display only. Lines scale with registered projects (40+) plus arbitrary stderr. Worst realistic tens of KB. Fix: 6000-char cap.

**11. CONFIRMED (caveat class) — per-LINE length uncapped in the line-capped renderers.** ApprovalsInbox.swift:137 (DiffPreview, maxLines 400) and ActivityDetailView.swift:48 (diffCap 600) build one Text per diff LINE with no per-line clip — a single minified 500KB line defeats the line cap. Precedent exists in-repo: HomeCommandCenter.swift:692 already does `line.prefix(Self.lineClip) + "…"`. Fix: apply that same `lineClip` (~2000 chars) in both renderers (and in whatever renders finding #1).

**12. CONFIRMED (count-growth only) — HomeCommandCenter.swift:462-467 (HomeFleetFeed) + RunMonitorDialog.swift:59/67.** `ForEach(running)`/`ForEach(queued)` (verified uncapped: `runs.filter` at :356-357, vs `prefix(6)`/`prefix(5)` for approvals/reviews in the same view) in plain VStacks — a ~44-project group-enqueue materializes ~44 rows at once; rows individually bounded (MissionStageRow/AgentRunRow are Equatable + lineLimited), so this is row-count growth, not per-row blowup. Fix: `prefix(20)` + "N more in the queue" line.

**REFUTED: none.** The finder's "clean" list also spot-checked consistent (DiffPreview's LazyVStack+400 cap is real; receipts are Go-capped at 20).

Cross-cutting note: findings 3, 4, 6, 10 (and arguably 1) would all be closed at the source by ONE shared primitive — a `CappedMonoText(text:, cap: 6000)` that slices on a line boundary and shows a "truncated (copy full)" affordance — mirroring how `previewDisplayCap`/`contentFoldThreshold` closed the earlier instances of this disease.

---

# Main-thread cost sweep (2026-08-01)

A second sweep, same method (delegated scan + evidence), for the sibling
class the Roadmap-labeled stalls exposed: EXPENSIVE WORK AT HIGH
FREQUENCY ON MAIN (vs unbounded layout). 13 findings; the cheap/highest-
value ones shipped immediately.

SHIPPED: MascotDock icon coalescing + FoundationModelSupport cache
(2875446); Dock BADGE coalescing (#1), Motion.reduced cache (#7, ~27
call sites incl. per-hover), LiveChatFlow participants change-guard
(#8), and the dirty-mirror mount bug the sweep spotted in passing.

WORKLIST (file:line + fix in the sweep report):
- #2 TitlebarBarAccessory: NSSplitView notification observed with
  object:nil (any window's divider relayouts every window's titlebar) +
  an O(n^2) view-tree walk whose early-return fails when the sidebar is
  collapsed. Scope the observer, cache the edge, throttle layout().
- #3 CommandemFiles: FSEvents reload has no minimum-interval floor (the
  Diff pane has 4s for exactly this reason) + unconditional @Published
  churn; also a missing watcher?.stop() before re-assign.
- #4 ChatTranscriptViews findMatches: lowercases the WHOLE transcript
  per body eval while find is open (~2MB/keystroke at 500 messages).
- #5/#6 MarkdownImageView + the two imagePreview computed props:
  NSImage(contentsOfFile:) per body eval (ProjectAvatar already has the
  NSCache fix with a comment naming this failure mode).
- #9 window-level attentionProjects/activeProjects computed filters +
  ICU sort re-run ~5x per body eval (attentionNames sets exist).
- #10 SyntaxHighlight: NSApp.effectiveAppearance query in front of the
  cache, on every call including hits.
- #11 chat.filesTouched published per tool event, read by the pane body
  (bypasses liveBuf/flushRender).
- #12 VoiceInput partials bypass the composer 450ms debounce.
- #13 MenuContent: Picker-heavy tray menu subscribed to fast-changing
  model state (plausible; the SMAppService incident is precedent).
