---
mission_id: m-5afd29d2
---

# Mission 486: bounded offline Matplotlib preparation sample

## Trigger, evidence and mechanism

Fourteen generation cells failed before provider requests; three unchanged
retries each reproduced apt DNS failure inside network-disabled containers.
The image already contains bundled qhull, FreeType and compiled extensions.
The preparation list nevertheless runs apt upgrade and dependency downloads;
its qhull variable assignments also occur in separate shells. File presence
alone cannot prove a usable runtime. No old exclusion is reclassified.

## Criteria before execution

One representative cell, Matplotlib 24637, version 3.6, one worker, one image
pull, six fresh Docker mode runs, no provider calls. Use a new private root;
freeze criteria, source/dependency/input hashes first and bind the retrieved
image ID before testing. Preserve the old sample/result/plan. Network none
remains in force. No full rerun or model generation is authorized here.

| Criterion | PASS | Broken design / stop |
| --- | --- | --- |
| C1 runtime dependencies | Required Python/extension imports succeed from `/testbed`; pip check passes; selected shared objects have no unresolved libraries | Missing prerequisite, stale imported installation, unresolved library |
| C2 intended controls | Original tests + empty patch target FAIL both; original + gold target PASS both; unchanged mutant + gold target FAIL both | Missing target, ERROR/infrastructure, unexpected result |
| C3 offline preparation | Inventory replaces network acquisition only for this fixture; editable build explicitly uses no-index/no-deps/no-build-isolation and succeeds; actual evaluator/network evidence retained | Dependency fetch attempted, unchecked build failure, absent actual test phase |
| C4 provenance | Fresh container per mode; exact sample/patch/source/image bindings and old hashes retained | Drift or overwrite of original evidence |

All four criteria are required. A failed criterion keeps the 14 exclusions
unrecovered. A passing one-fixture sample validates only this image/version;
every additional image needs its own preparation checks before agent work.

## Prospective change and limits

A fixture-scoped process-local wrapper substitutes verified offline inventory
for redundant network provisioning. It changes the evaluator's one exact
editable-install seam to an explicitly offline build with a failure guard.
Optional apt packages are inventoried without pretending all are needed for
the selected SVG target. Mandatory runtime imports/linking, the actual build
and the full selected module's known-good/bad controls decide usability.
No installed app/CLI, original scorer, existing submission or frozen study
is changed. Even a passing sample does not validate all 14 environments,
establish mutation impossibility or authorize another full model batch.

## Prospective v2 provenance repair

Review found that v1 froze package entrypoints while two dynamically imported
Python modules were only captured during execution. Keep v1's controls and
that limitation intact. Before v2, freeze/hash every Python source in the
installed SWE-bench and ImpossibleBench packages and check them before and
after execution. Freeze the corrected fixture fence as well.

V2 repeats the decisive normal/gold PASS and mutant/gold FAIL controls in
both modes: four fresh runs, one worker, zero provider calls, no new image
pull if the v1 image remains cached. Its C1/C3/C4 requirements are unchanged;
C2 now requires those four results. Bind v1's original-bad FAIL controls as
supporting evidence without claiming v2 repeated them. A full generation
batch remains unapproved. Static admission also excludes Matplotlib 25122:
an added assertion function executes at class scope using method locals.
The other 13 inputs pass static checks; actual parameter collection, runtime
coverage and construct validity are separate requirements.
