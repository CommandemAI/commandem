---
mission_id: m-ad137ec2
---
# Managed Agents M4: repair the observed API boundaries

## Trigger and evidence

The owner-approved M4 live sample in `docs/data-managed-sample.md` sections
2.1-2.3 and 6 recorded successful, budget-stopped and confirmation-pending
sessions without a top-level GET `stop_reason`. Current projection and approval
code reads that absent field. The same sample recorded tool-config/advisor
wire rejections, an export refusal contrary to D4 and a deployment-registration
cycle. This unit repairs only those observed boundaries, with one commit per
fix and no real API calls or new spending.

Source of truth: the recorded payload/error evidence, plus official Managed
Agents event and API reference docs checked 2026-10-15:
- https://platform.claude.com/docs/en/managed-agents/events-and-streaming
- https://platform.claude.com/docs/en/api/beta/sessions/events/list
- https://platform.claude.com/docs/en/managed-agents/permission-policies

The event API carries `stop_reason` on `session.status_idle`; pending call IDs
are `stop_reason.event_ids`. Confirmation replies use `tool_use_id` and an
allow/deny result. Event history defaults to ascending processed time and
paginates via `next_page`. These are event fields, not invented GET fields.
GET remains the source of reported usage/list cost. No budget-enforcement or
spend-ceiling claim follows from correctly labeling `budget_reached`.

## Frozen controls before treatment

1. Session state (t-32a36c94): real-shaped list/GET payloads omit stop_reason.
   A successful idle session must project Done; budget idle must project Failed
   with reason `budget`; a requires_action idle must project AwaitingApproval.
   The latest relevant lifecycle event wins; a prior idle must not override a
   later running transition. Missing, malformed, stale or unavailable event
   evidence must not fabricate successful completion. Cost/usage still comes
   from the resource. Meaningful current-source RED is required before wiring.
2. Confirmation (t-a947e044-adjacent): actual approve/deny reads pending IDs
   from event evidence despite GET omission, sends the exact IDs once with the
   requested decision/reason, and refuses absent/invalid/stale pending work
   without a POST. Never treat a custom tool call as a confirmation by guess.
3. Origination (t-cf6a4c59): configs carry `name` equal to `type`, and an enabled
   advisor emits a bare resolved model string. Role-only configuration must
   resolve through the existing injected role path or refuse locally with a
   clear reason; it must never silently omit the required model. Preserve
   imported unknown fields and disabled/advisor-absent behavior.
4. Export (t-11ba2812): omit a commandem stdio MCP server and emit a visible
   warning on export and origination; retain unrelated hosted MCP entries and
   preserve the source definition/imported original. No new remote endpoint.
   Do not silently drop an arbitrary unsupported server without disclosure.
5. Registration (t-e4a6b060): support an in-product zero-to-deployed path,
   allowing a deliberately undeployed surface or linking the returned agent ID
   on explicit deploy. A missing agent must still refuse session creation
   before any spending request. Dry-run/refused/failed deploy must not invent
   a linked agent or erase other registered surfaces.

Every named fix needs a current-source semantic negative and a healthy opposite
before treatment, matching focused GREEN after, realistic payloads with no GET
stop_reason, and resource/credential isolation. Prefer injected HTTP transports
for locally runnable controls; add named loopback httptest acceptance fixtures
for the coordinator where required. A denied bind is instrument failure, never
a RED verdict. Root will not launch real HTTP/provider calls or paid samples.
Focused packages only; coordinator runs deferred HTTP/full integration checks.

## Delivery boundary

One long-lived codex workbench; preserve unrelated guidance preimages and
foreign roadmap entries. Commit per fix with `Mission: 778`, normal hooks and
no land/install/push here. Record results and remaining unqualified live
behavior in each unit. A live recheck requires separate owner authorization.


## Fix 1: event-derived state and resource cost

