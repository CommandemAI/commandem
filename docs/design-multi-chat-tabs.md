# Design: multiple chat tabs per project, in one pane

## Trigger
Owner: "is there support for multiple chat tabs within the same project?
let's say i want to have multiple chat tabs in a single pane instead of
splitting them across both panes."

## Prior art in this codebase (owner-recalled, confirmed by inspection)
The Shell tab already shipped this exact problem, solved, for terminal
sessions: `TerminalRegistry` (`TerminalPane.swift:45-121`) holds `[String:
[Session]]` keyed by project, each `Session` an ordered `(id: Int, view:
LocalProcessTerminalView)`; `newSession`/`close`/`select`/`ids(for:)` are
the whole mutation surface, and `selectedByProject` persists which session
is active per project across switches. `TerminalRegistry`'s own comment
says it "mirrors ChatRegistry" — true of ChatRegistry's SINGLE-instance
shape today (`chats: [String: CommandemChat]`, `CommandemChat.swift:4880`),
which is exactly the "before" state the terminal registry evolved past
when a project needed more than one live shell. `TerminalTabView.sessionBar`
(`TerminalPane.swift:225-247`) is the UI half: a small `HStack` of numbered
capsule pills (one per session, an inline "x" to close, a trailing "+"),
distinct from both `ProjectTabBar` and the detail-tab enum below.

This is the template to COPY, not just a precedent to cite: ChatRegistry's
upgrade from one `CommandemChat` per key to an ordered array per key is
structurally the same change `TerminalRegistry` already made and shipped,
down to the close-falls-back-to-a-neighbor selection logic. The plan below
is written against it directly — `newSession`/`close`/`select` on
ChatRegistry should read as siblings of the terminal registry's methods of
the same name, and the tab strip should read as `TerminalTabView.sessionBar`
retargeted at chat sessions instead of terminal sessions.

## Current state (confirmed by inspection, file:line)
- `ChatRegistry` (`CommandemChat.swift:4881`) keys a live chat as
  project + pane-namespace (`\u{1}secondary`) + `\u{1}agent:<provider>`
  (`:5004-5012`, lookup at `:5060`). There is no session/tab dimension —
  exactly two pane slots exist (primary, secondary), one chat per
  provider per pane.
- Session PICKS persist per pane+provider (`ChatPrefs.swift:629`); the
  live-session pointer is also per pane+provider (`:587`). The composer's
  Auto/New/Resume menu (`ChatComposerClusters.swift:272`) REPLACES a
  pane's current chat rather than adding one.
- A single per-project `@latest` pointer in `agents.json`
  (`ChatPrefs.swift:578-586`) is what a fresh "Auto" pick resumes — two
  simultaneous fresh chats on the same project would race on this pointer.
- `ProjectTabBar.swift` already exists but switches DETAIL tabs (Files,
  Diff, etc.), not chat sessions — reuse its visual language, not its
  wiring.
- **The historical blocker is gone**: commit `60dfc425` (2026-10-05)
  removed the 2-concurrent-chat-per-project cap for watched interactive
  chats (`internal/agents/lock.go:20-31,228-256`); only unattended runs
  stay single-flight per project. So the lock no longer refuses what this
  mission wants to build.

## Design
Give `ChatRegistry` the same explicit multi-session shape
`TerminalRegistry` already has, rather than inventing a parallel structure
or leaning on string-key suffixing alone:
1. `ChatRegistry` gains an ordered-array-per-key store (today's
   `chats: [String: CommandemChat]` becomes `[String: [Session]]`, a
   `Session` pairing an id with the existing `CommandemChat`), plus
   `newSession(for pane:, agent:) -> Int`, `close(pane:, session:)`,
   `select(_:for pane:)`, `ids(for pane:) -> [Int]`, and
   `selectedSession(for pane:) -> Int?` — the same five-method surface
   `TerminalRegistry` exposes, keyed by the existing pane+agent string so
   a pane with one session behaves exactly as today (ids = [0]). The
   underlying `CommandemChat` key gains the session id as its session
   suffix the way the original plan described; the methods above are
   the only call sites that need to know that.
2. A per-pane TAB STRIP, a direct retarget of
   `TerminalTabView.sessionBar` (`TerminalPane.swift:225-247`): one
   capsule pill per open session, a trailing "+" (`newSession`), an
   inline "x" per pill (`close`), tap-to-select. Distinct from both
   `ProjectTabBar` (detail tabs) and the terminal tab strip (a different
   instance, scoped to chat). Closing a tab tears down that entry
   (respecting the existing `stopAll`-on-close discipline, not the
   "invisible background shell" trap already learned from the
   terminal/chat registries) and falls back to a neighbor exactly as
   `TerminalRegistry.close` does.
