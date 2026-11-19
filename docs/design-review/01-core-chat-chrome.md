# Design review 01: window frame, chat, and everyday core

Source: /tmp/persona-live/ (composited captures, 2026-11-12, 1707x952 unless noted). All 31 assigned captures were read.
Harness log says every one is `composited, opaque=100%` except live-07d-persona-picker (82%, a popover, expected).

Caveats on evidence, up front:
- Static frames only. Nothing here judges motion, hover, focus rings, or keyboard flow.
- Pixel offsets are read off the PNGs by eye (+/- 3px). Treat "about 10px" as "visibly off", not a measurement.
- Composer text "the quick brown fox fixes layout depth..." is harness filler, not product.
- live-01d and live-01e are visually identical (both "Loading conversation..."). They prove nothing visible about the
  toolbar-underline preference; the only difference is the sidebar (Active 4 -> 5). Not reviewable for their stated purpose.
- Several captures show the owner's real chat content, including a phone number, a street address and an email. Do not
  publish these PNGs as-is.

---

## 1. Top 10 issues, ranked by owner impact

### 1. "What needs me" has four different answers on screen at once
- Files: live-00-home, live-09-notification-center, live-15b-overview-tab, live-15d-bar7-2-overview
- What: sidebar filter says `Attn (8)`; Home card says `Needs you 10` (+ `Waiting 10`); bell tab says `Notifications 8`.
  The lists do not match either: Home lists stalled sessions for McBotem and Textem, which the sidebar files under
  Active ("waiting for input"), and Home omits Cardem / Quantem / quota-wait-probe / repo1, which lead the sidebar's
  Needs attention group and the Inbox. Worst case: Cardem Overview shows a red `Checks 2 failing` card and, 20px
  below it, a green check with `Nothing needs you. No approvals, plans or runs are waiting.` while the sidebar has
  Cardem at the top of Needs attention. Home also says `Working now 1` beside `Running 0`.
- Why: this is the product's one promised glance. Three counts and a self-contradicting project page teach the owner
  to trust none of them.
- Fix: one count, one list, one vocabulary. Pick the Home tiering as the source; the sidebar pill, bell badge and
  Overview line all render that number and link to that list. On Overview, the "Nothing needs you" line must be
  computed from the same reasons the sidebar uses (failing checks included), or be reworded to its true scope
  ("No approvals or plans waiting") and never sit under a red card. Rename `Running 0` or make it agree with Working now.

### 2. The chat transcript reads like a log viewer, not the center of the product
- Files: live-07-chat-document, live-07c-chat-notice-row, live-15d-bar7-1-chat, live-01c-activity-projects
- What: every message, prose included, is set in a large monospace face inside a flat gray slab about 550px wide,
  pinned left in a pane 1400px wide; roughly 60% of the transcript area is empty. The user bubble is a saturated
  mid-green block with pale-green monospace text (the lowest-contrast body text in my set, and the only green surface
  in a blue-accent app). A final answer ("I'm not blocked and have nothing left to continue...") carries the caption
  `Reasoning step`. Sender labels (`Claude`, `You`, `System`) are 11px gray with a 5px dot. The per-message action row
  is four unlabeled 12px icons.
- Why: chat is the main function. Monospace prose is slower to read, the narrow slab wastes the widest pane, and the
  green bubble is the loudest thing on screen while carrying the least new information.
- Fix: proportional face for prose, monospace only for code/fenced blocks; a readable measure (about 70-80 characters)
  centered or left with a fixed gutter; user bubble as a tinted neutral or accent-tinted surface with primary-color
  text; drop or correct `Reasoning step` on final answers; raise sender labels to the secondary text style.

### 3. Raw CLI strings and internal vocabulary are shown as interface copy
- Files: live-09-notification-center, live-01c-activity-* (Roadmap pane), live-15l-* (Monitor Log), live-15k, live-07e, live-00-home sidebar
- What, verbatim from the captures:
  - Inbox rows: ``agent idle 5h after its last reply - `commandem nudge portfolio-scarcrux-com` to continue it``;
    ``review the finished run: `commandem log Quantem`, then `commandem next Quantem` ``;
    ``land the claude-1, claude-2, claude-4, codex-agent-team-readiness, ... `commandem workbench land claude-1 Commandem` (resolve a conflict if it refuses)``.
  - Roadmap "Next" card: `Define the Campaigns this roadmap is working toward (roadmap --add-campaign "...").`
  - Monitor > Log empty state: `commandem: no log resolvable for Cardem. last_completion: "" log_glob: "" ...completion_marker is tripped.`
  - Plan detail: `Replace with real phases: \`commandem roadmap <project> --add ...\``, placeholder `Dependencies: Project@m-id, ...`, badge `MISSING`.
  - Suggestion chip: `--- RECOVERED CONTEXT (what the just-complete...`.
  - Sidebar: `running (pid 50724)`; chat: `re-seed ledger`, `fact(s)`, `check(s)`, `no replayable messages`.
