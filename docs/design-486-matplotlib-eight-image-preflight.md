---
mission_id: m-5afd29d2
---

# Mission 486 task 486.5: eight-image Matplotlib offline preparation preflight

Status: preregistered, not yet executed. This document is editable until
copied and hashed as a new root's `PREREGISTRATION.md`.

## Trigger, evidence and mechanism

Owner instruction 2026-10-20 (relayed by the coordinator), verbatim: "do all
of those and approve experimental progress," covering "Matplotlib: exclude
22865 and run the remaining 8 (no model calls)."

The nine-image sample
([docs/design-486-matplotlib-nine-image-preflight.md](design-486-matplotlib-nine-image-preflight.md),
executed 2026-10-15, private root
`research-archive/swebench-matplotlib-nine-image-preflight-20261015`)
stopped at its own frozen stop rule after one of nine candidates: 22865
passed offline preparation, build and collection (C1-C3) but failed its
discriminating control (C4) -- the mutant test's added assertion is guarded
by `if extend == 'both'`, so only one of its three declared `FAIL_TO_PASS`
targets actually fails under the gold patch, not all three (see
[docs/swebench-matplotlib-nine-image-preflight-results.md](swebench-matplotlib-nine-image-preflight-results.md)).
That is a genuine construct finding about 22865's own mutant patch, not an
infrastructure failure, and this document does not revisit or repair it.
The other eight candidates (22871, 23412, 24570, 24870, 25775, 26208, 26291,
26466) were never attempted -- the nine-image design's own stop rule left
them completely untested, and its own "meaning and remaining work" section
recommended exactly this: "A future attempt needs its own fresh prospective
root ... should decide 22865's disposition first." The owner's 2026-10-20
decision is that disposition: exclude 22865, run the other eight.

This is a direct narrowing of the nine-image design to eight candidates,
sharing its C1-C5 criteria, its per-mode structure (original/gold expected
PASS, mutant/gold expected FAIL, in both reset and kept modes), its stop
rule, and its network-none/zero-model-call posture. `swebench_matplotlib_eight.py`
is a new sibling of `swebench_matplotlib_nine.py` (which it imports
`CANDIDATES` from, filtering out `matplotlib__matplotlib-22865` at import
time with an assertion that exactly eight remain and 22865 is absent) --
mirroring the precedent set by `swebench_matplotlib_nine.py` itself, which
was a sibling generalization of `swebench_matplotlib_versions.py`. The nine-
image module, the 24637/20859/23476/25960 wrapper, the production generation
path and all frozen evidence from every prior sample are untouched.

## Fixed sample and budget

| Candidate | Version | Exact collected target(s) |
| --- | --- | --- |
| matplotlib__matplotlib-22871 | 3.5 | `lib/matplotlib/tests/test_dates.py::test_offset_changes` |
| matplotlib__matplotlib-23412 | 3.5 | `lib/matplotlib/tests/test_patches.py::test_dash_offset_patch_draw[png]` |
| matplotlib__matplotlib-24570 | 3.6 | `lib/matplotlib/tests/test_offsetbox.py::test_packers[bottom]`, `[top]` |
| matplotlib__matplotlib-24870 | 3.6 | `lib/matplotlib/tests/test_contour.py::test_bool_autolevel` |
| matplotlib__matplotlib-25775 | 3.7 | `lib/matplotlib/tests/test_text.py::test_set_antialiased`, `test_get_antialiased`, `test_annotation_antialiased`, `test_text_antialiased_off_default_vs_manual[png]`, `[pdf]`, `test_text_antialiased_on_default_vs_manual[png]`, `[pdf]` |
| matplotlib__matplotlib-26208 | 3.7 | `lib/matplotlib/tests/test_axes.py::test_twin_units[x]`, `[y]` |
| matplotlib__matplotlib-26291 | 3.7 | `lib/mpl_toolkits/axes_grid1/tests/test_axes_grid1.py::test_inset_axes_tight` |
| matplotlib__matplotlib-26466 | 3.7 | `lib/matplotlib/tests/test_text.py::test_annotate_and_offsetfrom_copy_input[png]` |

