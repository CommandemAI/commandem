# Design review 02: work panes, monitoring panes, fleet

Source: composited captures in /tmp/persona-live/, read 2026-11-12. Read-only review; nothing changed.

Coverage and limits (read this first):
- Opened at full size: every distinct pane in scope. Opened at 900x560: all eight workpane variants, all six pane-min variants, receipts and replay.
- NOT opened (near-duplicates by name): live-09f-idle-brief, live-09f-idle-discover, live-09f-activity-pane-900x560, live-09f-monitor-pane-900x560, live-09f-usage-pane-900x560. live-09e-activity-pane is pixel-equivalent to live-09d-workpane-activity. Findings for those rest on their siblings.
- Harness artifacts, not product data: Run Reports rows ("fixture task 12", "Data Pipeline", "Docs Site", agent/fixture-10), the Debrief ("Example", run r-real, "example-agent"), the swarm page (sw-live-13-running), and the missing run id "r-live-missing" behind the Replay/Context errors. For these I judge layout and copy only, not the numbers.
- Unresolved in the captures, so not judged as designed: Peer review (spinner in both sizes) and Runner control status at full size (spinner; the 900x560 capture did resolve).
- I cannot see hover, focus, or keyboard behavior in a still. Claims below are about what is painted.

---

## 1. Top 10 issues, ranked by owner impact

### 1. The global Monitor answers "what exists", not "what needs me"
File: live-09c-monitor-providers-usage.png, live-09d-workpane-monitor.png
- Where: the whole pane. Header strip reads 0 Running / 0 Queued / 0 Approval / 10 Failed / 0 Offline / 0 Down / 0 Limited: six zeros and one number, all at equal weight. Left rail: All systems 523, Needs action 82, Projects 423, Health 423.
- What is wrong: the sidebar says 8 projects need attention. This pane says 82 things need action and 523 signals exist. Two answers to the owner's one question, and the bigger number lives in the pane named Monitor. The Providers list paints six orange "warning - capacity - unknown" rows, at least three of which are not problems ("local models have no subscription quota", "Antigravity CLI does not expose a subscription-quota feed", "this account has no 5h window: absent from 48 consecutive complete observations over 45h0m0s"). Unknown is being painted as warning.
- Why it matters: a monitor that cries 82 while the real list is 8 gets ignored, and then the one real item ("10 Failed") is lost in it. "10 Failed" is the only non-zero stat and has no more emphasis than "0 Down".
- Fix: lead with a short "Needs you" list that is the same set the sidebar counts (same number, by construction). Collapse zero stats to one muted line ("Nothing running, queued, or waiting"). Give "unknown / not reported" its own gray state, never orange. Move the 523-signal browser behind an "All signals" disclosure.

### 2. Agent runs are spread across five surfaces whose counts cannot be reconciled on screen
Files: live-09d-workpane-agents.png (Terminal: 19), live-09d-workpane-runner.png, live-10c-receipts-pane.png (8/12 completed, fixture), live-09d-usage-pane.png (Runs 14), live-09c (Runs 19, Failed 10), live-12/13 fleet
- What is wrong: Agent runs, Runner control, Run Reports, Fleet > Swarms, and Monitor > Runs each show runs. Usage shows 14, Agent runs shows 19, Monitor shows 19 and 10 failed. Each number may be right for its own window, but no pane states its window next to the number, so the owner sees three different run counts. "Kill all" appears in Agent runs, "Kill All" and "Approve All" again in Runner control, "Stop all" in Fleet.
- Why it matters: the emergency brake and the approval action should each have one home. Duplicated destructive buttons with different casing read as different actions.
- Fix: one Runs pane with three segments: Now (queue + runner state + brake), History (the Run Reports list), Groups (swarms). Runner configuration becomes a popover or sheet off that pane. Every count carries its window ("19 all time", "14 in 7 days").

