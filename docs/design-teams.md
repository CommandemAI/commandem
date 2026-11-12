# Teams: saved persona chat tabs

Proposal, 2026-11-12. Mission `m-ff91ecf0`. Design only; no new commands or
runtime behavior are implemented here. Owner decisions are at the end.

## Trigger, evidence and boundary

The owner wants reusable Plan/Build/Review tabs that coordinate through operator
notes, as in Harbor. Today a user assembles each tab and its routing separately.
A saved roster removes that repeated setup; it does not authorize a swarm run.

Read against `162fea69b`, announce on `origin/main` at `e52a403cd`, and pending
persona commits `10a606bfd` / `c3e7d940e` on `agent/claude-4`:

- The pending picker stores `commandem.chatTabPersona.<tab>` and the existing
  per-tab Role, exporting `COMMANDEM_CHAT_PERSONA` / `COMMANDEM_CHAT_ROLE`.
  Claude receives appended instructions and tool selection. Other engines
  currently receive the Role label only; persona prompt/tool parity is absent.
- `internal/swarmtemplate` already stores immutable, locked, hashed TOML
  versions under the private support directory's `swarm_templates/`.
  Worker routing already includes agent, account, model, effort, role and
  `definition`; its current parser requires task/project data and rejects
  unknown keys. The schema below is proposed, not accepted by today's parser.
- [Swarm agent teams](design-swarm-agent-teams.md), Mission `m-5736adda`, owns
  definition resolution, projection and execution. Its section 12a records
  owner decisions, superseding the Mission's older “eight decisions open” note.
  Definition-bearing swarm execution is still refused by the inspected CLI.
- Announce has permanent names, rename aliases, named mailboxes and seven Role
  IDs. `owner` is not an agent Role. Role text confers no authority, and an app
  owner PID proves process ownership, not that a human is present.

Confidence: these seams exist in source; no Team runtime, spend bound or UI
behavior below has been measured. No comparative or provider-success claim.

## One roster, two uses

Reuse the **existing versioned swarm template store**, adding an explicit
`kind = "chat"` discriminator. Missing kind preserves legacy swarm semantics.
Share the routing/definition resolver and roster types; keep chat opening and
swarm execution as separate, validated projections. Do not add another team
scheduler, definition language or independent manifest roster.

A project manifest may later reference a template name/version; it must not copy
its roster. The private store suits reusable local account selectors and already
has atomic publication, permissions, revisions and history. A manifest-first
roster would duplicate that machinery and risk committing account identities.
Sharing/export is explicit and strips account bindings by default.

Proposed TOML (illustrative references, resolved and checked before use):

```toml
name = "harbor-launch"
kind = "chat"
description = "Plan, build and review Harbor Desk"

[[worker]]
id = "plan"
title = "Plan"
agent = "claude"
role = "planner"
definition = "library:planner"

[[worker]]
id = "build"
title = "Build"
agent = "codex"
role = "developer"
definition = "library:developer"

[[worker]]
id = "review"
title = "Review"
agent = "gemini"
role = "reviewer"
definition = "library:reviewer"
```

For chat kind, all members bind to the one project chosen at Open. Member IDs
are unique, stable kebab IDs; order is tab order. Optional account, model and
effort reuse existing routing fields. Omitted account means an explicit local
binding chosen during preview, not whichever account is available at launch.
No secrets, personal identifiers, session IDs, PIDs, transcripts, task prompts,
execution caps, schedules or approval grants belong in the recipe.

`definition` references existing Agent Builder definitions, not copied prompts.
Resolve and display the exact source, revision/hash and engine support at Open.
Project definitions resolve in the chosen project; library versions can be
pinned. Adapt references to the picker's slug only after proving the source
resolves identically; reject shadowing or unsupported version pins rather than
silently picking another persona. Recheck content at process start; changed or
missing definitions require review, never the picker's current silent fallback.

Apply Persona through the existing per-tab preference path, then the reviewed
Role. A conflicting definition engine or Role is a preview blocker until the
owner chooses a compatible definition/Role; do not silently rewrite either.
Codex/Gemini rows say “Role only; persona instructions/tools not applied”.
Any requested safety restriction that cannot be enforced blocks activation.
Guardrails and execution mode remain separate from Persona and Role.

`swarm run` must reject chat-kind templates. `team` must reject autonomous task
fields, not turn them into chat prompts. Any later conversion is an explicit
preview requiring the swarm Mission's separate execution authority. Older
binaries reject chat kind through unknown-key validation, without dispatching.

