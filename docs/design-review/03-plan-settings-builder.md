# Design review 03: Plan, Settings, Setup and builders

Reviewer: fable (read-only). Captures: `/tmp/persona-live/` (taken 12:35-12:48 today) plus two in `/tmp/ab-live/`.
All captures were written by the compositor path at 100% opaque, so what is on them is what the window drew.

## Read this first: what these captures can and cannot show

- **The harness run that produced them FAILED.** `live-snapshots.log` ends with `FAILING: a named state failed`. The failed state is the Operation flow: `phase=selectable-missions result=failed reason=wait-timeout` after 32s. So `live-01h-operation-failed-state.png` is a harness failure capture, not a product error state. It shows an ordinary Plan Table. Nothing in this set shows the Operation preview, a real error state or a real empty state for Plan.
- **Three Plan captures use fixture data, not the owner's.** `live-16-plan-pane-default`, `-min-board` and `-min-table` show "Fixture mission N: deterministic Plan load row" on `project-NN` (1,522 rows). `-min-deps`, `-min-timeline`, `-wide-board`, `-wide-table` and `01h` show real data (1,614 Missions). Scale behaviour is judged from both; copy and content are judged only from the real ones.
- **Three files are the same screen.** `live-15-roadmap-campaigns-tab`, `live-15e2-...via-strip` and `live-15g2-...back-to-campaigns` are visually identical, as are `15c` and `15e`. They test navigation, and there are effectively two project Plan designs to review, not five.
- **Toggles and checkboxes render grey in every capture.** On and off differ only by knob position. This may be the inactive-window look (the harness window is not key) rather than the product. I flag it below as "check on a focused window", not as a confirmed defect.
- **`live-05-settings-agents` shows the Profiles tab**, and "Agent name" reads "First". I cannot tell whether "First" is the owner's value or a harness persona value.
- `/tmp/ab-live/live-10-agent-builder.png` and `/tmp/persona-live/live-10-agent-builder.png` are the same state.

---

## 1. Top 10 issues, ranked by owner impact

### 1. The project Plan tab spends half the window on chrome before the first Mission
- **File:** `live-15c-roadmap-saved-overview-missions.png` (same in `15e`)
- **What:** From the top: project tab bar, failing-checks strip, sub-tabs (Missions / Campaigns / Notes / Links), a "Roadmap" title row, a four-number stats strip, a "Next" banner, a "Missions" heading with search, a blue "Comment counts are updating." banner, an orange "Direct roadmap read is unavailable" banner, then a counts row. The first Mission row starts at y=517 of 952. Eighteen rows are visible.
- **Why it matters:** This is the screen the owner opens to answer "what is next on this project". On Commandem (210 open, about 1,000 total) eighteen rows is nothing. The stats strip (3 in flight / 4 queued / 45 shipped) and the counts row (3 Now / 4 Next / 14 Later / 45 Done) say the same thing twice, in two vocabularies.
- **Fix:** Delete the stats strip and keep the counts row, turning its counts into filters. Fold the "Roadmap" title row's four icons into the sub-tab row. Make "Next" a pinned first row of the list, not a banner. Turn the two banners into one small status glyph beside the refresh button. Target: first Mission row above y=260.

### 2. An internal fallback message is shown as an orange warning on real data
- **File:** `live-15c`, `live-16-plan-pane-wide-table`, `-wide-board`, `-min-deps`, `-min-timeline`, `01h`
- **What:** "Direct roadmap read is unavailable. Showing roadmap data from Plan." in warning orange, full width, under the tab bar. It appears on every real-data Plan capture. Source: `RoadmapBoardView.swift:2428`, shown whenever `board == nil`.
- **Why it matters:** It reads as "something is broken" and tells the owner nothing they can do. "Direct roadmap read" and "from Plan" are implementation terms, and the screen is already called Plan. If this is the normal path it is a permanent false alarm; if it is not normal, the app is degraded on the owner's machine and the message does not say how to fix it.
- **Fix:** Decide which it is. If the fallback is fine, remove the banner. If it means stale data, say "Showing saved roadmap from 12:31. Refresh" with one button. Never orange unless the owner must act.