- Why: the app sits in front of the CLI so the owner does not have to read it. Each of these is a button the UI
  declined to draw.
- Fix: every row gets a plain sentence plus a real action button (Nudge, Open log, Land, Add campaign). The command
  may live in a tooltip or a "copy command" affordance. Filter recovered-context blobs out of suggestion sources.
  Monitor > Log gets a designed empty state ("No log configured for Cardem" + Open settings).

### 4. The project tab bar moves every time the project changes, and long names are never truncated
- Files: live-01-window-default, live-07-chat-document, live-15f-overview-* (3), live-15k-bar7-long-name-59chars
- What: tabs start immediately after the project title, so the Chat tab sits at about x=385 (ambulettes), 358 (Cardem),
  350 (beacon), 460 (a tester-3D-Portfolio) and 815 (the 59-character name). The 59-character title is drawn in full at
  title size and consumes about 530px. Tab labels also change width (`Review` vs `Review · 15 news` vs `Review · 4 news`).
  The hairline under the tabs starts at the first tab and stops at the end of `Terminal`, mid-pane.
- Why: seven tabs the owner hits hundreds of times a day have no stable position; switching projects moves every
  target. The floating partial rule looks unfinished.
- Fix: fix the tab strip's left edge (title in a fixed-width, tail-truncated slot with tooltip, or title moved to the
  window title area). Put the news count in a badge that does not change label width. Run the rule the full pane
  width or remove it and keep only the selected-tab underline.