## Open and reuse

Open first shows one project, pinned template revision and per-member outcomes:
Reuse, Create, Needs account, Unsupported persona, or Conflict, with causes.
It creates/reuses tabs only after confirmation; **Open sends nothing and starts
no provider process**. Missing accounts, credentials or unavailable engines are
shown per member. No silent account substitution or paid account probe.

Persist local membership beside existing tab state: project identity, Team
instance ID, template version/hash, member ID and exact tab preference key.
Session IDs remain in existing session state, outside the template. The same
Open reuses only that exact instance/member binding; matching a title, Role,
provider or name is insufficient. A fresh instance creates distinct bindings.

Reconcile under the existing store lock plus the app's serialized tab mutation
path; concurrent Open requests cannot create duplicate members. Resolve all
members before mutation. Persist each created binding before acknowledgment;
an interrupted Open reports partial completion and retries only missing members.
The app performs no blocking CLI/file I/O on the main thread.

Do not change a busy reused tab's agent/account/persona. Report its mismatch and
let the owner leave it, stop it, or create a new instance. No hidden restart.
A closed member stays closed unless the owner explicitly recreates it. Recreating
gets a new identity/name, not old queued notes. Never infer `@latest`; any resumed
session must pass existing exact-session/history-scope admission.

## Names and roster notes

Use `ChatTabNameRegistration` and the locked announce name directory as the one
naming authority. Preserve every existing binding, including commandem-main,
commandem-side and commandem-coord. Request a generated project/team/member name
for a new member, obeying existing validation, truncation and collision suffixes.
Display the **actual assigned name**, including suffixes, not a guessed string.
Rename uses the existing CLI; old aliases keep queued notes reachable to the
same identity. A template stores member IDs, never globally reserved @names.

At startup, prepare a roster locally: project, instance/version, each member's
actual @name, agent, Role, persona effect and started/not-started status. Say
“Use commandem announce --to @name” and “a stored note is not confirmed delivery”.
The roster contains no initial task, invented success, account identifier or
blanket instruction to execute. It is a visible draft, not provider input yet.

“Review & send roster” previews every recipient and the total number of messages.
Its explicit confirmation may start admitted tabs, at most two concurrently,
through the existing start-this-tab path. Exact session rules and all existing
privacy, stop/kill, account/quota and unattended gates still apply. A new chat
must first establish its own exact session through normal user-start admission.
If it cannot, leave the roster waiting with the reason; never claim it delivered.

Use existing mailbox idempotency, keyed by instance, roster revision and exact
recipient binding. Reopening alone never resends. Keep stored, accepted, confirmed
and uncertain separate. No automatic retry after an uncertain send; the owner
reviews the evidence. A changed roster needs a new explicit send confirmation.

## Consent, limits and what stays manual

Recommended v1: **owner-reviewed coordination**. Opening or restoring a Team,
picking Persona, saving a roster or receiving a peer note grants no new spend.
Peer notes are staged for owner review before they can start a turn; there is no
Team background-run switch. Already approved messages may finish after the human
steps away. Do not advertise continuous proof that a human is watching.

This requires a new Team-recipient admission fence in the actual backend/drain,
not a sentence in the roster or a hidden UI button. Bind each one-note review to
its payload and exact recipient/session; CLI-origin notes cannot bypass it.
Do not claim this protection until tested at live and idle delivery boundaries.
Ordinary non-Team notes retain their existing policy. Team designation is not a
way to weaken strict privacy, incognito, pending approvals or fleet policy.

Manual: select accounts/sign in, approve initial tasks and coordination messages,
choose worktrees and file ownership, resolve conflicts, grant tool approvals and
check results. Roles do not grant these permissions; neither does an orchestrator
label. No shared filesystem isolation is created by opening tabs.
There is no aggregate budget or successful provider run implied by a saved Team.
Autonomous swarm dispatch remains a separate explicit action with its own gates.
Closing a member stops it through normal tab behavior; it is not Team deletion.
Deleting a recipe never kills processes or deletes chat history or queued notes.

## Save current tabs

Save previews selected chat tabs for one project, in their current order.
Exclude Terminal/files and unrelated projects. Capture titles and routing plus
resolvable definition references; show unsupported fields and Role-only effects.
Do not capture messages, session identities, guardrail grants or live PID state.
Account bindings stay local; exported recipes omit them unless explicitly mapped.

Publish a new immutable version through the existing template store. Saving does
not alter running tabs or upgrade existing instances; offer an explicit diff at
next Open. Failed validation writes nothing. Agent/plugin callers retain the
store's current mutation refusal; a saved definition is not self-start permission.

