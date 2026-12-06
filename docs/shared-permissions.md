# Shared approval grants

Rework record (2026-09-13): this feature was first built as a SEPARATE
layer -- an `internal/permissions` package with its own `permissions` verb
and manager -- by the codex shared-permissions session, whose own closing
assessment was that it "duplicates parts of the existing system and falls
short of my stated plan to extend it." The owner chose the recommended
rework, and the store now lives in `internal/policy` (grants.go): policy
owns BOTH permission kinds (hand-authored rules and these runtime grants),
the CLI surface is `commandem policy grants [project] [--json]` /
`policy grants --revoke ID`, and the gate consults one authority. The
store code, matching semantics, dropdown UX and tests carried over intact.

The rework also RESTORED the disclosure invariant the donor had regressed:
the donor routed every scoped Allow into the grant store, which would have
made a project-scope Allow of a LIFTABLE command (git push / gh / curl /
wget) a standing floor lift with no `unsafe_allow` entry, no `policy ls`
visibility and no spawn-time disclosure. `scopedAllowRoute` now classifies
the raw command, its existing recognized shell-wrapper body and command
segments together. Any hard-floor candidate wins over elevated candidates.
Hard-floor session consent stays in the disclosed, memory-only floor cache;
elevated session consent keeps the existing conversation-grant behavior.
Project/All projects saves for either restricted class are refused by name
until the separate standing-approval transaction is available. The exact
raw action is preserved; classification does not store a stripped inner
command or introduce a new shell parser.

Saved grants cannot authorize a recognized hard-floor request at any scope.
A saved record containing any recognized hard-floor command is inactive as a
whole, including a mixed record whose other action covers an ordinary file
edit. Older wrapped-command saves can already exist in the file; they are not
necessarily hand-forged. Inactive records remain on disk, listable and revocable
with `policy grants`. A denial after rejecting matching inactive records leaves
the grant file and `LastUsedAt` unchanged. Reuse of a separate eligible record
may stamp that record; the inactive record's fields remain unchanged.
The text listing labels such a record inactive. Existing `--json` output is
unchanged; the label is text only. An ordinary prefix record can remain active
for ordinary requests while being unusable for a hard-floor request.

An ignored matching record cannot fall through to an ordinary automatic
allowance. Where native permissions admit fresh review, an armed, watched
interactive gate asks again; an unattended or unbound gate denies with a named
reason. Independently valid live Claude floor consent remains a separate
memory-only authority, subject to the existing policy and native walls. An
eligible elevated Conversation grant and an ordinary grant retain their reuse
behavior; elevated Project/All projects grants remain ineligible. No stored
record creates the live-owner posture or lifts a native wall.

Live floor consent also keeps its original raw coverage boundary. An exact
repeat of the consented request, including a wrapped or compound request, can
reuse that consent. For a different request, every recognized command candidate
must be covered by a literal in-memory session allowance. A new command after
`&&` or `;` needs fresh review unless it is itself covered. Candidate expansion
is used on the request only: quoted filename data in an earlier consent cannot
become permission for another command. Consent for a compound request does not
create standalone permission for its components.

The floor-consent receiver denies a declared-unattended, agent-run or plugin
request by name. This is a receiver defense; ordinary unattended execution still
depends on its existing native wall. The repair does not change the separately
disclosed authority of a fully permissive mode.

Wrapper/segment recognition remains best effort, with the sandbox as the
execution boundary. Already-open chat proxies keep their launch-time binary;
these changes apply after the chat process restarts, without an automatic
relaunch of an active chat.

The approval card has one Allow button and a scope dropdown: Once,
Conversation, Project, All projects. Once is the default. Choosing a scope
only changes the selection; Allow saves the grant and answers the request.
Deny never saves a grant. Requests without an equivalent reusable operation
remain one-time only, with an explicit explanation.

Grants are stored in Commandem's private `permissions.json`, under its support
directory, with versioned JSON, a strict interprocess lock, atomic writes and
0600 permissions. Project identity is the registered project key, independent
of provider, model and native thread ID. Renaming that registered key currently
requires granting again; changing only the working directory does not.

