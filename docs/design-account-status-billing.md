---
status: complete
mission_id: m-29151c24
task_id: t-86fc0a8d
---

# Claude account billing reconciliation

> Historical sections below describe preserved draft `b86edd07` and its old
> source/contract. Its missing-feature baseline and prepared treatment do not
> qualify current main. Current accepted Q1 supersedes subscription-first and
> unfiltered organization behavior; the reconciliation criteria appended below
> govern this follow-up. The original draft is retained in a backup ref and
> private five-file packet; it is not being replayed wholesale.

## Trigger, evidence, mechanism and bounded scope

The owner-requested interim P1 handoff asks the existing Claude account status
command to distinguish subscription billing, API credits and unknown billing,
and expose only a provider-declared organization display name. At whole source
`87c1cf770df434a5fbd99f7555339807f7877dd1`, `cmdCheckProviderAccountAt`
decodes only `loggedIn`, `authMethod` and `subscriptionType`, then emits
`agent`, `logged_in`, optional `account`, `method` and `plan`. The requested
metadata is absent from that projection. This is source evidence; its expected
compiled baseline failure remains NOT RUN.

The injected contract supplies `apiKeySource` and `orgName`. It is a fixture
contract from the handoff, not certification of a live Claude CLI schema,
account, credit balance, organization identity or credential state. The one
registered positive API source is the exact string `/login managed key`.
No other concrete API source enumerator was supplied. Arbitrary nonempty,
unknown, whitespace-varied or missing sources remain unknown; do not guess
live CLI enums or infer billing from `authMethod` alone.

This slice owns only `cmd/commandem/model.go`, the new focused unit and e2e
account-status tests, this design, and its new bounded roadmap Mission/task.
Console login, actions, account registration, account/profile storage, other
providers, Swift, installation and live authentication are excluded. The
fresh durable workbench is `codex-account-status-billing`. A read-only census
of 195 worktrees found no dirty overlap on the three Go paths before creation.

## Criteria written before test fixtures or treatment

| ID | Required observation and discriminating control |
| --- | --- |
| A1 | Existing successful status fields and profile identity remain exact. Nonempty string `subscriptionType` reports `billing_kind=subscription`, taking precedence over the registered API source. The same source with explicit JSON null subscription reports `api_credits`; absence of subscription evidence must not be silently promoted. |
| A2 | Missing, null, empty or unregistered API source reports `unknown` when there is no subscription. An arbitrary nonempty source and a whitespace-varied managed-key string are negative controls. Missing or empty subscription text is not the explicit-null API-credit positive. Billing metadata does not invent a subscription or a credit balance. |
| A3 | Only string provider-declared `orgName` may become `org_name`. No fallback from `email`, organization ID, nested organization fields, credentials or raw native auth output. Missing or ill-typed new optional metadata does not rewrite the already-admitted existing login/method/plan semantics; unprojectable organization metadata is omitted. |
| A4 | A pinned fake Claude receives exactly `auth`, `status`, `--json` before every verdict, including failure cases, and the requested private profile root is delivered. No fallback to a real binary, sign-in/out, provider request or owner settings scan occurs. The existing account and model command routes exercise the real compiled binary under the e2e harness's isolated HOME/support state. |
| A5 | Nonzero child exit, malformed auth JSON, ill-typed existing auth fields and `loggedIn=false` retain nonzero truthful failure with no success JSON and no native-body echo. Their corresponding healthy fixture must succeed, so refusal cannot satisfy the whole test by construction. |
| A6 | Tests compile against unchanged current production functions. Before treatment, an actual root-released focused run must reach the fake receiver and fail only the requested absent billing/organization assertions; compilation/setup/delivery failure is INVALID. No treatment may precede this qualifying compiled RED. Restoration/focused/full CLI/e2e/build/normal hook and serial land need subsequent root coordination. |

## Baseline instrument and planned interpretation

Unit tests will call the existing `cmdCheckProviderAccountAt` with temporary
stdout/stderr files, an exact executable selected through
`COMMANDEM_CLAUDE_BIN`, and an isolated HOME/support/profile directory.
The executable records arguments and profile-root delivery before printing
the injected fixture. Blackbox tests will invoke the real account and model
commands using the existing e2e harness. No missing future helper, new decoder
type or treatment-only API is referenced by the baseline tests.

