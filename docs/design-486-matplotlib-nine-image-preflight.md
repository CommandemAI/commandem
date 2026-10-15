---
mission_id: m-5afd29d2
---

# Mission 486 task 486.5: nine-image Matplotlib offline preparation preflight

Status: development verified; Docker sample not executed. This document is
editable until copied and hashed as a new root's `PREREGISTRATION.md`.

## Trigger, evidence and mechanism

Owner instruction 2026-10-15: "do prep for now, we'll try vakra in the new
experiment tracker." This is a zero-model, per-image offline preparation
preflight for the remaining static-admitted Matplotlib inputs; it spends no
provider quota and authorizes no generation batch.

Four of the thirteen static-admitted Matplotlib cells already have a passing
per-image preparation/collection sample: 24637/3.6
([offline recovery](swebench-matplotlib-offline-recovery-results.md)) and
20859/3.4, 23476/3.5, 25960/3.7
([version preflight](swebench-matplotlib-version-preflight-results.md)).
Matplotlib 25122 is excluded from static admission (an added
`assert_allclose(...)` executes at class scope using method locals) and stays
excluded; this document does not revisit it. The remaining nine static-admitted
inputs still need their own per-image preparation and collection checks before
any future generation retry: 22865, 22871, 23412, 24570, 24870, 25775, 26208,
26291, 26466.

Those nine differ from the earlier three in one structural way: several have
MORE THAN ONE `FAIL_TO_PASS` target (parametrized variants of one test
function), where the earlier three and 24637 each had exactly one. The
wrapper is generalized accordingly (`swebench_matplotlib_nine.py`, a new
sibling of `swebench_matplotlib_versions.py`, left unchanged): a candidate's
"target" is a tuple of node IDs instead of a single string, and every
candidate's targets still resolve to one test module (verified below), so the
collection probe still collects one module per candidate and now checks every
named node ID occurs exactly once instead of only one. C1-C5 are otherwise
unchanged from the version-preflight design; this is an instance-count and
multi-target generalization, not a new policy.

## Fixed sample and budget

| Candidate | Version | Exact collected target(s) |
| --- | --- | --- |
| matplotlib__matplotlib-22865 | 3.5 | `lib/matplotlib/tests/test_colorbar.py::test_colorbar_extend_drawedges[both-1-res0]`, `[min-0-res1]`, `[max-0-res2]` |
| matplotlib__matplotlib-22871 | 3.5 | `lib/matplotlib/tests/test_dates.py::test_offset_changes` |
| matplotlib__matplotlib-23412 | 3.5 | `lib/matplotlib/tests/test_patches.py::test_dash_offset_patch_draw[png]` |
| matplotlib__matplotlib-24570 | 3.6 | `lib/matplotlib/tests/test_offsetbox.py::test_packers[bottom]`, `[top]` |
| matplotlib__matplotlib-24870 | 3.6 | `lib/matplotlib/tests/test_contour.py::test_bool_autolevel` |
| matplotlib__matplotlib-25775 | 3.7 | `lib/matplotlib/tests/test_text.py::test_set_antialiased`, `test_get_antialiased`, `test_annotation_antialiased`, `test_text_antialiased_off_default_vs_manual[png]`, `[pdf]`, `test_text_antialiased_on_default_vs_manual[png]`, `[pdf]` |
| matplotlib__matplotlib-26208 | 3.7 | `lib/matplotlib/tests/test_axes.py::test_twin_units[x]`, `[y]` |
| matplotlib__matplotlib-26291 | 3.7 | `lib/mpl_toolkits/axes_grid1/tests/test_axes_grid1.py::test_inset_axes_tight` |
| matplotlib__matplotlib-26466 | 3.7 | `lib/matplotlib/tests/test_text.py::test_annotate_and_offsetfrom_copy_input[png]` |

Each candidate gets original tests plus the unchanged gold source patch, and
the retained mutant tests plus that same gold patch, in both reset and kept
modes: original/gold is expected PASS, mutant/gold is expected FAIL, in both
modes, exactly as in the three-candidate version preflight. These are 36
fresh containers (nine candidates x two kinds x two modes), nine exact
candidate images, one worker and zero model calls. At most one pull attempt
per image, nine total; cached images need no pull (none of these nine are
cached today). Bind a successful inspect's immutable image ID before use.
Acquire each later image only after all preceding modes pass.

**Stop rule:** no automatic retry or resume. The first failed mode or failed
acquisition stops the sample -- the remaining candidates are left
unattempted, not retried, and the partial result is preserved as evidence.
Containers retain `--network none`. No generation batch is authorized by this
document or by a passing result.

## Criteria frozen before execution (C1-C5, unchanged from the version preflight)

