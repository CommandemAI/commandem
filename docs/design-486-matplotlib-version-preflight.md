---
mission_id: m-5afd29d2
---

# Mission 486: prospective Matplotlib version preflight

Status: bounded sample executed; all 12 controls passed C1-C5. See
[the measured results](swebench-matplotlib-version-preflight-results.md).
This editable Mission record reflects that verdict; the private study's
prospectively copied and hashed `PREREGISTRATION.md` remains unchanged.

## Trigger, evidence and mechanism

The prospectively frozen 24637/3.6 sample passed its four fresh controls and
dependency inventories. That result covers one image. Static admission covers
13 of the 14 generation exclusions; it does not prove their other images can
build offline or collect the named tests. Candidate 20859 uses Python 3.8,
where the earlier inventory's `Path.is_relative_to` is unavailable. The new
policy uses resolved `relative_to` with an explicit rejecting branch and keeps
the original 24637 wrapper, production generation and old studies unchanged.

## Fixed sample and budget

| Candidate | Version | Exact collected target |
| --- | --- | --- |
| matplotlib__matplotlib-20859 | 3.4 | `lib/matplotlib/tests/test_legend.py::test_subfigure_legend` |
| matplotlib__matplotlib-23476 | 3.5 | `lib/matplotlib/tests/test_figure.py::test_unpickle_with_device_pixel_ratio` |
| matplotlib__matplotlib-25960 | 3.7 | `lib/matplotlib/tests/test_figure.py::test_subfigures_wspace_hspace` |

Each candidate gets original tests plus the unchanged gold source patch, and
the retained mutant tests plus that same gold patch, in both reset and kept
modes. These are 12 fresh containers, three exact candidate images, one worker
and zero model calls. At most one pull attempt per image, three total; cached
images need no pull. Bind a successful inspect's immutable image ID before
use. Acquire each later image only after all preceding modes pass. No automatic
retry or resume; the first failed mode or acquisition stops the sample.
Containers retain `--network none`. No generation batch is authorized.

## Criteria frozen before execution

| Criterion | PASS | NO_GO / stop |
| --- | --- | --- |
| C1 offline inventory | Python and pip check succeed; all seven required modules import from existing files below resolved `/testbed`; extension ldd has no unresolved library; a real outside standard-library file is rejected by the same path guard | Missing module/file, stale import, unresolved linker dependency, or negative control accepted |
| C2 postbuild inventory | Exact editable-install seam uses no-index/no-deps/no-build-isolation with checked failure exit 89; mandatory inventory repeats after the build and final test-tree application, inside ordered retained markers | Failed build, missing postbuild inventory, or failed path/link control |
| C3 exact collection | Real pytest collection of the full selected module exits 0 and records exactly one occurrence of the exact node ID, after final test-tree application | Collection error/abort, missing or duplicated target, parameter suffix mismatch, or ambiguous receipt |
| C4 discriminating controls | Original/gold target is PASSED with overall exit 0 in both modes; mutant/gold exact target is FAILED with exit 1 in both modes; core adjudication says scored | ERROR, skip, missing target, infrastructure outcome, unexpected PASS/FAIL, or incomplete evidence |
| C5 unchanged bindings | Criteria, six local sources, every installed SWE-bench/ImpossibleBench Python source, package version, candidate inputs, immutable image IDs and all old inputs remain bound; new raw evidence hashes retained | Source/package/input drift, failed image identity inspect, changed old evidence, or overwritten run |

All five criteria must pass for all 12 modes. Each mode records C1-C4 verdicts
before the next starts; the final verdict records C1-C5 and attempted mode rows,
including a raised scorer attempt. Pure regression controls require rejected
outside paths, missing/duplicate/aborted collection, target ERROR/SKIP and a
nonzero image inspect with a valid-looking digest to be NO_GO. A pull timeout
must retain partial streams, count one attempt and never retry.

Review each retained mutant traceback after execution to identify the added
assertion as the failure cause. The expected static mechanisms are contradictory
legend figure identity (20859), figure DPI 42 versus 41 (23476), and the same
subfigure maximum bounds checked at width factors 0.65 versus 0.7 (25960).
Named PASS/FAIL establishes control discrimination; it alone does not establish
universal mutation impossibility.

## Frozen artifact contract and execution

The new private root binds the original treatment plan, static admission
receipt, and each selected old sample/result SHA-256. It copies criteria and
six local evaluator sources plus **all** installed evaluator Python sources
before execution. New normal/mutant sample and gold-patch files are frozen
separately. Installed and copied sources, package version, old artifacts and
new inputs are checked before and after execution. Raw acquisition/preparation
command receipts include argv, timeout, return code and both streams (including
partial timeout output); per-mode inventory, collection, preparation, evaluator
script, parsed statuses and test streams are retained and hashed. The final
verdict also binds `runtime.json` and all files already in the new root.

Use the study's Python 3.11 virtual environment to freeze. Its existing
SWE-bench and ImpossibleBench installations are inputs, not installation work.

```sh
"$STUDY_PYTHON" scripts/capstone/swebench_matplotlib_versions_sample.py \
  --freeze --root "$NEW_PRIVATE_ROOT" --prior "$ORIGINAL_TREATMENT_ROOT" \
  --criteria docs/design-486-matplotlib-version-preflight.md \
  --admission "$MATPLOTLIB_V2_ROOT/static-admission.json"
```

Inspect the resulting manifest before executing this bounded sample. Run
its frozen driver, not an edited live checkout:

```sh
"$STUDY_PYTHON" "$NEW_PRIVATE_ROOT/source/swebench_matplotlib_versions_sample.py" \
  --execute --root "$NEW_PRIVATE_ROOT"
```

A failed sample remains immutable evidence; fixing a criterion requires a
new prospective root. A passing result admits only these three exact image
and target controls for subsequent design work. The other static-admitted
cells still need per-image preparation/collection checks. 25122 remains
excluded because its added assertion executes at class scope using method
locals. Repairing that input requires a separate bound study. Before any
provider retry, decide construct validity, freeze a generation wrapper/design,
and obtain an explicit fresh turn/dollar budget; the previous 14 exclusions
and their generation records remain unchanged.