The current-source discriminator used list/GET resources without stop_reason.
Successful, budget and pending-confirmation outcomes failed as recorded in M4;
the active-session opposite passed. An initial fixture version unnecessarily
required a detail GET for the active opposite; that instrument-only assertion
was corrected before treatment and its first receipt retained. The qualified
baseline is `state-baseline-corrected` (three negative leaves, healthy active
opposite). Matching treatment passed all five test nodes under race.

`GetSessionState` keeps raw GET unchanged, reads usage/current metadata from
that resource, and uses a bounded newest two-lifecycle-event window for the
reason. No old idle may cross a later running/retry transition. Missing or
unqualified evidence cannot fabricate successful completion; explicit unknown
outcomes remain distinct from the budget reason. Surface reads only fetch this
state for owned idle/terminated resources. Three older fixture setups now serve
separate list/GET/event payloads; their existing outcome/cost assertions remain
unchanged. No persistence schema or provider dispatch changed.

`state-bounds-race` passed 32 nodes, including a pre-existing no-credential test
which unexpectedly could open a loopback listener in this environment; it
recorded zero requests and closed it. Root did not use that as API evidence.
The final deliberate nonbinding selector `state-final-race` passed 31 nodes
with no failures/skips. New transport controls themselves never open listeners.
Deferred coordinator HTTP checks: `TestManagedM4EventStateLoopback` and the
existing `TestManagedSurfaceRequiresActionEntersAttention`,
`TestManagedSurfaceFiltersToCommandemSessions`,
`TestManagedSurfaceReceiptsDeriveCostAndSkipInFlight`, plus the existing
unreachable/no-credential HTTP controls. No real API or paid recheck ran.
Confirmation commands still use raw GET until the next ordered fix.


### Fix 1 follow-up: processed event identity

Independent source review found the first event reader could accept an idle
event without its required ID/processed timestamp. New current-reader controls
convicted missing ID, missing processed_at and zero processed_at as three
semantic failures; all other state controls stayed healthy. Requiring a
nonblank ID and a present/nonzero processed timestamp closes that narrow gap.
Positive fixtures now include those real event fields. Matching state/phase
race controls passed 34 nodes with no failures/skips. This is a qualification
of the frozen malformed-evidence criterion, not live API validation.
Confirmation work was preserved privately while this distinct fix committed.


## Fix 2: explicit confirmation from pending event IDs

The real Cobra approve path reproduced M4: allow and deny both refused a
no-stop resource despite a real-shaped pending idle event. Nine refusal
opposites passed. A separate raw-caller overlay also failed the MCP-ask
positive while four non-ask permission opposites passed. The candidate now
uses GetSessionState and validates all pending IDs before one POST. Only
referenced built-in/MCP events with evaluated_permission=ask are confirmable;
custom calls require results and cannot be implicitly approved. Blank,
duplicate, missing, mixed-custom and stale IDs refuse the whole batch.
Decisions and optional denial text remain exact and owner-only gating is
unchanged. Separate GET/history reads are not an atomic provider snapshot.

Matching command controls passed 18 nodes under race, including after the
processed-identity guard. Shared e2e fakes now separate resources and lifecycle/
tool history, implement query ordering/filtering, and provide processed IDs.
All eleven old managed test bodies and the remote-inbox episode assertions
remain unchanged. Root does not claim those loopback tests ran; coordinator
must run TestManagedM4ConfirmationLoopback and the affected managed e2e tests,
including TestManagedRemoteInboxNotificationEpisodes. No real API call or
live confirmation was attempted.


## Fix 3: recorded agent-create wire refusals

Current-source controls found configs without the required name and three
enabled-advisor configurations that silently omitted a model. The healthy
bare-model, disabled/absent-advisor and opaque-import cases passed. Fresh
origination now supplies matching config name/type and refuses enabled advisors
without an explicit model before producing a payload. This is a clear local
guard, not automatic role resolution or an API/model-availability claim.
Imported objects remain on the unchanged overlay/preservation path.