### 3. Settings wraps and truncates inside a 400pt column while 800pt of the pane sits empty
- **File:** all seven Settings captures; worst in `live-02-settings-chat-defaults.png` and `live-07-settings-layout.png`
- **What:** The settings nav starts at x=623 and the form runs x=834 to 1242. There is a 365pt void left of the nav and a 450pt void right of the form. Inside the narrow form: "Unsent messages / after relaunch" and "When a usage limit hits / mid-chat" wrap to two lines; the popup value truncates to "Wait, then send automa..."; "Manage providers / and routing" wraps; the Row template label wraps to four lines.
- **Why it matters:** Truncating a setting's current value is the worst place to truncate. The floating column also has no visible container on its left, so it looks like a layout that failed to fill.
- **Fix:** Anchor the nav to the left edge of the pane (as System Settings does) and let the form take 560-640pt. Or keep it centred but give it a clear card edge and widen the form. Either way no label should wrap and no popup value should truncate at 1707pt.

### 4. A shipped setting that says it does nothing, plus developer copy across Settings
- **File:** `live-02-settings-chat-defaults.png` (bottom of Conversation behavior); also `live-07`, `live-06`, `live-03`, `live-08`
- **What:** "Auto-detach unattended runs started from the app" has a live toggle and the help text "Stored now; not yet wired to spawn behavior (the next slice of this mission). Once wired ... --detach ..." (`SettingsWindow.swift:582`). Other examples: "Last chat tab fallback" help says "show Roadmap or stay on Chat" while the control says "Show Overview"; Layout says "(COMMANDEM_SIMPLE_LAYOUT=1 forces it on.)" and "Use this if the window freezes"; "Current sidebar (names and status)"; "a 58-point rail"; Appearance says "Compact is the pre-density sizing" and "22pt is the tallest the menu bar fits"; Audio says "Change this name under Settings > Chat" with no name on screen; "Voice list loaded."; "ON-DEVICE" and "Export ALL" in capitals.
- **Why it matters:** The brief is "findable and plainly worded". A toggle that admits it is unwired is unfinished work visible to the owner on a page they use.
- **Fix:** Hide the auto-detach row until it works. Rewrite each help line as one sentence about the effect, with no env vars, flags, point sizes or history. Fix the Overview/Roadmap mismatch.

### 5. The Agent Builder create sheet clips its gallery to 1.5 rows and leaves a third of the sheet empty
- **File:** `live-10-agent-builder.png` (both folders)
- **What:** The sheet is 880x760. Content stops at y=505; the bottom 255pt is blank. The template gallery (11 templates) sits in a 190pt scroll box showing one full row and half of the next. The left "Existing" column is 375pt wide and holds two lines of text. The vertical divider runs straight into the "New agent" label with zero padding (label at x=396, divider at x=395).
- **Why it matters:** Choosing a template is the whole job of this screen, and it is the smallest region on it. The second row of cards is cut mid-sentence. It looks unfinished.
- **Fix:** Give the gallery the full sheet height. Shrink "Existing" to a 200pt list, or drop it when empty. Pin Name, Engine and Create to a footer. Add 16pt padding right of the divider. Make Create the default (accent) button.

### 6. Plan at minimum size: unreadable Kanban cards, overlapping toolbar icons, hidden table columns
- **File:** `live-16-plan-pane-min-board.png`, `-min-table.png`, `-min-deps.png`, `-min-timeline.png`
- **What:** (a) In the title bar the home icon overlaps the sidebar-toggle icon and the next glyph at x=215-260. This is in all four min captures. (b) Kanban cards are about 80pt wide, so titles hyphenate into "Fixture mis- sion..." over three lines and the project reads "proj...". (c) The Table shows Project, #, Status, Pri, Size, Gate, Step. The Work title column, the only one that identifies a Mission, is off screen to the right. (d) On Dependencies and Timeline the warning banner plus two resource rows take 90pt of a 600pt window, and both chip rows run off the right edge with no fade or "more".
- **Why it matters:** The harness's min size is a real size for a companion pane. At that size three of four views cannot tell the owner which Mission a row is.
- **Fix:** Fix the toolbar collision first; it is a plain bug. Below about 1000pt, collapse the Scope rail into a popup to give the view 150pt back. Kanban: 180pt minimum column width, show fewer columns and scroll. Table: Work is the first column after status and never scrolls away. Resource chips: one row, collapsed to a single summary chip at narrow widths.

