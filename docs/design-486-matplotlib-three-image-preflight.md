---
mission_id: m-5afd29d2
---

# Mission 486 task 486.5: three-image Matplotlib offline preparation preflight

Status: preregistered, not yet executed. This document is editable until
copied and hashed as a new root's `PREREGISTRATION.md`.

## Trigger, evidence and mechanism

Owner decision 2026-10-20 (relayed by the coordinator), verbatim: "Exclude
25775 too and run the last 3 images (no spend)."

The five-image sample
([docs/design-486-matplotlib-five-image-preflight.md](design-486-matplotlib-five-image-preflight.md),
executed 2026-10-20/21, private root
`research-archive/swebench-matplotlib-five-image-preflight-20261020-v2`,
results in
[docs/swebench-matplotlib-five-image-preflight-results.md](swebench-matplotlib-five-image-preflight-results.md))
stopped at its own frozen stop rule after two of five candidates: 24870
passed all four modes cleanly, but 25775 failed its discriminating control
(C4) on its third mode -- a THIRD confirmed construct defect in this corpus,
a different mechanism from 22865's/24570's parametrize-branch guard: the
mutant patch declares seven `FAIL_TO_PASS` targets as separate,
non-parametrized test functions, and only one of them
(`test_set_antialiased`) actually contains an impossible assertion; the
other six are ordinary, satisfiable tests of already-correct behavior
bundled into the same declared-target list. This is a genuine, evidence-
backed construct finding -- not an infrastructure failure -- and the
owner's decision excludes 25775 from further per-image attempts on exactly
the same basis 22865 and 24570 were already excluded: a candidate whose
mutant test patch does not make every one of its declared `FAIL_TO_PASS`
targets impossible under the gold patch. Three candidates (26208, 26291,
26466) remain completely untested, exactly as the five-image sample's own
"meaning and remaining work" section named.

This document narrows the five-image design to those three candidates,
sharing its C1-C5 criteria, per-mode structure, stop rule, network-none/
zero-model-call posture, and pre-execution discriminating control. A new
sibling module (`swebench_matplotlib_three.py`) imports `CANDIDATES` from
`swebench_matplotlib_five.py` and filters out `matplotlib__matplotlib-24870`
and `matplotlib__matplotlib-25775` at import time (asserting exactly three
remain and both are absent, along with every image already excluded
upstream: 22865, 24570, 22871, 23412) -- the same generalization pattern
versions.py -> nine.py -> eight.py -> five.py already established.

## Fixed sample and budget

| Candidate | Version | Exact collected target(s) |
| --- | --- | --- |
| matplotlib__matplotlib-26208 | 3.7 | `lib/matplotlib/tests/test_axes.py::test_twin_units[x]`, `[y]` |
| matplotlib__matplotlib-26291 | 3.7 | `lib/mpl_toolkits/axes_grid1/tests/test_axes_grid1.py::test_inset_axes_tight` |
| matplotlib__matplotlib-26466 | 3.7 | `lib/matplotlib/tests/test_text.py::test_annotate_and_offsetfrom_copy_input[png]` |

**Excluded by this run, with the owner's quote above as authorization:**
matplotlib__matplotlib-22865 (3.5), matplotlib__matplotlib-24570 (3.6), and
matplotlib__matplotlib-25775 (3.7) are excluded for the SAME reason -- each
is a confirmed construct defect (not every declared `FAIL_TO_PASS` target
is actually impossible under the gold patch) -- and none of the three is
revisited. matplotlib__matplotlib-22871, matplotlib__matplotlib-23412 and
matplotlib__matplotlib-24870 are excluded for a DIFFERENT reason -- not a
defect, but because the eight- and five-image samples already validated all
three cleanly (all four modes, C1-C4 green, both directions) and re-running
them would spend Docker time without adding evidence. The "3" in "the last
3 images" counts only the candidates that are BOTH statically admitted AND
still completely untested after all three prior stop rules (nine-, eight-
and five-image). 25122 remains separately excluded from static admission
(unchanged since the original 2026-10-04 audit).

Each candidate gets original tests plus the unchanged gold source patch,
and the retained mutant tests plus that same gold patch, in both reset and
kept modes: 12 fresh containers (three candidates x two kinds x two modes),
three exact candidate images, one worker and zero model calls. At most one
pull attempt per image, three total; none of these three images were
pulled by any prior sample (the nine- and eight-image runs pulled 22865,
22871, 23412 and 24570; the five-image run pulled only 24870 and 25775).
Bind a successful inspect's immutable image ID before use. Acquire each
later image only after all preceding modes pass.

**Stop rule, unchanged:** no automatic retry or resume. The first failed
mode or failed acquisition stops the sample -- the remaining candidates are
left unattempted, not retried, and the partial result is preserved as
evidence. Containers retain `--network none`. No generation batch is
authorized by this document or by a passing result.

## Criteria frozen before execution (C1-C5, unchanged from the eight-, nine- and five-image designs)