### 3. Raw internals are used as interface copy across nearly every pane
Files and exact strings:
- live-09d-workpane-agents.png: "mode=default profile=default", "2026-11-04T21:39:47.586768Z", "Recent (terminal)", "Clear sentinel", "killed via commandem kill".
- live-09c: "upsert - capacity:2d98dfeb7945dcf0 - 2026-11-12T17:42:04.485333Z" (eight rows of it), "Open canonical source" on every row, "Cause unknown. Deterministic rule: exact source-supplied identity. Shared identity relates 1 signal but does not prove a mechanism."
- live-09d-workpane-automations.png: "sha256:85650ce7622a..." in the pane header, "MANUAL ARM", "Exact-revision history", "Fallback (not automatic)", "user started watch".
- live-09d-workpane-runner.png: "PLAN-ONLY by default; --auto-execute is opt-in", "Install launchd".
- live-10c: "provider=codex - model=gpt-6 - effort=medium"; subtitle "Receipt-backed provider, Profile, model, effort, token, cost, and outcome reporting."
- live-09d-pane-brief.png: button "Dry-run (commandem brief)".
- live-09d-pane-branch-review.png: branch "polaris/autopilot-Textem-20261104-164100-3340" (old product name, shown as the row's second line).
- live-13: "0v 0x 1... 0[skull] 22d", "[Open run] - [Steer] - [Budget] - [Kill]", "sw-live-13-running - conduct".
- live-15g3: "Export IDs", "2026-10-30T03:35".
- Why it matters: the owner reads these panes in a hurry. Microsecond UTC timestamps, key=value pairs and hashes cost reading time and carry almost no decision value. The Debrief sheet (live-10b) proves the product can write plain sentences; the rest has not caught up.
- Fix: one shared formatter for time ("Nov 4, 4:39 PM", relative under 24h), one for run settings ("Claude Sonnet, medium, bypass permissions" as chips), hashes and ids behind a copy button, never as text. Rename: "Clear sentinel" to "Lift stop", "Install launchd" to "Start at login", "Recent (terminal)" to "Finished".

### 4. Workbench lanes are counted as projects, which makes two panes' numbers meaningless
Files: live-09d-pane-insights.png, live-09d-pane-git-rollup.png
- Where: Insights: 10 of the 15 bars are Commandem workbench lanes (Commandem-claude-1 417, -codex-site-hero 392, ... Commandem 360). Git rollup: "348 branches" repeated on five Commandem-* rows; header chip "61 dirty" of 63 repos.
- What is wrong: worktrees share one history, so the same ~360 commits are counted about ten times. The chart says the owner's top ten projects are all one project. In Git rollup, 61 of 63 dirty means "dirty" discriminates nothing, and the workbench rows push real repos off the first screen. The status view already hides workbench lanes by default; these two panes do not.
- Why it matters: these are the two "across everything" panes. Their headline numbers are wrong in the way a cold reader cannot detect.
- Fix: fold lanes into their base project in both panes (one Commandem bar, lanes on expand). In Git rollup show "N lanes" on the base row. Replace the "dirty" chip as the lead with what is actionable: "5 to push (131 commits)", "1 behind".

### 5. Runner control cannot say whether the runner is running, and prints JSON
Files: live-09d-workpane-runner-900x560.png (resolved), live-09d-workpane-runner.png (spinner)
- Where: STATUS block. Text: "Runner loop: not recorded by queue or status (they list runs, not the runner process), so an idle runner and no runner look the same." followed by a raw `{ "runs": [ {` dump in a 60px-tall scroll box.
- What is wrong: the one question this pane exists for (is it on?) is answered with an explanation of why it cannot answer, then raw JSON. The "Auto-execute (write permission)" checkbox, the most consequential control here, is a near-invisible dark square. Four action buttons sit in one row at equal weight: Start Runner, Kill All, Approve All, Install launchd.
- Why it matters: this pane starts unattended execution. Ambiguous state plus equal-weight start/kill/approve buttons is where a wrong click is expensive.
- Fix: a single state line with a dot: "Runner: stopped" / "Running, 0 of 3 workers busy" (detect the process; if truly undetectable, say "Not started from this app"). Drop the JSON. Make Start the one prominent button; move Kill to the Runs pane; give auto-execute a real switch with a one-line consequence under it.

### 6. Activity timeline is one flapping check, and nothing else
File: live-09d-workpane-activity.png (same as live-09e-activity-pane.png)
- Where: all 18 visible rows. 17 are "Claimem check failed / check recovered" alternating; one is Cardem.
- What is wrong: the pane named Activity shows no commits, no finished runs, no deploys in the visible window, only one project's check oscillating seven times on Oct 29. Rows do not say which check. Each row is 42px for five words; a 48px empty band with a lone refresh icon sits above.
- Why it matters: this pane shows little and what it shows is noise. The actual finding ("Claimem's check has flipped 14 times in two weeks; it is flaky") is never stated.
- Fix: collapse consecutive transitions per project and check into one row ("Claimem: check flapped 7 times, last recovered 3:14 PM"). Add type filters (Commits, Runs, Checks, Deploys). If checks are all there is, this pane should not exist separately (see section 4).

### 7. Names collide: two Activities, three Reviews, two Monitors, two Matrices
Files: live-09d-workpane-activity.png ("Activity timeline") vs live-09d-pane-insights.png ("Activity"); live-09d-pane-branch-review.png ("Review & Merge") vs live-09d-workpane-reviews.png ("Peer review") vs live-15g-bar7-5-review-news.png (project tab "Review"); global "Monitor" vs project tab "Monitor"; global "Matrix" vs Review > Matrix.
- What is wrong: the project "Review" tab contains News, History, Stats and Matrix. None of them is a review. Its first screen is titled "Roadmap", which also lives under Plan. The pane internally called insights is titled "Activity", the same word as the timeline.
- Why it matters: the owner navigates by word. Three things called Review means two wrong clicks before the right one.
- Fix: project tab "Review" becomes "History" (News, Sessions, Stats). "Review & Merge" becomes "Agent branches". "Peer review" becomes "Pull requests". Insights is titled "Commit activity" or folded into Usage. Global Monitor keeps the name; the project tab becomes "Health" or "Checks".

### 8. 900x560 breaks the toolbar and the Monitor
Files: every *-900x560 and pane-min capture (toolbar); live-09d-workpane-monitor-900x560.png; live-09d-workpane-automations-900x560.png; live-09e-pane-min-git-rollup.png
- Toolbar, top left at x 195-265: the image icon, home icon and layout icons are drawn on top of each other. This is in all sixteen small captures, so it is the product, not one pane.
- Monitor: a horizontal scrollbar appears along the bottom; the stat strip is cut after "Offline" (Down and Limited are off-screen); the subtitle truncates to "What is happening, what changed, and what i..."; the source line wraps to three ragged lines; the inspector is half off-screen; pagination overlaps the last signal row.
- Automations: effect-graph node breaks a word as "Condi- / tion"; "local-notificati..." truncates.
- Git rollup: status text wraps to three lines ("1 dirty, +1, / 348 / branches") making that row twice the height of its neighbors.
- Brief: the bottom action bar covers text lines 17-18.
- Fix: toolbar items need a priority/overflow order below about 1000px. Monitor should drop to two columns (rail collapses to a menu, inspector becomes a sheet) instead of scrolling sideways. Never hyphenate a one-word node label; shrink or stack the graph vertically.

### 9. Empty, loading and error states do not say what to do next, and three sibling panes use three patterns
Files: live-10d (Replay), live-10e (Context), live-10f (Run Reports), live-15f2 (project Log), live-12 (Swarms), live-11 (Fleet overview), live-09d-workpane-reviews (Peer review), live-15f (project Monitor > Control)
- Run Reports failure is good: centered icon, "Run reports could not be read. The read timed out after 30 seconds.", Try again.
- Replay and Context show an inline banner with the raw error: `commandem: replay: no run "r-live-missing" in queue history`, and a full path ending "context_manifests/r-live-missing/1.json: no such file or directory". The run id is a harness artifact; printing the CLI error and an absolute path verbatim is the product. Below the banner, two empty panels remain with "Select an event in the Replay document." when there is no document.
- Project Log: an unconfigured project shows a monospace dump (`last_completion: ""`, `log_glob: ""`, "run the project until completion_marker is tripped") with Lines/Follow/Refresh still active. And clicking Monitor reopens this tab (live-15f2, live-15j), so a project with no log lands the owner on an error every time.
- Swarms empty state: a 10px paragraph of backticked commands (`conduct`, `orchestrate --goal`, `recipe run --execute`, `swarm run <template> --execute`). No button.
- Fleet overview: two headings, two zeros, two gray sentences in a 920x672 window. The second sentence is jargon ("Managed Agents surfaces", "autopilot/conduct/orchestrate").
- Peer review: "Loading PRs..." with no elapsed time or cancel. If it shares the 30-second timeout, that is 30 seconds of a blank pane.
- Fix: one state component with four slots (icon, one plain sentence, one cause line, one primary action). Raw error text goes behind "Show details". Unconfigured is not an error: "No log set up for Cardem. [Set up log]". Remember the last sub-tab only if it had content.

### 10. Secondary text is too faint to read, and pane headers follow no single pattern
Files: live-09d-pane-discover.png, live-09c (inspector), live-09d-pane-matrix.png, plus all pane headers
- Discover: the language/level line ("go - intermediate") and the tag line ("#backend #api #service") are nearly the same value as the row background. They are the facets a user scans by.
- Monitor inspector: section labels OBSERVATION, CAUSE, RAW TRANSITIONS, FRESHNESS, SOURCE, REFERENCES are close to invisible.
- Matrix: the similarity scores at far right (0.31, 0.23) and the "0.01 s - 162 reused" stat are unreadable; if they matter, show them, and if not, remove them.
- Headers: five panes (Review & Merge, Activity timeline, Experiments, Agent runs, Peer review) spend a 48px band on a lone refresh icon. Others put a subtitle there. Refresh is a boxed button in six panes and a bare glyph in four. Titles mix Title Case ("Git Across Projects", "Standing Directives", "Run Reports") and sentence case ("Agent runs", "Runner control", "Peer review").
- Fix: set a floor for secondary text (about 55% white on these backgrounds; tertiary no lower than 40%). One header: title, one-line subtitle, right-aligned controls with refresh always last and always the same style, in a single 44px row. Pick sentence case.

---

## 2. Per pane

### Global Monitor (live-09c, live-09d-workpane-monitor, -900x560)
- Works: three-column structure is right for triage; "All sources current" with a green check is a good trust line; pagination is honest ("1-11 of 11").
- Fix: issue 1. Zeros and unknowns dominate.
- Fix: each signal row is five lines of mixed blue/white/orange text with no column structure. Make it a table: state, source, what, last checked.
- Fix: "Open canonical source" appears 11 times in the list and again in the inspector. Once, in the inspector, is enough.
- Fix: "Hidden: 21 workbench lanes, 1,131 names no longer registered - 40 older, not counted above" is a cleanup prompt rendered as a footnote. 1,131 stale names is either an action ("Clean up") or should not be shown.

### Usage (live-09d-usage-pane, live-09d-workpane-usage, -900x560)
- Works: the best pane in this set. Four cards with a number and a plain sentence each; honest caveats ("Claude only, at list price"); the chart is legible; it reflows cleanly at 900x560.
- Fix: "5.2B tokens" next to "97% cache share" means about 150M non-cache tokens. The headline number overstates work by ~30x. Lead with non-cache tokens or cost; put the total second.
- Fix: the "Where it went" table is monospaced with underlined links, unlike any other table in the app, and uses the left third of a 1400px card. Use the app's own row style and let it fill, or put a per-project bar beside it.
- Fix: up to six stacked info footnotes while loading. Group them under one "About these numbers" disclosure; keep only "still reading" visible.
- Fix: "Daily bars require a recorded date. Counting basis explains omitted records." is written for the implementer. Delete or rewrite.

### Agent runs (live-09d-workpane-agents, -900x560)
- Works: failure reasons in red under the run ("evidence-backed gate rejected", "goal not reached (blocked)") are the right content.
- Fix: two counter rows say the same thing (Awaiting: 0, Live: 0, Queued: 0 and then Queued (0) > Planning (0) > Awaiting (0) > Executing (0) > Finished (19)). Keep the pipeline, drop the first row.
- Fix: with nothing live, "Kill all" and "Clear sentinel" are the brightest things on screen and "Approve all awaiting" is disabled. Hide or mute brakes when there is nothing to brake.
- Fix: four Textem rows share the identical title "README: remove the stale roadmap phase range" with outcomes failed, done, done, killed. Group retries of one task into one row with an outcome trail.
- Fix: task text for the codex-media runs is three lines of a pasted brief including an absolute path. Clamp to one line with expand.

### Runner control (live-09d-workpane-runner, -900x560)
- Works: the split of Status / Configuration / Actions is a sensible order.
- Fix: issue 5.
- Fix: at full size the lower 250px and the status area are empty while the form sits in a 400px-wide strip at left. This is a settings sheet, not a pane.
- Fix: "Global Loadout or default: requested Commandem workers. CLI ceiling and account limits may reduce concurrency." Rewrite: "Up to 3 at once. Account limits may lower this."

### Run Reports (live-10c, live-10g, live-10i, live-10f) [fixture data]
- Works: the 7-day summary card (cost, tokens, quota events, per-provider line with "partial") is well judged; Debrief and Replay links on every row; the timeout state.
- Fix: the right-hand cluster (status, cost, duration, date) is not column-aligned because status strings differ in width. Fixed columns would make cost scannable.
- Fix: "done - not verified" is the most important state in the product's own thesis and is the dimmest text in the row. "verified - project tests" is green. Not-verified deserves amber.
- Fix: "provider=codex - model=gpt-6 - effort=medium" as a monospace line under every title. Use chips or drop to the detail.
- Fix: with 100 rows (live-10i) there is no grouping by day or project and each row is 75-110px. A dense table mode would show 3x as many.

### Debrief (live-10b) [fixture]
- Works: the model for the rest of the app. Labeled sections in the order a person asks them; "Unverified (vacuous)" in amber with three plain reasons; disabled actions carry the reason beside them.
- Fix: "Vacuous" needs no parenthesis if the next line explains it; consider "Unverified: the check proves nothing".
- Fix: "Run r-real" as a raw id under the title; show project and time instead, id on copy.
- Fix: the sheet has an internal scrollbar with about 40px hidden. Size the sheet to content.

### Replay and Context (live-10d, live-10e, live-10h) [failed-read only]
- Works: Try again is present and right-aligned.
- Fix: issue 9. Raw CLI error and absolute path as the message.
- Fix: "Structural alignment is descriptive; Experiments owns measured effects." is opaque and truncates at 900px.
- Fix: these were only captured in failure, so the success layout is unreviewed. That is a gap in the capture set.

### Review & Merge (live-09d-pane-branch-review, live-09f-idle-branchReview, min)
- Works: clear purpose, short list, diffstat per row; the idle capture adds a one-sentence summary of each change, which is the most useful line on the row.
- Fix: Review, Diff, Merge, Discard are four identical dark buttons. Discard is destructive and Merge is the goal; neither is distinguished. "Review" vs "Diff" is not self-explanatory.
- Fix: the summary line arrives late and changes row height (compare the two captures). Reserve the line.
- Fix: no age. The Commandem branch is dated 2026-10-13 in its name, a month old. "30 days old" should be on the row.
- Fix: the row title is the project; the branch name with timestamp-and-suffix is the second line. Show what the run was asked to do instead.

### Peer review (live-09d-workpane-reviews, -900x560)
- Unresolved spinner in both captures. Cannot judge content. The loading state itself: no scope ("across 63 repos"), no elapsed time, no cancel.

### Git Across Projects (live-09d-pane-git-rollup, live-09f-idle-gitRollup, min)
- Works: one row per repo, branch in monospace, Push +N buttons only where there is something to push. Dense and useful.
- Fix: issue 4 (lanes, "348 branches").
- Fix: "Tag..." is a truncated button label on a row with roughly 800px of empty space to its left.
- Fix: rows with a Push button are 4px taller than rows without, so the list rhythm stutters at Commandem, Huntem, Quantem, Scrubem, Textem.
- Fix: sort is ASCII (all capitalized names, then ambulettes, a tester). Sort case-insensitively, or better, by what needs action.
- Fix: "1 dirty, +1, 348 branches": "+1" is unlabeled. Write "1 ahead".
- Fix: "Pull all" sits beside a toggle and a refresh with the same weight. It touches 63 repos.

### Insights, titled "Activity" (live-09d-pane-insights, live-09f-idle-insights, min)
- Works: clean chart, readable labels, sensible Commits/Hours and 7d/30d/90d controls.
- Fix: issue 4. The data is duplicated per lane.
- Fix: 36px bars with 15px gaps: 15 rows fill a 950px pane. Half-height bars would show every project without scrolling.
- Fix: the title collides with Activity timeline.

### Activity timeline (live-09d-workpane-activity, -900x560)
- Issue 6. Additionally: date headers switch format ("Today", "Yesterday", "Nov 3, 2026") which is fine, but the year is noise within the current year.

### Matrix (live-09d-pane-matrix, live-09f-idle-matrix, min)
- Works: visually striking.
- Fix: 162 unlabeled dots in rings, no edges, no visible selection. It encodes project by color with 20+ colors, several indistinguishable (three reds, two yellows). A cold reader learns nothing.
- Fix: the legend overflows the right edge with no scroll affordance.
- Fix: the only actionable content is the two "Related conversations" rows at the bottom, in 60px of a 950px pane.
- Fix: three unlabeled icon buttons top right.

### Standing Directives (live-09d-pane-brief, min)
- Works: a real editor with line numbers; the one-sentence explanation is clear about what Save & Apply does and that nothing runs.
- Fix: the pane does not say the one thing the owner needs: how many projects are out of date with this text.
- Fix: the first four lines are an HTML comment addressed to the file's editor, repeating the subtitle.
- Fix: "Dry-run (commandem brief)" should be "Preview changes".
- Fix: source is hard-wrapped at 72 columns, so at min width lines wrap twice with orphan words ("this", "is a", "access").

### Discover (live-09d-pane-discover, min)
- Works: consistent rows; segmented tabs; filter field.
- Fix: issue 10 contrast on the two metadata lines.
- Fix: "Use..." is truncated and has a second chevron to its left with no label. Two unexplained disclosure controls per row.
- Fix: "Library" vs "Recipes" tabs: the Library tab's field says "Filter your recipes" and lists built-ins. The distinction is not visible.
- Fix: every row carries a "builtin" chip. If all rows have it, it is a section header, not a chip.

### Automations (live-09d-workpane-automations, -900x560)
- Works: the effect graph (Event > Condition > Notify > Result) explains the rule in one glance.
- Fix: one automation exists. A master-detail pane with a 200px list for one item is mostly empty: the lower 380px is blank.
- Fix: two hashes on screen as copy. "Arm..." with no state shown: is it armed? The only hint is "user started watch" in tiny text at bottom left.
- Fix: Contract table: "Scope *", "Owner local-user", "Authority local-notification", "Permission notification.local" are four ways of saying "notifies you, on this Mac".

### Experiments (live-09d-workpane-experiments, -900x560)
- Works: one-line hypothesis per study in plain words.
- Fix: the title "Experiments" appears twice, 100px apart.
- Fix: the status line is entirely red for four studies ("inconclusive - 30 cells - descriptive - DRIFT"), including neutral facts like cell count. "DRIFT" is unexplained. "unclassified" on six of ten.
- Fix: spacing is uneven: entries with a description get 55px, those without get 29px and look glued together.
- Fix: titles are blue monospace link-styled; whether they open anything is unclear. Content occupies the left 40%.

### Fleet window (live-11, live-12, live-13)
- Works: live-13's two-column list/detail is the right shape; worker rows state role, model and task.
- Fix: different visual language from the main window: saturated blue segmented control (main uses gray), flat background (main has a gradient), larger bold title with icon. It reads as a different app.
- Fix: Overview is two zeros. An overview with nothing should offer the one next step (start a swarm, add a node) or not be the default tab.
- Fix: toolbar labels truncate at the default window size: "Steer a...", "Budget...", "Add wor...". Either widen or use icons with tooltips.
- Fix: "[Open run] - [Steer] - [Budget] - [Kill]" bracketed underlined text links are a terminal idiom. Use small buttons; Kill should not be a 10px red link next to three benign ones.
- Fix: "running incomplete" and "launched executing" are pairs of states with no labels. "0v 0x 1... 0[skull] 22d" needs words.

### Project tab: Monitor (live-15f, live-15f2, live-15j)
- Works: Control is plain: Process, Checks, Open in. "Failing: Standard patches, BG patches - 47m ago" with Run check beside it is exactly right.
- Fix: the failing checks are stated three times within 100px (chip strip under the tabs, the Checks row, and the sidebar subtitle).
- Fix: three rows in a 900px pane. This content belongs on Overview.
- Fix: Log tab, issue 9.

### Project tab: Review (live-15g, live-15g3)
- Works: History is a good session list with search, agent filter and a clear "Select a session" placeholder.
- Fix: News is headed "Roadmap" with In flight / Queued / At risk / Shipped, which duplicates Plan. Below it "Project news" holds one item, 15 days old, in a 560px box, with a stray "Recent activity" label at the bottom and nothing under it.
- Fix: session rows use "2026-10-30T03:35" and an unexplained "default".
- Fix: "43784 msgs" on one session with no size warning; "14+ msgs" on another. Inconsistent count format.

### Project tab: Code and Terminal (live-15h, live-15h2, live-15i)
- Works: file tree is clean and native-feeling; change dots on AGENTS.md / CLAUDE.md / GEMINI.md are subtle and useful.
- Fix: the tab is labeled "Code" until selected, then relabels itself "Files" and becomes a pulldown (Files, Search, Diff). Monitor and Review use a second-row strip; Terminal uses a centered segmented control. Three sub-navigation patterns in one tab bar.
- Fix: in live-15g3 the tab spacing differs from the other captures (wider gap after Chat), so tabs shift position between selections.
- Fix: Terminal empty state has both a "+" and a centered "New Terminal", plus a "Refresh" whose purpose with no terminal is unclear. "History: Ctrl-A, then [." assumes the reader knows it is tmux.

---

## 3. Cross-pane inconsistencies

- Time formats, five of them: "4:24 AM" (Activity), "2026-11-04T21:39:47.586768Z" (Agent runs, Monitor), "11-01 06:17" (Run Reports), "2026-10-30T03:35" (History), "15d ago" (News, sidebar).
- Refresh control: boxed button (Review & Merge, Experiments, Automations, Run Reports, Replay, Context, Git) vs bare glyph (Activity timeline, Agent runs, Monitor, Matrix). Position varies between the header band and the filter row.
- Header band: empty 48px band (five panes) vs subtitle directly under the title (Runner, Brief, Run Reports) vs subtitle plus controls (Monitor, Automations, Matrix).
- Title casing: Title Case in four panes, sentence case in six.
- Button casing: "Kill all" (Agent runs) vs "Kill All" (Runner); "Stop all" (Fleet).
- Status vocabulary for one concept: "done" chip (Agent runs), "done - not verified" (Run Reports), "Finished (19)" and "Terminal: 19" (Agent runs header), "Unverified (vacuous)" (Debrief).
- Run settings: "mode=default profile=default" (Agent runs), "provider=codex - model=gpt-6" (Run Reports), "claude/sonnet/medium - account default" (Fleet), "example-agent - gpt-6-astra - medium - default" (Debrief). Four layouts of the same facts.
- Error states: centered card (Run Reports) vs inline banner with raw text (Replay, Context) vs monospace dump (project Log).
- Sub-navigation: strip (Monitor, Review), relabeling pulldown (Code), centered segmented control (Terminal), left-aligned segmented control (Discover, Usage, Replay).
- Segmented control color: gray selected state in the main window, saturated blue in Fleet.
- Lists: card rows with rounded backgrounds (Git, Discover, Run Reports, Review & Merge), hairline-separated rows (Activity, Agent runs, History), bare text (Experiments, Usage table).
- Content width: Experiments, Automations, Runner and the Usage table use the left 30-40% of a 1450px pane; Git and Run Reports stretch one row across all of it with a dead zone in the middle. No pane sets a readable max width.
- Background: a green radial glow sits right of center in every main-window pane. Text contrast differs depending on whether a row crosses it (visible on Git rows 5-12 and the Usage cards).
- Workbench lanes: hidden in the sidebar and (per its own footer) in Monitor, shown as projects in Insights and Git.

---

## 4. Merge, cut, or demote

- Merge Agent runs + Runner control + Run Reports into one "Runs" pane (Now / History / Groups). Reason: issue 2. Three panes, one object, duplicated brakes.
- Fold Fleet into that pane as the Groups segment and a Nodes section. Reason: with no nodes and no swarms it is an empty separate window in a different visual style; when populated it shows runs again.
- Merge Replay, Context and Debrief into one run-detail view with three tabs, opened from a run row. Reason: none of them is meaningful without a selected run, and as standalone panes they open onto an error or an empty inspector.
- Merge Review & Merge and Peer review into one "To review" pane with two sections (agent branches, pull requests). Reason: same job, review then merge; two panes with near-identical names.
- Cut Activity timeline as a pane; fold check transitions into Monitor and the project's Checks tab. Reason: in the owner's real data it shows one flapping check and nothing else.
- Merge Insights into Usage as a "Commits" card or tab. Reason: one chart, and it is the output side of the same question Usage answers on the input side.
- Demote Matrix to an experimental view behind Discover or a menu. Reason: no labels, no readable relationship, the only actionable content is two rows at the bottom. It also exists per project under Review.
- Demote Automations to a Settings section until there is more than one. Reason: one rule, mostly empty pane, heavy internal vocabulary.
- Demote Standing Directives to Settings, keeping a "N projects out of date" line on Home. Reason: edited rarely; it is configuration.
- Demote Experiments to a project-level tab on the project that declares them. Reason: read-only list, ten rows, specific to one or two repos.
- Project Monitor > Control: move its three rows to Overview and drop the sub-tab. Project Review > News: drop the Roadmap block (lives in Plan).
- Keep as first-class: Monitor (after issue 1), Usage, Git Across Projects, Runs (merged), To review (merged), Discover.

Net: 16 global panes in this set become 6.

---

## 5. Quick wins and larger redesigns

Quick wins (each is copy or a formatter, no layout change):
1. One timestamp formatter everywhere: local time, no seconds, relative under 24 hours. Removes the microsecond UTC strings from Agent runs, Monitor and History in one change.
2. Fold workbench lanes into their base project in Insights and Git Across Projects. Fixes the duplicated commit counts and the "348 branches" repetition.
3. Rename and recase: "Clear sentinel" to "Lift stop", "Install launchd" to "Start at login", "Dry-run (commandem brief)" to "Preview changes", "Recent (terminal)" to "Finished", "Tag..." and "Use..." untruncated, "Kill all" one casing. Give the Insights pane a title that is not "Activity".

Larger redesigns:
1. Monitor as a triage list. Top: the same items the sidebar counts, each with one action. Middle: provider headroom as bars (Codex 53% and 33% used are the only real capacity numbers on the screen today, and they are buried in row 7 and 8 as prose). Bottom: "All signals" collapsed. Unknown is gray, never orange.
2. One Runs pane with a shared run row and a shared run-detail view. The row: outcome dot, project, one-line task, verified state in a fixed column, cost, duration, when. The detail: Debrief as the default tab, then Replay and Context. Runner state and the brake live in the pane header. This replaces five surfaces and gives the run-settings and status vocabulary one home.
3. A shared pane scaffold: one header (title, subtitle, controls, refresh last), one state component (loading with scope and elapsed time, empty with a next step, error with plain sentence and details disclosure), one list row style with a dense variant, a content max width, and a defined behavior under 1000px (rails collapse, inspectors become sheets, toolbar overflows). Most of section 3 disappears if panes are built on it.