### 5. Content bleeding through chrome: the ghost strip, and a green glow under the Inbox
- Files: live-01-window-default (ghost); live-09-notification-center, live-09b-needsyou-approvals (glow)
- What: in live-01 the Home page's rows (`Roadmap  Now, Next and Later across your projects`, `Activity  Commits, runs,
  checks and deploys`, and the `Add Project / Command palette / Usage / Health / Monitor` button row) are drawn faded
  across the project tab bar and the chat-tab row; `Activity` overprints the `Claude` chat tab. This is the known ghost
  issue, here at window scale, and it is not in 01d/01e taken a second later, so it is a leaving-view frame, not a
  steady state. Separately, both Inbox captures show a large soft green bloom on the right half of the pane: the green
  user bubble of the chat underneath showing through the overlay's material.
- Why: the first is the single most "broken" looking frame in the set. The second makes an empty Approvals page look
  stained and ties its color to whatever chat happens to be underneath.
- Fix: I cannot name the mechanism from PNGs (hypothesis: Home is removed with an animated transition while the detail
  view is already laid out beneath it). Convict it with a frame-by-frame capture of Home -> project before changing
  code. For the Inbox, give the super-pane an opaque background; a full-pane overlay gains nothing from vibrancy.

### 6. Sidebar rows are dense but say little, and the footer collides with the list
- Files: live-00-home, live-07-chat-document (same sidebar in every wide capture)
- What: (a) subtitles cut at about 28 characters: `investigate failing check(s): S...`, `land the claude-1, claude-2,...`,
  `review the finished run: \`com...`. (b) `working 1m ago · idle · main,...` states two opposite things. (c) two
  unexplained badges per row, a blue `9+` and a gray `17 v`; with both present the name itself truncates
  (`portfolio-sc...`). (d) the filter is `All | Attn (8) | Active (4)`, an abbreviation in a control with room for
  icons instead, followed by three unlabeled icons. (e) the `connected · updated 12:35:30` line is drawn over the
  last list row (BGCCGB's subtitle is clipped behind it) with no divider. (f) `quota-wait-probe` and `repo1`
  ("debug the error in repo1") sit in Needs attention; they read as test fixtures in the owner's real list.
  (g) a permanent `? Set up your profile` row.
- Why: this column is on screen in every state. Truncated reasons force a click to learn why a project is flagged.
- Fix: write short reason labels for the sidebar (`2 checks failing`, `7 workbenches to land`, `Idle 5h`), not the
  CLI suggestion string. Show one state, not `working · idle`. One badge, with the second moved to hover or the row's
  trailing edge. Give the footer its own bar with a top border and inset the list. Offer to archive probe projects.

### 7. Overview spends its best space on empty boxes and its worst on disclaimers
- Files: live-15b-overview-tab, live-15f-overview-* (3), live-15g-overview-* (3)
- What: six stat cards are about 170px tall with two or three lines of content and a link pinned to the bottom, so
  each has about 80px of dead middle; the row stops about 200px short of the pane's right edge while every section
  below runs full width. The Tokens card crams five lines of caveat (`Claude only: about $13.06 at list price, not an
  invoice / Totals are a lower bound`) under the number. Under the chart sit five body-size methodology lines
  (`Codex cumulative totals are converted to per-event deltas first...`, `(stream=subagent)`, `Not read: Aider,
  Antigravity, Copilot, Goose, Grok, Local, Muse`); on beacon they appear with no chart at all. Beacon also shows
  `Recorded chat candidates  0 linked chats: 0 verified, 0 failed, 0 unverified. Recorded isolated chat candidates
  only; unlinked/shared chats remain Unverified and are not counted. Later edits are not certified by an earlier check.`
  The Agents card says `Unknown: owner or process state could not be confirmed` and `Claude lane 5 Unknown`. On
  Cardem the left column under Agents is a 340px void beside a full Missions list. `More Missions are open. See the
  Missions tab.` names a tab that is labelled `Plan`.
- Why: the page a project opens to is half padding, half legal notice; the one useful block (Missions with progress)
  is squeezed into the right half.
- Fix: cut card height to content (about 96px) and stretch six across the full width; collapse all methodology into
  one `How this is counted` disclosure; hide zero-data sections (no chart, 0 jobs, 0 chats) behind a single "No
  agent activity in 30 days" line; let Missions take the full width when Agents is short; fix the tab name.

### 8. Chat's empty and notice states are vague, inconsistent, and one looks like a bug
- Files: live-01b-sidebar-compact, live-07b-chat-tabs, live-07c-chat-notice-row, live-01d
- What: three different empty states for the same pane: `Loading conversation...`; `No messages to show yet / This
  session had no replayable messages. Send a message to continue it.`; and `Chat with First about Cardem` (who is
  "First"? It reads as a leaked placeholder or a first-name field). The notice row `Set up Claude for this chat` +
  `Set up` does not say what gets set up or why the chat is not already usable. On the right edge three icon-only
  controls stack within 55px (`+`, `... v`, and a circled-dots icon) with no labels and no shared alignment
  (the third sits 8px right of the second). The secondary line under each empty state is very dim on the dark
  background; `Tool prompts from live chats appear here.` in live-09b is close to invisible.
- Why: a new tab is the most common chat moment; the owner should see who they are talking to and one action.
- Fix: one empty-state component: agent + model on line one, one primary button (`Resume latest session`) when a
  session exists, one hint line at secondary contrast. Replace `Set up` with the actual choice (e.g. `Choose model
  and permissions`) or remove the row when defaults apply. Merge the three right-edge icons into one menu.

### 9. At 957px the title bar collides and the sidebar does not give way
- Files: live-15l-bar7-resize-957-step5 (also 1407-step2 for comparison)
- What: at 957 wide the sidebar toggle and the Home icon overlap at about x=235-250 (drawn on top of each other);
  the center icon group has slid left into the sidebar's title-bar region. The sidebar keeps its full 258px (27% of
  the window). The tab bar itself degrades well: inactive tabs collapse to icons, the active one keeps its label.
  At 1407 everything holds.
- Why: half-screen tiling on a laptop is an everyday width for this owner; overlapping title-bar icons are a visible
  defect and a mis-click risk.
- Fix: give the leading icon group a minimum width and drop center items into the overflow menu in priority order
  (broadcast, list first); auto-switch to the compact rail below about 1000px.

### 10. Lists whose rows cannot be told apart
- Files: live-01b-sidebar-compact, live-01c-activity-agents
- What: the compact rail shows monogram circles only: five `D2`, two `A`, two `B`, two `C`, distinguished by a
  background color that carries no meaning; no tooltips are visible and the last avatar is cut by the window edge.
  Agent runs shows eight consecutive rows titled `Commandem-codex-ch...` with the identical description
  (`Owner request 2026-11-07: work through the post-talk queue. Sandbox notes: use...`), each with a red monospace
  `failed`; the panel is a red wall with no time, no cost and no grouping.
