# Customizability audit (2026-07-26)

Full sweep of every user-facing knob across the app + CLI, the hardcoded
values a power user plausibly wants, and the asymmetries between surfaces.
Raw inventory from a whole-codebase agent sweep; this doc records the
findings + the prioritized verdicts. The per-project **default view**
(rowMenu > Default view, `ProjectDefaultViewPrefs`) shipped alongside the
audit and is excluded from the gap list.

## What exists (summary)

- **Settings window, 7 tabs**: Chat (model/mode/effort defaults, nudges,
  chips, replies, fallback, bubble/font/size/background/animation, custom
  thinking words), Agents (policy editor, elevated tools, autonomy tier,
  restart behavior, directives), Appearance (mode/accent/status palette/
  tray icon size/theme), Layout (click actions, file-link target, dual
  pane, split, sidebar browser/group/sort), Projects (pinned/hidden),
  Keyboard (3 rebindable), System (login item, settings.toml editor,
  Desktop connect, registry URL, reset).
- **Per-project**: group, tags, pin, hide, rename, icon, chat mode/model/
  effort/agent/session-pick/auto-continue/draft, last tab per pane, and
  now the default view.
- **CLI prefs (`commandem prefs`)**: default_mode, worker_mem_limit_mb,
  attention_decay_hours, ntfy_topic, lang, autonomy.
- **Env**: the full `COMMANDEM_*` set (legacy `POLARIS_*` aliased), split
  user-facing (lang/autonomy/local LLM/registry/...) vs diagnostic
  (render watch, snapshot harnesses, chat timing).

## Gaps, prioritized

### Fix soon (small, high-value, asymmetries)

1. **No global default agent.** Chat agent (claude/codex/gemini) is
   per-project only -- unlike model/mode/effort, which have global
   defaults + Settings controls. A codex-preferring user re-picks it per
   project. Add `ChatAgentPrefs.defaultKey` + a Settings Chat row.
2. **Snooze is always 24h.** Six call sites hardcode "24h"; the CLI takes
   `--for` but no app surface does. Make the app's snooze a submenu
   (1h / 4h / 24h / 3d) and honor a default pref.
3. **`commandem prefs` can't set what the struct holds.**
   `chat_allow_override` and `local_llm_*` live in Preferences + env but
   are absent from `knownPrefs`, so the validated CLI path can't list or
   set them (override is env-or-hand-edit only). Add them to knownPrefs
   (local_llm_* documented as "usually set via `commandem model`").
4. **Reset-to-defaults is partial.** `resettableKeys` omits
   chatSuggestions, chatSmartReplies, chatAutonomy, fullAutoRestartMode,
   defaultChatEffort, sidebar click actions, openFilesIn, trayIconSize,
   shellMode, newProjectParentDir. Complete the list.

### Fix deliberately (needs a design decision)

5. **`default_mode` split-brain.** FIXED (2026-07-26, owner call "they
   should be in sync"): settings.toml is the source of truth at rest --
   the app adopts it at launch and writes changes back through
   `commandem prefs` (ModeSync.swift). The drift bug underneath -- the
   hand-duplicated support.ValidModeNames lacked "auto", so
   `prefs default_mode auto` was rejected while `--mode auto` worked --
   is fixed and pinned by TestPrefsModeNamesLockstep (internal/agents,
   where both packages import). The app picker stays curated (no
   dontAsk, recorded rationale); an adopted TOML value passes through
   verbatim regardless.
6. **Keyboard: 3 of many.** Only open/ack/snooze are rebindable; the rest
   of KeyBindingsView is display-only. A full rebind pass is real work --
   roadmap item, not a quick fix.
7. **Focus-window mirror.** FIXED (2026-07-26, owner call): `focus_window`
   is now a settings.toml pref (`commandem prefs focus_window 2h`) --
   ApplyEnv seeds COMMANDEM_FOCUS_WINDOW for the Go core (explicit env
   still wins) and PrefsSync adopts it into the app's marker at launch,
   so both surfaces read one value.

### Deliberately NOT exposing (recorded so it's a choice)

- **Layout-safety clamps** (transcript maxVisibleCount 60, content fold
  6000, first-paint 12, preview display cap 48KB): these exist to keep
  SwiftUI layout bounded -- the hang history is what happens without
  them. Exposing them hands users a freeze-the-app dial. Env-only
  overrides could be added for debugging, never Settings.
- **Poll cadences** (stream 3s, agents dialog 3s, reconnect backoff):
  tuned against source fan-out cost; a Settings dial invites accidental
  self-DoS. Env-tunable already where it matters (`stream --interval`).
- **Per-project chat appearance** (bubble/font/background): global by
  design -- appearance is a user identity, not a project property.
- **Home feed caps** (approvals 6, reviews 5), dock menu cap 12: display
  bounds, not policy.

## Cross-reference

- Sidebar hidden/pinned, groups, tags: registry + shared sets -- fine.
- `recipeRegistry` app pref == `COMMANDEM_RECIPE_REGISTRY` env: consistent.
- Diagnostic env (RenderWatch thresholds incl. the new
  `COMMANDEM_STALL_THRESHOLD_SECONDS`, snapshot harnesses,
  `COMMANDEM_CHAT_RESUME_MAX_MB`, POLARIS_CHAT_TIMING): dev-facing by
  intent, documented in CLAUDE.md.