Commands match exact command text and a project-relative working directory.
File edits/writes match exact project-relative paths. Symlinks escaping the
project do not produce reusable grants. This version does not generalize shell
prefixes, directory trees, network destinations or connector operations.
Matching a grant never rewrites native sandbox settings or global floor mode.
Explicit project/global deny rules preempt grants for requests reaching the
approval bridge. Native permissions still govern operations the provider does
not send for approval.

## Owner policy and automatic allowance

Owner-written command rules use the most-specific matching token prefix.
A more-specific explicit owner Allow can narrow a broader owner Ask or Deny:
for example, Deny `git push` with Allow `git push origin main`. At equal
specificity, Deny beats Ask, which beats Allow. Thus equal owner Deny and
Allow for `git push` denies, and equal Ask and Allow asks. These are owner
rules, not permission proposals from a repository.

The shipped floor retains its own provenance. An owner Ask or Deny remains a
separate rule even when it names the same command as the floor. Repository
Ask and Deny independently constrain the owner baseline at any specificity;
repository Allow does not grant execution authority. A tier cannot erase a
resolved explicit restriction. A resolved Deny is checked before grant or
session reuse, and a resolved Ask blocks tier, default and configured automatic
allowance. The interactive hook checks Bash commands and the WebFetch tool
name separately, rather than pretending a WebFetch input is a shell command.

Full auto and other permissive postures do not mean "skip my Ask rules".
For a request reaching the approval bridge without existing explicit saved or
session consent, a resolved owner or repository Ask requires a fresh decision
at an armed interactive gate, or a named denial when no live owner can decide. Full remains automatic for operations without a
resolved explicit restriction, subject to its other existing checks. A bounded
search of the current policy, chat options and preferences found no separate
owner setting that explicitly skips those Ask rules; this change adds none.
The existing explicit saved/session consent order below still applies. This is
the policy rule, not a claim that every native mode installs an approval bridge;
executor qualification and native coverage limits must be reported separately.

A configured owner Allow for an outer wrapper must also satisfy any resolved
owner or repository Ask or Deny on a recognized inner command. For example,
`allow = ["sh"]` with `ask = ["make release"]` still asks for
`sh -c 'make release target'`. A more-specific owner Allow for the exact inner
command keeps its usual precedence over the owner's broader Ask or Deny;
repository restrictions still narrow that Allow.

Watched Codex child command approvals follow the parent's explicit rules and
ordinary saved-consent order. Without eligible prior consent, an Ask needs a
live owner card; an unattended or unarmed request is refused by name. Full
keeps automatic approval for requests without a resolved explicit restriction.

A live gate reads the current policy for each request. For tier, default and
configured automatic allowance, a newly added Ask or removed configured Allow
takes effect on the next request. Existing explicit saved and session grants
retain their reuse order; adding an Ask alone does not revoke them. A resolved
Deny still blocks that reuse. If a source becomes unavailable, already loaded
Deny rules remain effective and the existing named repair/refusal behavior
applies. This is a request-entry snapshot, not an atomic transaction with later
tool execution. Native argv walls were built at process start and are not
rewritten during a request.

For supported literal Bash prefixes, a live gate can enforce a narrow
owner-Allow exception to a broader owner Deny. The qualified broad prefix
contains only ASCII letters/digits, single spaces, and `_`, `-`, `.`, `/`.
For example, owner Deny `make` with owner Allow `make release` permits the
literal request `make release target`; `make other` remains denied.

An unsupported winning child is a different result. With owner Deny `make`
and owner Allow `make release*`, the raw request `make release*` requires
repair/interactive review rather than automatic allowance. Its shared reason
names both rules: `Owner policy needs repair: owner Allow (owner request)
narrows owner Deny (owner request) using syntax not qualified for native enforcement;
use supported literal Bash prefixes.` Commandem's policy matcher treats that
asterisk literally; this example does not expand a glob or interpret native
wildcards. A supported sibling such as Allow `make release` cannot hide the
longer unsupported winner. `policy test` reports Ask with the reason, and its
unattended verdict is Deny.

In the watched Claude hook, this repair Ask is checked before consuming saved
or session grants, so those grants cannot silently bypass it. This safeguard
is limited to that hook; it is not a promise about every provider's saved-grant
path. Ordinary owner Ask retains the existing explicit saved/session reuse
order described above. No grant is revoked merely by this diagnostic.

