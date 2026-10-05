# Design: multiple chat tabs per project, in one pane

## Trigger
Owner: "is there support for multiple chat tabs within the same project?
let's say i want to have multiple chat tabs in a single pane instead of
splitting them across both panes."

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
Add a session dimension to the existing keys rather than inventing a
parallel structure:
1. `ChatRegistry` key gains a session id: project + pane-namespace +
   `\u{1}agent:<provider>` + `\u{1}session:<id>` (default id = "" for
   back-compat with the single-chat case, so existing single-chat
   behavior is byte-identical when only one tab exists).
2. A per-pane TAB STRIP (visually modeled on `ProjectTabBar`, but a
   distinct instance scoped to chat tabs, not detail tabs) listing the
   open sessions for that pane's current project. New tab = new
   `ChatRegistry` entry with a fresh session id; closing a tab tears down
   that entry (respecting the existing `stopAll`-on-close discipline, not
   the "invisible background shell" trap already learned from the
   terminal/chat registries).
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
1. Add the session-id dimension to `ChatRegistry` keys (default ""
   preserves current behavior).
2. Audit and re-key every per-pane+provider `ChatPrefs` entry to also
   carry session id.
3. Tab strip UI per pane, scoped to chat tabs.
4. New-tab / close-tab wiring, with proper teardown on close.
5. Resolve the `@latest`-resume race (recommend: first tab resumes,
   subsequent new tabs always start fresh) — confirm with owner.
6. Re-check the 8-chat in-memory cap against realistic multi-tab use.
7. `make live-snapshots` scripted through opening 2+ tabs in one pane
   (window-level structural change, not just a pane's own appearance).
