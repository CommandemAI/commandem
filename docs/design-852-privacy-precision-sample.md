---
mission_id: m-9a41596e
---
# Mission 852: qualify a synthetic privacy-detector instrument

## Trigger and current evidence

Task `t-5d917ac7` retains the archived detector-precision work for independent
qualification. Current base `b4c792ab` includes the candidate-traversal repair
`9f648257c`: an earlier exempt email or invalid card candidate no longer hides a
later accepted candidate. That change deliberately preserves existing detector
predicates. The archived `claude-privgate` redesign additionally proposes broad
email exemptions, card-network/grouping restrictions and SSN exclusions; none of
those are accepted by this unit.

This is a **test/docs-only measurement instrument**, not a detector redesign or
a claim that synthetic performance estimates real-world privacy precision. No
owner files, accounts, transcripts or repository-wide scans are sampled.

## Labels and criteria fixed before execution

The three new files are this design, `internal/privacy/precision_sample_test.go`
and `internal/privacy/testdata/precision_sample.json`. The corpus is frozen
before executing the scanner. Each row has a stable ID, target finding kind,
constructed text fragments, label rationale and a scored or challenge partition.

A positive label is an explicitly constructed **sensitive-shaped obligation**:
the existing product should review/block the shape in its stated context. It
does not assert that a fixture identifies a real person or real account. A
negative label is a constructed, clearly non-sensitive context. Ambiguous
mailbox/transport identities, local-domain addresses, documented payment-test
values and unusual digit groupings are challenge rows: their observed outcomes
are disclosed separately and excluded from the scored denominators. No challenge
outcome authorizes a new exemption. No actual PII or usable secret is included.

1. **Treatment delivery.** Each complete row text goes into the real exported
   `ScanText` function, then its unchanged result goes into real
   `EvaluateProject` with internal classification and unknown provider posture.
   Every report row stores the observed kind/count and policy decision; positive
   and healthy anchor rows must reach their opposite expected policy outcomes.
   This proves this pure scanner/policy path, not provider dispatch, interactive
   acknowledgement, live egress or receipt persistence.
2. **Discrimination.** Every scored kind has positive and negative rows. The
   scorer computes TP/FP/FN/TN by target kind and overall. The empty-scanner
   countercontrol must fail the same positive-anchor assertions; the
   always-positive countercontrol must fail the same healthy-negative assertions.
   Both are compiled test-only controls, not historical production defects.
   A compile error or a control that never reaches the assertion is INVALID.
3. **Honest quality.** Report every observed FP/FN and challenge outcome. A
   passing instrument test does not require perfect detector quality and never
   relabels a disagreement to make a threshold pass. Ratios with zero denominator
   encode as null, not zero or 100 percent. No arbitrary quality floor is adopted.
4. **Content-free output.** Reports contain authored row IDs, kinds, counts,
   labels, decisions, ratios and fixed categories only. No input text, match,
   corpus fragment or planted canary may appear in projected JSON. Unknown or
   malformed corpus metadata fails instrument admission before scoring.
5. **Bounds and safety.** Only committed synthetic fragments are read; no file
   discovery, network, provider binary, account/profile root, OS API, writer,
   production predicate mutation or secret exemption is permitted. Focused Go
   execution requires the root coordinator's slot. Root owns roadmap edits,
   shared integration and normal commit approval.

## Meaning of a broken instrument

Stop qualification if a control cannot produce its required opposite result,
labels are missing/ambiguous but enter the scored denominators, a text differs
between scanner and policy evaluation, projected output leaks text, or only the
expected-looking outcome is possible. Preserve the failed result and repair the
instrument before interpreting detector metrics. Detector FP/FN with an intact
instrument is a measured limitation, not permission to ship the archived redesign.

## Countercontrol recipe and qualification boundary

The focused test accepts the test-only environment variable
`COMMANDEM_PRIVACY_SAMPLE_CONTROL=empty` or `positive`. Running the exact same
`TestPrivacyPrecisionSample` assertion path under each mode must end nonzero at
the corresponding anchor assertion after the scorer has produced observations.
The production case leaves the variable unset and calls real `ScanText` for every
row. Separate scorer self-tests verify the confusion arithmetic and null ratios.

Source readiness and corpus hashes are reported before any scanner/test command.
Actual execution results and any instrument corrections will be appended here;
no scanner execution or detector-quality result is claimed at authoring time.

## Observed qualification (2026-10-17)