A qualified broad owner Deny may route these requests to a live gate, which
still denies the complement and token-boundary near matches. A repository
Deny, a missing gate, and an unarmed hard floor do not acquire that exception.
An unsupported broad Deny remains native-walled and is outside this repair
classification; its ordinary CLI/native interpretation can still differ.
No arbitrary native-pattern equivalence is claimed.

The watched Claude hook checks explicit Deny, ordinary Ask and this repair
case over the same existing recognized command candidates: the raw command,
one supported shell-wrapper layer and the recognized operator-separated
segments. This reuses the existing matcher; it is not a new shell parser.
Names and prefixes remain best effort against nested wrappers, `eval`,
substitutions, scripts and other indirect behavior. The engine's native sandbox
or the declared `autopilot --sandbox` profile remains the actual execution
boundary, with its documented limits; the hook does not replace it.

Conversation identity belongs to the Commandem chat instance, so model and
provider switches retain it. A new/forked conversation gets a new identity,
as does switching to a different native conversation of the same provider.
Quitting the app also ends this lifetime. Old conversation grants may remain
visible in the manager but cannot match a new conversation identity.

Use the composer's shield button to inspect grants and revoke by ID. The
manager shows action, scope, source provider, creation and last-use timestamps.
The CLI equivalent is `commandem policy grants [project] --json` and
`commandem policy grants --revoke ID`. Revocation is checked on the next approval
request, including in already-open chats. It cannot undo an action already
approved. Existing policy rules remain a separate source of native permissions.

Claude's hook gate, Codex's native app-server approvals, Gemini's ACP
permission requests, and Commandem's local-model tool executor consult this
store.
Codex uses on-request approval policy, and its per-turn app-server restarts no
longer discard Commandem conversation/project grants. Readable Codex reasoning
summary deltas are forwarded to the existing thinking display.

Gemini CLI 0.59 added stable ACP, whose `session/request_permission` method is
the verified approval-response bridge. Watched chats map Gemini's command and
file requests to the same provider-independent operations, so a Claude/Codex
project grant can answer Gemini and vice versa. Unsupported ACP client requests
fail closed. Gemini's own `-s` wrapper consumes stdin until EOF before re-exec,
which deadlocks a persistent ACP connection; Commandem therefore applies its
own macOS seatbelt around ACP, confines writes to the workspace and Gemini
state, and forces egress through a `.googleapis.com`-only loopback proxy. A live
isolated API-key smoke received a real file confirmation, approved it once,
and verified the exact file content. Full-auto and unattended paths do not gain
this watched approval channel.

Local OpenAI-compatible servers receive schemas but no execution authority.
For watched chats, Commandem is the sole executor: read/search paths are
canonicalized and confined to the project, and exact edits or shell commands
pass through explicit denies, cross-provider grants, mode/autonomy rules, and
the existing confirmation card. Plan and unwatched local turns send no tool
schemas. A model cannot bypass a denial by changing tool names because unknown
schemas fail and the server itself has no filesystem or subprocess handle.

Causal record: the prior Claude scoped menu wrote its own session lists/policy,
while Codex only accepted one-time replies and never consulted those grants.
The ordinary Claude Allow button also implicitly remembered a session grant.
The new explicit dropdown and provider-independent operation store address
those concrete causes. Tests cover exact matching, project/conversation
isolation, global scope, concurrent writes, revocation, file symlink escapes,
explicit deny precedence and real fixture-backed Codex approvals using a grant
created for Claude. A native-process restart test proves a Codex project grant
prompts once across turns. No live model turn is needed for these checks.

Validation (2026-09-13): full Go suite passed after adding the required CLI
verb documentation; focused permission/adapter race checks passed again after
legacy-rule compatibility was added. Full Swift completed 1,182 tests with
20 skips and zero failures, including snapshots. The first restricted Go run
could not bind localhost test servers; a restricted full Swift run stalled and
was stopped before rerunning successfully with normal AppKit access. Release
packaging likewise needed normal SwiftPM compiler access. No live model turn
or production grant was created for validation.

