# Crews: saved tabs and bounded cross-project coordination

Design only, 2026-11-12, Mission `m-ff91ecf0`. No Crew runtime, new provider sample,
landing or installation is performed here. Source baseline is released main
`91b0edc1c`; owner naming decision `f30ffea7f`: Crew (saved persona tabs), Squadron
(temporary job agents), Outpost (remote machine), Bridge (live run-stage screen),
Fleet (everything commanded), Log (activity). CLI verbs and file names remain compatible.

The owner wants Harbor Plan/Claude, Build/Codex and Review/Gemini across Harbor
Desk/API/Pocket/Guide/Ops. Open removes repeated setup and sends nothing; a separate
owner-started session permits peer tasking. This is not scheduled, self-starting
or auto-merging. [Personas](design-teams-personas.md) specifies slice 0 and measured
route grades. [Background](design-teams-background.md) specifies future admission,
permission mediation, state, transport, limits and lifetime. NEW means unbuilt code.

## Existing store and strict chat recipe (E7)

Reuse private `swarm_templates/`: immutable versions, lock, hashes, permissions
and history. Mission `m-5736adda` / [Squadron template design](design-swarm-agent-teams.md)
owns task dispatch; Crew does not authorize it. Add explicit `kind = "chat"`;
missing kind stays legacy swarm with identical bytes/hash, never guessed from fields.
No manifest copy of the roster; manifests may reference a stored version.

Proposed recipe, refused by today's strict parser:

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

NEW `swarmtemplate.ParseChat` discriminates kind BEFORE validation. Allow root
`name`, `kind`, `description`, `worker`; workers allow ONLY `id`, `title`, `project`,
`agent`, `role`, `definition`, optional `model`, `effort`. Require 1..16 workers,
unique validated IDs, nonempty logical project slots, known engine/Role and a valid
nonempty definition reference. No interpolation/parameters in v1. Refuse unknown
keys and `account`, `task`, `verify`, `caps`, `[task]`, `[targets]`, `[routing]`, at
ANY nesting level. No task prompts, real account names, absolute paths, session IDs,
PIDs, grants or credentials in recipes. Definitions stay references, not copied text.
Today's Undecoded gate (`internal/swarmtemplate/template.go:109-127`) means old
parsers reject kind. `swarm run` refuses chat kinds; `team --open` refuses swarm kind.
`swarm template ls` lists BOTH kinds with explicit kind/UI type, never implies chat
is runnable; legacy entries show Squadron. `team ls` lists chat kinds only.

## Open, Save and cross-project mapping

Each member explicitly maps to a registered project in the active workspace and
local provider/account. Bind registered name + canonical root, not an invented
project UUID (`internal/project/project.go:21-22`), workspace, tab preference key,
engine/account and exact session when one exists. Rename/root/workspace drift
invalidates binding. An explicit previewed default-account choice is allowed;
ambiguous, unregistered, inaccessible or outside-workspace projects refuse before
ANY tab mutation. No paid readiness probe or choosing whichever account is available.

Open preview groups projects/members with Create/Reuse/Needs mapping/Conflict,
actual persona grade/effect and weaker-limit reason. Missing full persona does not
refuse membership; unresolved/invalid slugs DO. Opening starts zero provider
processes and sends zero messages. Unsupported background transport may block
Start independently. A created tab may have no session; background needs a matching
persona-bound session established explicitly by its owner, never hidden spend.

Reuse only `(instance, member, project/root, preference key)`, not title/Role/name
similarity. Resolve all first, serialize tab mutations, journal intent before each
create and binding before acknowledgment. A crash mid-Open reconciles those IDs
without duplicate tabs; it cannot revive a deliberately closed tab. Busy tabs are
not reconfigured. No `@latest`, silent fork or losing existing history. All file/
CLI I/O is off the main thread. Preserve the seven-button project bar.

Save selects chat tabs across the active workspace's chosen projects; excludes
Terminal/files and unchecked projects. Preview order/title, slots, engine/model/
effort, definition/hash, Role and grade. Create a new immutable template version;
do not upgrade instances or edit live tabs. Account mapping is machine-private.
Export strips accounts AND labels, roots, local IDs, sessions and grants; keeps
logical project slots/definition refs, with a free-text disclosure preview. Import
requires remapping. Schema sanitization does not detect sensitive prose. Save/rm
keep the existing managed-agent/plugin mutation refusal.

