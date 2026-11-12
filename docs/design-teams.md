# Teams: saved persona chat tabs

Design revision, 2026-11-12. Mission `m-ff91ecf0`. No product code or runtime
behavior is implemented by this document. The owner decisions below authorize
this design direction, not a build, provider spend, landing or installation.

## Trigger, evidence and proposed effect

The owner wants reusable Plan/Build/Review tabs that coordinate through operator
notes, including Harbor's five projects in one Team. Saving the roster removes
repeated setup. A separately owner-started, bounded session permits background
coordination; opening tabs alone never authorizes that session.

Source baseline: `162fea69b`, announce on `origin/main` at `e52a403cd`, and
pending Persona commits `10a606bfd` / `c3e7d940e` on `agent/claude-4`:

- The picker stores `commandem.chatTabPersona.<tab>` and per-tab Role, exporting
  `COMMANDEM_CHAT_PERSONA` / `COMMANDEM_CHAT_ROLE`. Its Claude path delivers
  instructions/tools; other engines do not yet have equivalent chat delivery.
- `internal/swarmtemplate` has locked, immutable, hashed private TOML versions,
  routing and definition references. Its parser currently requires task/project
  fields and rejects unknown keys; the example below is a proposed extension.
- [Swarm agent teams](design-swarm-agent-teams.md), Mission `m-5736adda`, owns
  definition projection/execution. Section 12a supersedes its older open-choice
  note. Inspected definition-bearing swarm execution remains preview-only.
- Announce supplies permanent names, aliases, mailboxes and seven agent Roles.
  `owner` is not a Role. Neither a Role nor an app owner PID proves consent.

Source mechanisms are evidenced; Team execution and per-engine persona parity
are unverified. The [background contract](design-teams-background.md) and
[slice 0 persona prerequisite](design-teams-personas.md) are normative parts of
this proposal. No provider success or security effectiveness is inferred.

## One versioned roster, distinct execution projections

Use the existing private `swarm_templates/` store, adding `kind = "chat"`.
Missing kind preserves legacy swarm behavior and bytes. Share roster routing,
resolution, locking, revisions and history; do not invent another store or
scheduler. A manifest may reference a recipe/version, not duplicate its roster.
A chat recipe carries no autonomous swarm task and cannot run via `swarm run`.
`team` refuses swarm-only task/cap fields rather than converting them to prompts.
Older binaries reject the new kind through strict unknown-key validation.

Proposed portable recipe; definitions and project slots are illustrative:

```toml
name = "harbor-launch"
kind = "chat"
description = "Coordinate the Harbor launch"

[[worker]]
id = "plan"
title = "Plan"
project = "desk"
agent = "claude"
role = "planner"
definition = "library:planner"

[[worker]]
id = "build"
title = "Build"
project = "api"
agent = "codex"
role = "developer"
definition = "library:developer"

[[worker]]
id = "review"
title = "Review"
project = "pocket"
agent = "gemini"
role = "reviewer"
definition = "library:reviewer"
```

Each worker's `project` is a logical project slot, never an ambiguous pattern.
Add Guide/Ops members the same way. Member IDs are stable unique kebab IDs;
order defines roster order and each project's relative tab order. Optional
model/effort and definition references reuse existing routing vocabulary.
Each member must have an explicit local account mapping, including a reviewed
mapping to a provider's default account; no availability-based substitution.

A machine-private instance binding maps every member to registered project UUID,
canonical cwd, workspace ID, provider and opaque account ID. Recipe versions store
no account names, paths, transcripts, sessions, PIDs, credentials or grants.
Account routing from existing swarm records is imported into this private binding,
not copied into an exported Team. No personal identifiers in examples or exports.
The existing store's permissions/atomic publication apply to new records too.

## Workspace, privacy and cross-project addressing

All mapped projects must be registered in the active workspace. Before mutation,
Open resolves every slot to exactly one project and validates canonical identity;
unregistered, ambiguous, inaccessible or outside-workspace mappings block Open.
An explicit workspace switch followed by a fresh preview is required to change
that boundary. Names or cwd strings alone are not project identity.

Freeze membership, project/account mappings and an allowed communication graph
at session Start. Same classification is not blanket permission to share.
Confidential-to-other-project edges default denied; incognito/strict-privacy
members remain subject to their existing refusal. Show source/destination
projects, classifications, providers and what context could leave in a separate
owner disclosure. Only an explicit decision allowed by existing privacy policy
can open a cross-classification edge. Never weaken policy to admit a Team.
Account/provider change or classification drift pauses the Team for re-review.

