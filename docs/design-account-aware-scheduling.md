---
mission_id: m-4418f005
---
# Design: account-aware lane scheduling

## Owner request (verbatim)

> "can we add awareness of agent slots per account across the program and
> efficiently handle that queue somehow?"

## Amendment (2026-10-31, owner, verbatim)

> "i think tab names should be the customized names for those chat sessions
> that way i can just do @ tabname (without the space) to query specific
> agents and i should also be able to view a list of them and their
> associated projects with current agent/model by typing @ which should also
> have the different loadout options like the orchestrator and so on"

Relayed by the coordinator as a requirement to fold into Phase 1 (lane
identity). It is the SAME lane-identity problem Phase 1 already exists to
fix (section 4.1), seen from the composer instead of the CLI: a human wants
to address a specific live lane by a name THEY chose, see every addressable
target in one list, and have that keep working after a relaunch. Sections 1,
3, 4.1, 5, and the Phase 1 rollout below are amended; sections 2 and 4.2-4.5
(account-aware queue admission, `announce reassign`) are unaffected and
unchanged.

## Trigger

2026-10-30: a coordinator kept reporting it was "waiting on" a Codex lane for
hours. That lane had silently hit its account usage limit (account alias redacted). Another Codex lane on a different account, holding
the needed context, sat idle. The owner had to notice and reassign the work
by hand. `commandem announce --history` reported "accepted by 1 matching
live lane." That reported acceptance selected/staged a matching lane;
pipe acknowledgment and the agent's ability to act weren't established.
Lane addresses also changed after an app relaunch,
orphaning in-flight assignments.

The owner already encoded the manual fix as a directive (support-dir
`directives.md`, "Coordinating lanes: a silent lane is a usage problem until
proven otherwise," line ~290): map the lane to its process and account,
check that account's usage, hand remaining work to a waiting lane with
headroom and context, tell the limited lane to stand down. Every verb in
that sentence is a manual step today. This document maps what already
exists, then designs only what's missing to make that directive something
tooling does, not something an agent eyeballs.

## Claim grading

- **[code]** - read directly from source in this workbench, file:line cited.
- **[data]** - observed via a read-only command or support-dir read during
  this investigation (2026-10-30, this machine).
- **[doc]** - from an existing `docs/*.md` record, not re-verified here.
- **[inferred]** - my conclusion from the above.

No paid provider call, no product code change, no test was made producing
this document.

## 1. Inventory: what already exists

**Account profiles.** `agentaccount.Profile{Name, Home, Managed, DataUse}`
**[code: internal/agentaccount/accounts.go:31-37]**; `commandem account
--agent codex|claude|gemini [...]` **[code: cmd/commandem/account.go:69-99]**.
A managed profile's state root encodes its name
(`support.Path("codex-accounts", name)`, etc.) **[code:
internal/agentaccount/accounts.go:176-191]** - so an account IS recoverable
from `CODEX_HOME`/`CLAUDE_CONFIG_DIR` by hand, exactly what the new directive
tells a coordinator to do.

**Usage telemetry.** Claude's `rate_limit_event` feeds `LatestWindow` **[code:
internal/agents/ratelimit.go:64-176]**; the composer's "Weekly NN%" reads it
**[code: menubar/.../ComposerWeeklyQuotaMeter.swift:5-101]**. Codex has a
read-only account quota RPC, `agents.ReadCodexQuotaAt` **[code:
cmd/commandem/nearlimit.go:148-179]**, shown via `CodexQuotaIndicator.swift`.
Gemini exposes no quota percentage **[doc:
docs/design-518-multi-account-usage-widget.md]**. `commandem usage --fleet`
**[code: cmd/commandem/usage.go:496-505 -> usagefleet.go:383-418]** folds
every configured profile into `fleetUsageRow{Provider, Account, Kind,
Window, UsedPct, ResetsAt}` - shipped per Mission 518. `commandem observe
--json` folds the same rows into `capacity` signals, one per `(provider,
account, kind, window)`, state `available|constrained|limited|unknown`
**[code: cmd/commandem/observe.go:489-529]**. **Live read during this
investigation [data]:** 11 capacity signals on this machine, including two
Codex accounts already `limited critical` (95% and 100% used) - present-
tense evidence of exactly the trigger condition.

**`limits` rules (per-run, not cross-lane).** `limitpolicy.Resolve` **[code:
internal/limitpolicy/policy.go:91-196]** produces `on_exhausted`
(wait|failover|queue|stop), a declared ordered `Failover` chain
(`account:name`/`model:name`/`agent:name[@account]`, session may only narrow
it **[code: internal/limitpolicy/policy.go:198-227]**), a `Near` sub-policy
(ignore|notify|prepare|failover, per-window thresholds **[code:
internal/limitpolicy/near.go:66-110]**), and a `Handback` sub-policy
(off|offer|auto, for RETURNING to the original identity once ITS quota
resets **[code: internal/limitpolicy/handback.go:36-69]**). `commandem
limits`/`limits test`/`limits set` expose it **[code:
cmd/commandem/limits.go:34-60]**. This is real account-aware scheduling, but
scoped to ONE run's own declared chain: `evaluateNearLimitAtBoundary` only
ever looks at the active run's own identity and its own declared
destinations, via a request-coalescing quota-signal cache
(`cachedQuotaSignalReader`) **[code: cmd/commandem/nearlimit.go:17-112,
207-253]**. It never considers other runs or other lanes. `AgentRun` itself
carries `Account`, `AccountSource`, `FallbackAccount`, `FailoverFrom`,
`LimitFailover`, `NearLimitRoute` **[code:
internal/agents/runs.go:161-192]** - one task is fully account-aware; the
queue as a whole is not.

