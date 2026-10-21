---
mission_id: m-29151c24
---

# Shared read-only account evidence for doctor and clis

## Trigger and bounded scope

Mission 777 G5 (`t-62a89c22`) asks doctor/clis to consume setupstate rather
than re-probe accounts. Q4 already ships exact Codex profile enumeration and
CODEX_HOME handling; those behaviors must remain. The new agent-only setup
inventory now supplies typed status, bounded read-only probes and attributable
last-use evidence. Existing health seams still independently use substring
classification and guarded turn environments.

Source hypotheses to test before changing production:

- `doctor.go`'s `codexLoggedIn` accepts exit-zero `Not logged in` because it
  contains `logged in`. `clis.go` uses the same substring.
- `codexAuthNote` calls all nonzero outcomes `not logged in`, conflating a
  started deadline/cancellation with proof of sign-out.
- The existing helper prepares guarded turn environments; that can create
  stashguard files even though fixed native status is read-only.

## Criteria frozen before execution

1. Exact synthetic `Logged in using ChatGPT` status remains healthy. Exit-zero
   `Not logged in`, a misleading prefix/suffix, and malformed status must never
   certify either doctor or clis readiness. Existing Codex-home and named-profile
   tests remain admitted. No new signed-out grammar is added in this slice:
   unrecognized/nonzero Codex output remains *unconfirmed*, with a typed cause.
2. A real fake publishes its start marker then replaces itself with a slow
   process. Its canceled/expired probe must be unconfirmed, not signed out, and
   the owned fake must be waited/reaped. Immediate nonzero opposite is also
   unconfirmed. No fake raw output or absolute profile path reaches the new account health text.
3. With stashguard enabled, fixed status calls must not create the shim or
   other support/profile state. Compare the complete fixture input/support tree
   excluding only the declared fake delivery receipt. This measures our fake
   path, not an OS sandbox around vendor executables.
4. `setup`, doctor and the clis Codex seam share one collector/projection. A
   doctor invocation collects account observations once and reuses the same
   report for the optional `agent-accounts` row and its OpenAI/Codex decision;
   no additional status command is allowed for that decision. API-key coverage
   keeps the existing `openaiDepDecision` behavior. Only current/default Codex
   can certify the doctor's default agent path; a healthy different profile
   cannot hide its unknown status.
5. Same-profile attributable last-auth failure overrides a free healthy status;
   a newer other-profile failure cannot contaminate it. The source includes
   profile names and fixed authored reason codes, never receipt/native detail.
   Unknown/timeout states remain distinct from actual historical auth failures.
6. The new aggregate row is OPTIONAL, never `missing`/required. It does not turn
   unused profiles into a hard doctor failure. Existing JSON root keys/rows and
   their required-status semantics stay intact.

Countercontrols use fake binaries in isolated HOME/support roots and actual
existing public seams. Missing dependencies, fixture errors and compile failures
are INVALID rather than semantic RED. Original healthy controls run beside the
negative expectations. New aggregate/duplicate-probe tests are feature controls,
not claims that the absent aggregate was a previously shipped defect.

## Exclusions and dependencies

The legacy Claude paid canary, Gemini tier/quota history, npm/version/update,
notification paths, installation, cache and interactive wizard remain unchanged.
These tests never invoke `clis`'s real Claude canary, external HTTP discovery,
provider APIs, OS activation or real accounts. G5 remains broader than this
agent-only bridge. Root owns roadmap, generated CLI artifacts and integration.

Planned source: extract the setup collector into `setup_projection.go`; keep
`setup.go`'s parsing/output contract; adapt only doctor account/default-Codex
projection and the clis Codex note. No new store or report format is introduced.

## Qualification

Unchanged-source baseline on `247e9954` completed 2026-10-17: one healthy
leaf passed and five negative leaves failed (seven assertions, plus the parent
substring test marked failed). The real seams accepted both negated and prefixed
status as healthy; immediate exit 7 and the started three-second canceled fake
became definite sign-outs; a healthy status read created guard/support files.
There were zero fixture errors/skips and no parent timeout. Actual runtime was
43.727 seconds including compilation. Source/test pins remained unchanged; the
owned process group was empty at closure.