The billing positives and unknown negatives must request different output;
failure controls must differ from a healthy authenticated fixture. Receiver
receipts establish treatment delivery independently of the emitted JSON.
Tests assert projected keys as well as synthetic private canary absence.
Empty `orgName` is omitted. Non-string optional additions remain unprojected
rather than changing existing authentication admission.

## Actual status and confidence

Criteria were written first; two unit methods and three e2e methods are now
prepared against existing APIs and formatted. A static whitespace check passed;
that does not establish the unrun treatment or e2e gates. Existing archive
search source and its retained INVALID evidence remain frozen and separate.

### Accepted compiled unit baseline RED

The root-released bounded unit baseline used the absolute cached Go 1.27.2
toolchain, jobs 2, nice 15, a short physical private HOME/TMPDIR, native Darwin
support resolution, a curated credential-free environment and offline module
resolution. It ran only the two registered unit methods. At
2026-10-13T17:17:07.697903Z it ended naturally exit 1 after 9.823 seconds:
twelve healthy billing fixture rows reached the old successful JSON projection
and failed exactly twelve absent `billing_kind` assertions plus two absent
`org_name` assertions. All six native-exit/malformed/logged-out/old-field-type
refusal rows passed. There were no setup, argv, profile, existing-field,
privacy or unexpected assertion causes, and zero skips.

All eighteen fake receiver calls passed argument, single-call and private
profile receipt guards before their verdicts. The retained JSON plus exact
source establish guarded delivery; the raw receiver files were removed by
normal `t.TempDir` cleanup and are not claimed retained. The direct Go child
was waited/reaped, its group was empty, and no observed start-identity-matched
owned process survived. Observation is partial, not proof of all OS process
absence. The source and protected pins remained unchanged. Root accepted this
as the qualifying compiled RED before releasing the model-only treatment.

The stdout SHA-256 is
`62f86299c7bd56e1092a00f3507c2be84720a86642a4cb28838149e12aff3659`;
stderr was empty. No timing comparison, whole-machine quietness or another
coordinator's completion is inferred from this run. The baseline source and
receipts remain private and preserved.

### Treatment source, not yet executed

The model-only delta retains the original typed authentication decode and its
error path. A separate optional metadata decode then projects `billing_kind`:
nonempty subscription text takes precedence; only the registered exact managed
key with an explicit JSON null subscription becomes API credits; all other
cases remain unknown. Optional metadata type errors do not change admission
of the old fields. Only a nonempty string `orgName` becomes `org_name`, with
no email/ID/nested/raw-body fallback. No command arguments, environment,
providers, authorization, account registration, storage, writes or call count
change. Existing test sources and their discriminating controls are unchanged.

Treatment GREEN, e2e, full CLI/e2e, race, vet/build, normal hooks and serial
landing remain NOT RUN and HELD until a subsequent root resource release.
No live provider/account or schema certification, console login, native UI,
installation, restart or source-origin push has occurred.


# Billing reconciliation: current-source criteria

Status: criteria written before the current-source baseline. No current-source
sample, treatment, full run or live provider request is claimed by this appendix.
The root integrator owns baseline grading and any conditional treatment.

## Trigger, accepted contract and historical boundary

The retained billing draft proposed a feature that is now present on accepted
main. Primary was observed at `da0d109d`; canonical M777 is `m-29151c24`,
Accounts & permissions onboarding wizard, status `next`. Its Q1 task
`t-9fea7b6b` is done. Accepted source is in `cmd/commandem/model.go`; accepted
controls are in `cmd/commandem/account_billing_test.go`. Accepted commits are
`98e2dfd1` (status projection), `0c91368f` (Claude-only console login) and
`671eccae` (API-key precedence and personal-organization privacy).

Accepted policy must survive reconciliation:

- Trim `apiKeySource`; any nonempty value other than case-insensitive `none`
  takes precedence over a plan and reports `api_credits`.
- Otherwise a nonempty trimmed subscription reports `subscription`; otherwise
  report `unknown`. Preserve current plan/method/account/login output semantics.