3. Drafts and view-state keys that were per-pane+provider become
   per-pane+provider+session. Audit every `ChatPrefs` key keyed that way
   (`ChatPrefs.swift` — the whole file) rather than special-casing a few;
   a missed key is exactly the kind of drift the project's "index-matched
   instrument" lesson (CLAUDE.md, `secondPaneKey`) warns about.
4. Fix the `@latest` race: either (a) the first tab opened per project
   claims `@latest`-resume and subsequent new tabs always start a FRESH
   session rather than racing to resume, or (b) `@latest` becomes
   per-session once a project has multiple tabs open. (a) is simpler and
   matches user intent better (a second tab is for a second, separate
   conversation) — recommend (a), but flag it for owner confirmation
   since it changes resume semantics.
5. In-memory chat cap: `ChatRegistry` already caps at 8
   (`CommandemChat.swift:4897`) across the whole app, not per project —
   confirm that cap is still sane once a single project can have 3+ tabs
   open, and raise it if needed (with the existing teardown-on-close
   discipline keeping steady-state low).

## As built (2026-10-05) -- and why it differs from the plan above
Implementation found a better seam than the session array, so steps 1, 3
and 4 were satisfied by construction instead of by new machinery:

- **A tab is a chat NAMESPACE, exactly like the secondary pane.** The
  secondary pane already gives one project an independent agent, session
  pick, live-session pointer, draft, account and view state by suffixing
  the pane key (`\u{1}secondary`). A chat tab does the same one level down:
  tab 0 IS the pane key (byte-identical behavior with one tab) and tab N is
  `<paneKey>\u{1}tab:<N>` (`ChatRegistry.chatTabKey`). Every preference
  already keyed by the pane key (`ProjectViewState`, `ChatPickPrefs`,
  `ChatLiveSessionPrefs`, drafts, accounts, work modes, privacy) is
  therefore per-tab with no per-key audit (step 3 dissolved), and the
  registry's existing `chats` dictionary holds each tab's chats under
  `<namespace>\u{1}agent:<provider>` with no array.
- **The @latest race (step 4) was already solved.** `ProjectViewState`
  falls back to a FRESH pick for any non-primary namespace, the rule the
  secondary pane needed; a fresh pick reverts to `.auto` once its session
  has an id, so a tab later resumes its OWN conversation (after eviction or
  relaunch), never the project's @latest.
- **The TerminalRegistry surface lives in `ChatTabStore`** (`ChatTabs.swift`):
  ordered ids, selection, new/close/select, persisted per base pane key,
  ids never reused, tab 1 (the pane's own) not closable. Closing a tab
  stops its chats (`ChatRegistry.closeChatTab`), asks first if a reply is
  in flight, and purges its namespace's preferences (prefix-safe:
  closing tab 1 never touches tab 12).
- **ChatTabHost** (`ChatTabStrip.swift`) took over provider switching from
  ProjectDetailView, per namespace. Tab switches create the target chat in
  the click handler so ChatPaneView stays mounted (render-path lookups stay
  pure). ChatPaneView's state-migration handler now fires on
  `(project, namespace)`, so a tab switch flushes and restores drafts like a
  project switch; `chatKey` and the 658 transcript presentation identity
  gain the namespace for tab namespaces only (pane identities unchanged, so
  no running chat restarts on upgrade).
- History, the session graph, and text handoffs: History/graph picks open
  in the SELECTED tab; a pending draft handed to the pane's chat (roadmap
  "work on it in chat") switches to tab 1, where it lands.