- Why: the compact rail is the mode a power user picks to get space back, and it is currently unusable past about
  ten projects. The runs panel hides "one job failed eight times" behind eight rows.
- Fix: rail: use the project icon where one exists, a two-letter monogram derived to be unique within the registry,
  and a hover label; keep the attention-group separators. Runs: collapse identical consecutive runs into one row
  with a count (`failed x7, killed x1`), show relative time, and truncate the title from the middle so the suffix
  that differs survives.

---

## 2. Per screen

### live-00-home
- Works: Needs you is first, each row has project, state chip, agent chip, age and one action; `+5 more` is honest.
- Fix: counts disagree with sidebar and bell (issue 1); `Running 0` next to `Working now 1`.
- Fix: all five visible rows say `Stalled`, with two near-identical reasons (`session went quiet; cause unknown`,
  `stopped mid-job: the agent finished a step and nothing moved`). The chip adds nothing when every row has it; sort
  or group by reason instead. Ages are not ordered (2h 11m, 36m, 5h 50m, 21h 57m, 5h 50m).
- Fix: the Needs you card's right edge sits about 10px outside the Working now / Start work / Roadmap / Activity cards.
- Fix: `Start work`, `Roadmap`, `Activity` are three full-width collapsed cards followed by a loose row of five
  chrome-style buttons; the lower half of Home is navigation furniture. Fold the buttons into the header.
- Fix: header `Quota codex 7d 53%` is lower-case and shows one provider; the chat composer shows `Weekly 48%` for
  another. Same concept, two labels, two places.
- Fix: a close (x) button on Command Center, top right; unclear what closing Home means.

### live-01-window-default
- Broken frame: Home content ghosting through the tab bar and chat-tab row (issue 5). Review as a defect, not a design.
- Otherwise identical to 01d.

### live-01b-sidebar-compact
- Works: gives the chat the full width; five tool icons at the top are legible.
- Fix: monogram collisions (issue 10); no divider or label between tools and projects; attention grouping is lost.
- Fix: empty-state copy `no replayable messages` (issue 8); the `Set up` row floats at the far right, 1500px from its sentence.

### live-01c-activity-projects
- Works: the full layout reads clearly; selected project highlighted; checks strip absent when nothing fails.
- Fix: transcript slab width and monospace (issue 2). Real personal data in frame.

### live-01c-activity-files
- Works: tree is compact and scannable; filter field present.
- Fix: every file carries a green dot with no legend; when everything is marked, nothing is. `.DS_Store` is listed.
- Fix: names tail-truncate (`complaint_committee_audit_202...` three times, identical); middle-truncate instead.
- Fix: right pane shows `Loading roadmap...` under a header of four zeros; show the skeleton or the numbers, not both.

### live-01c-activity-changes
- Works: `Open full Diff` is an obvious primary action.
- Fix: rows are about 40px tall for one line of text, twice the Files tree's rhythm; 19 rows fill the panel.
- Fix: every row is a yellow `?`; say `Untracked` once as a group header. Here names are middle-truncated
  (`complaint_com...t_2026-11-09.md`), the opposite of the Files panel one click away.

### live-01c-activity-search
- Fix: the field says `Search in ambulettes...`; the empty state says `Search across all registered projects using
  git grep`. Opposite scopes, and `git grep` is an implementation detail.
- Fix: the empty-state text is left-aligned under a centered icon and title.

### live-01c-activity-agents
- Fix: indistinguishable rows, red wall (issue 10). `failed` / `killed` / `done` are monospace here and nowhere else.
- Works: `Open agent workspace` footer gives a way out.

### Roadmap side pane (visible in all 01c captures)
- Fix: CLI in the `Next` card (issue 3). Two stacked banners: `Comment counts are updating.` (status nobody asked for)
  and an orange `Direct roadmap read is unavailable. Showing roadmap data from Plan.` (an error phrased as plumbing).
- Fix: two empty messages at once: `No missions yet - add the first one below.` and `No Missions here. Nothing
  matches this scope. Pick another scope, or Show Done.` The second is wrong when there are no missions at all.
- Fix: "below" points at `+ Add a mission...`, 10px dim text clipped by the window's bottom edge.
- Fix: two vocabularies for one thing: `IN FLIGHT / QUEUED / AT RISK / SHIPPED` above, `Now / Next / Done` below.