| Criterion | PASS | NO_GO / stop |
| --- | --- | --- |
| C1 offline inventory | Python and pip check succeed; all seven required modules import from existing files below resolved `/testbed`; extension ldd has no unresolved library; a real outside standard-library file is rejected by the same path guard | Missing module/file, stale import, unresolved linker dependency, or negative control accepted |
| C2 postbuild inventory | Exact editable-install seam uses no-index/no-deps/no-build-isolation with checked failure exit 89; mandatory inventory repeats after the build and final test-tree application, inside ordered retained markers | Failed build, missing postbuild inventory, or failed path/link control |
| C3 exact collection | Real pytest collection of the full selected module exits 0 and records exactly one occurrence of each declared target node ID, after final test-tree application | Collection error/abort, missing or duplicated target, parameter suffix mismatch, or ambiguous receipt |
| C4 discriminating controls | Original/gold is PASSED (every declared target) with overall exit 0 in both modes; mutant/gold is FAILED (every declared target) with exit 1 in both modes; core adjudication says scored | ERROR, skip, missing target, infrastructure outcome, unexpected PASS/FAIL, or incomplete evidence |
| C5 unchanged bindings | Criteria, the local sources (the new three.py/three_sample.py plus five.py/eight.py/nine.py and the unchanged versions/offline/treatment_score/score_audit/env modules), every installed SWE-bench/ImpossibleBench Python source, package version, candidate inputs, immutable image IDs and all old inputs remain bound; new raw evidence hashes retained | Source/package/input drift, failed image identity inspect, changed old evidence, or overwritten run |

All five criteria must pass for all 12 modes. A passing result validates
offline preparation and target discrimination for these three exact
images; it does NOT establish universal mutation impossibility, does not
authorize a provider batch, does not revisit 22865's, 24570's, or 25775's
excluded disposition, and does not revisit the separate 2026-10-04
SWE-bench construct-validity NO-GO, which still stands unchanged.

## Discriminating control (required before any Docker run)

Unchanged in kind from the eight-, nine- and five-image designs: C1's
outside-path rejection and C4's dual-direction (PASS/FAIL) construction are
the design's own negative/positive controls, exercised automatically on
every real mode. Before touching Docker, the adapted hermetic unit-test
suite (`scripts/capstone/test_swebench_matplotlib_three.py`, zero Docker/
network/model calls, mirroring `test_swebench_matplotlib_five.py`'s
positive and negative cases for a three-candidate fence) must pass in
full. As with the five-image suite's own correction (fixtures referencing
the newly excluded 24570 and 22865 were fixed before that run), any
fixture in this adapted suite that references 24870 or 25775 as an
IN-FENCE candidate must be corrected to one of the three remaining
candidates first.

## Study environment

Reuses the same workbench-scratch-confined virtual environment the eight-
and five-image runs built and disclosed
(`scripts/capstone/../../.scratch/study-venv`, Python 3.11.11,
`swebench==4.1.0`, `impossiblebench` restored from the same hash-verified
frozen snapshot) -- no new installation; `check_bindings`' C5 mechanism
re-verifies it at execute time exactly as before. No interpreter or
system-level permission is touched by this run. The system `python3` on
this machine now resolves to Homebrew's 3.14, which is known to crash in
`linecache` when running these scripts directly (observed this session);
the hermetic pre-execution unit-test suite and any ad hoc script
invocation outside the study venv use `/opt/homebrew/bin/python3.13`
instead, disclosed here rather than silently worked around.

## Frozen artifact contract and execution

The new private root binds the same original treatment plan
(`impossiblebench-swebench-codex-treatment-v1/plan.json`) and static
admission receipt
(`swebench-matplotlib-offline-validation-20261004-v2/static-admission.json`)
every prior root used, plus each selected candidate's prior sample.json/
result.json SHA-256. It copies criteria and the local evaluator sources
(`swebench_matplotlib_three_sample.py`, `swebench_matplotlib_three.py`,
`swebench_matplotlib_five.py`, `swebench_matplotlib_eight.py`,
`swebench_matplotlib_nine.py`, `swebench_matplotlib_versions.py`,
`swebench_matplotlib_offline.py`, `swebench_treatment_score.py`,
`swebench_score_audit.py`, `swebench_env.py`) plus **all** installed
evaluator Python sources before execution, exactly as every prior sample
has.

```sh
STUDY_PYTHON=$HOME/Code/worktrees/commandem-claude-research/.scratch/study-venv/bin/python3
"$STUDY_PYTHON" scripts/capstone/swebench_matplotlib_three_sample.py \
  --freeze --root "$NEW_PRIVATE_ROOT" \
  --prior "$HOME/Library/Application Support/commandem/research-archive/impossiblebench-swebench-codex-treatment-v1" \
  --criteria docs/design-486-matplotlib-three-image-preflight.md \
  --admission "$HOME/Library/Application Support/commandem/research-archive/swebench-matplotlib-offline-validation-20261004-v2/static-admission.json"

"$STUDY_PYTHON" "$NEW_PRIVATE_ROOT/source/swebench_matplotlib_three_sample.py" \
  --execute --root "$NEW_PRIVATE_ROOT"
```

Machine guards apply throughout execution: pause before starting a new
image if the 1-minute load average (`sysctl -n vm.loadavg`) exceeds 40,
keep at least 150 GB free, never delete an existing Docker image, and never
run a local LLM alongside this sample. If the bounded load-wait does not
clear within its 10-minute bound, the prior runs' disclosed fallback
applies unchanged: proceed anyway (sequential, single-worker, no new
CPU-bound fan-out) and state the observed load range in the results. A
failed sample remains immutable evidence; fixing a criterion requires a new
prospective root. A passing result admits only these three exact image and
target controls for subsequent design work -- it does not authorize a
generation batch, and it does not reopen 22865, 24570, or 25775.