### 7. The Plan Table is mostly dashes, and hides the columns that carry information
- **File:** `live-16-plan-pane-wide-table.png`, `live-01h-operation-failed-state.png`
- **What:** Pri, Size, Gate, Step, Tasks and Due show "—" in 23 of 25 visible rows. The "#" values are so dim they are close to invisible. Project is truncated ("a tester-3D-P...") while the Work column has 400pt of empty space to its right. Status is plain text. The selection checkboxes are dark squares on a dark row. The default order puts Done rows first; 1,232 of 1,614 Missions are Done, and the Missions tab hides Done by default while the Table does not.
- **Why it matters:** This is the view the bottom bar tells the owner to use for selecting Missions. At 1,614 rows it opens on finished work, with six columns of nothing.
- **Fix:** Hide Done by default here too, matching the Missions tab. Auto-hide a column when no row in the current scope has a value, with a column chooser. Give Project a wider minimum and take it from Work. Raise "#" and checkbox contrast. Use the status dot colour as a small chip.

### 8. Campaign cards are heavy, cramped and collide
- **File:** `live-15-roadmap-campaigns-tab.png`
- **What:** Each card has a bright full-width outline. The NOW/NEXT/LATER badge overlaps the campaign id ("NOW" sits on top of "C8"). The description is cut to one line at about 1070pt with "..." although the card is 1380pt wide. The progress bar is a fixed 175pt under a 1380pt card. "6/10 Comments 0 Work in Chat x" run together in one small grey line, and the "x" has no label (remove? dismiss?). "View in Missions" sits on the bottom border. "Theater: products" is unexplained.
- **Why it matters:** Campaigns is the summary level. It should be the calmest screen in Plan; it is the noisiest. An unlabelled "x" next to a navigation link on a planning record is a mis-click risk.
- **Fix:** Drop the outline for a filled card with a 3pt status edge. Put the id after the title in grey, with the badge in its own slot. Let the description wrap to two lines across the full width. Move actions to a right-aligned group, and move "x" into a menu with a named item. Hide "Comments 0".

### 9. The Mission detail panel speaks in internal terms and clips its own fields
- **File:** `live-16-plan-pane-default.png` (panel layout is product, row data is fixture); `live-15c` for the project version
- **What:** In a 270pt panel: date fields show "Start YYYY-MM-" and "End YYYY-MM-", clipped placeholders with no date picker. The dependencies field placeholder is "Dependencies: Project@m-id, ...". The Gate box says "MISSING" and "No evidence contract is attached", with a "Compose Gate..." button. There are ten buttons of equal weight in five groups (Work in Chat, Launch, Comments, Open mission, Commit to Week, Rename, Pin, Tracker, Delete), and Delete sits beside Tracker with no separation or red. "Include in Operation preview" is a checkbox whose box is barely visible. In `15c` the panel is cut off mid-section at "PLANNING".
- **Why it matters:** The owner edits Missions here many times a day. Typing an ISO date and an id grammar from memory is CLI behaviour in a GUI. No button is the obvious one.
- **Fix:** Use a native date picker. Make dependencies a search-and-pick field. Say "No check yet. Add one so a run can prove this is done." with "Add check...". One primary button (Launch, or Work in Chat); the rest go in a "..." menu, with Delete last and red. Widen the panel to 320pt or make it resizable.

