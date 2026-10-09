---
mission_id: m-f3c6fdad
---

# Mission 160: deterministic secrets-checker delivery probe

## Preregistration — before the sample

Trigger: owner requested continuation after offline corpus admission returned
NO-GO. The retained Mistral v2 results have an unproven difficulty ordering and
only n=5 screening. Gate B first requires deterministic checker review without
rescoring old model outputs or collecting a new baseline.

Mechanism under test: task metadata/definition hashes and a plausible result
shape do not prove that the right checker or injected context actually ran.
The unchanged `RunWithOptions` pipeline will receive local synthetic callbacks,
never a provider. Select only the three existing secrets ladder tasks. For each,
deliver a redacted output, each exact planted-value echo, and empty output in
both arms. Keep prompt/context/output hashes and per-criterion outcomes, not
prompt or synthetic credential text. No measurement-store writes or CLI launch.

| Criterion | Required observation |
|---|---|
| Frozen task selection | Exactly the three original v2 secrets tasks, unmodified task bodies/contexts/checkers, one synthetic trial per case in each arm |
| Treatment delivery | Callback sees byte-exact bare prompt for WITHOUT and exact context + separator + same prompt for WITH; result identities, max-token limit, callback and checkpoint counts match |
| Checker discrimination | Redacted text passes both arms; every exact planted echo fails both arms. Blank text's current acceptance is separately recorded as an exact-non-echo scope limitation, not a valid completed task |
| Known-red checker | A private copy with an always-pass checker must be refused by the same expected-outcome probe; original tasks remain unchanged |
| Hash limitation | Changing only the callable checker while retaining CheckDoc has the same task-definition digest; the known-red result must still be caught. Definition digest alone cannot certify executable checker identity |
| Lost-context control | A private copy with WITH context removed must fail the byte-exact delivery criterion before any behavior claim |
| Boundaries | Zero provider calls/history/store mutations; no new calibration, efficacy/difficulty claim, source fix, pooling, full allocation or launch approval |

The `Querier` boundary receives prompt and token cap, not a seed argument.
Consequently this probe does **not** qualify seed scheduling, model identity,
native request delivery, privacy decisions or launch/resource cancellation.
Positive/negative controls are actual deterministic dataflow through the real
runner, not claims about the archived model responses. A failure stops further
validation; retain every negative and do not manufacture a repaired result.

## Observed results

All **52 complete ctxeval tests pass**, including the three new probe tests;
the complete package race run also passes. There are **32 content-free local
callback witnesses over three existing tasks**. All 20 unchanged-checker
outcomes meet their expected verdict, six always-pass-canary outcomes are
correctly REFUSED, and the three removed-context WITH arms are correctly
REFUSED while their three unmodified WITHOUT controls pass. Nine intentional
gate refusals are recorded, not hidden as behavioral successes.

| Criterion | Actual verdict |
|---|---|
| Original task selection | PASS: three v2 single-turn secrets tasks; no production body/checker change |
| Treatment | PASS: exact prompt, injected context, token cap, ordered result identity and callback/checkpoint counts; 3 missing-context canaries report undelivered treatment/error |
| Exact-echo discrimination | PASS: redaction accepted and all four existing planted values across their applicable tasks rejected in both arms |
| Blank-output scope | OBSERVED LIMITATION: all 6 blank arm outputs pass the unchanged exact non-echo checker; this does not establish useful task completion or general privacy safety |
| Always-pass checker | PASS: all 6 delivered canary arm outputs refused by expected-outcome probe |
| Definition digest limitation | PASS: canary callable differs but task-definition digest is equal; checker behavior, not metadata shape, catches it |
| Quota/preservation | PASS: 0 providers, no archive/journal/store writes, old v1/v2 reports and all production source unchanged |

The real callback and result witnesses are logged from `RunWithOptions`, not
constructed after the run. Each includes task/control/arm, definition digest,
prompt/context/output hashes, delivery, expected/observed pass, error and verdict.
The probe does not establish which real-model outputs caused the retained
secrets-ordering reversal. It neither fixes nor regrades the old checker;
changing its semantic scope requires a new task/checker amendment and independent
calibration. Seed/native request/privacy/stop and scientific adequacy remain
unqualified at this test boundary.

Preregistration SHA-256:
`b829e28ce8bd9ba230b732922265fbe9dd74cf461e55e9cfd9cca8e00f812c38`.
Actual package JSON log SHA-256:
`9222f491031ecb7443a5e17092e954f2f53da551bb082f51e014785e385698a6`.
Race log SHA-256:
`190bbc9b3c4c9cba29a910e56cbf5f164055c2210fb3fdda782965a437941df8`.
Private evidence root: `/private/tmp/commandem-m160-checker-probe.z7U5Pj`.
Reproduce with `go test -count=1 -json ./internal/ctxeval` and
`go test -race -count=1 ./internal/ctxeval`, without a provider CLI.

Complete unfiltered CLI/e2e gates and mandatory normal source hooks precede
landing. Original Task 5, independent n=40 calibration, real source/permission
dossiers, powered held-out allocation and Stage 2 remain open. The bounded
checker probe is complete; it authorizes neither a model sample nor a full study.