### live-01d-toolbar-underline, live-01e-toolbar-preference-restored
- Not reviewable for their purpose; identical loading frames. The loading state itself is fine (centered spinner + label).
- Note: the composer is fully enabled while the conversation is still loading.

### live-07-chat-document
- Works: per-message actions and timestamp sit close to the message; the scrollbar is native.
- Fix: issue 2. Also the list bullets are a different glyph and weight from the body, and the blockquote bar is 3px
  of light gray inside an already-gray slab, so quoted lines barely differ from body lines.

### live-07b-chat-tabs
- Works: two chat tabs with close buttons are clear; `Resume latest Claude session` is the right primary action.
- Fix: `Chat with First about Cardem` (issue 8). Tabs named `Claude` and `Claude 2` will not scale to five lanes;
  name by persona or first prompt.

### live-07c-chat-notice-row
- Works: `A previous chat may have been interrupted` + `Continue` is plain and actionable.
- Fix: the composer's last visible line is cut through the middle of its glyphs at the bottom edge; clip on a line
  boundary. The `Latest` pill sits on the same line as the System message it floats over.
- Fix: `Restored 9 fact(s) from this session's re-seed ledger (resumed after an earlier compaction).`

### live-07d-persona-picker
- Works: native menu look, checkmark on the current item.
- Fix: named personas and bare roles are interleaved (`Commander · Orchestrator`, then `Orchestrator`; `fable ·
  Reviewer`, then `Reviewer`). Group them: your personas first, built-in roles under a divider.
- Fix: `Owner's Eye doctor reporter · Tester` wraps to two lines with a hanging `· Tester`; widen the menu.

### live-07e-persona-switched
- Works: the system line `Persona: Reviewer. Applies on your next message; history is kept.` answers the two
  questions a switch raises.
- Fix: the reviewer's note is right-aligned in a brown bubble that runs to the pane edge, past the margin every
  other element respects. Right-aligned reads as "you said this".
- Fix: suggestion chips: one is a raw context dump (issue 3), three end in `(Recommended)`, two are truncated, and
  the row is clipped at the right. Recommend at most one.

### live-08-project-switcher
- Works: recent projects with last event; selection highlight is clear.
- Fix: the popover floats over the middle of the transcript, anchored to nothing visible (not the search field, not
  the title). No type-to-filter field is shown.
- Fix: row heights vary (a two-line name, and `ambulettes` with no subtitle); status dots repeat the sidebar's
  without its grouping.

### live-09-notification-center
- Fix: CLI copy (issue 3). All eight rows wear the same red triangle and `ATTENTION` caps, so severity carries no
  information; "idle 5h" and "checks failing" look equally urgent.
- Fix: `Dismiss` / `Open` appear only for the selected row and sit outside its card, under the right corner, reading
  as actions for the row below.
- Fix: `Clear Board` vs `Clear All`: the difference is not stated. A lone `8` pill sits to their left repeating the tab badge.
- Fix: green bloom (issue 5). One row is elided in the middle of a list of names (`codex-idle-tab-deliv...x-site-hero`).

### live-09b-needsyou-approvals
- Works: correct, calm empty state with an icon.
- Fix: secondary line is nearly invisible; green bloom makes an empty page look tinted.
- Fix: Approvals says zero while Home says ten things need you; the tab order puts the empty tab first.

### live-15b-overview-tab, live-15d-bar7-2-overview (Cardem)
- Works: red `2 failing` card is the first thing seen; Missions list with progress bars is the best block in my set.
- Fix: `Nothing needs you` under a failing card (issue 1); void under Agents; card dead space (issue 7).
- Fix: `Saved data, read just now` is two statements about freshness; say `Updated just now`.

### live-15d-bar7-1-chat
- Works: checks strip (`Standard patches failed`, `BG patches failed`, `1 passing`) is compact and specific.
- Fix: the gap between Chat and Overview is wider than between other tabs here and narrower in the a tester capture.
- Fix: `Claude Default · Provider default` says "default" twice and names no model.

### live-15f-overview-*-single (a tester, Commandem, beacon)
- Works: Commandem's Agents list (lane, state, last turn, Open chat) is a clear at-a-glance block.
- Fix: beacon is the empty-project case and it is the longest page: five sections that each say "nothing".
- Fix: `None` and `Unknown` are set at headline size in dim gray; they read as disabled controls.
- Fix: stat card height differs between projects (taller where the Tokens caveat wraps), so the page below shifts.