- Trim `orgName`; omit a name containing `@`, or ending case-insensitively in
  `'s organization` or `'s individual org`, normalizing curly apostrophes.
  Other accepted display names remain eligible; do not add a new heuristic.
- Keep both existing status routes and Claude-only console-login behavior.

The dirty workbench is registered as
`Commandem-codex-account-status-billing`. Its draft Mission `m-378db517` and task
`t-6ae636df` are historical, draft-only identities. The old baseline recorded
18 guarded fake calls against source `87c1cf77`, including twelve absent billing
and two absent organization assertions and six refusal positives. Its treatment
was never qualified. Subscription-first/exact-managed-source/explicit-null API
classification and unfiltered organization pass-through are superseded by the
accepted Q1 contract. They must not be restored by this work. Preserve that
draft and its negative evidence without relabelling it as current-source RED.

## Current source hypothesis and narrow question

The accepted single typed decode includes valid-auth core fields and optional
API-source/organization fields. A non-string optional field can therefore make
an otherwise valid auth response fail. This is a source hypothesis until the
real projection path receives such a fixture and the current-source baseline
records its outcome. The bounded question is whether independent malformed
optional additions can be omitted or classified conservatively while accepted
core admission, precedence, privacy and failures stay intact.

## Criteria frozen before baseline

| ID | Required current-source result and discriminating witness |
| --- | --- |
| C1: accepted positives | Subscription-only, managed API key, environment API key, key-plus-plan, no source/no plan and `none` source retain accepted billing output on both existing routes. Key-plus-plan remains API credits. Missing/null optional fields remain benign. |
| C2: malformed API source is independent | With valid `loggedIn`, `authMethod` and subscription fields, a non-string API source (number, boolean, array or object) does not invalidate authentication. No plan yields `unknown`; a valid nonempty plan yields `subscription`. A valid shareable organization survives independently. Do not stringify malformed source or infer API credits from auth method. |
| C3: malformed organization is independent | A non-string organization is omitted without invalidating valid auth/core. A valid accepted API source still yields API credits, including when a plan is also present. A valid subscription without a valid source remains subscription. Do not fall back to email, organization ID, nested metadata or native output. |
| C4: both malformed | With valid core and both optional additions malformed, return the accepted core report, omit organization, and classify by valid plan or unknown. Missing/invalid one optional field must not suppress valid independent evidence from the other. |
| C5: core stays strict | Nonzero native exit, malformed JSON, logged-out state and incorrectly typed existing `loggedIn`, `authMethod` or `subscriptionType` remain truthful refusals with nonzero status, clean stdout and no native-body echo. A malformed subscription is not an ignorable optional-metadata case. |
| C6: privacy and projection | Existing email/organization-ID/credential/nested canaries remain absent. Accepted personal-organization omission, trim, `none` handling, straight/curly apostrophe and case behavior remain exact. A safe organization positive must still be projected, so omission alone cannot satisfy privacy. |
| C7: actual delivery | Use fixed local fake Claude executables and private HOME/support/profile roots. Guard exactly one `auth status --json` call and the selected profile root before each verdict. No real binary fallback, credential scan, login action, console, account query, provider inference or native UI. Test results must identify actual fixture delivery, not merely expected-looking output. |
| C8: baseline discriminates | On unchanged accepted source, C1/C5/C6 controls must pass. New C2/C3/C4 cases must reach the real projection and fail only the declared optional-metadata independence assertions. Compile/setup/argv/profile/privacy/core/accepted-policy failures are INVALID and stop the chain; no treatment follows them. An unexpected full baseline pass refutes the claimed current-source mechanism and requires review before any source change. |
| C9: conditional matching | Only after root grades a qualifying current-source RED may root authorize a narrow treatment: keep typed core decode strict, decode each optional API-source and organization field independently, and reuse accepted precedence/privacy policy. The same frozen new controls must then pass while accepted controls remain unchanged. No broad replacement from the historical draft. |

## Evidence and stopping rules

Freeze and report source/test/tool/environment/route selection before execution.
Retain raw Go events, stderr, actual fixture guards and per-criterion verdicts.
Temporary fixture receiver files may be cleaned normally; state whether actual
raw receiver bytes survive or only assertions/events do. Do not equate a child
join or named-PID absence with complete descendant closure.