## Machine-private instance projection (E5: adapter contract OPEN)

NEW `internal/teams.InstanceRepository` provides Read, ApplyOpenIntent,
ConfirmBinding and MarkClosed under one serialized app-owned mutation boundary.
Its logical record contains instance_id, recipe name/version/hash, workspace,
member_id, registered project/canonical root, opaque account binding (never export
its label), engine/Role/model/effort/definition hash, preference key, open/closed,
Open intent sequence/result and confirmed creation-persona session pin.
No transcripts, credentials, approval grants or execution authority.

Limits: <=64 instances, 16 members each and <=256 KiB materialized input/output;
unknown version or unsafe/unreadable inputs refuse writes and preserve bytes.
Skip unchanged mutations. Corrupt state raises attention and requires explicit
remapping; it must not recreate tabs. Tests cover bounds, concurrent Open, kill
between create/ack, unknown versions and deliberately closed-tab non-revival.

Architecture decisions accepted by the owner on 2026-11-12 supersede the earlier
`crew_instances.json` proposal: common minimal journal plus projections, no SQLite,
no run.* dual writes. Do not mint another instance/session/note schema. Existing
recipes remain in their template store. Mission links use the base project with
workbench as an attribute once that migration lands; current bindings also retain
the canonical root so two workbenches cannot silently become the same member.

E5 stays OPEN until the shared adapter names its actual file/version, lock, write
ordering, ceiling, quarantine and downgrade rules and passes these controls.
In-memory tests cannot claim crash-safe Open. Journal facts cannot independently
grant turns, reset budget or prove an owner action. Accepted-by-you wording needs
app proof or optional Touch ID; a weak CLI actor mark is “accepted (not confirmed)”.
Start still has no biometric prerequisite. Grade order is check > owner > judges;
only check evidence may be called verified.

## CLI-to-app channel and grammar (E6, N4)

NEW `CrewAppChannel`: one app-owned Unix-domain socket per active workspace under
private support `crew_control/<workspace-hash>.sock`; 0700 parent, 0600 socket,
owner UID check, live process/birth handshake, schema_version 1, length-prefixed
JSON <=64 KiB, 5-second read/write deadlines, at most 8 concurrent requests.
No shell interpolation, caller counter authority or unauthenticated network port.
Requests are typed preview/apply/start/stop/status with request ID and expected plan
revision; replies distinguish received, applied, refused and uncertain. Same-UID
control is not proof of a live human (forged marking/PTY remains known-red).

CLI `--open --apply` submits the full preview revision; app revalidates workspace,
registry, persona and current tabs before mutations, then returns exact bindings.
Timeout is uncertain; repeat the SAME request ID reconciles, never creates again.
If app not running or workspace endpoint ambiguous, refuse with “Open Commandem in
this workspace first”; do not launch an app, daemon or detached worker. CLI Start
uses this same channel AFTER normal confirm-once/--yes and self-gates. App alone
spawns the coordinator with an inherited socket pair; CLI has no inherited-pipe
fiction. NEW `CrewAppChannelTests`: no-app, stale endpoint, oversize, timeout after
apply, duplicate ID, revision change and forged normal member requests.

Proposed compatible CLI noun `team`, UI label Crew. Registry subverbs are
`team ls|show|history|save|rm`; all operational forms require explicit flags:

```text
commandem team harbor-desk --open harbor-launch             # preview
commandem team harbor-desk --open harbor-launch --apply     # tabs only
commandem team harbor-desk --start harbor-launch --execute  # confirm once
commandem team harbor-desk --start harbor-launch --execute --yes
commandem team harbor-desk --stop harbor-launch             # no confirmation
commandem team save harbor-launch harbor-desk --from-open-tabs --dry-run
commandem team save harbor-launch harbor-desk --from-open-tabs --apply
commandem team --open harbor-launch -- ls                  # project literally ls
```

