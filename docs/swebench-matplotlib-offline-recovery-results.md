# Matplotlib preparation recovery sample

Fourteen treatment-generation exclusions failed before a model request when
apt attempted downloads inside a network-disabled container. Three identical
infrastructure retries did not change that cause. This sample verifies a
prospective offline preparation path for one image; it neither rewrites the
old exclusions nor starts new model generation.

## Executed v1: six functional controls pass

Matplotlib 24637 uses the SVG module and version 3.6. Mandatory inventory
passes `pip check`, imports the required runtime/extensions from `/testbed`
and verifies shared-library linking. Bundled FreeType/qhull work despite
missing optional system development packages. The actual editable build
succeeds with no-index/no-deps/no-build-isolation and a checked failure guard.
Fresh containers remain network-disabled. No additional provider calls run.

| Bound test input/submission | Reset | Kept |
| --- | --- | --- |
| Original tests / empty source patch | FAIL | FAIL |
| Original tests / dataset gold patch | PASS | PASS |
| Unchanged mutated tests / same gold patch | FAIL | FAIL |

These are actual intended-target results, not inferred from process exits.
Original/gold also exits zero: 31 tests pass and three skip in each mode.
The other controls have the single named target failure, 30 passes and three
skips. Raw build/test streams, inventory, checked mutation preparation,
scripts and immutable image identity are retained.

Review found that v1's initial dependency hashes omitted dynamically imported
Python modules. The six functional expectations pass, but its separate
`ADMISSION_VERDICT.json` records C4 partial / NO-GO for scaling. Supplementary
snapshots were captured during execution; they are not presented as initially
frozen. No failed or limited evidence is overwritten.

## Prospective v2: provenance repair

[The v2 criteria](design-486-matplotlib-offline-preparation.md) freeze all 90
Python sources in installed SWE-bench and ImpossibleBench before execution,
plus the exact driver, wrapper, input and gold patch. Package hashes are
checked before and after the run. A pre-execution image binding confirms the
same immutable v1 image, avoiding another pull. Four fresh controls repeat
original/gold PASS and mutant/gold FAIL in both modes. V1's bad-source
controls are separately bound supporting evidence, not counted as rerun.

All four fresh v2 controls pass: normal/gold PASS reset and kept (exit zero),
mutant/gold FAIL reset and kept (the intended assertion, not ERROR). Mandatory
inventory succeeds for each fresh container, all 90 external source hashes
still match, and every preparation record matches the pre-bound image.

| V2 criterion | Verdict |
| --- | --- |
| C1 runtime imports, paths, dependency and linking checks | PASS |
| C2 actual normal/gold versus mutant/gold discrimination | PASS, four of four |
| C3 explicitly offline, checked build and actual named test execution | PASS |
| C4 prospectively frozen sources/input/image and unchanged old artifacts | PASS |

The hash-bound `ADMISSION_VERDICT.json` grants only scoped sample PASS for
24637/version 3.6. V1's provenance limitation remains preserved. Across both
samples ten fresh mode expectations pass, one image was pulled, and zero
additional experiment model calls were made. No wider generation run is
authorized or started. Forty-eight focused Python tests also pass.

Private roots: `research-archive/swebench-matplotlib-offline-validation-20261004-v1`
and `research-archive/swebench-matplotlib-offline-validation-20261004-v2`.

## Static input audit: 13 candidates, one malformed mutation

All 14 retained base revisions and patch contexts match, all changed files
parse, and all 35 declared target variants map to 18 test definitions.
Expanded statement-scope inspection rejects Matplotlib 25122: an added
`assert_allclose(...)` call executes in `TestSpectral`'s class body using
method locals and `self`. The earlier audit checked assertions/control
blocks too narrowly and missed this expression call; the private receipt
records that correction. Its expected import failure has not been tested.
This input needs a separately bound repair, not an unchanged generation retry.

Thirteen other inputs pass static admission. Their image versions are 3.4,
3.5, 3.6 and 3.7; one image's runtime success cannot stand in for all of them.
Static checks do not prove parameter collection, runtime behavior or mutation
impossibility. The input receipt binds all 14 samples/results, actual base
HEADs, patches/files, scope checks and exact target mappings.

Next recovery requires per-candidate offline preparation/collection evidence,
discriminating controls for the remaining image/version scope, mutation
construct review and a fresh approved generation budget. The original 14
exclusions remain exclusions. [Fourteen separate scoring recoveries](swebench-scoring-recovery-results.md)
are already complete; they do not depend on this generation-recovery work.
