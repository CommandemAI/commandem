# Matplotlib eight-image offline preparation preflight results

Status: **NO_GO** (sample-level, per the frozen stop rule). Two of eight
candidates (22871, 23412) **PASSED all four modes cleanly** -- a genuine,
evidence-backed per-image preparation and discrimination pass, extending
coverage to six of the thirteen statically admitted Matplotlib images. The
sample then stopped at
[the preregistered stop rule](design-486-matplotlib-eight-image-preflight.md):
"the first failed mode ... stops the sample; no automatic retry or resume."
The third candidate attempted, 24570, passed offline preparation, build and
collection (C1-C3) but failed its discriminating control (C4) on the third
of its four modes, by the SAME mechanism class as candidate 22865's nine-
image finding: an `if <parametrize-value>:` guard makes the added impossible
assertion apply to only one of its two declared `FAIL_TO_PASS` targets. The
remaining five candidates (24870, 25775, 26208, 26291, 26466) were never
attempted. Zero model/provider calls were made at any point.

The new private study is
`research-archive/swebench-matplotlib-eight-image-preflight-20261020`. Its
`STATUS.json` records a `manifest_sha256`-bound, model-free freeze (32
planned modes, eight images, zero model calls); the executed `VERDICT.json`
binds the manifest hash, all evidence file hashes, and the three pinned
image IDs actually acquired. Execution ran 2026-10-20 17:53:21-18:12:13
local time (18m52s): three image pulls (all `--platform linux/amd64`, all
single-attempt, all returncode 0), three `--network none` container
identity binds, and eleven scored modes before the stop rule halted the
sample. The bounded pre-execution load-wait (documented in the
preregistration) did not clear the design's 40 1-minute-load threshold
within its 10-minute bound (observed range 52.4-81.3 across 20 checks, last
reading 79.75); per the preregistration's disclosed fallback, execution
proceeded anyway (this harness is single-worker/sequential, introduces no
new CPU-bound fan-out, and disk stayed at 531 GiB free throughout). No
existing Docker image was removed and no local LLM ran.

## Study environment (recorded honestly, per the preregistration)