Receipts are under `/private/var/tmp/cm-setup-health777-8ytcswet/`, including
`BASELINE_PLAN.json`, `BASELINE_RESULT.json`, `baseline.jsonl` and the actual
`GROUP_CLOSURE.json`. This is not evidence of an unbounded doctor hang: that
function's baseline status fixtures exited immediately. The delivered timeout
countercontrol exercised the existing clis context seam.

Only after that RED, the treatment routes those seams through the existing
bounded typed setup collector and pure environment builders. The doctor's new
optional summary and OpenAI agent decision reuse one report. No new Codex
signed-out grammar was introduced. Final matching and feature controls are graded below; no live-provider
claim follows from fake qualification.

### Focused treatment results

Final frozen code on 2026-10-17 passed 81 selected cmd test nodes in normal and
race modes (zero failures/skips), then two compiled CLI E2E tests passed. Exact
normal/race runtime was 47.932s/38.036s; E2E was 19.593s. All original semantic
negative leaves now pass alongside the exact healthy and profile-home controls.
Existing OpenAI decision and all 62 Claude projection compatibility nodes stay
admitted. No full cmd/E2E package or `go test ./...` run is claimed.

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| Exact status grammar and original home routing | PASS | Same negated/prefixed/current-function assertions GREEN; old Codex home/profile tests unchanged and GREEN. No signed-out grammar added. |
| Started slow/failed status stays unconfirmed | PASS (fakes) | Same real fake startup receipt and context deadline; no invented signout. Actual owned groups empty after each chain. |
| Read-only status environment | PASS (fakes) | Same baseline guard-write negative now GREEN; E2E input/support tree bytes/modes/paths unchanged except its one declared delivery log. |
| Shared report, one probe per profile, default scope | PASS (fakes) | Compiled doctor recorded exactly one free Claude auth-status call and two distinct Codex home/status calls; projection helpers start no children; another healthy named profile cannot certify default. Existing unrelated fake gh auth check is not included in this agent-status count. |
| Exact-profile last-use wiring | PASS (fakes) | A direct real codexAuthNote control reads registered profiles and real fixture receipts through the collector, then runs exact default/named fake children. Same-profile failure yields the work auth-failure note; opposite-profile failure leaves both healthy. The doctor aggregate warning alone is still not treated as unique receipt-delivery evidence. |
| Optional aggregate and preserved API-key behavior | PASS | Optional row never required/missing; not-used state remains optional. Existing independent HTTP-key disclosure and decision controls pass. |

One initial treatment attempt failed compilation due to a stale unused
`agentaccount` import after moving the old clis loop. Zero controls executed;
that artifact is INVALID for runtime grading. Removing only that import allowed
the unchanged selected assertions to run. It is not called a semantic RED.

The legacy Claude canary/classifier/history section is byte-identical to the
pre-treatment source (SHA256
`52aa372a59a76a04c1d0f1231593556cd9909cc27a46f22c814875136c10214f`).
It was not invoked. No real status command, network request, provider spending,
native/permission action or cache was part of qualification. Broad G5 remains
open. Artifacts retain both failed-compile and final treatment logs/plans, plus
`TREATMENT_CLOSURE.json`; normal commit and integration are separately pending.


A final targeted addition closes that last-use evidence gap without changing any
production byte: `TestSetupHealthCodexActualLastUseWiring` and its two subcases
passed three nodes in normal mode (31.720s including compile) and three in race
mode (41.035s). Each observed exactly the default and named profile's fake status
execution. A same-work newer auth-failure receipt produces the specific work
note; a newer other-profile failure cannot contaminate healthy work/default.
Raw detail stays absent; registry/journal bytes remain unchanged. Both owned
groups were empty at closure. `LAST_USE_RESULT.json` and
`LAST_USE_CLOSURE.json` preserve the actual receipt. The previous 81-node and E2E
runs were not replayed; their production pins are unchanged. No source change,
full-suite run, provider call or integration was added for this evidence.


## Combined integration: exact delivery versus completion order

The first combined CLI run retained 159 passing nodes and failed the inherited
`TestClisCodexHonorsCodexHome` assertion: its two fake-process receipts contained
the exact managed and ambient homes, but in the reverse order. The shared
inventory has two bounded workers, so ordering is not an account-routing
contract. This is a test assumption exposed by the changed collector, not a
missing or cross-routed status call. The failed run is retained; later gates
were not run by that stopped launcher.