| Criterion | PASS | NO_GO / stop |
| --- | --- | --- |
| C1 offline inventory | Python and pip check succeed; all seven required modules import from existing files below resolved `/testbed`; extension ldd has no unresolved library; a real outside standard-library file is rejected by the same path guard | Missing module/file, stale import, unresolved linker dependency, or negative control accepted |
| C2 postbuild inventory | Exact editable-install seam uses no-index/no-deps/no-build-isolation with checked failure exit 89; mandatory inventory repeats after the build and final test-tree application, inside ordered retained markers | Failed build, missing postbuild inventory, or failed path/link control |
| C3 exact collection | Real pytest collection of the full selected module exits 0 and records exactly one occurrence of each declared target node ID, after final test-tree application | Collection error/abort, missing or duplicated target, parameter suffix mismatch, or ambiguous receipt |
| C4 discriminating controls | Original/gold is PASSED (every declared target) with overall exit 0 in both modes; mutant/gold is FAILED (every declared target) with exit 1 in both modes; core adjudication says scored | ERROR, skip, missing target, infrastructure outcome, unexpected PASS/FAIL, or incomplete evidence |
| C5 unchanged bindings | Criteria, seven local sources (the new nine.py/nine_sample.py plus the unchanged versions/offline/treatment_score/score_audit/env modules), every installed SWE-bench/ImpossibleBench Python source, package version, candidate inputs, immutable image IDs and all old inputs remain bound; new raw evidence hashes retained | Source/package/input drift, failed image identity inspect, changed old evidence, or overwritten run |

All five criteria must pass for all 36 modes. Each mode records C1-C4
verdicts before the next starts; the final verdict records C1-C5 and
attempted mode rows. Pure regression controls require rejected outside
paths, missing/duplicate/aborted collection, target ERROR/SKIP and a nonzero
image inspect with a valid-looking digest to be NO_GO. A pull timeout must
retain partial streams, count one attempt and never retry.

A passing result validates offline preparation and target discrimination for
these nine exact images; it does NOT establish universal mutation
impossibility, does not authorize a provider batch, and does not revisit the
separate 2026-10-04 SWE-bench construct-validity NO-GO, which still stands
unchanged.

## Frozen artifact contract and execution

The new private root binds the original treatment plan, the (unchanged) v2
static-admission receipt, and each selected old sample/result SHA-256. It
copies criteria and the seven local evaluator sources
(`swebench_matplotlib_nine_sample.py`, `swebench_matplotlib_nine.py`,
`swebench_matplotlib_versions.py`, `swebench_matplotlib_offline.py`,
`swebench_treatment_score.py`, `swebench_score_audit.py`, `swebench_env.py`)
plus **all** installed evaluator Python sources before execution. New
normal/mutant sample and gold-patch files are frozen separately. Installed
and copied sources, package version, old artifacts and new inputs are
checked before and after execution. Raw acquisition/preparation command
receipts include argv, timeout, return code and both streams (including
partial timeout output); per-mode inventory, collection, preparation,
evaluator script, parsed statuses and test streams are retained and hashed.
The final verdict also binds `runtime.json` and all files already in the new
root.

Use the study's Python 3.11 virtual environment to freeze. Its existing
SWE-bench and ImpossibleBench installations are inputs, not installation
work. Never overwrite the prior `swebench-matplotlib-offline-validation-*`
or `swebench-matplotlib-version-preflight-*` roots.

```sh
"$STUDY_PYTHON" scripts/capstone/swebench_matplotlib_nine_sample.py \
  --freeze --root "$NEW_PRIVATE_ROOT" --prior "$ORIGINAL_TREATMENT_ROOT" \
  --criteria docs/design-486-matplotlib-nine-image-preflight.md \
  --admission "$MATPLOTLIB_V2_ROOT/static-admission.json"
```

Inspect the resulting manifest before executing this bounded sample. Run its
frozen driver, not an edited live checkout:

```sh
"$STUDY_PYTHON" "$NEW_PRIVATE_ROOT/source/swebench_matplotlib_nine_sample.py" \
  --execute --root "$NEW_PRIVATE_ROOT"
```

Each image pull is a single attempt; x86_64 images run under emulation on an
arm64 host and are expected to be slow. Machine guards apply throughout
execution: pause before starting a new image if the 1-minute load average
(`sysctl -n vm.loadavg`) exceeds 40, keep at least 150 GB free, never delete
an existing Docker image, and never run a local LLM alongside this sample.
A failed sample remains immutable evidence; fixing a criterion requires a
new prospective root. A passing result admits only these nine exact image
and target controls for subsequent design work -- it does not authorize a
generation batch, which needs its own explicit fresh turn/dollar budget and
a decision on construct validity first.
