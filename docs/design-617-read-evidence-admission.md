---
mission_id: m-8feb9153
---

# Mission 617: unambiguous read-only Issue evidence

## Trigger, evidence and candidate mechanism

The owner asked to continue the mission batch. The bounded polling reader
already verifies login, repository privacy, fork policy and exact Issue URL.
Source inspection found that its two fixed `gh --jq` object projections are
decoded with `encoding/json.Unmarshal`. That decoder accepts repeated members,
matches struct fields case-insensitively and keeps the later value. The
candidate defect is therefore admission of contradictory projected evidence,
not a demonstrated live GitHub response or permission failure.

This unit owns only the read-only projected-response decoder/callers, new
adapter and CLI tests, this ledger, and a bounded Mission 617 task. It does not
change the write runner, sync-stamp owner, shared contract decoder, process
limits, field/conflict semantics, Matrix, notifications or Swift.

## Criteria written before the first compiled control

| Criterion | Required result | Broken-design result |
| --- | --- | --- |
| E1 discriminate actual admission | Fixed GET executor witnesses prove delivery of healthy repository/Issue objects and contradictory duplicate/case-aliased objects to the actual reader. Healthy objects pass; duplicates/aliases refuse with zero observation. Before-change negatives must fail their intended refusal assertions. | Controls bypass the actual reader, never deliver the payload, or a rejecting-all decoder passes the positive. |
| E2 fixed projection shape | Exactly one UTF-8 JSON object, with every projected member once using its decoded exact spelling and only scalar values of the existing typed fields. Missing/extra members, duplicate escaped spelling, aliases, null/composite/wrong-type values and trailing documents refuse. Member order and surrounding whitespace do not matter. | Last-key-wins evidence, case-folded admission or nested/extra data is accepted; a valid differently ordered projection is refused. |
| E3 no invented lifecycle result | Invalid evidence yields no observation/core entries; it never becomes `read_unavailable`, deletion proof or a closure result, including failure after a healthy earlier target. Error strings disclose no fixture canary or raw payload. | Partial entries or an unavailable/deletion label appears from invalid JSON. |
| E4 actual CLI preservation | A privately pinned fake `gh` delivers exact read-only argv and payload witnesses through the real CLI. Healthy open/closed samples remain green; malformed repository/Issue evidence refuses with exit 1, empty stdout and fixed generic stderr. Complete temporary home bytes/inventory/modes/mtimes remain unchanged. | A mutation/real provider is launched, evidence was not delivered, private bytes leak or persistent state changes. |
| E5 acceptance | Restored adapter/race controls and complete unfiltered CLI/E2E/full Go, vet/build and normal applicable hooks pass before immediate workbench land. Every failed run remains recorded. | Filtered checks substitute for full acceptance, a failure is hidden, or unrelated source/assertions are weakened. |

The projections are deliberately fixed by this reader's existing jq queries.
Unknown fields in arbitrary GitHub API resources are not prohibited: this
boundary receives only the selected four repository and seven Issue members.
Response validation happens before field evidence is used; no payload or raw
parse cause is retained in user-visible errors.

## Results

Before-change controls ran through the actual `CLIIssueReader`: twelve
negative samples and the core zero-result assertion failed at their intended
admission checks. The payload digest/exact GET logs establish delivery.
Five already-invalid shapes refused, and both healthy ordering/whitespace
controls passed. An invalid UTF-8 title was silently replaced and admitted;
that negative is retained rather than conflated with duplicate handling.

The actual CLI lifecycle test then produced the six intended new failures:
repository duplicate/alias, Issue duplicate/alias/extra, and a duplicate on
the second target after a healthy first target. The original sixteen modes
passed. All six failing samples returned success instead of the required
refusal; actual fake-GET mode/count/digest logs establish delivery. No real
provider was reachable through that pinned fixture.

Treatment adds a token-level admission pass for exactly the four/seven
projected members before the existing typed decode and semantic guards.
It rejects duplicated decoded keys, case aliases, missing/extra members,
non-scalar/null values, invalid UTF-8 and trailing documents. Typed fields,
repository/URL checks and all existing lifecycle/error priority remain the
authority after structural admission. This is a fixed projection boundary,
not a generic relaxation or a schema change to saved bindings.

## Delivered treatment verdicts

| Criterion | Actual verdict and evidence |
| --- | --- |
| E1 | PASS in local controls. All 17 reader refusal samples, both healthy ordering/whitespace samples and core-zero-result assertion pass after the narrow treatment; pre-change twelve admission failures plus the core assertion remain retained. Exact GET paths and delivered payload digests are logged. |
| E2 | PASS for the tested fixed projections. Duplicate/escaped duplicate, case alias, missing/extra/null/composite/wrong-type/trailing-document and invalid-UTF-8 samples discriminate; healthy object ordering and whitespace remain accepted. No general API schema or escaped-Unicode scalar certificate is inferred. |
| E3 | PASS in reader/core/CLI controls. Invalid evidence yields zero observation/core preview and fixed generic CLI refusal, never final-GET unavailable/deletion. The second-target duplicate discards the earlier healthy closure result. Existing genuine unavailable and closure modes remain accepted at their respective boundaries. |
| E4 | PASS in actual fake-transport CLI controls. All 22 lifecycle modes pass, with exact GET count/order, mutation tripwire and complete temporary-home bytes/inventory/modes/mtimes checks; the six new shapes fail as intended, unlike their retained successful pre-treatment outputs. Full unfiltered E2E: 630 PASS, six named SKIP, zero FAIL, 117.406 seconds. |
| E5 | Test/build acceptance PASS: adapter race 12.739 seconds, complete unfiltered CLI 48.279 seconds, E2E 117.406 seconds, uncached full Go 8,945 PASS/20 named SKIP/zero FAIL (135 passing packages), vet and build all pass. Normal applicable hooks and immediate land still gate source acceptance; their actual terminal is reported in the scoped board closeout. |

Private raw receipts are `/private/tmp/commandem-617-read-evidence-*`:
`before.log`, `cli-before.log`, `after.log`, `race.log`, `cli.log`, and
`e2e.jsonl`, `all.jsonl`, `vet.log`, and `build.log`. Successful hooks may suppress suite counts; missing counts will
not be inferred. The temporary fixtures contain only synthetic identities
and content, and no vendor CLI/model/provider is launched.

Verification used source base `46536083`. Incoming Matrix and later desktop
units change none of this unit's four production/test files; landing must
preserve their tested hashes. This is a projected CLI-output contract, not
evidence about ambiguity already collapsed inside gh/jq, atomic account
switching, write-response parsing or live GitHub/private-repository behavior.
Saved binding extensions and accepted baseline persistence remain unchanged.

The bounded task is `t-ebc67f88`; the broader original Tasks 5/6 and Mission
617 remain open. No live GitHub, quota, model, provider mutation, app
install/restart or push is authorized by this unit.