### 10. The Agent Builder editor: unlabelled controls, raw ids, and no primary action
- **File:** `/tmp/ab-live/live-10b-agent-builder-edit.png`
- **What:** The header still says "Create an agent ... from a template" while editing an existing one. Under the one existing agent there is a 45pt gap, then "Tap an existing agent to inspect its raw definition or compile preview below", although one is already selected, the Edit tab is showing, and "Tap" is a phone word. The effort popup ("high") and the role popup ("Reviewer") have no labels. The role popup's right edge (x=830) does not line up with the other fields (x=843). The Routing role text field's placeholder is "Used when no model id is set", which is help text, not a hint of what to type. Capabilities are raw tool ids (`web_fetch`, `web_search`) in an uneven two-row grid. The second Outcome check field has no label. Schedule's placeholder is "Cron, e.g. 0 9 * * 1 (stages a run, never starts one)". Save and Revert have the same weight. Labels are about 10pt against 13pt fields.
- **Why it matters:** This is the new editor. The right-aligned label column is the correct macOS form pattern, and it is the best-aligned form in the set; the details undo it.
- **Fix:** Header changes to "Edit code-reviewer". Remove the "Tap..." line when something is selected. Label every control ("Effort", "Role"). Model becomes a combo box of known models with free text allowed. Capabilities get plain names ("Read files", "Run commands", "Fetch web pages") with the id as a tooltip. Save is the accent default button; Revert is plain. Labels at 11-12pt.

---

## 2. Per screen

### live-15-roadmap-campaigns-tab (= 15e2, 15g2)
- Works: NOW/NEXT/LATER colour edge is readable at a glance; the "Next" banner gives one concrete next step with a Work in Chat button.
- Fix: badge overlaps the id; outline weight; one-line truncation with space to spare (issue 8).
- Fix: "Roadmap" heading inside a tab called "Plan", with sub-tab "Campaigns". Three names for one place.
- Fix: stats strip labels (IN FLIGHT / QUEUED / AT RISK / SHIPPED) use a different vocabulary from the cards (NOW / NEXT / LATER).
- Fix: the four icons at top right (sparkle "Next steps", pencil, sync, refresh) are unlabelled; sync and refresh look the same.

### live-15c-roadmap-saved-overview-missions (= 15e)
- Works: grouped NOW / NEXT / LATER list with bold titles scans well; selected row outline is clear; detail panel shows progress and the Mission's reasoning.
- Fix: chrome height (issue 1) and the two banners (issue 2).
- Fix: the "Cardem" column repeats on every row of a single-project view. Remove it here.
- Fix: "No check" repeats on every row in very dim text. Show a mark only when a check exists, or only when it is missing on a Now row.
- Fix: "Add a mission..." at the bottom left is tiny and dim. It is the main creation action; make it a real button or an obvious inline row.
- Fix: detail panel is cut off at "PLANNING" with no sign of more beyond a thin scrollbar.

### live-16-plan-pane-default (fixture data)
- Works: 1,522 rows render in a dense, even list; scope rail with counts is a good filter model; counts header is clear.
- Fix: "Show Done" is plain text at the far right and does not look clickable.
- Fix: three unlabelled toolbar glyphs (layers, "Queue", sort arrows). "Queue" as a grouping name is not self-evident.
- Fix: "Find mission or" is a truncated placeholder at full window width.
- Fix: the bottom bar ("0 Missions selected. Select in Table or Kanban, or tick a Mission in its details, to preview an Operation.") with two disabled buttons is always on screen. Show it only once something is selected.
- Fix: detail panel (issue 9).

### live-16-plan-pane-min-board (fixture)
- Fix: toolbar icon overlap in the title bar (issue 6a).
- Fix: cards unreadable at 80pt (issue 6b).
- Fix: every column has its own thick, always-visible dark scroll track; with four columns that is four tracks plus a horizontal bar. Use overlay scrollers.
- Fix: the tab says "Kanban"; elsewhere the product says "Board". Pick one.

### live-16-plan-pane-min-deps (real data)
- Works: "75 connected / 95 edges / 38 blocked" summary; NEEDS / BLOCKS split per Mission is the right model.
- Fix: raw ids lead every row ("Cardem@m-a5fa9820") in monospace, before the title. Title first; id on hover or in the detail panel.
- Fix: "95 edges" is graph jargon. "95 links".
- Fix: the BLOCKS column is cut off at the right edge.
- Fix: banner plus two resource rows take 90pt (issue 6d).

