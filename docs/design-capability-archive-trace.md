---
title: Owned archive Trace and Replay evidence
description: Recover saved Codex tool observations without manufacturing status or ownership.
mission_id: m-0ca62c69
---

# Owned archive Trace and Replay evidence

Trigger: the owner asked to close gaps listed on the capabilities page.
The live page still reviews source 28f803ae; repository documentation reviews
54867e97. Both describe Codex tools/results as unavailable.

Evidence: `traceConversation` consumes `codex.ReadConversation`, a message-only
graph projection. The existing Codex history fixture contains custom tool calls
and paired output bodies that this projection discards. Replay consumes the same
trace. The mechanism is loss at the reader boundary, not missing provider data.

## Criteria written before controls

| Criterion | Required evidence / failure |
| --- | --- |
| C1 | Actual Trace retains function/custom tool calls and exact output bodies in archive order, with messages appearing once. A message-only reader must fail this control. |
| C2 | Replay retains output bodies linked only to a unique preceding call with the exact nonempty call ID; output text cannot establish success/failure. |
| C3 | Missing, orphan, duplicate or malformed records stay explicit gaps; no synthetic successful result, cross-call pairing or empty-body inference. Empty string output is an observed empty body. |
| C4 | Provider/Profile/project/session ownership stays exact, including duplicate session IDs across Profiles. Changed metadata in the retained read refuses the entire read; unseen file contents remain unknown. |
| C5 | Reads are bounded by bytes, line size, event count and text; truncated/malformed evidence is degraded. No provider execution, archive mutation, quota or installation. |
| C6 | Existing message-only traces, Claude result-status projection and Gemini/local paths remain compatible. Complete CLI/e2e/full Go, vet/build and normal hooks pass on final code. |
| C7 | Capability documentation names the bounded implemented scope and remaining uncertainty; publication/live-provider certification is not inferred. |

Implementation is limited to the saved Codex rollout schema: `response_item`
messages, function/custom calls and their output records, plus older event-only
messages. Other tool forms and provider status semantics are not certified.
Inputs and outputs are archive observations, not proof of execution success.
No archive reader can infer unrecorded tool activity. Future Gemini recovery,
Incognito and continuity classification are separate gaps.

Late C3 review produced two intended RED cases before correction: an unsupported
tool record reused a recognized call ID, and malformed evidence could conceal
duplicate IDs. Those records previously still allowed a correlation. Preserve
the bodies but withhold the link for either case. This qualifies uniqueness
within admitted retained evidence, not complete archive or run exclusivity.

The first whole Go run failed on an unchanged fake-child witness publication
race, reproduced in an isolated 20-case repeat. The separate fixture-only
dependency 51185f76 waits for complete marker contents; its adapter race suite
and 50 cancellation controls passed. A subsequent full run caught that new
ledger missing its stable Mission ID; d36ffde1 fixes the documentation tag,
with the actual e2e design guard passing. Both failures remain retained.

An initial actual-CLI control was invalid because its fixture directory did not
exist. The corrected fixture, using the original message-only CLI wiring, was
RED for the intended missing-tool/body reason. Do not count the invalid attempt
as evidence. The first dependency commit used the canonical guide's legacy
`POLARIS_HOOK_DRYRUN` flag; the current hook expects `COMMANDEM_HOOK_DRYRUN` and
therefore refreshed the universal CLI from production-identical code. Neither
app restarted. Subsequent hooks use the actual flag.