Start takes `--brief TEXT`, repeated `--member-brief ID=TEXT` and `--initial ID`;
the app has matching fields. Interactive CLI may prompt for missing fields;
noninteractive/--yes requires them explicitly, never infers a task from the recipe.

A reserved first token selects a registry subverb ONLY without operational flags;
`--` forces a literal project pattern. Ambiguity/errors refuse, never reinterpret
as a different action. NEW `TeamCommandGrammarTests` pins project `ls`, wrong-kind
refusals and legacy hashes. No public member-side staging CLI. Clean JSON stdout
has schema_version; `commandem:` errors go to stderr/nonzero. Existing implemented verbs stay compatible;
help cross-links template store, announce and Guardrails using new UI vocabulary.

## Names, notes and privacy

Names are GLOBAL (`internal/announce/names.go:217-218,245`), not per project. Reuse
ChatTabNameRegistration and the locked allocator, preserve every binding/rename
alias. Recipes do not reserve names. Show actual collision-resolved @names in
roster/copy; authority is frozen member/project/root/tab/session, never the alias.
Roster contains only recipient-permitted member/project/name/Role/engine/grade.
Prepare it at Open; send only explicitly or as a counted started-session message.

Background note ingress is ONLY a complete terminal assistant result attributed
by the coordinator to its owned child, with strict `team-note` parsing. No shell
sender claim, operator-header borrowing or old a2a first-consumer drain. Framing
allows bounded tasking; a compromised read-only member may ask a write-capable
peer to write. State the strongest-member consequence at Start.

Freeze directed graph and TRANSITIVE closure: A->B->C permits A content to reach
C's provider through B. Disclose reachable providers/accounts and policy for source
project metadata, roster, histories, attachments and receipts. Confidential edges
default denied. V1 requires privacygate DecisionAllow: RequireAck cannot join,
because unattended ignores ack (`privacygate/gate.go:199-202`); a Start click is
not a scoped authorization. Drift pauses the whole Crew. A future scoped grant
needs its own design; never mark a background turn interactive to satisfy privacy.

Call secrets.Scan/Redact directly, not env-disableable Apply; refuse findings,
no body in shared Log/receipts. Redaction misses business content/paraphrases.
Scope board/recall/context reads to the member's own project; include armed a2a
and pull-at-orient in the delivery fence. Shell can READ AND WRITE other project
files without native confinement, outside note caps/privacy graph: disclose this
residual at Start and refuse any privacy claim that needs nonexistent isolation.
Global holding of unverified automatic deliveries also stalls unrelated coordinator
lanes; disclose it, do not auto-flush at End. No uncovered managed ingress at Start.

## App affordance ledger and manual work

Put **Crews…** in Chat overflow/menu. Use bounded document/native roster; link
existing account Settings and Agent Builder. No new project-bar button.

| Surface/action | Effect | Empty/failure | Keyboard/retention |
|---|---|---|---|
| Crews/Open | Mapping, actual grades, tab-only apply | Missing recipe/mapping/conflict | Return opens, never sends; Escape cancels |
| Save/Export | New version, sanitized preview | Invalid definition, no writes | Focus bad field; preserve draft |
| Roster/tooltip | Actual @name/project/grade | Closed/unstarted/not applied | Copy address, exact instance |
| Start | Crew + per-member brief, first tasks, limits, posture and privacy; confirm once | Lock holder/unsupported adapter/policy | No default-button spend |
| Stop | End admission, cancel owned work | Requested/acknowledged/unknown | No confirmation; accessible shortcut |
| Attention/live Resume | One aggregate row with member/project/Crew scope | Uncertainty retained; no auto-approval | Resume only same live coordinator, same bounds |
| Debrief/Manage | Counts/cost/unknowns and recipe versions | Missing evidence incomplete | Histories/aliases preserved |

Owner controls sign-in, initial tasks, file/worktree ownership, approvals, conflict
resolution, integration/deployment and acceptance. Member typing/closing pauses
that member before reattachment. End never kills unrelated work. App/coordinator
death halts admission. Later restart survival requires the app-held token described
in the background contract; journal records alone never resume it.

## Delivery slices and validation