**`announce --when <agent>-available`.** Defers a note to a named lane until
`<agent>`'s usage falls below a threshold on every window, via a pure
`EvaluateGate` (fails closed on unknown/stale/future-dated evidence) **[code:
internal/announce/gate.go:83-126]**, released by `commandem announce
release-deferred` (installable, default 5m) **[code:
cmd/commandem/announce_deferred.go:176-240]**. **Critical limit, read at the
call site:** the account argument passed is the literal empty string -
`announce.StageDeferred(binding.Name, record, agent, "", threshold, now)`
**[code: cmd/commandem/announce_deferred.go:62]** - so this gates on
`<agent>`'s DEFAULT account usage, not on the account the named lane
actually runs under. It answers "deliver to me once MY default account
frees up" (a self-timer), not "route to whichever lane has headroom now."

**The lanes ledger and relaunch.** `chat_processes.json` /
`internal/chatlanes.Read`, surfaced via `announce --lanes --json` **[code:
cmd/commandem/announce_lanes.go]**, documented in Mission m-62902978 **[doc:
docs/design-chat-lane-ledger.md]**. **Live read [data, 2026-10-30]:**

```json
{"pid": 72553, "project": "Commandem", "agent": "codex", "ownerPid": 72148,
 "preferenceKey": "Commandem\u0001tab:4",
 "address": "codex@9c4fc67e-...", "session_id": "01a11eee-...",
 "state": "busy", "last_turn_end": "...", "preview": "Turn in progress",
 "names": ["commandem-main"]}
```

**There is no `account` field** - confirmed reading the raw ledger file
directly, matching the field list the ledger design actually shipped
(`address`/`session_id`/`state`/`last_turn_end`/`preview`, no `account`)
**[doc: docs/design-chat-lane-ledger.md]**. This is the exact gap behind
"map the lane to its account" being a manual step. `address` is
`provider@<random-UUID-per-instance>`, assigned at spawn, and "deliberately
does not provide durable delivery to an app instance after relaunch" **[doc:
docs/design-643-exact-agent-lane-addressing.md:20]**. A proposal to derive a
stable UUID from session+pane+project exists but is marked PROPOSAL ONLY,
not built **[doc: docs/design-chat-lane-ledger.md, "PROPOSAL ONLY" section]**
- cited as a dependency, not redesigned here. What DOES survive relaunch
today: `announce name set <name> <provider@uuid>` binds a name to `(project,
full preferenceKey)`, and delivery re-resolves against the current live
registry by that pair at send time, not the frozen UUID **[doc:
docs/design-stable-lane-mailbox.md:9-25]**.