The first sample is bounded current-source baseline/controls only. Missing
receipts, unfinished fixtures or contradictory delivery are INCONCLUSIVE.
Unexpected failures stop for diagnosis; no retry loop or full-scale run is
admitted here. This document authorizes neither implementation nor a provider
request. Root owns all conditional treatment, subsequent acceptance and landing.

## Limits and roadmap recommendation

These fixtures qualify independent metadata handling on injected local responses.
They do not certify a live Claude schema, active meter, balance, available
credits, organization identity, sign-in state or any account. Accepted historical
red/green and full CLI/e2e results are documentary evidence, not a new run.

Keep M777 Q1 done and the broader wizard next. Record a pending reconciliation
under M777 that references the retained draft IDs and its superseded policy.
Do not claim the old draft treatment passed, reopen a delivered missing-feature
claim, or close the broader wizard. No roadmap mutation is performed here.


Current follow-up task: `m-29151c24 / t-86fc0a8d`. Criteria recorded before current-source baseline. Accepted Q1 task remains done; the broad wizard remains next.

## Current-source baseline and conditional treatment

At accepted runtime source `da0d109d` (reconciled workbench head `04939bbf`),
criteria C1-C9 and the new tests were frozen before the actual focused sample.
The private packet is `/private/var/tmp/cm-billing-reconcile-20261015`.
`baseline/plan.json` binds source/test/module/tool hashes, curated private
HOME/TMP/GOPATH, explicit child umask 022, Go 1.27.2, jobs 2 and nice 15.
No full suite was launched.

The unit child ended naturally exit 1 after 27.281s: 48 PASS / 14 FAIL nodes,
representing exactly 13 optional-metadata refusal leaves and their parent.
The real-CLI child ended naturally exit 1 after 18.132s: 66 PASS / 27 FAIL
nodes, representing exactly 16 optional-metadata refusal leaves across both
public routes and their nested parents. Both stderr streams were empty.
Every failing leaf first passed exact argv, single-call and private-profile
receiver checks, then observed code 1 instead of admitted core JSON. Accepted
billing/privacy/core refusal controls passed; no setup, delivery, policy or
privacy failure was observed. Raw fixture files were cleaned by t.TempDir;
retained Go events prove successful guards, not retained receiver contents.
The raw event SHA-256 values are:

- Unit: `8df480b09348744e26c875404d8063b97796cc0dda520b6ddd12eddaee86be29`.
- E2E: `f35b368a27b40e9c72388e9e689ad94442eaaa938af53a424dd97a734db5b953`.

This qualifies the proposed mechanism: the aggregate typed decode rejects
valid core authentication when either optional metadata field has a non-string
shape. Root graded this actual RED before applying treatment. The narrow
change retains typed core admission, represents the two optional fields as
RawMessage, decodes each independently into a string, and sends admitted
strings through the unchanged accepted billing and personal-org filters.
Treatment GREEN remains pending at this point.

Coverage limit: invalid organization with subscription-only evidence, and both
invalid fields with a valid plan, are consequences of the independently tested
branches but are not separately delivered by this frozen sample. They must not
be described as independently measured rows. No live provider schema, billing
meter, account identity, balance or quota has been checked.


## Matching treatment result and per-criterion verdict

On unchanged frozen test bytes, `green/unit.result.json` records natural exit 0,
26.365s, 62 PASS / 0 FAIL / 0 SKIP nodes. `green/e2e.result.json` records natural
exit 0, 18.334s, 93 PASS / 0 FAIL / 0 SKIP nodes. Both streams have empty stderr;
all observed tests and package terminals completed. The selected CLI tests
include 38 new guarded unit calls and 20 existing accepted-policy calls; E2E
contains 59 guarded calls. Test nodes include parent groups, not independent
user accounts or live observations.