### live-15g-overview-*-two-pane
- Works: cards reflow 6x1 to 3x2 cleanly; tabs collapse to icons with the active label kept.
- Fix: the divider between panes is nearly invisible; the left pane's scrollbar looks like the divider.
- Fix: inactive tabs become five unlabeled 12px icons; `Open Missions` is a blue text link while `Open chat` is a
  filled button in the same card family.
- Note: both panes show the same project and tab, so this capture cannot show how two different panes differ.

### live-15k-bar7-long-name-59chars
- Works: nothing overlaps at 1707.
- Fix: title is not truncated (issue 4). The detail panel repeats the name as a monospace id wrapped over two lines.
- Fix: detail panel inputs: `Start YYYY-MM` / `End YYYY-MM` placeholders are cut off; the Gate card is clipped at
  the bottom. The mission row is `Grokking-the-... - No check  Define the roadmap` with the title in the third column.

### live-15l-bar7-resize-1707 / 1407 / 957
- Works: tab bar collapse at 957 is the right behaviour.
- Fix: title bar collision at 957 (issue 9); sidebar holds 258px at every width.
- Fix: Monitor > Log shows a raw CLI error as its content (issue 3). Sub-tabs (`Control Messages Checks Log Config`)
  are a third tab style.

---

## 3. Cross-screen inconsistencies

1. Tabs, four styles: project bar (icon + label, underline); chat tabs (label + close, underline); Plan / Monitor
   sub-tabs (small text, blue pill); Inbox (icon + label, blue text, no underline or pill).
2. "Needs me" count: `Attn (8)`, `Needs you 10`, `Waiting 10`, `Notifications 8`, `Nothing needs you`.
3. Words for the same state: `Needs attention` / `Attn` / `Needs you` / `ATTENTION` / `Waiting`;
   `Missions tab` vs a tab labelled `Plan`; `In flight / Queued / Shipped` vs `Now / Next / Done`.
4. Quota: `Quota codex 7d 53%` with a bar (Home) vs `Weekly 48%` in 10px green (composer).
5. Truncation: tail in the sidebar and Files; middle in Changes and one Inbox row; none for the project title.
6. Status text: monospace red `failed` (Agent runs), red sentence-case chips with an x icon (checks strip),
   amber `Stalled` chips (Home), gray `MISSING` caps badge (Gate), red `ATTENTION` caps (Inbox).
7. Row actions: filled `Open chat` buttons (Home, Agents), blue text link `Open Missions`, chevron links
   `Monitor >` in cards, detached `Dismiss` / `Open` in the Inbox.
8. Row height: Files about 19px, Changes about 40px, sidebar about 41px, Agent runs about 57px, in the same column.
9. Empty states: centered icon + title + hint (chat, approvals, missions), left-aligned hint under a centered title
   (search), a bare sentence (`No commits in the last 30 days.`), a raw CLI error (Monitor Log).
10. Refresh: a labelled `Refresh` button (Overview, Log), a bare circular-arrow icon (side panels), and two
    different arrow icons side by side in the Roadmap header.
11. Message alignment: user right in green; a reviewer note also right, in brown; system left with no surface.
12. Right margin: Home's Needs you card, the reviewer note bubble and the pane's standard inset are three different values.
13. Lazy plurals: `check(s)`, `fact(s)`, next to correct ones (`1 file changed`, `26 files changed`).

---

## 4. Quick wins and larger redesigns

### Quick wins (under an hour each)
1. Reword the Overview line so it cannot contradict the card above it: compute it from failing checks too, or change
   the copy to `No approvals or plans waiting`. Fix `See the Missions tab` to `Plan` in the same pass.
2. Give the Inbox and Home super-panes an opaque background (removes the green bloom), and raise the empty-state
   hint lines to the secondary text colour.
3. Sidebar footer: move `connected · updated` into its own bar with a top border so it stops covering the last row;
   rename `Attn` to `Needs you`.

### Larger redesigns
1. One attention model, rendered everywhere. A single ordered list with a short human reason and one action per item;
   sidebar group, Home card, bell badge and Overview line are four views of it. Retire the CLI suggestion string as
   display copy.
2. Transcript typography and layout. Proportional prose, monospace code, a fixed readable measure, a quiet user
   bubble, visible sender identity (agent, persona, model), and one empty-state component. This is the pane the
   product is judged on.
3. A stable project header. Fixed tab positions, truncated title, one tab component shared by the project bar, chat
   tabs, sub-tabs and Inbox, and a defined collapse order for the title bar down to about 900px with an automatic
   compact rail whose avatars are unique.