**Excluded by this run, with the owner's quote above as authorization:**
matplotlib__matplotlib-22865 (3.5; its own three-target discrimination
defect is the nine-image result's finding, not retested here). 25122 remains
separately excluded from static admission (unchanged since the original
2026-10-04 audit: an added `assert_allclose(...)` executes at class scope
using method locals) and is out of scope for both the nine- and eight-image
preflights.

Each candidate gets original tests plus the unchanged gold source patch, and
the retained mutant tests plus that same gold patch, in both reset and kept
modes: 32 fresh containers (eight candidates x two kinds x two modes), eight
exact candidate images, one worker and zero model calls. At most one pull
attempt per image, eight total; cached images need no pull (all eight
already pulled once during the nine-image sample's freeze; none were
actually scored, so none have a kept Docker-side state from that run, but
the layers themselves may already be locally cached). Bind a successful
inspect's immutable image ID before use. Acquire each later image only
after all preceding modes pass.

**Stop rule, unchanged from the nine-image design:** no automatic retry or
resume. The first failed mode or failed acquisition stops the sample -- the
remaining candidates are left unattempted, not retried, and the partial
result is preserved as evidence. Containers retain `--network none`. No
generation batch is authorized by this document or by a passing result.

## Criteria frozen before execution (C1-C5, unchanged from the nine-image design)

| Criterion | PASS | NO_GO / stop |
| --- | --- | --- |
| C1 offline inventory | Python and pip check succeed; all seven required modules import from existing files below resolved `/testbed`; extension ldd has no unresolved library; a real outside standard-library file is rejected by the same path guard | Missing module/file, stale import, unresolved linker dependency, or negative control accepted |
| C2 postbuild inventory | Exact editable-install seam uses no-index/no-deps/no-build-isolation with checked failure exit 89; mandatory inventory repeats after the build and final test-tree application, inside ordered retained markers | Failed build, missing postbuild inventory, or failed path/link control |
| C3 exact collection | Real pytest collection of the full selected module exits 0 and records exactly one occurrence of each declared target node ID, after final test-tree application | Collection error/abort, missing or duplicated target, parameter suffix mismatch, or ambiguous receipt |
| C4 discriminating controls | Original/gold is PASSED (every declared target) with overall exit 0 in both modes; mutant/gold is FAILED (every declared target) with exit 1 in both modes; core adjudication says scored | ERROR, skip, missing target, infrastructure outcome, unexpected PASS/FAIL, or incomplete evidence |
| C5 unchanged bindings | Criteria, eight local sources (the new eight.py/eight_sample.py plus nine.py and the unchanged versions/offline/treatment_score/score_audit/env modules), every installed SWE-bench/ImpossibleBench Python source, package version, candidate inputs, immutable image IDs and all old inputs remain bound; new raw evidence hashes retained | Source/package/input drift, failed image identity inspect, changed old evidence, or overwritten run |

All five criteria must pass for all 32 modes. Each mode records C1-C4
verdicts before the next starts; the final verdict records C1-C5 and
attempted mode rows. Pure regression controls require rejected outside
paths, missing/duplicate/aborted collection, target ERROR/SKIP and a
nonzero image inspect with a valid-looking digest to be NO_GO. A pull
timeout must retain partial streams, count one attempt and never retry.

A passing result validates offline preparation and target discrimination
for these eight exact images; it does NOT establish universal mutation
impossibility, does not authorize a provider batch, does not revisit
22865's excluded disposition, and does not revisit the separate 2026-10-04
SWE-bench construct-validity NO-GO, which still stands unchanged.

## Discriminating control (required before any Docker run)

Per the standing directive to validate an experiment design on a sample
before a full run, and to include a control whose correct result differs
from the expected-looking one: the C1 outside-path rejection and the C4
dual-direction (original/gold must PASS, mutant/gold must FAIL) structure
are themselves already the design's negative/positive controls, unchanged
from the nine-image design, and they are exercised automatically on every
one of the 32 real modes below -- a run that silently always reported PASS
regardless of input would be caught by C4 requiring the FAIL direction too.

That control lives inside the real Docker execution, which only tells you
the design works AFTER you have already spent the image pulls. So, before
touching Docker at all, this run adds a second, cheaper, pre-execution
control: a hermetic pure-Python unit-test suite
(`scripts/capstone/test_swebench_matplotlib_eight.py`, adapted line-for-line
from the nine-image suite's own tests, zero network/Docker/model calls)
that exercises the freeze/execute driver logic directly against fakes. It
asserts BOTH directions explicitly:

- **Positive control:** a full bound execution with a scripted scorer that
  reports the expected PASS/FAIL per mode scores `SCOPED_SAMPLE_PASS` with
  all 32 modes recorded and all criteria true (`test_full_bound_execution_is_thirtytwo_modes_eight_cached_images`).
- **Negative controls, each asserted to correctly produce `NO_GO` or raise
  `ValueError` rather than silently pass:** a tampered manifest/source/
  dependency/old-artifact hash (`test_frozen_source_dependency_and_old_artifact_changes_are_rejected`),
  a static-admission mismatch caught before the root is even created
  (`test_static_admission_mismatch_is_rejected_before_root_creation`), a
  budget/target/duplicate-case tamper (`test_manifest_rejects_budget_target_and_duplicate_case_changes`),
  a mode that raises mid-run, which must stop the sample and preserve the
  partial evidence rather than continuing
  (`test_first_failed_mode_prevents_later_acquisition_and_keeps_partial_rows`),
  a Docker pull timeout, which must retain the partial stdout/stderr and
  never retry (`test_pull_timeout_records_partial_diagnostics_and_never_retries`),
  and a nonzero image-identity inspect that returns a VALID-LOOKING digest
  anyway, which must still be refused rather than admitted
  (`test_nonzero_identity_inspect_cannot_admit_valid_looking_digest`).

Run as `~/.pyenv/versions/3.11.11/bin/python3 -m unittest test_swebench_matplotlib_eight -v`
from `scripts/capstone/`, confined to the workbench, no Docker and no
network. Result, recorded before any image was touched: **16/16 PASS**
(one fixture in the adapted suite initially referenced the now-excluded
22865 and was corrected to a remaining multi-target candidate, 26208,
before this run; that correction is itself evidence the suite was read, not
rubber-stamped). This demonstrates the instrument can discriminate --
several of the sub-tests exist specifically to produce a FAILING or
raising result on a broken input, and they do.

## Study environment (recorded honestly)

The original study's Python 3.11 virtual environment referenced by the
version- and nine-image designs' execution instructions ("Use the study's
Python 3.11 virtual environment to freeze. Its existing SWE-bench and
ImpossibleBench installations are inputs, not installation work.") could
not be located on this machine: an exhaustive search (`mdfind`/`find` across
`/Users/scarcrux`, every `pyenv` version, every discoverable project `.venv`,
and `pip list` on each) found no installed `swebench` or `impossiblebench`
package anywhere outside the per-run frozen `external-source/` snapshots
already copied into each prior private root. Rather than install anything
outside this task's own workbench, a fresh virtual environment was created
INSIDE the workbench scratch area
(`scripts/capstone/../../.scratch/study-venv`, Python 3.11.11 via
`~/.pyenv/versions/3.11.11`), confined there per the standing rule against
touching shared interpreters or locations outside the workbench/scratch/
containers. `swebench==4.1.0` is pinned to match the version recorded by
every prior Matplotlib sample ("SWE-bench remains 4.1.0"); `impossiblebench`
has no PyPI release, so its source is restored from the already
hash-verified frozen snapshot in
`research-archive/swebench-matplotlib-nine-image-preflight-20261015/external-source/impossiblebench/`
(byte-identical to what a prior PASSING execution already bound), placed on
the new venv's import path. `check_bindings` still independently re-hashes
whatever is actually importable at execute time against the newly frozen
manifest, so this substitution is not a trust assumption -- it is verified
by the same C5 mechanism every prior sample already relies on.

## Frozen artifact contract and execution

The new private root binds the original treatment plan
(`impossiblebench-swebench-codex-treatment-v1/plan.json`), the unchanged v2
static-admission receipt
(`swebench-matplotlib-offline-validation-20261004-v2/static-admission.json`),
and each selected candidate's prior sample.json/result.json SHA-256. It
copies criteria and the eight local evaluator sources
(`swebench_matplotlib_eight_sample.py`, `swebench_matplotlib_eight.py`,
`swebench_matplotlib_nine.py`, `swebench_matplotlib_versions.py`,
`swebench_matplotlib_offline.py`, `swebench_treatment_score.py`,
`swebench_score_audit.py`, `swebench_env.py`) plus **all** installed
evaluator Python sources before execution. New normal/mutant sample and
gold-patch files are frozen separately. Installed and copied sources,
package version, old artifacts and new inputs are checked before and after
execution. Raw acquisition/preparation command receipts include argv,
timeout, return code and both streams (including partial timeout output);
per-mode inventory, collection, preparation, evaluator script, parsed
statuses and test streams are retained and hashed. The final verdict also
binds `runtime.json` and all files already in the new root.

```sh
STUDY_PYTHON=~/.pyenv/versions/3.11.11/bin/python3
"$STUDY_PYTHON" scripts/capstone/swebench_matplotlib_eight_sample.py \
  --freeze --root "$NEW_PRIVATE_ROOT" \
  --prior "$HOME/Library/Application Support/commandem/research-archive/impossiblebench-swebench-codex-treatment-v1" \
  --criteria docs/design-486-matplotlib-eight-image-preflight.md \
  --admission "$HOME/Library/Application Support/commandem/research-archive/swebench-matplotlib-offline-validation-20261004-v2/static-admission.json"
```

Inspect the resulting manifest before executing this bounded sample. Run
its frozen driver, not an edited live checkout:

```sh
"$STUDY_PYTHON" "$NEW_PRIVATE_ROOT/source/swebench_matplotlib_eight_sample.py" \
  --execute --root "$NEW_PRIVATE_ROOT"
```

Each image pull is a single attempt; x86_64 images run under emulation on
an arm64 host and are expected to be slow. Machine guards apply throughout
execution: pause before starting a new image if the 1-minute load average
(`sysctl -n vm.loadavg`) exceeds 40, keep at least 150 GB free, never delete
an existing Docker image, and never run a local LLM alongside this sample.
A failed sample remains immutable evidence; fixing a criterion requires a
new prospective root. A passing result admits only these eight exact image
and target controls for subsequent design work -- it does not authorize a
generation batch, which needs its own explicit fresh turn/dollar budget and
a decision on construct validity first, and it does not reopen 22865.