The acceptance test now compares exact whole-line home identities and requires
one receipt for each of the two profiles. It still refuses a duplicate, missing,
or substituted home, and no longer splits legal path whitespace with Fields.
No production routing, worker bound or status interpretation changed for this
repair. Matching combined results are recorded separately after execution.

Matching integration on the frozen three-unit stack passes 160 selected CLI
nodes, 27 public E2E nodes and all 75 privacy nodes, with no failures/skips.
Affected vet/build pass and both generated CLI reference outputs remain exact.
The first failed order-assumption run remains NONACCEPTING (159 passing CLI
nodes and one failed leaf); it did not proceed to E2E/vet/build. No full Go or
real provider/native notification check is claimed.

## Reconciliation follow-up: gemini was still unrouted (t-62a89c22)

Trigger: a 2026-10-21 reconciliation pass over Mission 777 found G2 shipped
(`internal/setupstate`, `04b56e241`) and G5 PARTIAL -- the bounded slice above
(`05521b22c`) routed codex's `clis` note through the shared collector but left
gemini's `clis` canary untouched, so the three surfaces could disagree.

Evidence: with `GEMINI_API_KEY` set (the existing "no API key in env" branch
silent) and a `receipts.jsonl` entry recording a gemini run that failed
authentication, `setup --json --only agents` and doctor's aggregate
"agent-accounts" row both already folded that failure into attention (the
vendor-agnostic `LastUse` evidence in `internal/setupstate/evidence.go`
applies to every agent, not just codex), while `commandem clis --json`'s
gemini row stayed empty (healthy) -- the exact disagreement G5 was opened to
close. Red-first proof: `cmd/commandem/clis_gemini_test.go`
(`TestClisGeminiSurfacesLastRealUseAuthFailure`, fails before the fix,
passes after) and the e2e counterpart `test/e2e/setup_health_projection_test.go`
(`TestSetupHealthClisSharesGeminiEvidence`), both confirmed red against the
unmodified source before the change below and green after.

Mechanism: gemini has no native sign-in probe (no `login status` equivalent),
so `setupstate.Inventory` never sets `ProbeResult.LoggedIn` for it and a
gemini `AgentItem` sits at a permanent `state: "unknown"`. Reusing
`setupCodexAuthNote`'s pattern wholesale (surface every non-ok/not_used
state) would have made clis nag on every single invocation regardless of
whether gemini is actually fine -- the "unknown" state is honest, not a
confirmed problem, and is not itself new evidence. So the fix is narrower
than codex's: `setupGeminiAuthNote` (cmd/commandem/setup_projection.go)
surfaces ONLY the one evidence class setupstate treats as an unambiguous
negative for any vendor -- a same-profile `needs_attention` /
`last_real_use_auth_failed` item, sourced from receipts.jsonl -- leaving the
permanent "unknown" state unsurfaced in clis exactly as before. `clis.go`'s
gemini branch calls the new `geminiAuthNote(ctx)` (one more
`collectSetupAgentInventory(ctx, "gemini")` call, mirroring
`codexAuthNote`'s existing call for codex) after the ineligible/quota checks
and before the "no API key" fallback, so a concrete auth failure outranks
the generic no-key nudge.

Effect (measured): `TestClisGeminiSurfacesLastRealUseAuthFailure` and
`TestClisGeminiHealthyStaysSilent` (cmd/commandem) plus
`TestSetupHealthClisSharesGeminiEvidence` (test/e2e, driving the real
compiled binary with fake claude/codex children, an outbound-HTTP proxy
tripwire to stay hermetic, and a single shared delivery marker) all pass;
the e2e test's exact-call-set assertion (`claude --version`, the one live
`claude -p` canary call, `codex --version`, `codex login status`) proves no
agent CLI is probed more than once per `clis` invocation, matching the
already-proven single-probe behavior of `doctor --deps`
(`TestSetupHealthDoctorSharesOneReadOnlyReport`, unchanged). Confidence:
PASS at both the unit and e2e layers, on a hermetic HOME, with no live
provider call, no network reached (proxy-blocked, asserted empty
`latest`/`behind`), and no secret/receipt detail leaked into output. The
dead, never-called `codexLoggedIn()`/`openaiDepCheck()` wrapper functions
in doctor.go (superseded by `depsAuditWithSetup`'s single shared report,
kept only for `TestSetupHealthCodexRejectsSubstringStatus`'s isolated-unit
coverage) were inspected and left unchanged -- removing tested code outside
this task's evidence is out of scope.
