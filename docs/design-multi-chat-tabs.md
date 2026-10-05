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

## Scope boundary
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
