---
mission_id: m-ad137ec2
---

# One JSON document at the findings boundary

Trigger: after the bounded foreground Swarm prerequisite landed, a source review of the already shipped Bug hunter findings validator found that exported `findings.Parse` decodes one array without observing the remaining bytes. This was recorded as a hypothesis before the baseline, with no production repair. Bounded child task: `t-8d435008`; the broad T2 flagship task remains open.

## Criteria before the baseline

Through the actual exported parser, a valid nonempty findings array alone and the same array surrounded by JSON whitespace must return identical entries. The identical prefix followed by another array, object, string, number, boolean or null, or by malformed/non-JSON trailing bytes, must refuse. Rejected input must expose no accepted prefix findings. Compile/setup failures are instrument-invalid; only an actual suffix admission is a semantic RED. The frozen external-package test contains two healthy and eight negative cases.

Only after a semantic RED may the outer decoder require EOF following the document. Existing field, grade, line, unknown-field and empty-array checks stay unchanged. Normal/race checks retain the existing findings package and the original `TestBugHunterAuditorGateControls`, whose Python `json.load` reads the complete file. This is one-document admission, not complete Go/Python semantic equivalence: existing Go unknown-field checks are stricter.

## Scope and limits

The existing validator, embedded auditor and template roster already exist. This unit adds none of them again. It changes only the public parser's document boundary, its new pure controls and this causal record. It does not alter findings byte-size or duplicate-key policy, `ValidateAtHEAD`, Git/output/process bounds, launchers, templates or provider behavior. The broad Bug hunter fan-out and validator wiring remain open.

## Observed mechanism, change and effect

On unchanged production source at whole main 89661895, the exported parser accepted the valid prefix for all eight invalid suffixes. The baseline exited 1 with two healthy passes and nine failing nodes (eight semantic cases plus the parent), without a compile/setup failure or timeout. The mechanism was the outer decoder accepting a valid prefix; entry validation never observed the suffix.

Only after that RED, the outer parser decoded once more and required `io.EOF` before admitting entries. A second valid document or malformed suffix returns an error and no findings. The unchanged new table then passed all 11 nodes. The full existing findings package passed all 30 nodes in normal and race modes, preserving the original structural and real private-Git HEAD checks. The original Python structural gate passed in both modes; the numbered-design identity gate, focused vet and build also passed. Every gate's owned process was waited and its group was absent; there were no outer signals, timeouts or skipped tests.

Confidence is limited to this source-bound one-document admission and the retained focused controls. No full-repository run, public flagship launch, paid/provider call, native execution, installation or integration is claimed by these author receipts. The private raw baseline, matching source pins and final receipts are retained under `cm-findings-document-boundary-20261018`; the original failed baseline remains failed.