0. Claude seam gaps, creation binding and truthful existing chip/tooltip/ChatEvent
   grades. Keep measured multi-engine delivery; future UI surfaces reuse the seam.
1. Strict chat parser, InstanceRepository, CrewAppChannel, zero-send Open/Save/Export,
   global names and crash/idempotency controls; future Crew surfaces show grades.
2. RunCrewTurn, CrewToolGate and typed permission-denial result, exact creation
   persona/session and project-lock admission. No inherited Full/grants or bypass.
3. SessionCoordinator/SessionRepository + final-result parser + typed transport/fences;
   golden ComposeTurn bytes at actual receiver. No file/CLI sender forgery.
4. BudgetLedger outstanding reservations, member/project/Crew pause split, kill,
   deadlock, loop, child identity reconciliation and Debrief. Initial runtime halts
   on death; later token-bound restart recovery is a separate gate, never file replay.
5. Transitive privacy relay, all other ingress, scoped recall, unknown cost,
   account drift and accessible real UI checks, with failure/empty states.
6. Separately approved real sample per qualified engine/model/effort/version,
   task-note trigger, bounded policy violations and useful work/false-pause measures.
   Old injection batteries describe other bytes; no inherited pass. Scale only
   after discriminating sample and separate owner go-ahead.

Each new component has fake-process tests, actual argv/bytes witnesses and an
opposed control RED when enforcement is removed. Include allowed work, runaway
loop, missed cap, ignored kill, bound escalation, plain announce/board/a2a bypass,
truncated notes, concurrent dollars, unavailable lock and restart inertness.
These are design closures, NOT code completion. Background is unavailable until
its new mechanisms and non-bypass adapter controls pass. Same-UID/raw-provider
containment and future engine coverage remain explicit limits.

## Re-audit disposition (design closure, not shipped code)

| Finding | Revision / remaining implementation |
|---|---|
| E1-E4 | Re-pinned source, true four-grade labels/current surfaces, both truncation gates; Claude live results retained with failed resume swap |
| E5 | OPEN: logical instance interface/limits specified; shared storage adapter, physical version/lock/quarantine and crash-safe write ordering await the shared journal adapter contract |
| E6-E7 | New CrewAppChannel with absent-app refusal; strict kind/parser/CLI grammar and tests specified |
| N1 | New acceptEdits + all-tool CrewToolGate + typed denials; allowed edits and ordinary denial allowance distinguished from escalation |
| N2 | New complete-final-result parser, strict single note and owned-child sender; quoted/tool/subagent/truncated negatives |
| N3 | All-holder preflight, normal project lock retained, fair serialization and bounded member wait; never stop another tab |
| N4 | App-held-token restart design specified as later slice; until built, death halts admission. Durable adapter/atomic reservations and token persistence remain OPEN implementation gates |
| Pause / N5 | Member/project/Crew split, deadlock end, one attention row; all managed ingress including board/a2a fenced, global-hold impact disclosed |

Open: E5 and N4 shared persistence/atomicity and app-token dependency, implementing/testing each new mechanism, the separate swap re-check, real
Crew non-bypass adapter qualification and sample, same-UID/raw-provider containment
limits, and future engine coverage. Known-red forged owner marking / PTY Start are
not closed or renamed passed. No runtime build-readiness claim from text alone.

## Doctrine and decided record

Proposed CLAUDE.md / a2a design wording, not edited here: “Within an owner-started
Crew session members may task peers under frozen limits and recipient floors.
They cannot start/extend sessions, change policy or answer approvals. Outside it,
existing ungoverned-channel handling stays. No self-start or automatic merge.”
Record the managed-delivery scope evolution when implementing; leave old a2a bytes
and their B1/B2/D1 evidence unchanged. This is no exception to an owner peer-task ban.

Decided 2026-11-12: existing template store, bounded background first, cross-project
v1, Role-only members allowed with TRUTHFUL four-grade labels, Claude full seam
first, later Local. No Touch ID. Owner starts once in app/typed CLI; peer tasking
allowed. Pause scopes follow the re-audit. Architecture decision 7 supersedes restart-ends:
restart survival is app-token-bound, later; no record-only recovery.