## App UI and affordance ledger

Place **Teams…** in the project's Chat tab-strip overflow/menu, beside existing
tab management. Keep the seven-button project bar exactly as it is. Manage/open
in a sheet; link to existing Agent Builder and account Settings instead of
embedding new editors. Use a bounded native list/document for arbitrary rosters,
not one composed view per row in a long scrolling region.

| Surface / action | Entry and result | Empty / failure | Keyboard / retained state |
|---|---|---|---|
| Teams… | Chat overflow opens saved recipes | “No Teams yet”; Save current tabs | Menu navigation; restore selection |
| Open Team… | Preview members, then Open tabs | Reasons per blocked member; partial Open receipt | Return confirms tabs only, Escape cancels; pin revision |
| Save current tabs… | Choose members, name, then Save version | Invalid name/definition; no write | Focus first invalid field; preserve draft |
| Team roster | Visible actual names/status; Copy @name | Not started/closed/waiting cause | Accessible names and tab navigation; preserve instance |
| Review & send roster | Review recipients and message count | Exact-session/privacy/quota refusal | Separate explicit Send; retain per-note receipts |
| Peer note review | Existing Inbox/card with sender and recipient | Uncertain delivery stays unresolved | Existing approve/decline controls; payload-bound decision |
| Manage versions / Remove | Show diff/history; confirm recipe removal | Read failure keeps current instance | Escape cancels; preserve chats and aliases |

No default Return in Open triggers Send. Hover still shows the existing @name;
Team labels supplement it. Error text names the member and next recovery action.

## Proposed CLI (not implemented)

`team` is a registry noun. Management follows `ls|show|history|save|rm`; operating
on project tabs uses flags and a positional project pattern, not `--project`:

```text
commandem team ls --json
commandem team show harbor-launch --json
commandem team history harbor-launch
commandem team save harbor-launch harbor-desk --from-open-tabs
commandem team harbor-desk --open harbor-launch                 # preview
commandem team harbor-desk --open harbor-launch --apply         # tabs, no send
commandem team harbor-desk --roster harbor-launch               # draft preview
commandem team harbor-desk --roster harbor-launch --execute     # reviewed sends
commandem team rm harbor-launch --yes
```

Save is an intentional registry write like `swarm template save`; it confirms
the captured selection/version, with `--dry-run` for a read-only preview.
Open resolves exactly one project; ambiguous patterns refuse. It uses an
authenticated existing app bridge and bounded acknowledgment; no running app or
no owner review means refusal, not a headless provider launch. `--execute` alone
cannot manufacture human consent. `--yes` skips a recipe confirmation only.
New JSON uses `{schema_version, teams|team|preview|result}` as named object fields;
errors are `commandem:` on stderr, nonzero, with clean stdout. Help cross-links
`swarm template`, `announce name`, Persona and Guardrails. No CLI added here.

## Delivery slices and acceptance before implementation claims

1. Shared template kind/roster and round-trip tests; legacy bytes unchanged,
   wrong-kind execution refused, account-safe export and definition drift red.
2. Save/Open app wiring: duplicate/race, partial creation, closed/busy tab,
   account mismatch and exact-session opposites; prove zero sends on Open.
3. Names, review fence and roster: CLI and idle drains, idempotent reopen,
   privacy/kill/quota refusal and uncertain receipts; no Role-based authority.
4. Scripted UI checks plus narrow/wide screenshots, keyboard and empty/error
   states. Fake providers first; any real spend needs separate owner approval.

No product code, runtime tests, screenshots or real turns are part of this
proposal. Adoption of the pending picker and these guardrails is prerequisite.

## Owner decisions (proposals, not approval)

Storage: recommend one versioned template store to reuse locking and history.

```options
Use the existing template store (Recommended)
Store project Teams in the manifest
```

Coordination: recommend reviewed messages for v1. Background delegation would
need a separately designed, bounded spend/stop contract before activation.

```options
Review Team messages before sending (Recommended)
Design bounded background coordination first
```

Scope: recommend one project per instance; Harbor's five projects can each open
its own Team. Cross-project rosters require explicit project/account mappings.

```options
Start with one project per Team (Recommended)
Design cross-project Teams in v1
```

Provider effects: recommend accurate Role-only disclosure until each engine's
persona delivery is implemented and verified; no pretend provider parity.

```options
Allow disclosed Role-only members (Recommended)
Require full persona support for every member
```