- File tabs (owner's VS Code reference): a "Commandem tab" file-link
  destination opens a file beside the chats in the clicked pane, deduped,
  persisted with the chat tabs (`ChatTabState.fileTabs`). The second-pane
  "Commandem preview" stays the default.
- **Saved Views capture and restore tabs** (owner via Codex, 2026-10-05).
  `SavedProjectPane` gains `extraTabs` (each a chat CONFIGURATION or a file
  ref) and `selectedTab`, both optional so earlier views decode unchanged
  and leave a pane's tabs alone. Configuration only, like the pane's chat:
  a restored chat tab is a fresh conversation with the saved agent,
  account, model, effort, mode and workbench; old conversations stay in
  History. Every tab agent's accounts are verified before anything is
  applied (no fallback), file tabs pass the same path rules as the file
  companion, and busy chats in any affected pane (tabs included) refuse
  the apply. A MANUAL apply replaces the pane's tabs; an AUTOMATIC
  project-default apply, which re-runs on every return to the project,
  only fills a pane that has just its own chat and never closes a tab the
  user opened. Verified by `scripts/verify-saved-views.sh`: the fixture
  carries a chat and a file tab, the leave step closes them, and re-entry
  must rebuild them from the default view.
- Known v1 limit: the per-chat last-read bookmark is per project, shared
  across its tabs.

Follow-up in scope (owner, 2026-10-05, VS Code screenshot): file-preview
tabs in the same strip, so a file opened from chat sits beside the
conversations instead of replacing the second pane.

## Scope boundary

### Compact captions (owner follow-up, 2026-10-05)

Trigger: content-derived tab labels are useful but now too long. Inspection
of 836c9032 found a 28-character prompt slice reused as both caption and hover
detail, uncapped file basenames, and pill text without a line or width limit.
The strip could grow or wrap instead of leaving room for adjacent tabs.

Separate title identity from presentation: keep the first user message's
first-line title for hover and accessibility; show at most 20 grapheme
clusters in the caption and bound its one-line text to 120 points. Chat
captions elide the tail. File captions elide the middle to retain the filename
suffix; hover still exposes the original project-relative path. Caption
whitespace is collapsed without changing the underlying title or tab id.
These are layout budgets, not a semantic summary or trained ranking.

Overflow scrolls horizontally while the new-tab button remains outside the
scroll viewport. One combined list/selection event scrolls its delivered
selected id into view; separate callbacks must not read a previous render's
captured selection (the existing provider-host sync lesson). The
provider host, conversation/session identity and persisted tab state are
unchanged. Long-title 640-point and narrow 320-point snapshot cases cover the
presentation. Initial focused acceptance passed all 45 caption/tab/Saved View controls,
including 10 new caption tests. Restoring just the original pre-truncation and
whitespace-trim policy produced six assertions in three failing tests, including
lost hover detail and newline-only titles; restoring the correction passes
without changing the tests. At that stage the normal full native gate and
rendered-pixel inspection were still pending. The provider host suffix
is byte-identical to the accepted baseline. Final review consolidated the two
scroll callbacks into that single delivered-value seam, with a new data control
and a fresh full native gate required, without claiming a reproduced
scroll failure in the live app.

The first full gate ran 2,250 tests (32 skipped) and stopped at the unchanged
`HotPathEnvTests` cached-flag timing check: 1,086 ns/read versus its 1,000 ns
limit. No caption assertion failed. The 640/320 renders were retained and
inspected: captions remain one line, the selected file is visible in the narrow
viewport, and Add is reachable outside it. This result does not establish the
cause of the timing miss; its threshold stayed unchanged for the retry.

Final focused revision passes 48/0: 46 caption/tab/Saved View controls
(11 new) plus both unchanged hot-path timing guards. Independent source,
test and pixel review is clear. The fresh normal full menubar Swift/snapshot
commit gate passed on the final revision, with the secret, roadmap and workbench
guards also passing. Both final 640/320 renders were retained from that same
gate and inspected again. Source `d0c01849` landed with no divergence; only the
new bounded caption task is closed. The earlier timing miss is retained, not
relabeled as a passing run. No live callback timing or general performance
improvement is claimed. The app/CLI installation and running sessions are
unchanged; no provider or study actions were taken.

This is UI/state plumbing, not a new execution model — each tab is still
an ordinary `commandem chat` session under the hood, same guardrails,
same per-provider sandbox. No change to `internal/agents` beyond what's
needed to key more than one chat per project+provider (the lock change
already shipped).

## Tasks
1. Give `ChatRegistry` the ordered-array-per-key store and the
   newSession/close/select/ids/selectedSession surface, mirroring
   `TerminalRegistry` (existing single-chat behavior unchanged: ids = [0]).
2. Audit and re-key every per-pane+provider `ChatPrefs` entry to also
   carry session id.
3. Tab strip UI per pane, scoped to chat tabs, a direct retarget of
   `TerminalTabView.sessionBar`.
4. New-tab / close-tab wiring, with proper teardown on close.
5. Resolve the `@latest`-resume race (recommend: first tab resumes,
   subsequent new tabs always start fresh) — confirm with owner.
6. Re-check the 8-chat in-memory cap against realistic multi-tab use.
7. `make live-snapshots` scripted through opening 2+ tabs in one pane
   (window-level structural change, not just a pane's own appearance).
