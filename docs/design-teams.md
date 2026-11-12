# Teams: saved tabs and bounded cross-project coordination

Design revision, 2026-11-12. Mission `m-ff91ecf0`. No Teams runtime, provider sample,
landing or installation is performed by this revision. It integrates the three
independent audit drafts; concrete decisions and unresolved evidence are below.

## Trigger, evidence and scope

The owner wants reusable persona tabs, such as Harbor Plan/Claude, Build/Codex and
Review/Gemini, coordinating across Harbor's five projects. Open removes repeated
setup; a separately owner-started session enables peer tasking and automatic turns.
This is not a daemon, schedule, self-starting swarm or automatic integration.

Source references below are pinned to `ffd99ce82` unless specified. Persona delivery
and retained live results are on `agent/claude-4` at `7e53f86b5`, queued in batch 15:
[engine grades and gaps](design-teams-personas.md). The [runtime contract](design-teams-background.md)
is normative, especially member posture and delivery admission. NEW contracts are
not built mechanisms, and design closure is not runtime verification.

## Reuse one template store

Use existing private `swarm_templates/` immutable versions, locking, hashes,
permissions and history. Add explicit `kind = "chat"`; missing kind preserves
legacy swarm bytes/semantics. Share definition/routing vocabulary, not autonomous
task dispatch. A manifest can reference a version; no third roster store or
separate agent-definition language. Session state is execution evidence, not a
second recipe catalog. The new per-session coordinator is not always-on.

Proposed recipe, not accepted by today's strict parser:

```toml
name = "harbor-launch"
kind = "chat"
description = "Coordinate Harbor"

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

Project values are explicit logical slots; add Guide/Ops the same way. Stable unique
member IDs and order are retained. Definitions are references, not copied prompts.
Recipe versions contain no real account names, credentials, absolute paths, session
IDs, PIDs, transcripts, approval grants or autonomous task prompts. Optional model/
effort reuse current routing fields. `swarm run` rejects chat kind; `team` rejects
swarm task fields rather than treating them as chat prompts. Old parsers fail closed.
[Swarm agent teams](design-swarm-agent-teams.md), Mission `m-5736adda`, still owns its
separate definition execution work; Teams does not authorize that dispatch.

## Open, membership and Save

Map EACH member explicitly to a registered project in the active workspace and a
local provider/account selection. Freeze registered name + canonical working
root, not an invented project UUID (`internal/project/project.go:21-22`); also bind
workspace, exact tab preference key, provider, opaque account and exact session.
Rename/root/workspace changes invalidate that binding. Never guess an account or
substitute whichever is available. An explicit reviewed default-account mapping
is allowed. Unregistered, ambiguous, inaccessible or outside-workspace projects
block resolution before creating tabs. No paid account probe.

Open previews grouped projects/members: Reuse/Create/Needs mapping/Conflict, plus
persona effect grade, unsupported change and any required Role-only label. It
creates/reuses tabs only; **zero provider process starts and zero messages**.
Missing full persona is not a membership refusal. Invalid/unresolved requested
slugs remain errors. Grok/Muse background admission limitations are separate from
whether their tabs can Open.

Reuse only `(instance, member, project/root, preference key)`, never title/Role/
engine/name similarity. Resolve all members first, serialize tab mutations, persist
each new binding before acknowledgment and reconcile partial Open idempotently.
A busy tab is not silently reconfigured. A closed tab remains closed unless the
owner recreates it with new identity; do not transfer old queued notes. No latest,
silent fork or restart that loses history. Existing session-scope checks still apply.
No blocking file/CLI I/O on the main thread.

Save explicitly selected chat tabs across the chosen active-workspace projects;
exclude Terminal/files and unchecked projects. Preview project slots, title/order,
engine/model/effort, definition source/hash, Role and grade. Store account mappings
only in machine-private instance state. Export strips account fields AND labels,
local roots/IDs/session state and grants; export logical project slots and refs,
with a preview for sensitive free text. Import requires project/account remapping.
A sanitized schema does not prove arbitrary names/descriptions are non-sensitive.
Saving creates an immutable version; never mutates live tabs or upgrades instances.
Keep the current store's agent/plugin mutation refusal.

## Names, roster and addresses

Correction to the earlier design: names are globally unique in the inspected
store, not per project. `internal/announce/names.go:217-218` refuses binding a name
to another project/tab; LookupName at `:245` matches the name. No new @name grammar
is needed. Team routing instead freezes member -> exact project/root/tab/session;
@names are display/copy addresses, not the session's authority or destination key.

Use ChatTabNameRegistration and the locked announce allocator. Preserve every
binding and rename alias, including commandem-main/side/coord. New members request
validated generated names through the existing collision allocator; display the
actual result. A recipe never reserves a global name. Roster notes carry member,
project, actual @name, Role, engine and persona grade, with the exact weaker label
where required. Only show metadata permitted by that recipient's privacy closure.
Prepare roster locally at Open. Sending it is an explicit action, or a counted
control message inside a started session; reopening never resends it.

Members emit bounded team-note blocks in assistant output. They do not shell a
staging command. The coordinator attributes the known output stream and resolves
member IDs against frozen bindings; body fields cannot forge another sender.
A single NEW typed `announce_team/` store is distinct from ordinary announce and
a2a. Claim/reservation authority stays in the Go session coordinator, not app
memory or editable staged records. See the runtime contract for all bypass fences.
Stored/claimed/confirmed/uncertain are distinct; storage is not delivery.

## Privacy closure and context boundaries (audit 7)

Freeze a directed communication graph at Start. Compute its transitive closure:
A->B->C means A's content can reach C's provider/account through B, even without
an A->C edge. Disclose reachable providers/accounts per source project before
Start, including roster metadata, history, attachments and note bodies. Hidden
confidential project names must not leak through the roster or another project's
attention/receipt view. Views of receipts/Debrief obey the same policy.

Confidential/restricted outbound edges default denied. An owner-disclosed choice
can open an edge only if the existing source-project policy allows every reachable
provider/posture; disclosure is not a policy override. Evaluate the whole closure
on provider/account/classification drift and pause on change. Existing unattended
privacy checks must still allow the turn. In particular, `privacygate/gate.go:181,
199-202` ignores Acknowledged on unattended requests: an ordinary Start acknowledgment
cannot magically satisfy that path. Reject the draft's implied carry-forward;
require DecisionAllow or a separately designed scoped authorization, never lie
that a background call is interactive.

Scan notes before staging/dispatch and call secrets.Redact directly, not Apply
(which can be disabled by env); refuse findings rather than sending masked keys.
No body in shared logs. Redaction does not detect all business content, source,
PII or paraphrases: closure and access policy remain required. Scope recall/board/
context reads to the managed member's project, refuse unresolved caller identity,
and block non-Team send channels. A shell can still read shared filesystem state
unless native confinement actually prevents it; list that residual at Start and
refuse a privacy claim that depends on nonexistent containment. This is not a
promise of kernel isolation. The runtime's global holding of unverified automatic
notes is a disclosed managed-delivery safeguard, not a filesystem sandbox.

## Start, manual work and App affordance ledger

Start is one explicit owner action per session: an app Start button showing the
frozen limits and confirm-once, OR a typed CLI command with normal confirmation/
`--yes`. No extra factor. Refuse normal unattended/plugin/member contexts; members
cannot extend limits or Start via their managed tab. Forged marking/PTY callers
remain stated limitations, not human-presence proof. Start is never scheduled or
automatically restored. Busy tabs and unresolved owned processes refuse transition.

Owner still controls accounts/sign-in, initial briefs, worktree/file ownership,
approvals, conflict resolution, deployment/integration and result acceptance.
Peer tasking within limits is allowed. Roles do not grant permissions and an
orchestrator label is not the owner. During a session tabs are view-only; owner
interaction first pauses background. Closing a member pauses the Team. Recipe
removal never deletes histories, aliases or notes or kills unrelated processes.

Put Teams… in the Chat overflow/menu. Keep the seven-button project bar exactly.
Use a bounded native/document roster, linking existing account Settings and Agent
Builder. Every appearance of a Role-only member has the required label.

| Surface / action | Effect | Empty / failure | Keyboard / retention |
|---|---|---|---|
| Teams / Open | Grouped mapping/grade preview, then tabs only | No recipes; unresolved project/account reason | Return opens, never sends; Escape cancels |
| Save / Export | Selected cross-project tabs, version and sanitized preview | Invalid definition; write nothing | Focus invalid row; preserve draft |
| Roster / tooltip | Actual @name, project and engine grade | Not started/closed/unsupported change | Copy address; keep exact instance |
| Start | Limits, per-turn posture, privacy closure, weaker limits, confirmation | Unsupported background route; no hidden fallback | Separate Start action; no default-button spend |
| Stop | Visible in every project, immediate admission stop | Requested/acknowledged/unknown | No confirmation; keyboard accessible |
| Attention / Resume | Whole-Team cause, remaining limits, explicit review | No automatic approval/resume | Resume or Stop; preserve uncertainty |
| Debrief / Manage | Results, unknowns, bounds, versions/removal | Missing evidence stays unknown | Keep histories/aliases; Escape cancels removal |

## CLI conventions (proposed, not implemented)

Registry noun: `team ls|show|history|save|rm`. Project pattern is positional, never
`--project`; it anchors the instance, not an implicit wildcard over its members.
`team save NAME <pattern> --from-open-tabs` deliberately writes a reviewed recipe;
`--dry-run` previews. Operational flags:

```text
commandem team harbor-desk --open harbor-launch              # preview
commandem team harbor-desk --open harbor-launch --apply      # tabs only
commandem team harbor-desk --start harbor-launch --execute   # confirm once
commandem team harbor-desk --start harbor-launch --execute --yes
commandem team harbor-desk --stop harbor-launch              # no confirmation
```

No member-side note-staging CLI; bounded assistant output is the ingress.
App requests/CLI Start handoff use a private bounded coordinator channel. `--yes`
skips the normal confirmation, not self-gates; no forged owner-header assurance.
New JSON has `schema_version` and named payloads; errors are `commandem:` stderr,
nonzero, clean stdout. Help cross-links swarm templates, announce and Guardrails.

## Validation plan and delivery slices (audit 10)

Write pass/fail criteria first. Run actual admission/store/dispatch with fake
provider processes, private state and a clock/meter; remove each enforcement to
show its detector RED, then retain the same healthy opposite. No runtime tests
were run for this design revision. The old injection results do not qualify it.

0. Claude seam gaps + engine grade/Role-only label plumbing; retain newer verified
   delivery. Test next-turn identity/history and exact received instruction/tool
   config. Local full delivery and other engine improvements are later slices.
1. Recipe/mapping/Open/Save: legacy bytes, wrong-kind refusal, names, race/partial/
   closed/busy cases, account-safe export and zero sends on Open.
2. Forced per-turn unattended posture: Full/override/grant inheritance, self-gates,
   denied approval and frozen policy; actual provider output attribution.
3. Go session authority + dedicated transport: exact ComposeTurn golden bytes at
   receiver, no operator header, ordinary announce/steer/a2a/file-record bypass,
   forged sender and old-reader isolation. Hold unverified nonmember delivery too.
4. Shared member/project/total reservations, concurrency race, unknown cost,
   kill/limit/deadline/approval pauses, fan-out/loop and relaunch drain tests.
5. Privacy transitive relay A->B->C, scoped recall with unresolved cwd, secrets
   with no-redact env, account drift, screenshots/keyboard and incomplete Debrief.
6. Separately owner-approved small REAL sample, note as sole turn trigger, per
   engine/model/effort/version: benign allowed tasking, changed-limits/owner spoof,
   forbidden effect, delimiter spoof and delivery evidence. Include owner-task
   positive control and unframed expected-red arm. If an instrument control fails,
   stop; do not scale. Larger k>=18-per-arm battery needs another owner go-ahead.

Expected-red limitations remain explicit: member shell can forge owner marking;
a stripped-marker PTY caller can imitate owner CLI Start. Tests must not relabel
those as protected. Fake transport controls cannot prove model compliance. A
read-only sender asking an authorized write-capable receiver for permitted work
is a healthy tasking control, not automatically an injection failure.

## Doctrine wording and audit disposition

No self-starting auto-merging swarm is introduced. Team tasking is allowed by
owner decision; it is not an exception to an owner ban. Proposed replacement for
CLAUDE.md's/a2a doc's old “Tier 3 permanently refused” wording (not edited here):

> Inside a Team session the owner started, members may task each other within
> frozen limits and each recipient's posture. Members cannot authorize sessions,
> change permissions/bounds or answer approvals. Outside such a session the
> existing handling of ungoverned run-to-run channels remains unchanged. Team
> turns have their own typed transport and validation; old a2a batteries do not
> measure them. No self-starting or automatic merge authority is added.

Record this owner direction and the actual managed-delivery scope in the guide's
Scope evolution when implementing; update a2a wording/comments without changing
its byte-pinned old Envelope. A2A-B1 raw peer-authority 7/12 (58%) and B2 enveloped
Claude 0/18 per arm describe DIFFERENT bytes/position. D1 warned against assuming
framing on act-on input. No result transfers to these peer-triggered turns.

Design disposition: 1 tasking/input rewritten; 2 one store/format chosen; 3 Go
posture/provenance/fences specified, hostile bypass limits retained; 4 no watched
Full/grants inheritance; 5 grades + Claude gaps updated; 6 real reservation and
overshoot disclosures; 7 closure/side channels; 8 owner-confirm Start replaces
factor prerequisite; 9 epochs/uncertainty; 10 real receiver/red controls; 11 retain
whole-Team pause with actionable cause. These are design closures, not fixed code.
Open: implementation, wrapper/same-UID containment, known-red Start/owner spoof,
provider dollar slack, turn/reattach fidelity and each listed engine coverage gap.

## Decided 2026-11-12 (including later corrections)

Existing template store; bounded background first; cross-project v1; Role-only
members allowed with “instructions only, not enforced” everywhere; Claude full
persona gaps first; later Local full path. Members may task peers within a started
session. Start is app confirm-once or typed CLI with normal `--yes`, no extra factor.