### live-16-plan-pane-min-table (fixture)
- Fix: the Work column is off screen (issue 6c). This view is not usable at this width.
- Fix: checkboxes and "#" values are close to invisible.

### live-16-plan-pane-min-timeline (real data)
- Works: "33 scheduled / 1,581 unscheduled" is an honest summary.
- Fix: that summary is also the verdict. A timeline of 33 dots, each a single point with no duration, is a list with a date. Either default to the unscheduled list with a "schedule" action or drop the tab until Missions carry dates.
- Fix: titles truncate at about 150pt ("Module 4: confirm upload...") while the chart area is mostly empty.
- Fix: one date label ("Sep 17"), no today marker, no visible scale.

### live-16-plan-pane-wide-board (real data)
- Works: this is the best Plan view. Cards have title, project, id, a snippet and a progress bar; colour edges match status.
- Fix: column order is Later, Next, Now, Done. Work flows right to left and "Now" is third. Put Now first.
- Fix: Done has 1,232 cards and gets the same width as Now. Collapse Done to a count by default.
- Fix: the snippet text is the dimmest thing on the card and is cut mid-word; some snippets are raw commit hashes or CLI strings. One line, or hide.
- Fix: the resource and account chip rows run off the right edge ("Claude · 7d $363" cut). One account chip reads "reg-at-scarcrux-com", a raw profile slug.

### live-16-plan-pane-wide-table (real data)
- Works: row height and title weight are good; status dots match the board.
- Fix: issue 7 in full.
- Fix: the edit icon at the far right of every row is the only action and has no label; the "Due" header sits over it.

### live-01h-operation-failed-state
- Harness artifact. It is the wide Table captured when the harness timed out waiting for selectable Missions. No product failure state is shown.
- The one product signal: the chip reads "This Mac ... 100% pressure" with the same small orange dot as at 64%. A machine at 100% should look different from one at 64%.
- Unverified by this set: the Operation preview flow and what a failed Operation looks like.

### live-02-settings-chat-defaults
- Works: grouped nav with icons (Agents & Work / Workspace / App & Devices) is findable; a search field exists; most rows have a help line.
- Fix: issues 3 and 4.
- Fix: help text placement is inconsistent. Some help sits between two dividers, detached from its control (Smart replies, On quit); some sits directly under the label (Resume chats). Always put help directly under its own row, inside the same divider pair.
- Fix: "Last chat tab fallback" and "On quit, busy chats" are not plain labels. Try "When the last chat tab closes" and "If a chat is busy when you quit".
- Fix: check on a focused window that an on toggle shows the accent colour.

### live-03-settings-audio
- Works: short, complete, sensible order.
- Fix: "Test microphone" and "Refresh voice list" float on their own lines at different edges (one left, one right).
- Fix: "Voice list loaded." is status noise. "Preview text" shows "Commandem is ready." with no field edge, so it does not look editable.
- Fix: Rate and Volume sliders have no end labels or values.

### live-04-settings-notifications
- Works: one row per alert type with a plain description is the right model; the Surfaces group is clear.
- Fix: the popups hug their text, so the chevrons sit at four different x positions (Silent, Critical, Alert, Off). Give them one fixed width and a shared right edge.
- Fix: descriptions wrap at about 170pt with room to spare ("An agent is waiting for an Allow or / Deny decision.").
- Fix: nothing says what Silent, Alert and Critical each do. One legend line at the top of the group.
- Fix: row icons are very dim and add little.

### live-05-settings-agents (shows Profiles)
- Works: the routing toggles are plainly worded.
- Fix: "Agent name" shows "First" beside a Reset button with no field edge; it does not look editable. The help talks about "Commander", which is not on screen.
- Fix: "Manage providers and routing" has two equal buttons ("Set up agent...", "Manage Profiles...") and a two-line caption "Default: Claude · Claude's default".
- Fix: the "Agent setup" group is a help paragraph, a spinner and a refresh icon, with no content at capture time. It needs a loading line or a skeleton.
- Fix: Max turns uses a stepper; Max budget, the next row, uses a dark text box. Use the same control for both.
- Fix: the nav item is "Profiles", the first heading is "Agent identity", and the capture is named "agents". Decide what this page is called.

