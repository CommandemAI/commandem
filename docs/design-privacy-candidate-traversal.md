---
mission_id: m-6060f2ea
---

# Examine every existing privacy candidate

Mission `m-6060f2ea`, bounded task `t-605278a5`. Trigger: archived privacy review found
`ScanText` checks only the first email/card regex candidate per line. An exempt
no-reply match or an invalid Luhn candidate can therefore hide a later match
that the same unchanged rules would report alone.

## Criteria and pre-implementation evidence

Criteria preceded runtime in private `privacy-candidate-preflight/CRITERIA.md`.
Actual unchanged `ScanText` with one virtual test overlay produced exactly two
semantic masking failures and eleven healthy leaf passes. Positive alone,
benign alone, reversed order, same-line duplicates and two-line counts go
through the same entrypoint. Synthetic email strings use a reserved example
domain; card-shaped values are constructed checksum fixtures, never real data.
The private traversal-only proposal then passed the identical 13 leaves plus
parent (14 nodes) and a 21-node bounded race selection including existing
exemption, content-free/bounded scan and credential/posture/mode controls.

## Change and claim boundaries

Iterate the existing non-overlapping email/card regex candidates until one
passes the existing email exemption/Luhn predicate, then emit exactly one
finding for that kind and line. Regexes, exemptions, Luhn, SSN, credentials,
operator patterns, count semantics and gate decisions are unchanged. This
fixes masked existing candidates; it does not redefine candidate extraction,
split merged numeric groups or certify broader detector precision/recall.

Mission 852 archive review is reconciled as retain/split. Exact native one-turn
review/ack delivery, honest preview-unavailable UI and unqualified precision
corpus work remain explicitly pending there. No archived blanket exemption or
network/grouping restriction is included here. Original archives, the current
source RED, identical private GREEN and source pins remain retained in support
`orchestration/evidence/codex-foreign-resume-20261017`.

## Actual-source verification

The exact reviewed private proposal and unchanged test bytes are now applied.
All `internal/privacy` normal/race and focused privacy-gate, receipt, secret and
posture acceptance, normal hooks and root land are pending at this checkpoint.
No provider, native UI, real corpus, installation, restart or push is claimed.

## Qualification before integration

The actual-source complete `internal/privacy` package passed **33 test nodes**
normally and **33 under race**, zero failures/skips; each includes all 13
original regression leaves plus their parent. Focused `privacygate`,
`privacyreceipt` and `secrets` regression packages passed **48 race nodes**,
zero failures/skips. The affected four-package `go build` exited zero.
All commands used cached Go 1.27.2, nice 10, two Go workers, a private cache and
fresh private HOME/support/TMP under `/private/var/tmp`; the inherited process
mask was captured unchanged. Both source runs use real repository files, not
an overlay. Driver closure and all outcomes are retained in the separate
`codex-privacy-candidates-20261017` evidence directory.

Before final freeze, the new test was formatted. Its resulting bytes are exactly
canonical `gofmt` output of the qualified original control bytes; production
`scan.go` remains byte-for-byte the reviewed private proposal. This formatting-
only delta reuses the semantic gates under the coordinator's explicit decision,
recorded in `FORMAT_ONLY_REUSE.json`; no gratuitous rerun or test assertion
change was made. Counts include aggregate parents and subtests.

Normal commit hooks and root normal land follow this qualification. No full
CLI/E2E replay is claimed or needed for this predicate-preserving traversal
slice. The prior guard's broader acceptance is a separate unit. Native review
and preview work, detector precision redesign, live providers, real corpora,
installation, restart and publication remain outside this change.