## Verdicts

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| C1 | PASS | Original core Trace omitted both saved calls and bodies; corrected real CLI before-control also RED. Final real CLI preserves custom/function input and output bodies, deduplicated messages and archive order. |
| C2 | PASS | Actual Replay CLI preserves exact body and exact call parent, with status unknown. Existing Claude paired-status and unpaired-call controls remain green. |
| C3 | PASS | Orphan/missing/empty/null/duplicate/wrong/backward/unsupported/malformed controls discriminate. Late unsupported-ID and malformed controls were RED before correction; final admission race suite passes. |
| C4 | PASS within retained read | Default/named Profiles with duplicate session IDs retain their own bodies despite inherited named CODEX_HOME; changed metadata, project and provider identities refuse partial reads. No hostile filesystem or unseen metadata certification. |
| C5 | PASS | Byte/line/event/text controls degrade bounded reads; archive byte comparisons prove read-only CLI Trace/Replay. No provider call or quota. |
| C6 | PASS | Final uncached full Go: 9043 PASS,20 named SKIP,0 FAIL across135 packages. Full CLI47.112s/e2e77.341s; final admission race14.696s/core1.144s; vet/build exit0. Normal hooks/land receipt on scoped board. Earlier failed packets remain retained and are not acceptance. |
| C7 | PASS for source handbook | Source1da2ba4e bound to actual runtime contracts, known-missing and actual changed-reader controls RED then restored GREEN. Complete site/freshness/package checks pass; no publication or live-provider certification. |

Private receipts are under `/tmp/commandem-capability-trace-receipts`; committed
verdicts contain only synthetic fixture evidence and content-free summaries.

## Source handbook criteria, before controls

D1: Pin trace.go, providertrace/trace.go and providertrace/codex.go as required handbook contracts. A named missing-contract control must be red on the old checker.
D2: Codex matrix cell describes bounded saved calls/output bodies with unknown execution status. Preserve Limited and all other providers/Incognito/continuity grades.
D3: Explain supported function/custom formats, exact saved Profile/session/project scope, missing/ambiguous output, first8MiB/1MiBline/2000event/8000rune bounds, archive status not proof and no provider/live certification.
D4: Verify source pins to the accepted production commit; review all changed contracts only. All unchanged pins byte-exact; global source notices update consistently.
D5: Complete static site, freshness, package checks + authentic changed-reader rejection. Source changes do not constitute live website publication.
D6: Correct canonical guide dry-run flag to the actual installed hook COMMANDEM_HOOK_DRYRUN; no hook implementation change.

Runtime1da2ba4e accepted after normal roadmap insertion rebase. Original
verifiedfda source/test/ledger bytes are exact; stable Missionm-0ca62c69 is
now ordinal743, preserving both foreign741/742 records. Integrated full
CLI44.638/e2e77.015 and actual-diff normal hooks passed; no source replay.

## Source handbook verdicts

D1 PASS: three missing-contract controls RED with the unmodified checker,
then GREEN after caller/model/reader coverage. Actual checker subprocess
refused a changed reader; restore returned GREEN, with code bytes exact.
D2 PASS: built HTML table comparison changes only the Codex Trace/Replay
cell; Limited and all other provider cells remain exact.
D3 PASS: supported saved function/custom observations, retained-evidence
joins, unknown status and first8MiB/2000-event limits are explicit. Whole
archive, run exclusivity and live-provider support remain uncertified.
D4 PASS: all pinned contracts equal accepted1da2ba4e. Only replay/baseline
changed among prior code contracts; the three added Trace inputs were
reviewed directly. Reference declarations/order are unchanged; its source
metadata and all handbook source notices now agree.
D5 PASS: final site57/freshness11/package8 tests (76 total),39-page references,
exact tracked-input package and actual source review pass. No deployment.
D6 PASS: canonical dry-run flag now matches the actual hook; hook source
and runtime code are unchanged in this documentation unit.

Retained failed/incomplete attempts: inherited recipe-registry overrides
were refused by packaging; invocation-only unsetting restored the canonical
website endpoint. Initial Python3.14 unittest/traceback formatting errors
were not graded as a valid control; system Python supplied the discriminating
missing-contract RED. That interpreter also exposed the stale reference-source
metadata assertion. Corrected metadata and installed Python3.13 supplied the
final full portable gates. No global Python or registry configuration changed.
The matrix's semantic claim is from direct source/fixture review; the added
freshness guard prevents unreviewed input drift, not generic provider certification.
