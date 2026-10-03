# Project Saved Views

Mission: `m-c832cecd` (636).

Trigger: the owner wants a project to open directly into two Chat panes with
different agents/accounts/models, not just a default Chat tab.

Evidence: `CommandemWindow.saveWorkspace` stores four delimiter-separated
fields (primary project/tab, secondary content, axis). It omits secondary tab,
chat configuration and divider position. Model/effort preferences are keyed
by project/provider, so two panes using the same provider overwrite each other.

Mechanism/change: versioned local Saved Views describe both panes and split
geometry. A project default references a saved view's durable UUID. Window
opening/switching applies that view once per project entry, ahead of ordinary
companion defaults. Manual recall suppresses that default for the same entry.
Model/effort gain pane-specific overrides, falling back to existing project
preferences for compatibility. Existing purpose-scoped project Workspaces are
unaffected; old window compositions remain available with explicitly incomplete
configuration until re-saved.

Contract:

- Capture tabs, agent, account name, model, effort, permission mode, workbench
  choice, axis, fraction and follow/pin behavior. Never capture credentials,
  prompts, transcripts or session IDs. Explicit resume/Matrix review remains
  owned by existing chat/session machinery, not Saved Views.
- Support one/two project panes and a project-relative file companion. Refuse
  transient image panes rather than silently saving an incomplete view.
- Validate the complete view before mutation: project/provider/account exists,
  tabs/geometry are valid, and affected interactive chats have no active turn.
  Account catalogs are refreshed read-only; missing accounts never fall back.
  A failed current catalog read refuses restoration, even if a previous picker
  populated a cached account list. Model strings remain explicit selections;
  Saved Views do not probe model capacity or promise provider availability.
- Saved Views is available in window actions and project context menus; each
  record exposes Open, Set as project default and Delete. Choosing an ordinary
  default tab or Last used clears the Saved View default explicitly.
- Preserve unreadable/unsupported storage; don't overwrite it with an empty
  list. Deleting a default removes its reference. Legacy records are retained
  in their original key, including malformed records.
- Scope default application to the primary project. A pinned other project is
  part of the explicit saved composition, not a recursive default application.

Verification: hermetic preference/storage tests, same-provider pane isolation,
round-trip/migration/default/error tests, a Saved Views panel snapshot and an
assembled-window scripted capture. Full Swift commit gate runs before landing.
No shared CLI install, research run mutation or provider generation is needed.

UI verification uses `bash scripts/verify-saved-views.sh`: a disposable signed
app with a unique preference domain, fixture projects, an isolated support
directory, an inert CLI path and the existing soak no-provider-start guard.
It verifies that the popover opens, perturbs the primary model, switches away
and back, then compares both pane configurations and split geometry. The
assembled-window cacheDisplay fallback omits composited surfaces on this
machine; the legible panel render is therefore checked separately, not claimed
as full-fidelity proof of every pixel in the assembled window.

Confidence: source inspection proves the missing fields and shared preference
scope. Completion requires tests and rendered evidence; no claim that Saved
Views are a cross-device sync feature or a session-transport mechanism.