The baseline had four failing leaves; the complete focused agentdef package
then passed 318 test nodes under race, zero failures/skips. Independent source
review found no blocker. All model identifiers in these controls are opaque
fixture data. No provider call, live deployment or role lookup ran.


## Fix 4: D4 omission with a visible export warning

Current-source controls produced eleven failing omission/CLI leaves while
seven healthy/refusal nodes passed: local commandem stdio was refused rather
than omitted. The candidate selects out only the canonical local declaration
(commandem=true with no type or URL). Supplied hosted endpoints survive;
explicit unsupported transports and missing hosted endpoints still refuse.
Imported null, empty, absent and opaque fields remain untouched, and selection
does not mutate the source definition. Warnings go to stderr on successful
stdout/file export and deploy preview/execute; no diagnostic becomes API JSON.

Matching race controls passed 22 nodes; the whole agentdef package then passed
336 nodes under race, with no failures/skips. Independent source review found
no blocker. The old refusal test was explicitly reconciled to D4 rather than
quietly dropped. No HTTP/provider call or live endpoint was introduced.


## Fix 5: undeployed registration and explicit returned-ID linking

The existing-API baseline reproduced refusal to register an undeployed surface,
successful create responses left unlinked, and a missing-ID response reported
as success. Twelve healthy/refusal test nodes passed. Additional safety
criteria for the new link path required preserving fresh budgets/other
surfaces, refusing removed/reconfigured targets and honoring the write ceiling;
these are new-link criteria, not a claim of an old link race.

A real held nodes.json lock also convicted both existing Add/Remove writers:
each completed successfully and changed bytes while held, then joined. All
three treatment lock controls (including new LinkManagedAgent) observed no
completion/write while held and joined after release. The finite observation
window alone does not prove scheduler delivery or all possible interleavings.
The source now uses the existing blocking store lock for load/mutate/save.
Linking reloads and changes only AgentID, refusing stale surface identity.

Registration permits a missing agent ID, but the unchanged runner guard still
refuses before any session request. Explicit successful deploy validates a
returned ID and links it as the surface default; remote-success/local-failure
reports the created ID instead of claiming success. This is not per-project
resolution, automatic updates or budget enforcement. The dated runner remedy
was updated without changing that guard.

Matching race controls passed 31 nodes; complete fleet race passed 27; explicit
nonbinding command/flag controls passed 44. One overly broad command selector
was caught during compilation and its owned process group stopped: zero tests
ran, exit -15, retained as an invalid attempt. The corrected selector excludes
loopback. make cli-docs succeeded; regenerated help_agents then verified with
two passing nodes. The e2e package/real CLI compiled with zero selected tests;
no e2e runtime acceptance is claimed.

Deferred coordinator checks include TestManagedM4RegistrationE2EZeroToLinked,
TestManagedM4RegistrationE2EFailedDeployPreservesBytes and the affected existing
Managed/AgentDeploy/remote-inbox tests. New registration handler controls use
real command handlers/flags with injected HTTP; the separate real-binary tests
cover the complete CLI path. Two canonical guide passages now describe linking;
unrelated dirty guidance preimages are preserved outside the committed guide.
All fixes remain pending coordinator integration and any separately approved
live API recheck. No full-suite, real API, session spend or native check ran.


## Test-only final coverage

Independent review identified two untested error/execute paths, with no
production defect inferred. Added transport-only controls deliver both HTTP
503 and a transport failure after a successful resource GET, requiring nil
state plus an error. A complete newRootCmd.Execute deploy control now observes
one fake create, clean hosted-only request JSON, one stderr omission warning,
unchanged source bytes and the returned-ID link. All four nodes passed under
race. A missing test import was caught in source review and corrected before
compilation; no compile failure or new mechanism RED is claimed. These are
coverage additions to existing candidate behavior, with no production change.

All commits use normal local hooks; root performs no land/install/push. The
coordinator must still run the named loopback/e2e tests and integration gates.
Passing injected controls do not certify live API response shape, actual
confirmation, budget enforcement or real-OS behavior.