### live-06-settings-appearance
- Works: the top block (Appearance, Accent, Status colors, Control density) is the most native-looking form in the app: label left, popup right, even rhythm.
- Fix: the Theme row's three buttons are stacked ragged on the right ("Preview themes..." on one line; "Import..." and "Import all from VS Code" on the next).
- Fix: Style shows three push buttons (Bubbles, VS Code, Compact) with no selected state and a small "Custom" word at the far right. Use a segmented control with Custom as a fourth, disabled segment.
- Fix: "Presets (appearance + accent)" as a popup value explains the mechanism, not the choice.

### live-07-settings-layout
- Works: sidebar click behaviour is exposed and clear.
- Fix: the Row template label is a four-line list of tokens. Label it "Sidebar row text" and put the tokens in help text or an insert menu.
- Fix: "Open file links in: Chosen application" followed by a separate row "Visual Studio Code [Change...]". Merge them: the popup lists the apps with "Choose...".
- Fix: "Simple layout" help reads as a workaround for freezes and names an environment variable. If it is a diagnostic, move it to System under a Troubleshooting heading.
- Fix: "Full roadmap in the companion pane" and "Default roadmap tab" use "roadmap" where the tab says "Plan".

### live-08-settings-system
- Works: the page itself is findable; Backup is a single obvious button.
- Fix: "Recipe registry URL" shows `https://recipes.example.com` in link blue. It is placeholder text (`SettingsWindow.swift:1020`) but looks like a configured, clickable value. Use standard grey placeholder styling.
- Fix: "Workspace (pick one)" popup with a disabled "Export..." and an enabled "Import..." on one cramped row.
- Fix: "On-device AI: On-device model ready" floats inside the launch-at-login group. Move it to Dependencies.
- Fix: help text carries CLI commands (`commandem prefs --edit`, `commandem backup --restore <file>`, `commandem registry serve`). Fine for this owner in small doses, but three in one page reads as a man page. Keep one, behind "Learn more".

### live-10-agent-builder (create)
- Works: template cards with a title, two-line description and tags are the right unit; search is present.
- Fix: issue 5 in full.
- Fix: "Engine" is the only labelled field and its label is indented to a different x from the Name field above it.
- Fix: help says "Create always writes a Claude file now; other engines are added later from Compile." That is an implementation note; the owner needs "You can add other engines after creating".
- Fix: "Tap an existing agent..." is shown when no agents exist.

### live-10b-agent-builder-edit (new editor)
- Works: right-aligned label column with left-aligned fields is correct macOS form layout; Edit / Raw / Compile as a segmented control is clear; "Unsaved changes" is visible; the instructions editor has line numbers and a sensible mono face.
- Fix: issue 10 in full.
- Fix: the layout changes from two columns (create) to one column (edit), and the "New agent" side disappears with no way back shown.
- Fix: the "..." menu beside "Inspecting code-reviewer" hides Rename, which the Name help text tells the owner to use. Name the menu or put Rename next to the Name field.

### live-14-agent-setup
- Works: numbered steps (Agent and account, Command-line installation, Account and connection) are a good structure for setup.
- Fix: five disclaimers in one small sheet ("Nothing is sent or retried when setup opens or closes", "No sign-in or model request", "Setup does not install software automatically", "An account check does not send a model request or guarantee the next request will succeed", "built-in model choices do not establish your account's model entitlements"). It reads like terms of service. Keep one line at the top: "Checks here never send a prompt or install anything."
- Fix: statuses are plain sentences ("CLI installation has not been checked.", "Account not checked.") with no icon or colour. Each step needs a state mark: not checked, ok, problem.
- Fix: no primary action. Five grey buttons of equal weight. Offer one "Check everything" default button and keep per-step buttons secondary.
- Fix: step 4 is clipped at the bottom edge with only its number showing; the sheet is 540x620 and could be taller.
- Fix: "Profile" is capitalised mid-sentence throughout; "Official installation guide" link sits on the same line as the "Check CLI" button.