Announce names are project-scoped addressing today. Team routing must use the
pair `(registered project UUID, actual announce name)` plus exact tab binding;
it must never resolve a bare member name by searching every project. Keep
ordinary announce semantics unchanged. A proposed Team `--to-member <id>` route
resolves this pair, checks the frozen graph, and stages through the same mailbox.
Include both project and @name in roster/copy-address UI; a copied cross-project
CLI command includes the exact target project. Do not change global @name syntax
or treat same-spelled names in different projects as the same member.

Context includes roster titles, project names, history and attachments, not just
note bodies. Give each member only its permitted roster/edges; do not broadcast
confidential metadata even in a startup note. Redacted receipt views and Debrief
must respect the same graph. Full metadata stays in authorized local storage.

## Open, reuse and provider admission

Preview all projects grouped by project with each member marked Reuse, Create,
Needs mapping, Unsupported persona or Conflict, stating the cause. No provider
probe or paid call occurs. **Open creates/reuses tabs only; it starts no provider
process and sends no message.** Block on unresolved mappings or invalid safety
requirements before creating any tab.

Persist membership beside existing tab state: instance ID, template version/hash,
project UUID, member ID and exact tab preference key. Reuse only that binding,
never a matching title, Role, provider or @name. Session identity stays in existing
session state, outside the recipe. Use the store lock and app's serialized tab
mutation path; concurrent Open cannot duplicate a member. Persist each created
binding before acknowledgment; an interrupted Open reports partial completion
and retry creates only missing tabs. No main-thread file/CLI blocking.

Busy tabs are not reconfigured or restarted. Report mismatches and offer leaving
them, stopping them manually or creating a fresh instance. Closed members stay
closed unless explicitly recreated, with a new identity and no inherited queued
notes. Resume is exact-session only, never `@latest`; existing history/account/
project scope checks still apply across all member projects.

Resolve definition source/revision/hash at preview and recheck at turn admission.
Apply the existing Persona and Role paths only after proving identical resolution;
project shadowing, missing definitions, changed bytes, conflicting engine/Role,
unsupported tool restrictions or failed history retention refuse activation.
No fallback to Role-only, silent picker fallback or guessed engine. Guardrails
remain distinct from Persona; tool limits can only narrow the policy floor.
Every engine must first pass [slice 0](design-teams-personas.md).

## Names, roster and coordination

Use `ChatTabNameRegistration` and the locked announce directory. Preserve all
existing bindings, including commandem-main/side/coord. New members request a
validated project/team/member name through the existing collision allocator;
display the actual result, not a predicted suffix. Recipe member IDs are not
reserved @names. Rename keeps existing alias/queued-note identity semantics.

Prepare a local roster draft after Open: permitted project/member addresses,
agent, Role, pinned persona and started/not-started status. No task, invented
receipt, account label or blanket execution permission. An explicitly reviewed
roster send counts every recipient against session turns/notes if background is
active; otherwise use normal owner-reviewed delivery. Opening never resends.

Use existing mailbox idempotency with instance, roster revision, member binding
and note ID. Stored, accepted, confirmed and uncertain remain separate. Unknown
handoffs are never automatically retried. A new member has to establish its own
exact session through user-start admission before queued notes can be released.
Background peer notes require the separately typed Start and all gates in the
[background contract](design-teams-background.md); an operator header alone
cannot turn a peer suggestion into an instruction or approval.

Manual work remains account sign-in, member tasks, worktree/file ownership,
conflict resolution, tool approvals and review of outcomes. Opening tabs creates
no shared filesystem isolation. No aggregate spend protection exists until the
shared accounting/admission gate is implemented and tested. Deleting a recipe
never kills processes or deletes histories/aliases/notes. Closing a member uses
normal stop behavior and pauses its active Team, rather than silently replacing it.

## Save current tabs and export

Save explicitly selected chat tabs across registered projects in the active
workspace. Exclude Terminal/files and any project not selected. Preview grouped
project slots, tab order, engines, definition pins and Roles; refuse unsupported
persona mappings. Do not capture transcripts, live identities or approval grants.
Publish a new immutable recipe version; save does not change running tabs or
upgrade existing instances. New Open shows a version diff before adoption.