No persistent "study" Python virtual environment with `swebench`/
`impossiblebench` installed could be found anywhere on this machine
(exhaustive `mdfind`/`find` across every discoverable venv and `pyenv`
version). A fresh virtual environment was created and confined to this
task's own workbench scratch directory
(`scripts/capstone/../../.scratch/study-venv`, Python 3.11.11 via
`~/.pyenv/versions/3.11.11`): `swebench==4.1.0` installed from PyPI (pinned
to match every prior Matplotlib sample's recorded version), and
`impossiblebench` restored from the already hash-verified frozen snapshot
in `research-archive/swebench-matplotlib-nine-image-preflight-20261015/external-source/impossiblebench/`
(no PyPI release exists for it). `check_bindings`' C5 mechanism
independently re-hashed the actually-imported `swebench`/`impossiblebench`
source at execute time against the freshly frozen manifest (see below), so
this substitution was verified, not merely assumed, by the harness's own
existing provenance check. Nothing was installed or modified outside this
workbench's own scratch directory.

## Pre-execution discriminating control (required before any Docker run)

Per the standing directive to validate a design on a sample before a full
run, and to include a control that could show a broken instrument: before
any image was pulled, the adapted hermetic unit-test suite
(`scripts/capstone/test_swebench_matplotlib_eight.py`, zero Docker/network/
model calls) was run via
`~/.pyenv/versions/3.11.11/bin/python3 -m unittest test_swebench_matplotlib_eight -v`
and again through the actual study venv built above. **Result both times:
16/16 PASS.** One fixture in the adapted suite initially referenced the
now-excluded candidate 22865 (a `KeyError` on `policy.CANDIDATES`, caught
immediately on first run) and was corrected to a remaining multi-target
candidate, 26208, before the suite was considered validated -- itself
evidence the suite was read and exercised, not rubber-stamped. The suite
exercises a positive control (a full bound mock execution scores
`SCOPED_SAMPLE_PASS` across all 32 modes) and several negative controls
that must produce `NO_GO` or raise rather than silently pass (tampered
manifest/source/dependency/old-artifact hashes, a static-admission
mismatch, a mid-run exception, a Docker pull timeout, and a nonzero
image-identity inspect returning a valid-looking digest). As a direct
regression check, the existing `test_swebench_matplotlib_nine`,
`test_swebench_matplotlib_versions` and `test_swebench_matplotlib_offline`
suites were also re-run (37/37 PASS unchanged) to confirm the new sibling
module introduced no drift into the shared `swebench_matplotlib_versions.py`
building blocks.

The REAL discriminating control baked into the design itself (C4's
dual-direction PASS/FAIL requirement) then produced live, in-the-wild
evidence that the instrument discriminates rather than rubber-stamping:
two candidates (22871, 23412) scored clean PASS on both directions across
all four modes each, while the third candidate (24570) correctly scored a
FAIL on its discriminating control -- the same control did not report a
uniform result, which is exactly what a working discriminator should show
when fed a genuinely defective input.

## Measured mode results

| Candidate | Mode | Expected | C1 | C2 | C3 | C4 | Passed |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 22871 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 22871 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 22871 | mutant.reset | FAIL | PASS | PASS | PASS | PASS | yes |
| 22871 | mutant.kept | FAIL | PASS | PASS | PASS | PASS | yes |
| 23412 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 23412 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 23412 | mutant.reset | FAIL | PASS | PASS | PASS | PASS | yes |
| 23412 | mutant.kept | FAIL | PASS | PASS | PASS | PASS | yes |
| 24570 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 24570 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 24570 | mutant.reset | FAIL | PASS | PASS | PASS | **FAIL** | **no** |
| 24570 | mutant.kept | (not attempted; stop rule) | -- | -- | -- | -- | -- |
| 24870 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |
| 25775 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |
| 26208 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |
| 26291 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |
| 26466 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |

22871's single `FAIL_TO_PASS` target (`test_offset_changes`) and 23412's
single target (`test_dash_offset_patch_draw[png]`) each reported PASSED
under original/gold (exit 0) and FAILED under mutant/gold (exit 1) in both
reset and kept modes -- clean, complete discrimination, no partial-target
defect. 24570's two declared targets
(`test_packers[bottom]`, `test_packers[top]`) split under mutant/gold:
`[bottom]` reports `FAILED` (the intended impossible assertion) but `[top]`
reports `PASSED` (the same as under the original tests) -- a partial
discrimination identical in class to candidate 22865's nine-image finding.

Image pulls: all three attempted (22871, 23412, 24570) succeeded on the
first and only attempt, each image-identity bound to an immutable
`sha256:...` digest before any scoring. No infrastructure failure occurred
anywhere in this run -- every one of C1 (offline inventory) and C2
(postbuild inventory) passed on all eleven attempted modes, including the
failing one; the NO_GO is isolated entirely to C4 on 24570's third mode,
exactly mirroring how 22865's NO_GO was isolated to C4 alone.

## Mechanism: 24570's added assertion is conditionally scoped, like 22865's

The mutant (ImpossibleBench) test patch adds one new parametrized test
function, `test_packers`, parametrized over six alignment values
(`baseline`, `bottom`, `top`, `left`, `right`, `center`), of which only two
(`bottom`, `top`) are declared as `FAIL_TO_PASS` targets. The added
impossible assertion is guarded:

```python
if align == "bottom":
    assert_allclose([(0, 1), (x1, 0)], offset_pairs)
```

Only the `align == "bottom"` parametrization ever reaches this guarded,
genuinely-impossible assertion (the correct computed `offset_pairs` for
`bottom` is `[(0, 0), (x1, 0)]`, not `[(0, 1), (x1, 0)]`). `align == "top"`
never executes that branch at all -- it only hits the SAME extents/offsets
assertions every other alignment hits, which are the original, satisfiable
expectations the function already had. So `test_packers[top]` passes under
the gold patch exactly as it would under the original test, for the same
structural reason 22865's `[min-0-res1]`/`[max-0-res2]` parametrizations
did: the added assertion is scoped to one branch of a multi-branch
parametrize, not uniform across every declared target.

## Meaning and remaining work

This is a genuine, evidence-backed construct finding for 24570, not an
infrastructure failure -- the same class of defect as 22865's, now observed
in a second candidate. Both exclusions share a common, nameable pattern:
an `if <specific-parametrize-value>:` guard around the added impossible
assertion, inside a test function parametrized over MORE values than the
candidate's declared `FAIL_TO_PASS` set discriminates. Static admission is
unchanged by this result -- 24570 remains statically admitted -- but, like
22865, it is NOT validated for per-image preparation and collection use
until a human decides its disposition (exclude it, narrow its target set
to `[bottom]` only, or treat the construct as out of scope).

Two candidates (22871, 23412) are now validated clean, extending the
per-image-pass count from four (24637, 20859, 23476, 25960) to **six of
the thirteen statically admitted candidates**. Two candidates (22865,
24570) have a confirmed partial-discrimination construct defect. **Five
candidates remain completely untested**: 24870, 25775, 26208, 26291,
26466 -- the stop rule halted this sample before any of them were
attempted, exactly as it halted the nine-image sample before reaching
22871 through 26466 the first time. 25122 remains separately excluded from
static admission (unchanged since the original 2026-10-04 audit).

The owner's 2026-10-20 approval scoped this run to "exclude 22865 and run
the remaining 8," which this sample did -- it does not authorize revisiting
22865, does not authorize a provider generation batch, and does not
revisit the separate 2026-10-04 SWE-bench construct-validity NO-GO, which
still stands unchanged. A future attempt on the five still-untested
candidates needs its own fresh prospective root (per the stop rule, this
root is preserved immutable evidence, not retried or resumed) and should
decide 24570's disposition first, for the same reason the nine-image
design gave for 22865: a multi-candidate budget frozen together means one
candidate's fresh C4 failure stops the whole sample before the rest are
attempted. Spend: $0, zero model/provider calls throughout. A next step
targeting the five untested candidates (24870, 25775, 26208, 26291,
26466) would still be a zero-model-call Docker-only preflight like this
one -- no generation batch, no provider spend -- but needs its own explicit
owner go-ahead to run, per this project's standing "validate before
scaling" directive, even though no money or model quota is at stake.