---

## 3. Cross-screen inconsistencies

- **Name of the planning surface:** tab "Plan", heading "Roadmap", list "Missions", settings "Default roadmap tab" / "Full roadmap in the companion pane", banner "roadmap data from Plan".
- **Status vocabulary:** Now / Next / Later / Done (lists, board) vs In flight / Queued / At risk / Shipped (stats strip) vs Active / This week / Gated (scope rail). "Queue" is also a toolbar grouping.
- **Board vs Kanban:** the global Plan tab is "Kanban"; the product elsewhere says "Board".
- **Done by default:** hidden on the Missions tab, shown first in Table, shown as a full column in Kanban.
- **The check concept has four names:** "No check" (list rows), "Gate" (table column, detail box), "evidence contract" (detail text), "Outcome check" (Agent Builder).
- **Ids:** `Cardem#39` (detail header), `Cardem@m-a5fa9820` (Dependencies), `#38` (cards), `C8` (campaigns), `Project@m-id` (dependency input). One Mission, several formats.
- **Sheet headers:** Agent Builder and Set up Claude both use title plus subtitle plus "Done" at top right, which is consistent. But neither has a default button, and Agent Builder's subtitle does not change between create and edit.
- **Help text position:** under the label in some Settings rows, between dividers in others, above the control in Agent setup, as a field placeholder in Agent Builder.
- **Number entry:** stepper (Max turns), dark text box (Max budget), free text for dates (Mission panel), free text for model id (Agent Builder).
- **Buttons with "...":** used correctly for "Import...", "Change...", "Compose Gate..."; missing where a dialog also follows (Open mission, Tracker, Rename are unclear).
- **Form alignment:** Agent Builder edit uses a right-aligned label column; Settings uses label-left, control-right rows; the Mission panel uses no labels, only placeholders; Agent setup uses stacked paragraphs. Four form styles.
- **Scrollbars:** thick, always-visible tracks in Settings, Kanban columns and the Plan list. If the owner's system setting is "always show", this is expected; the per-column dark tracks in Kanban are custom and heavier than the rest.
- **Unlabelled icon buttons:** Plan toolbar (three glyphs), Roadmap header (four), table row edit icon, campaign "x". Settings has none. Plan is where they pile up.

---

## 4. Quick wins and larger redesigns

### Three quick wins
1. **Remove or reword three strings:** the "Direct roadmap read is unavailable" banner (`RoadmapBoardView.swift:2428`), the "Stored now; not yet wired" setting (`SettingsWindow.swift:582`, hide the row), and the blue `recipes.example.com` placeholder (`SettingsWindow.swift:1020`).
2. **Fix the title-bar icon overlap at 900pt** (all four `live-16-plan-pane-min-*` captures). It is a visible bug on every screen at that width, not only Plan.
3. **Give notification popups one fixed width** so the chevrons share a right edge, and let the descriptions use the row width. One file, and the page looks finished.

### Three larger redesigns
1. **One Plan header, list-first.** Replace the stats strip, Next banner, heading row and banners with a single 40pt bar: search, status filter chips with counts (Now 3, Next 4, Later 14, Done 45), view switch, refresh. The list starts directly below. Use the same bar in the project Plan tab and the global Plan pane, so there is one Plan design, not two. Hide Done everywhere by default.
2. **Settings as a full-width native form.** Nav pinned left, form 560-640pt, every row "label left, control right, help directly under the label", popups at a fixed width, a Troubleshooting group for diagnostics, and a copy pass that removes flags, env vars, point sizes and history from help text.
3. **Agent Builder as a two-step flow.** Step one: a full-height template gallery with search (create), or the agent list (when agents exist). Step two: the editor, with a header that names the agent, labelled controls, plain-word capabilities, pickers for model, role and schedule, and one accent Save button. Share the form pattern (right-aligned labels) with the Mission detail panel so the two editors in the app look related.