Keep account bindings only in machine-private state, keyed by member/project.
Export strips account fields, account labels, absolute paths and local UUIDs;
export project slots and definition refs, with a preview for sensitive titles/
project labels and source content. Import requires explicit project/account
remapping. Refuse accidental identity/secret export; neither redaction nor a
logical slot name proves arbitrary user text contains no sensitive information.
Agent/plugin mutation refusal of the existing template store remains intact.

## App UI and affordance ledger

Put Teams… in Chat tab-strip overflow, with an instance visible across its
project windows. Keep the seven-button project bar. Use a sheet and a bounded
native/document roster; link existing account Settings and Agent Builder.

| Surface / action | Entry and effect | Empty / failure | Keyboard / retained state |
|---|---|---|---|
| Teams… / Open | Grouped project/account preview, then tabs only | No recipes; blocked mapping reason | Return opens tabs, never sends; Escape cancels |
| Save current tabs… | Choose tabs/projects and save version | Invalid definition; write nothing | Focus invalid row; keep draft |
| Roster / Copy address | Project plus actual @name | Closed/not started/privacy reason | Accessible names; preserve instance |
| Start background… | Frozen plan, typed owner confirmation | Unsupported engine/bound/consent refusal | No default-button send; retain receipt |
| Stop Team | Always visible while active; idempotent stop | Show stopping/unknown children | Keyboard-accessible; preserve pending evidence |
| Attention / Resume | Limit/approval/privacy/quota reason | Team paused, never auto-answer | Explicit reviewed resume, same remaining caps |
| Debrief / Manage | Counts, reasons, history, recipe removal | Missing evidence stays unknown | Escape cancels removal; preserve chats |

Hover retains @name. A Team budget view separates known dollars from unreported
cost, including per-project totals. Empty, blocked and partial states explain
what changed and the next permitted action, without implying success.

## Proposed CLI (not implemented)

Registry management: `team ls|show|history|save|rm`, reusing template versioning.
`team save NAME <pattern> --from-open-tabs` captures an explicitly selected set;
`--dry-run` previews. `<pattern>` is the instance's anchor project, not an
implicit selector for its other members; explicit saved mappings define those.
Operational flags follow existing conventions, with no `--project` flag:

```text
commandem team harbor-desk --open harbor-launch             # preview mappings
commandem team harbor-desk --open harbor-launch --apply     # tabs only
commandem team harbor-desk --start harbor-launch --execute  # typed Start required
commandem team harbor-desk --to-member review               # target/address preview
commandem team harbor-desk --stop harbor-launch             # immediate stop
```

Start freezes the exact plan and finite bounds described in the companion.
No daemon, schedule, unattended/plugin invocation, `--yes`, JSON flag or app
relaunch can substitute for fresh typed owner consent. App requests use a bounded
authenticated bridge; absence of the app is a refusal, not a headless launch.
New JSON is an object with `schema_version` and named payloads. Errors use
`commandem:` stderr, nonzero and clean stdout. Help cross-links swarm templates,
announce names, Persona and Guardrails. No flags or commands are added here.

## Delivery slices and gates

0. **Full persona delivery per engine**, next-turn exact history retention,
   native/tool-dispatch enforcement and red/green receiver controls; unsupported
   engines refuse membership. See the [engine matrix](design-teams-personas.md).
1. Shared recipe kind, cross-project slot/account binding, safe export and legacy
   round-trips; wrong-kind execution, ambiguity and privacy edges must refuse.
2. Open/Save UI: race/partial/busy/closed cases, unchanged seven-button bar,
   cross-project keyboard and screenshots; prove zero provider sends on Open.
3. Frozen background plan, shared atomic member/project/total reservations,
   owner admission, kill, limits, approvals and receipts; run the companion's
   fake-provider falsification controls before any real-provider proposal.
4. Governed note routing, roster, privacy graph, loop/fan-out limits and Debrief;
   test named/idle/live delivery, forged authority and unknown send outcomes.
5. Record scope evolution and validate an actual cross-engine injection sample;
   separate owner approval before real spend or scaling. Full qualification and
   installation authority remain separate. No design approval is a runtime PASS.

## Decided 2026-11-12

Owner: use the existing template store; design bounded background coordination
before building; include cross-project Teams in v1; require full persona support
for every member. No Role-only downgrade. All four choices are resolved.