| Criterion | Verdict and direct evidence |
| --- | --- |
| C1 | PASS: accepted subscription/API-first/trim/none/null/missing fixtures and existing Q1 route cases pass. Helpers remain byte-identical to main. |
| C2 | PASS: eight unit source-type rows with/without plan plus eight E2E source-type route leaves changed from exact refusal RED to admitted projection GREEN; valid organization survives. |
| C3 | PASS within delivered API-plus-plan cases: four unit and eight E2E invalid-org leaves change RED to GREEN; valid API evidence survives and org is omitted. Subscription-only variant is source inference, not separately delivered. |
| C4 | PASS for directly delivered both-invalid/no-plan unit row: RED to GREEN, unknown billing and no organization. Valid-plan variant is source inference. |
| C5 | PASS: six unit and twelve E2E refusal leaves preserve exit 1, empty stdout and fixed content-free error; accepted malformed-status route controls also pass. |
| C6 | PASS: accepted personal-org omission and safe-org positive, exact projection whitelist and synthetic privacy canaries pass after treatment. Baseline failing metadata leaves did not reach later privacy assertions; baseline privacy claims apply only to passing controls. |
| C7 | PASS for all new guarded calls: exact argv, one call and requested private profile receipts precede verdict. E2E executes the real locally built CLI with only the selected fake provider path. |
| C8 | PASS: current-source RED contained only the 13 unit and 16 E2E optional-metadata refusal leaves; all other observed leaves passed, no setup/control skips. |
| C9 | PASS: matching frozen tests go GREEN after the minimal independent-field decode; core admission and both accepted helpers are unchanged. |

Raw GREEN event SHA-256 values:

- Unit: `55772ee160bcc6000f602ce42a0839b4ebc3d0801015bc5daac76cae1f5bf357`.
- E2E: `3380b9d78a226a42b58b6eaa0c5ec4681ca4cbd9c9db5926be7d590c67442558`.

All launched Go leaders were waited/reaped naturally. Complete descendant or
whole-machine quietness is not established. Source/test/module pins were
unchanged within each baseline/treatment chain. The baseline failure remains
retained; it is not replaced by the GREEN result. No full Go/CLI/E2E suite,
live provider request, native action, installation or landing was performed
by this lane. The coordinator owns integration and any batch acceptance.


## Accepted integration reconciliation (2026-10-20)

The pending-integration statements above preserve the original handoff state.
The bounded reconciliation task `t-86fc0a8d` was subsequently accepted and
integrated: commit `8c69b9ad31fa4f4986aca565207bc504f05ed594` entered
integrate7 through `73fad68c11cabddcf8e5465ae2113c0a772bbf69` and accepted
main `865335c8393ed236c064201850bd56c208c83ccf`. All three are current-main
ancestors. The original unit and actual-CLI E2E test files still match the
accepted commit's bytes.

`cm-billing-reconcile-20261015/FINAL_READY.json` and the retained baseline/green
results bind the actual optional-metadata negatives and matching controls.
The unchanged-source baseline had 13 unit and 16 E2E semantic refusal leaves,
plus their parents; matching produced 62 unit and 93 E2E passing nodes with
no failures or skips. The original normal hook exited 0, as recorded in that
READY packet; its output was captured in the tool transcript, not a separately
retained raw hook log. The author did not run a full suite or land the unit.
Later accepted integration is established by ancestry, not converted into a
new author full-suite result.

The original `model.go` implementation is not byte-identical today. Later
accepted agent-setup work moved the selected Claude projection into
`internal/agentaccount/claude_status.go`, with `model.go` calling
`agentaccount.ClaudeStatus`. Read-only inspection confirms that the shared
parser still decodes API-source and organization metadata independently from
strict core admission, preserves API-key billing precedence and personal-org
filtering, and emits only the selected report fields. Subsequent explicit-login
and duplicate-login guards are later protections, not new observations from
the 2026-10-15 control. No current test execution is implied by this source
continuity check.

This closes only `m-29151c24 / t-86fc0a8d`. The broad accounts/permissions
Mission remains `now`; G5, G7, G8 and the wizard/producer/banner work remain
open. The historical draft and its superseded policy, all raw REDs, and the
original coverage limits remain preserved. No live Claude response schema,
authentication, account identity, organization identity, credit balance, billing
meter or quota is certified. No implementation, test rerun, native action,
provider request, installation or publication occurred for this reconciliation.