**Chat tab titles today are agent-derived, not custom.** `ChatTabStrip.Item`
accepts an arbitrary `title` string, but `ChatTabStrip.items(...)`'s doc
comment is explicit: "A chat tab titles itself by its OWN agent (owner,
2026-10-06: 'change the tabs to just show the name of the current agent')"
**[code: menubar/.../ChatTabStrip.swift:249-269]** - a PRIOR custom/content-
derived title (what was once typed into the tab) was deliberately replaced
by the current agent label, because the two drifted the moment a tab
switched provider. There is no "rename this tab" UI action anywhere in the
menubar sources today **[inferred: no match for rename/nickname/custom-title
affordance outside project-registry rename, which is a different feature -
`CommandemWindow.swift:3788-3808`]**. So the owner's "tab names should be
the customized names" is a reintroduction of custom naming, not a tweak to
an existing toggle - and it must compose with the 2026-10-06 decision rather
than revert it: a tab with NO custom name keeps showing its agent label
(today's behavior, unchanged); a tab WITH an owner-set custom name shows
that name instead. `Item.helpText`'s existing `title == agentLabel ? title :
title + " (" + agentLabel + ")"` branch **[code:
menubar/.../ChatTabStrip.swift:122-126]** already anticipates a title that
differs from the agent label and shows both - this composes for free.

**The existing `@`-address convention: `CommanderSummon`.** `@Commander
<task>` (no space after `@`) or spoken `"Commander, <task>"` already
delegates, in the SAME transcript, to the `commander` subagent via claude's
documented natural-language delegation; detection is pure and unit-tested
**[code: menubar/.../CommanderSummon.swift:41-81]**, wired at the composer's
send path only `where chatAgent == "claude"` **[code:
menubar/.../ChatComposerViews.swift:1100-1104]**. This is NOT cross-process:
it rewrites the WIRE prompt of the CURRENT session, never touches another
lane. It already matches the owner's "@tabname (without the space)" syntax
exactly - the leading-`@`-then-name-then-boundary grammar in `strippedTask`
**[code: menubar/.../CommanderSummon.swift:58-74]** is the precedent this
design extends to OTHER handles, not a conflicting convention to replace.

**The existing short-list typeahead pattern.** `ProjectTypeaheadPicker` is a
bordered button that opens a popover: a search field over a case-insensitive
substring filter, a bounded `ScrollView` (`maxHeight: 240`) of plain
`Button` rows, Return commits the top match **[code:
menubar/.../ProjectTypeaheadPicker.swift:9-89]**. This is a DIFFERENT thing
from `CommandPaletteDialog.swift` (a global Cmd-K-style palette for window-
level actions, not an inline composer affordance) **[code:
menubar/.../CommandPaletteDialog.swift:1-30]**. `ProjectTypeaheadPicker`'s
shape - popover, filter field, bounded plain-row list, Return-commits-top -
is the right precedent for a composer-inline "@" picker; a NEW component is
still needed (it is triggered by composer text, not a button).

**The "@" typeahead is a known, not-yet-built follow-on.** CLAUDE.md's own
"Lessons from your own history" / Commander-unification record states
plainly: "@alias + spoken-name summon shipped; '@' typeahead popup is the
soak-gated follow-on" - i.e. the owner and a prior session already named
this exact gap and flagged it as render-perf-sensitive enough to need
`make soak` before shipping (CLAUDE.md's own soak doctrine: a popup that
can appear on every "@" keystroke is a live-typing-driven surface, the
class the soak harness exists for). **[doc: CLAUDE.md, "Commander
unification" project-memory entry]** This design is the first concrete spec
for that follow-on, not a reinvention of it.

**"Loadout" sources already exist as separate listings.** `commandem agents
--templates --json` lists built-in agent-definition templates **[code:
cmd/commandem/agentsdef.go:115,187,351-377]**; `commandem persona ls`
lists named security/autonomy postures (`persona.Builtins`/`IDs`) **[code:
internal/persona/persona.go:47,109,133]**; per-role agent/model@effort
bindings are `roleRow` (section 1, limits) **[code:
cmd/commandem/roles.go:54-71]**. None of these is today joined with the
live lane list in one picker; the owner's "@" typeahead is the first place
that join needs to happen.

**`roles` already has the EXACT project-relative-with-global-fallback
precedence this amendment needs.** `roles.ResolveForTheater(cfg, prefs,
theater, role)` tries, in order, the project manifest's `[roles]` table
(`cfg.Roles map[string]string` **[code: internal/registry/registry.go:515]**),
then an OPTIONAL theater-scoped global table (`prefs.RolesByTheater
map[string]map[string]string`, keyed by theater name, case-insensitive
**[code: internal/support/prefs.go:48-62]**), then the plain global table
(`prefs.Roles`), then a hardcoded built-in default - returning BOTH the
resolved binding AND which tier supplied it (`"manifest"`/`"theater:<name>"`/
`"global"`/`"default"`) **[code: internal/roles/roles.go:93-139]**. `roles
set <role> <agent/model@effort> [<pattern>]` writes the project tier (no
pattern) or omits it for the global tier; `roles set --theater <name> <role>
<value>` writes the theater tier and is mutually exclusive with a project
pattern (theater bindings are global by construction, since one project can
belong to more than one theater) **[code: cmd/commandem/roles.go:73-170,
143-151]**. This is precisely "project override > theater > global >
built-in," already built, already self-describing. The amendment below
PORTS this exact mechanism rather than inventing a second one.

**`retry --run ID --account`.** Stages a new QUEUED `AgentRun` from a
FAILED/KILLED terminal run with an explicit destination account; never
auto-starts **[code: cmd/commandem/agentretry.go:27-104]**. Proves the
double-execution-safe pattern this design reuses: `PutRun` refuses to
resurrect a run another process already moved to a terminal phase
(`ErrTerminalRun`) **[code: internal/agents/runs.go:16-21, 373-390]**,
`ClaimQueuedBatch` atomically claims under the store's lock **[code:
internal/agents/runs.go:537]**. Nothing analogous exists for LIVE lanes.

**`handoff --type`.** Stages a QUEUED `AgentRun` (`Kind: "handoff"`) on a
TARGET PROJECT with a deterministic structured briefing
(`internal/handoff.Build`/`Render` - roadmap `now`, commits/diffstat, open
tasks, failing checks, memory, last receipt; every section states
ok/empty/unknown, never fabricated) **[code: cmd/commandem/handoff.go:44-173,
internal/handoff/handoff.go:228, render.go:48]**, plus a `board.KindHandoff`
note **[code: internal/board/board.go:35]**. PROJECT-targeted and
QUEUE-staged, not LANE-targeted or immediately delivered. The briefing
machinery is exactly what a lane-to-lane handoff should reuse; the
destination model is not.

**Runner/op/swarm admission.** `runnerStep` calls
`agents.RunnerShouldPause(now)` before claiming any batch **[code:
cmd/commandem/runner.go:276-289]**, which reads **one global** Claude
`rate_limit_event` observation **[code:
internal/agents/ratelimit.go:216-238]**. Not account-scoped: if the default
Claude account is in overage, the whole runner halts, including runs
targeting Codex/Gemini/a different Claude account **[inferred: the pause
check runs before any claimed run is inspected for its own account]**.
Concurrency is separately capped per-project (default 1) and optionally
globally **[code: internal/agents/lock.go:19-69]** - no per-account cap
exists (`BusyRun`/`ErrBusy` carry no `Account` field **[code:
internal/agents/lock.go:72-90]**). `swarm.Worker.Account` is declared
statically per worker **[code: internal/swarm/swarm.go:217-227]** with no
admission check against that account's headroom before launch.

**Fleet/Monitor UI.** `FleetArea.swift`/`FleetRows.swift` render Outpost
nodes and active swarms **[code: menubar/.../FleetArea.swift:99-403]** -
node/run-oriented, not account-capacity-oriented. Per-account usage lives
only in the composer/Home widgets; no surface shows "N live lanes per
account, with headroom."

## 2. Account capacity model: what exists, what's missing

**Exists, reusable as-is:** per-`(provider, account, kind, window)` state
with freshness and disclosed evidence (`collectCapacitySignals`, shared by
`observe` and `usage --fleet`); a request-coalescing, TTL-cached reader for
claude/codex already built for near-limit prep (`cachedQuotaSignalReader`);
fail-closed staleness handling in two independent places
(`invalidSignalReason`, `announce.EvaluateGate`).

**Missing:** (a) live lane count / concurrency per account - nothing
correlates "95% used" with "2 live lanes already on it," because the ledger
carries no `account` (gap closed in Phase 1); (b) reset-time-aware admission
for the QUEUE as a set - `RunnerShouldPause` reasons about one global signal,
never a specific queued run's own resolved account (gap closed in Phase 2).

## 3. Stable lane identity across relaunch

The durable, relaunch-surviving identity primitive already exists:
`(project, preferenceKey)`, reachable through a bound `@name` (section 1).
Raw `provider@uuid` does not survive relaunch by design.

**Decision for everything below:** any new durable record this design
introduces (the lane-account binding in 4.1, the task-claim record in 4.3)
keys identity as `(project, preferenceKey)` - never the raw UUID, never a
bare provider name (which collides across multiple same-provider lanes,
exactly the ambiguity Mission 643 resolved). The existing exact-address
stable-UUID proposal is a complementary, independent improvement to live
routing; this design neither depends on nor redesigns it.

**Announce must report capacity honestly.** Once a lane carries `account`
(4.1), staging results and `--history` must distinguish three states, never
one "accepted" word: **delivered** (proposed: pipe-write acknowledgment for the exact
named target), **deliverable** (delivered AND the target account is not
disclosed-limited), and **target account at its limit** (delivered to a
live process whose own account is `limited`/`constrained`). This is a
disclosure, never a refusal to stage.

**Current evidence, 2026-11-02.** The current accepted receipt establishes
matching-lane selection/staging, not pipe acknowledgment, target-account
binding, or ability to act. The required Phase 1 follow-up (942.3) is
named-target send plus receipt evidence for pipe acknowledgment and the
target account; it remains pending. Unknown or stale capacity evidence
remains unknown.

**The tab-name handle is the SAME `(project, preferenceKey)` identity,
derived automatically instead of typed by hand.** The owner wants to SET a
custom tab name and have `@<that name, no spaces>` just work. Rather than a
second identity system, a custom tab title IS the input to the existing
`announce name set <name> <provider@uuid>` binding (section 1) - the app
derives a handle from the title and calls the binding on the user's behalf,
so it inherits every relaunch-survival property already designed: the
binding is keyed to `(project, preferenceKey)`, re-resolved against the
live registry at send time, not the frozen UUID. No new durable identity
type is introduced for this amendment.

## 4. An account-aware queue and router

### 4.1 Bind lanes to accounts AND stable, owner-set handles (Phase 1 primitive)

Add `account`/`account_source` to `ChatProcessLedger.Entry`/
`internal/chatlanes`, additively, the same way `address`/`session_id`/
`state` were added. The value is the already-resolved
`agentaccount.Profile.Name` from the exact in-process resolution that
already picks `CODEX_HOME`/`CLAUDE_CONFIG_DIR` - never scraped from `ps`
env - written once at spawn, consistent with the ledger's "state
transitions only" writer discipline. `announce --lanes --json` then reports
`account` for free (additive field, no schema bump per CLAUDE.md "Contract
resilience").

**4.1.a Custom tab names and their derived `@handle`.** A new "Rename tab"
action (same affordance class as the existing project-rename alert,
`CommandemWindow.swift:3788`, adapted to a chat tab) lets the owner set a
tab's `title` directly, superseding the agent-derived default (section 1)
for THAT tab only - every other tab is unaffected. On commit:

1. Derive a candidate handle from the custom title: lowercase, strip
   whitespace, collapse any run of non-`[a-z0-9]` characters to a single
   `-`, trim leading/trailing `-`. This is the SAME transform
   `normalizeAgentName`/`agentdef.NormalizeSlug` already implement
   **[code: cmd/commandem/agents.go:319-334, internal/agentdef/
   agentdef.go:223-238]** - reuse one of the two (they are presently
   duplicated; do not add a third copy) rather than inventing new
   slug rules.
2. `announce.ValidName` additionally requires the result to START WITH A
   LETTER and be at most 48 characters **[code:
   cmd/commandem/announce_names.go:163-164]**; `normalizeAgentName` does
   not enforce the leading-letter rule. A title that slugs to a
   digit-leading or empty string needs a disclosed fallback (prefix `t-`,
   or refuse the rename with a stated reason) - this exact fallback rule is
   an open question (6.6), not decided here.
3. **Collision disambiguation**: `announce.SetName` refuses a DIFFERENT
   binding for an existing name with a plain (`errors.New`, no typed
   sentinel) `"announce: lane name is already bound to a different tab"`
   error, and is idempotent only for the exact same `(name, project,
   preferenceKey)` triple **[code: internal/announce/names.go:186-224]**.
   Rather than parse that error string, the app PRE-CHECKS via the
   existing read-only `announce name ls --json` **[code:
   cmd/commandem/announce_names.go:24]** before calling `set`, and picks
   the first available `-2`, `-3`, ... suffix itself - the owner asked to
   set a NAME, not to manage a namespace by hand.
4. Call the existing binding, `announce name set <handle>
   <provider@uuid-of-this-lane>` **[code:
   cmd/commandem/announce_names.go:162-199]**, via the SAME subprocess-
   dispatch path every other UI mutation already uses (`CommandemDispatch`/
   `model.runCaptured` - the app shells `commandem <verb>`, per the
   menubar's own "shell owns no business logic" doctrine). This is the
   ONLY new write; no new Go/Swift durable store is introduced for naming.
5. The tab's visible title is the custom name as typed (free text, may
   contain spaces/case); the derived handle is what `@<handle>` matches
   (no spaces, by construction of step 1) - matching the owner's own
   distinction ("tab names should be the customized names... so i can just
   do @ tabname (without the space)").

**4.1.b Composer `@handle` dispatch reuses the named-mailbox path, never a
second channel.** Today's send path already special-cases a leading
address before the ordinary send (`chatAgent == "claude" &&
CommanderSummon.parse(...)` **[code: menubar/.../
ChatComposerViews.swift:1100]**). This design adds ONE earlier check,
ahead of that one: parse a leading `@<token>` generically (same grammar
`CommanderSummon.strippedTask` already uses - leading `@`, no space,
boundary-terminated), then resolve `<token>` against three closed
candidate sets, in order:
  1. **A bound live-lane handle** (from 4.1.a, listed in `announce --lanes
     --json`) - dispatch via the EXISTING CLI path, `commandem announce --to
     @<handle> --idempotency-key <per-send-uuid> --yes "<message>"`
     (idempotency key per CLAUDE.md's `announce` doctrine: a retry with the
     same key resolves to the already-staged note rather than duplicating
     it). This STAGES into the OTHER lane's turn queue; it does not run a
     turn in the current session.
  2. **`Commander`/`@super`** - unchanged: falls through to the EXISTING
     `CommanderSummon`/`@super` in-session delegation (section 1). Not a
     lane address, not cross-process, not touched by this amendment.
  3. **A saved agent-definition/persona handle** - routes to applying that
     loadout to the CURRENT tab (switching its agent/model/effort/
     permissions the way the existing Loadout-selection UI already does,
     `design-532-account-profile-loadouts.md`), not to a new dispatch
     target. Whether "@<loadout>" should instead OPEN that loadout in a NEW
     tab is a real open question (6.7) - the owner's wording ("query
     specific agents... loadout options") is consistent with either and I
     did not find an existing convention that disambiguates it.
A token matching none of the three resolves as plain text (today's
unchanged behavior) - this is purely additive.

**4.1.c A bare `@` opens a keyboard-first typeahead, built on the existing
pattern.** Modeled on `ProjectTypeaheadPicker` (section 1): a popover
anchored to the composer, a filter field, a bounded (`maxHeight` similar to
the existing 240pt) `LazyVStack`/`ScrollView` of plain rows, arrow-key
navigation and Return-commits-selected (not merely top-match, since rows
here carry more than a name). Per the render doctrine's own stated
exception ("a SHORT, SHALLOW list does not need converting... five flat
rows are fine"), this does NOT need the document-over-ScrollView treatment
the chat transcript/diff/roadmap panes needed - the row count is bounded by
how many lanes + loadouts exist, realistically single digits to a few
dozen, not an unbounded transcript. Two row kinds, visually distinguished:
  - **Live lane rows**: `@handle`, project, agent, model@effort (`roleRow`,
    section 1), account, and capacity state (`available|constrained|
    limited|unknown`, section 2) - every field Phase 1's ledger binding
    (4.1) + `collectCapacitySignals` (section 2) already compute; NO new
    data source.
  - **Loadout rows**: resolved via 4.1.d below, each row showing which tier
    supplied it (manifest/theater/global/built-in), never a silently-picked
    binding.
  Data for both kinds is sourced from the SAME additive `snapshot`/
  `announce --lanes --json` payloads Phase 1 and section 5 already define
  - the picker is a rendering of existing data, not a new collector.

### 4.1.d Project-relative `@loadout` shortcuts (owner amendment, 2026-10-31)

> "also we should have @ shortcuts for the loadout configs but keep in mind
> these can vary across projects so there would have to be a relative
> setting that could be expanded globally"

`@super` already maps onto an EXISTING role (`roles.Super`) with exactly the
precedence the owner is asking for; `@commander` maps onto a specific
agent-definition file that is already, trivially, per-project (each
project's own `.claude/agents/commander.md`). What's missing is a UNIFORM
mechanism so an ARBITRARY shortcut name (`@reviewer`, `@docs-writer`, ...)
gets the SAME project > theater > global > built-in resolution the four
roles already have, AND a resolved shortcut can point at any of three
different THINGS - a role binding, a persona, or an agent definition -
which `roles.Binding` alone cannot represent (it is only agent/model/
effort).

**New, small type**: `LoadoutRef{Kind: "role"|"persona"|"agentdef", Value
string}` (e.g. `role:super`, `persona:balanced`, `agentdef:commander-ci`) -
the same compact `kind:value` string encoding `roles.Parse`/`Binding.
String()` already use for a role binding, generalized to three kinds
instead of one.

**Storage - a direct, deliberate port of the `roles` tables, not a new
precedence engine:**
- Project manifest `[shortcuts]` table, `registry.ProjectConfig.Shortcuts
  map[string]string` (sibling to the existing `Roles` field **[code:
  internal/registry/registry.go:515]**).
- Global `[shortcuts]` table, `support.Preferences.Shortcuts
  map[string]string` (sibling to `Preferences.Roles` **[code:
  internal/support/prefs.go:48]**).
- Global theater-scoped `[shortcuts.theater.<name>]`,
  `support.Preferences.ShortcutsByTheater map[string]map[string]string`
  (sibling to `RolesByTheater` **[code: internal/support/prefs.go:49-62]**).

**Resolution**: `shortcuts.ResolveForTheater(cfg, prefs, theater, name)
(LoadoutRef, source string)` - the SAME four-candidate loop as `roles.
ResolveForTheater` **[code: internal/roles/roles.go:117-139]**, generalized
from the closed `Role` enum to a plain string name: manifest -> theater (if
an explicit theater is given, case-insensitive, same as roles) -> global ->
built-in. Built-in defaults seed `super`/`worker`/`research`/`trivial` as
`role:<name>` (so they resolve through `roles.Resolve` itself - zero
duplicated routing logic) and `commander` as `agentdef:commander`, so
`@super` and `@commander` work with no configuration anywhere, exactly
today's behavior, unchanged. A shortcut with NO built-in default and no
configured tier resolves to source `"undefined"` - explicit, never a
silent fallback to some other binding.

**CLI, following the `roles` verb shape exactly** (CLAUDE.md CLI
conventions: a new verb mirrors an existing sibling's shape rather than
inventing a third idiom):
```
commandem shortcuts [<pattern>]                         # resolved + source, like `roles`
commandem shortcuts set <name> <kind:value> [<pattern>] # project tier (pattern) or global (no pattern)
commandem shortcuts set --theater <name> <kind:value>   # global theater tier; mutually exclusive with <pattern>
```
`<kind:value>` is validated against the closed `role|persona|agentdef`
prefix; `role:<x>` is further validated against `roles.Role.Valid()`,
`persona:<x>` against `persona.Find`, `agentdef:<x>` against the project's
own `.commandem/agents/<slug>` existing (or `.claude/agents/<slug>.md` for
the legacy form) - an unresolvable reference is refused at `set` time, not
discovered later at dispatch time.

**Undefined in a project**: the picker (4.1.c) shows an undefined shortcut
greyed out with its source as `"undefined"`, never omitted silently (so a
project missing a team's usual `@reviewer` is visibly missing it, not
invisibly absent); composer dispatch of an undefined `@<shortcut>` in the
CURRENT project is refused with a message naming the shortcut and pointing
at `shortcuts set <name> <kind:value>` - never silently falling through to
plain text (which would let an owner type what they believe is a loadout
address and have it quietly become an ordinary chat message instead).

**Picker self-description**: each loadout row shows `@<name>` plus its
resolved kind/value AND its source tier, exactly mirroring `roleRow`'s own
`Source` field **[code: cmd/commandem/roles.go:54-71, 255-258]** - "@reviewer ->
agentdef:code-reviewer (project)" vs. "@reviewer -> persona:balanced
(global)" are visibly different facts, never collapsed into one undated
"reviewer" row.

### 4.2 Admission: queue-side, per-account

Generalize `RunnerShouldPause` to check the CLAIMED run's own resolved
account (reusing `exactQuotaRole`/`cachedQuotaSignalReader`, not a second
probe): overage on one account requeues only that run (`WaitingUntil`,
already a field on `AgentRun`) and the batch continues draining runs
targeting other accounts. Add `COMMANDEM_MAX_AGENTS_PER_ACCOUNT` next to the
existing per-project/global caps in `internal/agents/lock.go` (default
unlimited, back-compat).

### 4.3 Live-lane reassignment: checkpoint, handoff, stand-down

The trigger was a LIVE session, not a queued `AgentRun` - no verb delivers
staged work directly into a live lane while marking the sender's task
reassigned. Proposed:

```
commandem announce reassign --from <lane-ref> --to <lane-ref> "<task>" [--yes]
```

`<lane-ref>` is a bound `@name` (preferred, relaunch-stable) or an exact
address (refused if its resolved account's capacity evidence is itself
unknown/stale). On confirm, three steps, each an existing primitive:

1. **Stand-down note to `--from`** - an ordinary `announce --to <from>`
   delivery (existing path), advisory text on the next turn; does not kill
   or interrupt the process.
2. **Handoff briefing to `--to`** - `internal/handoff.Build`/`Render`'s
   existing fields, delivered as a LIVE `announce --to <to>` note instead of
   a queued `AgentRun`.
3. **Task-claim record** - one content-free line, `{task_id, from:(project,
   preferenceKey), to:(project, preferenceKey), at, reason}`, appended via
   the existing `store.AppendLine` + atomic-write idiom. Surfaced in
   `announce --history`.

**Double-execution, honestly scoped.** Solved for queue work
(`ErrTerminalRun`/`ClaimQueuedBatch`). NOT solved for live lanes: there is
no shared, lockable "who owns this task" resource for a live conversation.
The claim record only makes a double-completion VISIBLE after the fact; it
does not prevent the limited lane from finishing anyway. State this limit in
the shipped `-h` text, not just here.

**No auto-reassignment**, ever: always an explicit, confirmed,
human-or-coordinator-typed call. Refused under
`COMMANDEM_AGENT_RUN`/`COMMANDEM_PLUGIN`, matching the self-gating pattern
`policy`/`prefs`/`exec` already use (CLAUDE.md, "How the agent runtime
works") - an unattended run must not reassign work to or away from itself.

### 4.4 Interaction with `integrate.lock`/`push.lock`

`orchestration/lane-rules.md`/`LAND_INTERFACE.md` **[data: read-only,
support-dir orchestration/]** is a hand-built human-coordination discipline
for THIS repo's own development, not product code, and this design does not
read, write, or depend on it. Worth noting as precedent only: its lease
pattern (hold `integrate.lock` only for the narrow admission step, never
across a wait; `push.lock` separately serialized) is the same shape as 4.2's
admission check (hold the store's lock only for the claim/requeue decision,
never across a quota wait) and 4.3's append-only claim record. Fully
orthogonal otherwise - one layer up from the product feature.

### 4.5 Guardrails checklist

No new authority (moves text between already-live, already-authorized
lanes). No auto-spend (stages notes into existing turn-queueing paths; does
not itself launch a process). Owner-visible (every effect in `--history`
immediately). Self-gated under `COMMANDEM_AGENT_RUN`/`COMMANDEM_PLUGIN`.
Reversible, non-outward-facing - ordinary single-confirm, not the
promptless-emergency-brake class.

## 5. Surfaces

**`announce --lanes --json`** (additive; `names` already exists today -
section 1 - this amendment adds `account`/`account_source`/`capacity`, all
from 4.1, not a new field for naming itself):
```json
{"lanes": [{"pid": 72553, "account": "example-account",
  "account_source": "stored", "state": "busy", "model": "...",
  "effort": "default",
  "capacity": {"state": "limited", "evidence": "95.0% used; ...",
               "fresh_until": "..."}, "names": ["commandem-main"]}]}
```

**The "@" picker's data contract** composes three EXISTING `--json`
surfaces client-side, rather than inventing a merged endpoint: the lane
list above (live-lane rows), `agents --templates --json` and `persona ls
--json` (loadout rows), plus the static `Commander`/`@super` entries. No
new CLI verb is required for the picker itself.

**`announce reassign --json`**:
```json
{"task_id": "reassign-<uuid>",
 "from": {"name": "commandem-side", "capacity": "limited"},
 "to":   {"name": "commandem-main", "capacity": "available"},
 "stand_down": {"outcome": "delivered"}, "briefing": {"outcome": "delivered"},
 "claim_recorded": true}
```

Both follow existing conventions: top-level object (never bare array),
`schema_version` where one already exists, clean stdout + `commandem:`
stderr on error.

**Fleet UI capacity strip.** Short, bounded, one row per `(agent, account)`
(1-4 rows in the live data above) - exactly the render doctrine's own stated
exception: "a SHORT, SHALLOW list does not need converting... five flat rows
are fine" (CLAUDE.md render-performance doctrine). No document-over-
ScrollView conversion needed. Lives near `FleetArea.swift`, an
`Equatable`-struct row sourced from the stream's additive `snapshot`
payload, not a new poll loop.

**Attention/inbox.** New reason `account_limited`, distinct from `stalled`
(disclosed/known vs. merely gone quiet), fed by correlating 4.1's binding
against existing capacity signals - no new data source, same pattern
`fleetAttention` already uses for Outpost nodes. Urgency comparable to
`stalled`/`review`; action `reassign`.

**The coordinator directive.** Out of scope to edit (support-dir content,
read-only here). Once Phases 1-3 ship, its manual steps collapse into one
`announce --lanes --json` read and one `announce reassign` call. Whether to
rewrite the directive to say so is an open question (6.7), not done here.

## 6. Phased rollout

### Phase 1: lanes bound to account + stable handles + honest capacity disclosure

- Trigger: the ledger has every other identity field but `account` (1); the
  owner separately asked for custom, addressable tab names (amendment,
  2026-10-31) - the same "a lane's identity is incomplete" gap, from two
  directions.
- Evidence: live ledger read has no `account` key; live `observe --json`
  already shows two `limited` Codex accounts with no lane correlation
  possible; no tab-rename UI action exists anywhere in the menubar sources
  today (section 1).
- Mechanism: 4.1 (account binding) + 4.1.a-c (tab rename -> derived
  `@handle` via the existing `announce name set`; composer `@handle`
  dispatch via the existing named-mailbox path; bare-`@` typeahead built on
  the existing `ProjectTypeaheadPicker` pattern) + 4.1.d (project-relative
  `@loadout` shortcuts, a direct port of `roles.ResolveForTheater`'s
  precedence).
- RED-first:
  - (a) a fixture lane with a resolved account decodes `account` as absent
    via `announce --lanes --json` on unchanged main;
  - (b) staging to a `limited`-capacity lane reports plain "accepted" with
    no capacity field in `--history`;
  - (c) renaming a chat tab today has no UI action to trigger at all - show
    its absence (no menu item, no keyboard shortcut) before adding one;
  - (d) a slug derivation test: titles `"Finisher"`, `"finisher"`, and
    `"  Finisher!! "` must all derive the SAME candidate handle
    (`finisher`) before any collision logic runs - assert this fails
    against a naive implementation that does not lowercase/trim first;
  - (e) a collision test: renaming a second tab to a title that slugs to an
    already-bound handle must receive `finisher-2`, never a `SetName`
    error surfaced to the user and never silently overwrite the first
    binding - show the current `announce name set` CLI refusing the raw
    collision (no disambiguation exists yet) before the app-side retry
    logic is added;
  - (f) a dispatch-order test: `@commander-task-1 do X` where a live lane
    happens to be named `commander-task-1` must resolve to that LANE (named
    binding wins), and literal `@Commander do X` (capital C, matching no
    bound lane) must still resolve to the in-session `CommanderSummon` path
    unchanged - prove both arms before this amendment and after, since the
    new check runs strictly before the existing `CommanderSummon.parse`
    call and must not change its behavior when no lane matches;
  - (g) a picker-render test (mirroring the existing off-screen `make
    snapshots` convention): the bare-`@` popover renders non-blank with a
    bounded row count for a fixture with N lanes + loadouts, and `make
    soak` (live-typing harness) shows no new STALL/HANG/STORM line when the
    popover opens/closes repeatedly while another lane streams - the exact
    gate CLAUDE.md's own note ("'@' typeahead popup is the soak-gated
    follow-on") already names as required before shipping this;
  - (h) a shortcut-precedence test: `@reviewer` with a project-manifest
    `[shortcuts]` entry, a DIFFERENT global `[shortcuts]` entry, and a
    DIFFERENT theater entry must resolve to the manifest value with source
    `"manifest"` - then, with the manifest entry removed, to the theater
    value with source `"theater:<name>"` - then, with that removed too, to
    the global value with source `"global"` - proven against `roles.
    ResolveForTheater`'s OWN existing precedence test shape (the four-role
    case) before `shortcuts.ResolveForTheater` exists at all, so the new
    function is shown to reproduce the same chain, not merely assert it;
  - (i) an undefined-shortcut test: `@docs-writer` with no manifest/
    theater/global/built-in entry anywhere must resolve to source
    `"undefined"`, render greyed-out in the picker, and REFUSE composer
    dispatch with a message naming the shortcut and the `shortcuts set`
    fix - never silently sent as plain text, and never silently resolved
    to some other shortcut's binding.
- Risks: Swift writer must stay within "state transitions only" (no
  per-token writes); the rename action and `@` picker are NEW UI surfaces
  on the hot composer/tab-strip render path, so (g) above is not optional -
  this is exactly the class of change the soak harness exists for
  (CLAUDE.md's "three real incidents" render-performance doctrine); the new
  `[shortcuts]`/`[shortcuts.theater.<name>]` tables are a NEW manifest/
  settings.toml surface, so `registry.WriteManifestFields` and
  `support.MutatePreferences`'s existing comment-preserving, lock-scoped
  write paths must be reused verbatim (section on `roles set`, above) -
  never a second ad hoc TOML writer.
- Non-goals: no routing behavior change for an UNNAMED tab (agent-label
  titling, section 1, is untouched); no change to `CommanderSummon`'s
  in-session delegation semantics; the loadout-row dispatch target (open a
  new tab vs. reconfigure the current one) is left to open question 6.7,
  not decided in this phase; `shortcuts` does not change `roles`' OWN
  four-role resolution or its CLI - it is an additive sibling that, for the
  four built-in roles, defers to `roles.Resolve` rather than duplicating it.

### Phase 2: account-aware queue admission

- Trigger: `RunnerShouldPause` is one global signal; no per-account
  concurrency cap exists (1).
- Evidence: `runner.go:276-289` + `lock.go:19-69` - no account parameter
  reaches either gate.
- Mechanism: 4.2.
- RED-first: two queued runs on two accounts, one artificially in overage -
  both currently blocked by the global pause; only the overaged one blocked
  after.
- Risks: must preserve `ClaimQueuedBatch`/`PutRun` atomicity - requeue,
  never silently drop.
- Non-goals: no change to a single run's own failover-chain behavior (1.3).

### Phase 3: `announce reassign` (the actual trigger scenario)

- Trigger: the 2026-10-30 incident; the directive's own text names this
  exact manual sequence as today's fix.
- Mechanism: 4.3.
- RED-first: (a) today, bridging a limited lane and an idle lane needs two
  unrelated `announce` calls with no shared `task_id` and no stand-down text
  - the absence of a single command IS the gap; (b) once built, two bound
  lanes (one `limited`, one `available`) must produce exactly one stand-down
  delivery, one briefing delivery, one claim record, and refuse under
  `COMMANDEM_AGENT_RUN`.
- Risks: the double-execution gap (4.3) is real and only partially closed;
  must be stated in `-h` text, not glossed over.
- Non-goals: no automatic triggering on a threshold; no kill/interrupt of
  the limited lane; no new credential or spend authority.

### Phase 4: Fleet UI capacity strip + attention/inbox folding

- Trigger: Phase 1 data has nowhere to be seen without a CLI call.
- Mechanism: 5.
- RED-first: a live-snapshot render before/after showing the new strip
  non-blank at the completeness floor; an attention-precision fixture
  (mirroring `TestAttentionPrecision`) adding `account_limited` as a new
  labelled reason.
- Risks: lowest of the four - additive presentation only.
- Non-goals: no change to existing `stalled` semantics.

## 7. Open questions for the owner

1. Is `announce reassign` the right surface, or a new top-level noun
   (`lane reassign`), given CLAUDE.md's convention that sub-actions are
   reserved for registry-noun management, not dispatch actions?
2. Is the disclosed-but-not-enforced task-claim record (4.3) acceptable for
   v1, or does this need a real cross-lane ownership lock before shipping?
3. Should `COMMANDEM_MAX_AGENTS_PER_ACCOUNT` default to unlimited
   (back-compat) or a small number, given real accounts are already
   observed at 95-100% used on this machine?
4. Once Phases 1-3 ship, should the "Coordinating lanes" directive be
   rewritten to point at the new commands? (Not done in this pass.)
5. `announce.GateAgents`/`nearlimit.go`'s readers are a closed
   claude/codex list; Gemini reports no quota. Extend the list later, or
   stay bounded to the two providers that actually report usage?
6. What's the disclosed fallback when a custom tab title slugs to nothing
   usable (all-punctuation, or starts with a digit, which
   `announce.ValidName` refuses)? A prefix (`t-`) or an outright refusal
   with a stated reason are both consistent with "no silent escalation";
   I did not find an existing convention to follow for this exact case.
7. For a loadout row (`@<agent-definition-or-persona>`) in the "@" picker:
   does addressing it RECONFIGURE the current tab, or OPEN a new one? The
   owner's wording ("query specific agents... loadout options like the
   orchestrator") reads consistently with either, and the two existing
   precedents point different ways - `CommanderSummon` stays in the
   current tab (in-session delegation), while picking a Loadout in the
   existing account-profile surface (`design-532`) is normally a
   per-tab/new-session configuration choice.
8. Is a THEATER override meant to sit BETWEEN project and global for
   shortcuts (as proposed, mirroring `roles` exactly), or does a shortcut
   - unlike a role binding - want project to win over theater always? The
   owner's wording ("project override > theater? > global > built-in", the
   coordinator's own `?`) reads as genuinely undecided; I kept `roles`'
   existing order on the reuse-don't-invent principle, but it is worth the
   owner confirming rather than inheriting by default.
9. Should `@commander`/`@super` remain SPECIAL-CASED built-in defaults
   (as proposed - zero configuration needed, matching today's unchanged
   behavior), or should the project manifest scaffold (`commandem init`/
   `new`) start writing an EXPLICIT `[shortcuts]` entry for them so a
   fresh project's resolved source reads `"manifest"` instead of
   `"built-in"` from day one? Either is consistent with the design; I have
   no signal for which the owner prefers.

## What I could not verify

- Whether the owner's 2026-10-30 incident used an exact `provider@uuid` or
  a bound `@name` - the trigger text matches exact-address relaunch
  behavior, but I did not find the specific transcript/receipt.
- Whether `agentaccount.Profile.Name` is reliably available at the exact
  Swift-side spawn moment the ledger write would need it; I read the Go
  resolution logic but did not trace the Swift spawn call site.
- Any real end-to-end behavior: nothing here was built or run against a
  live provider in this pass, per the read-only constraint.
- Whether `ChatTabStrip.Item`'s `title`/`displayTitle`/`helpText` computed
  properties (section 1) need further changes beyond "show the custom name
  verbatim" to look right at the strip's existing truncation widths; I read
  the struct but did not render it.
