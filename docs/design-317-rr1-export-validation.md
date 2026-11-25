---
mission_id: m-2225ed80
---

# Mission 317: bounded RR-1 evidence-export preservation

## Preregistration, before controls

Trigger: the owner delegated course deliverables to research-deliverables, while this
repository owns the evidence artifacts that feed them. Claude approved only
export correctness, not figures, notebooks, slides, website or study work.

Source-supported hypothesis: the existing exporter silently skips absent
results, uses `get` for required fields and opens the committed output for
truncation even when the archive is absent or empty. A plausible hypothesis is
not a reproduced defect. First run the unchanged exporter against synthetic
archive/reference files, never its real archive or committed output.

The existing dataset is a frozen 30-cell, 18-field RR-1 metadata projection.
The preserved reference defines the approved cell identities and experimental
bindings. It is not a classifier, a new measurement or a scientific certificate.
All controls invoke the real exporter `main` in a child Python process, with
only its archive and output-location globals redirected to temporary fixtures.
No model, provider CLI, retrieval, feedback store or real transcript is used.

| Criterion | Required observation |
|---|---|
| Known-green delivery | Exactly 30 complete, unique synthetic cells matching a valid 30-cell reference export successfully, in deterministic order, with only the 18 approved fields. Private raw-log fields do not enter the output. |
| Known-red preservation | The original pipeline must actually accept an empty or partial archive and replace the fixture reference incorrectly. The corrected pipeline must refuse before publication; reference bytes remain exact. |
| Complete coverage | Missing archive/result, wrong count, duplicated/unknown ID or changed experimental binding refuses; never silently skip a missing row. |
| Typed metadata | Required fields, booleans, finite nonnegative numeric accounting and digest fields are explicit; null/missing, malformed JSON, duplicate members and non-finite numbers refuse. No label is inferred. |
| Read/publication safety | Nonregular or aliased evidence refuses. All inputs validate before publication; a publication error leaves the existing output intact, and success preserves its permission mode. This is not a kernel/crash/concurrent-writer durability certificate. |
| Actual artifact boundary | Inspect the current committed dataset's metadata shape/count/hash only. Never run the exporter against the actual archive, rewrite that dataset, reclassify labels, or fetch unavailable raw evidence. |
| Regression/authority | Hermetic controls and complete unfiltered CLI/e2e gates pass before normal hooks and immediate land. Zero provider calls, labels, corpus generation, Docker or course-deliverable changes. |

Unexpected outcomes stop qualification and remain recorded. Any correction
requires a convicted control, not a guessed improvement. Preserve the original
source, preregistration, actual child exits, delivered input/reference hashes,
output hashes and per-criterion outcomes in a private validation root. Synthetic
passing fixtures establish exporter behavior only, not the authenticity of a
real archived measurement or the truth of a historical label.

Original Mission 317 figures/notebook work remains open and owned by
research-deliverables. This bounded unit may close only export preservation/testing.

## Delivered controls and measured correction

The unchanged pipeline ran 15 synthetic controls: two passed and 13 failed.
Empty/nonexistent archives, missing results, duplicated/unknown identities,
changed experimental bindings, missing/null/boolean/non-finite fields and
duplicate JSON members actually reached `main`, returned success and replaced
the fixture reference incorrectly. A result symlink was accepted, even though
its copied content did not change the reference. The healthy complete fixture
and malformed-JSON refusal were the two passing controls.

One of the 13 failures is explicitly **undelivered treatment**, not an old I/O
failure observation: patching `os.replace` cannot inject a rename error into
the old exporter, which did not call rename. The corrected publication control
retains `SYNTHETIC_REPLACE_REFUSAL_DELIVERED` from the actual patched call,
nonzero child exit and identical before/after reference hashes. This qualifies
that error branch only, not real disk failures, power loss or process crashes.

Correction: require the existing approved 30-cell reference, exact unique
archive identities and unchanged experimental bindings; validate required
typed fields and stable, bounded regular-file reads before publishing. Reject
duplicate JSON keys, non-finite numbers, missing/aliased evidence and unobserved
infrastructure outcomes. Only the same 18 fields are exported; label strings
are copied, never inferred or scientifically re-adjudicated. An entirely new
battery or a changed experimental identity needs a separately reviewed
reference, not this frozen RR-1 regeneration path.

Publication stages the complete projection beside the output, flushes it,
preserves the reference's mode, rechecks the reference and atomically replaces
it. Temporary names are randomized and created exclusively; the staged file
adopts the reference's permission mode before replacement. Descriptor-relative
no-follow opens fence the archive/cell/result and output components. Host
ancestor identity, hostile concurrent writers, filesystem durability after
power loss and authenticity of source measurements are **not** certified.

The final **22 real-child controls pass on Python 3.9.6 and 3.14.4**: two healthy
exports and 20 preservation refusals. Additional controls cover FIFO refusal
without blocking, oversized results, aliased cells, invalid digests, an
incomplete reference and output mode preservation. All negative outputs retain
their exact reference bytes; healthy output is deterministic and excludes the
raw-log sentinel. A first added FIFO *harness* test stopped before invoking the
exporter because `unittest.mock` was not imported. Its log remains retained;
the correction avoids opening nonregular inputs during receipt hashing and
the final FIFO control actually reaches the exporter. No product failure is
claimed from that preparatory harness error.

## Existing artifact and acceptance

A read-only call to the metadata validator accepts the committed 30 unique
cells/18 fields. Its SHA-256 remains
`047a07f48632a5134950cebf5c11b7832a122a1aa2a340f03483c13fd98f46fd`
before and after. Existing labels and measurements were not changed, pooled
or rescored; the actual archive and actual export `main` were never invoked.
This is structural validation of committed metadata, not a fresh raw-journal
or deidentification audit.

Complete unfiltered `go test -count=1 -p 2 ./cmd/commandem ./test/e2e` passes
(42.046s / 68.214s). The original public dataset, existing study sources and
course deliverables remain unchanged. Normal mandatory hooks and immediate
workbench land are required for acceptance. No model calls, real labels,
corpus acquisition, Docker or app action occurred.

The selected-roadmap preservation check caught the CLI adding IDs to eight
legacy tasks while appending the bounded task. Those unrequested additions were
removed; all prior task records remain exact. This was a record-preparation
negative, not an exporter or scientific result.

Preregistration snapshot SHA-256:
`d3605058ee8f40867211519cd147d8c7357296cf2434551de9ec6a19f864d1b2`.
Original control traces:
`d6769b542b13bc9feac2513f26bcc3f7ca52ed8904011387b5b5dce8f3a60322`.
Qualified Python 3.9 control traces:
`ef58cbbc90b1d121ce56d465cff5c8ec20158be1825c2ed3ede27bace9e64f27`.
Qualified Python 3.14 control traces:
`cf6639dc63f5891e4f13a0b3c95307af52a3d1123648fa922815c6907be2bf63`.
Private root: `/private/tmp/commandem-m317-export-validation.03CnD1`.
Reproduce hermetically with
`python3 -I -S scripts/capstone/test_export_real_repo_gates.py -v`.