Existing project/global command allow rules also participate in Codex approvals
for simple matching commands. Compound shell syntax does not inherit a legacy
prefix grant; it needs an exact-operation grant. Those older policy rules remain
visible and editable through the existing policy settings, separate from the
new grant manager.
## Access labels

The desktop picker and badge use **Guarded auto** and **Full auto** for the
respective autonomy tiers. Gemini calls its native full-access mode **YOLO**.
Claude's native automatic decision mode appears as **Auto (Claude decides)**.
These display labels use the existing stored mode and tier values.

# Codex Guarded auto update

Codex now receives the desktop autonomy preference and consults the existing
policy/tier classifier for native approval requests. In Guarded auto, familiar
local commands (including direct Go/Swift builds and tests) and concrete
project-local file edits can be accepted for that request without a card.
Explicit asks/denies, hard-floor commands, compound shell expressions, wrappers,
unknown scripts, remote environments, and native network/root expansion
requests do not receive this automatic approval. Existing explicit grants
remain available for recurring operations outside this conservative subset.
This does not install native policy amendments or persistent sandbox roots;
Codex still determines how an accepted individual command executes.

## Recorded automatic approvals

Full autonomy keeps its per-request approval audit records without posting a
count notice in the chat pane. To inspect retained automatic approvals, run
`commandem metrics --family approval`; add `--json` for the additive
`metrics.approvals.full_autonomy_auto_approved` count. Ordinary `metrics` also
includes it. This counts distinct approval identities with a recorded
Full-autonomy allow decision, not executed commands or the previous chat
turn's count. It does not resolve contradictory lifecycle evidence.

The report states its retention and read limits (currently up to 30 days),
missing or unavailable sources and recorded capture losses. History is not
exhaustive: incognito is excluded, capture is asynchronous, and retention or
bounded reads can omit records. With no retained approval events, human output says “not observed” and
JSON coverage says `no_data`; a partial source gap can coexist with a count
and remains disclosed. Reading the report grants no
permission and does not alter approvals, saved grants or journal files.

### Recognized execution prefixes and hard-floor admission

An Allow for an outer wrapper does not lift a hard-floor command inside it.
Every recognized candidate must have its own real owner `unsafe_allow` lift
(owner policy only, never a repository file; no `floor_mode` switch is needed);
lifting `ssh` does not lift a later `scp`. In Full access the same candidate
check applies in every engine: the protected entries (remote shells, agent CLIs,
history rewrite, publishers, cloud CLIs) are refused or carded unless lifted,
while git push, gh, curl, wget and WebFetch stay allowed.
An unarmed, unlifted floor request refuses before a card. Full autonomy keeps
its explicit posture, and an explicit owner or repository restriction still
constrains it. Static saved-grant classification remains separate from these
per-request disclosed lifts.

Recognition covers literal `command`, `exec`, `builtin command` or
`builtin exec`, `nohup`, `time`, `nice` (including `-n` with a numeric value),
and `env` with literal assignments, `-i`, or `-u NAME`. At most eight prefix
steps are peeled. `command -v` and `command -V` remain queries. This is
best-effort lexical recognition, not a shell parser: quoted or expanded env
assignments, deeper prefix chains, nested shells, `xargs`, `sudo`, `eval` and
`find -exec` are not covered. The engine's native sandbox or
`autopilot --sandbox` remains the confinement boundary.

### Supported named-tool policy

`WebFetch` is the supported named atom. Owner and repository Deny are checked
before automatic approval in the shared ACP and Muse network request paths,
even though those requests carry no command grant action. Ask keeps its
interactive decision path. A policy query is never stored as a grant action.
Claude's existing WebFetch hook path also enforces those rules.

Codex's approval bridge exposes command and file requests, Antigravity's
translator has no WebFetch mapping, and Local declares no WebFetch operation.
These are not claims of named native-web enforcement on those adapters;
recognized network commands retain command-policy checks. Native operations
that never reach a bridge remain outside its guarantee. Read, Edit, search
and MCP-like entries are currently stored as command prefixes, not enforceable
named-tool rules. Their grammar, native projection and explicitly ruled launch
matchers are a separate design unit (Mission `m-19e2a7ca`); unruled reads keep
their current behavior.