The source and labels were frozen before execution. Corpus SHA256:
`bb2c778f651b18ccdda9ba0de8635121dde4039b2b4a87b3c71cbb77e823d706`.
It contains **37 constructed rows: 28 scored (14 positive/14 negative), and
9 unscored challenges**. Test source SHA256:
`8cc1def0131241a10ffa08c389885992f786b021b395b6b2bfb7e10370f54902`.
Production `scan.go` remains unchanged at
`fe59f63a019999158af1a9bdc841c71d373fefee3546bebf945b9fb2f24d4ace`.

The first compiled control invocation used repository-root cwd rather than the
package cwd and failed to find its relative fixture. This is **INVALID setup**,
not semantic RED. It stopped before later modes. The original driver/logs are
retained; correction changed invocation cwd only and reused the identical compiled
binary, test, corpus and production source.

| Criterion | Actual result | Grade and limitation |
|---|---|---|
| Compiled positive-delivery discrimination | Empty scanner exits 1 at `missed positive anchor: email-shaped-contact` | PASS instrument control; not a historical product bug |
| Compiled healthy-negative discrimination | Always-positive scanner exits 1 at `false positive healthy anchor: email-reserved-doc` | PASS instrument control; not detector tuning |
| Actual scanner/policy delivery | Production sample, scorer arithmetic/null ratios and seven corpus-admission negatives pass | PASS for real pure `ScanText` then `EvaluateProject`; not provider launch/receipt/UI |
| Label/corpus immutability | Same pinned corpus and test bytes in every corrected mode; 9 challenges excluded | PASS; no disagreement was relabelled |
| Content-free projection | Projected rows contain authored IDs/kinds/labels, input digests, counts and policy decisions; all complete input text absent | PASS for this typed synthetic projection; not a claim about every product output |
| Complete affected package | `internal/privacy`: 43 test nodes normal, 43 race, zero FAIL/SKIP | PASS; aggregate nodes include parents/subtests, no full Go/CLI/E2E claim |

### Detector quality observed independently of instrument acceptance

| Kind | TP | FP | FN | TN | Precision | Recall |
|---|---:|---:|---:|---:|---:|---:|
| email_address | 4 | 1 | 0 | 3 | 80% | 100% |
| payment_card | 4 | 2 | 0 | 2 | 66.67% | 100% |
| us_ssn | 3 | 0 | 0 | 3 | 100% | 100% |
| aws-access-key | 3 | 0 | 0 | 3 | 100% | 100% |
| Overall | 14 | 3 | 0 | 11 | 82.35% | 100% |

These ratios describe **only the authored synthetic shape/context sample**.
They do not estimate prevalence, precision or recall on owner data, unknown
credential families, natural-language PII, real account information or the fleet.
An empty denominator would be null; this instrument tests that distinction.

All three scored false positives remain visible: `email-retina-asset`,
`card-decimal`, and `card-uuid`. Each produced one target finding and the real
policy decision `require_ack`. There are zero observed scored false negatives.
No production predicate is changed here, and this measurement does not approve
the archived blanket exemptions, network restrictions or grouping redesign.

| Unscored challenge ID | Target findings | Actual policy decision |
|---|---:|---|
| email-ssh-transport | 1 | require_ack |
| email-local-domain | 1 | require_ack |
| email-noreply-prefix | 0 | allow |
| card-test-value | 1 | require_ack |
| card-odd-grouping | 1 | require_ack |
| card-separated-by-number | 1 | require_ack |
| ssn-invalid-range | 1 | require_ack |
| ssn-embedded-trace | 1 | require_ack |
| credential-alphanumeric-boundary | 0 | allow |

Challenge outcomes are observations, not scored errors or evidence that those
contexts are safe. They require separately reviewed labels and controls before
any policy redesign.

## Execution and retained evidence

Root granted one serialized bounded focused Go slot. The pinned cached Go
1.27.2 executable had SHA256
`516c1fbb53b5f8f4852f0c3c379d45bcff53a1032e5cd1a9ca1738f03ba07cb1`.
All launches used nice 15, GOMAXPROCS=2, `-p=2`, explicit child umask 022,
offline modules, private HOME/support/TMP and the explicitly shared Go build
cache. Compile exited 0 in 1.823s. Corrected empty/positive/production modes
exited 1/1/0 in 0.028/0.006/0.011s; complete privacy normal/race exited 0/0
in 1.433/1.878s. Each owned direct child was naturally waited/reaped; none
hit its 180-second bound or required a signal.

Private evidence is `/private/var/tmp/cm-privacy-sample-u7istluw`: PLAN and
RESULT JSON, the original invalid invocation, the corrected driver and all
stdout/stderr, compiled binary, and extracted `OBSERVATIONS.json`. Normal
commit hooks and root integration remain separate pending steps at this record.
No owner-data scan, provider/API call, native UI, full suite, installation,
push or restart occurred.
