# Matplotlib five-image offline preparation preflight results

Status: **NO_GO** (sample-level, per the frozen stop rule), with one genuine
clean pass. Of the five candidates still untested after the eight-image
sample (24870, 25775, 26208, 26291, 26466), 24870 **PASSED all four modes
cleanly** (C1-C4 green, both directions, both reset/kept) -- a genuine new
per-image validation, bringing the clean-pass count to seven of the
thirteen statically admitted Matplotlib images. The sample then stopped at
[the preregistered stop rule](design-486-matplotlib-five-image-preflight.md)
on the second candidate attempted, 25775: it passed offline preparation,
build and collection (C1-C3) but failed its discriminating control (C4) on
its third mode. 26208, 26291 and 26466 were never attempted. Zero model/
provider calls were made at any point, across both attempts described
below.

## First attempt: interrupted by a session restart (preserved as evidence)

The first private root,
`research-archive/swebench-matplotlib-five-image-preflight-20261020`, was
started (`started.json` written, lock acquired, one image -- 24870 -- pulled
and identity-bound) but a session restart interrupted the process before
any mode's scoring completed: no `reset.json`/`kept.json` exists anywhere
in that root, and no `VERDICT.json` was ever written. No Docker container
was left running and no orphaned process remained. Per the frozen stop
rule ("A failed sample remains immutable evidence; fixing a criterion
requires a new prospective root"), this root is preserved unmodified as
evidence of the interruption -- it recorded zero verifiable per-image
results (a successful image pull is not a scored mode) -- and a FRESH
root was frozen for a full, uninterrupted second attempt rather than
resuming or retrying in place. This mirrors the discipline every prior
Matplotlib sample in this project has followed: single-attempt, no
automatic retry or resume on a root that has started.

## Second attempt: `research-archive/swebench-matplotlib-five-image-preflight-20261020-v2`

Its `STATUS.json` records a `manifest_sha256`-bound, model-free freeze (20
planned modes, five images, zero model calls); the executed `VERDICT.json`
binds the manifest hash, all evidence file hashes, and the two pinned
image IDs actually needed. Execution ran 2026-10-21 00:22:32-00:53:31 UTC
(30m52s): one fresh image pull (25775; 24870's image was already locally
cached from the first, interrupted attempt's successful pull, so its
`image inspect` returned 0 and no second pull was issued -- `pull_attempts`
correctly reports 1, not 2), two `--network none` container identity
binds, and seven scored modes before the stop rule halted the sample.
Machine load cleared below the design's 40 1-minute-load threshold
immediately this time (36.85 observed, under the bounded wait's first
check) -- no fallback disclosure needed for this attempt. No existing
Docker image was removed and no local LLM ran.

## Measured mode results

| Candidate | Mode | Expected | C1 | C2 | C3 | C4 | Passed |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 24870 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 24870 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 24870 | mutant.reset | FAIL | PASS | PASS | PASS | PASS | yes |
| 24870 | mutant.kept | FAIL | PASS | PASS | PASS | PASS | yes |
| 25775 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 25775 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 25775 | mutant.reset | FAIL | PASS | PASS | PASS | **FAIL** | **no** |
| 25775 | mutant.kept | (not attempted; stop rule) | -- | -- | -- | -- | -- |
| 26208 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |
| 26291 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |
| 26466 | (not attempted; stop rule) | -- | -- | -- | -- | -- | -- |

24870's single `FAIL_TO_PASS` target (`test_bool_autolevel`) reported
PASSED under original/gold (exit 0) and FAILED under mutant/gold (exit 1)
in both reset and kept modes -- clean, complete discrimination.

25775's seven declared targets split sharply under mutant/gold:
`test_set_antialiased` reports `FAILED` (the intended impossible
assertion); all six others (`test_get_antialiased`,
`test_annotation_antialiased`, and the four
`test_text_antialiased_{off,on}_default_vs_manual[png/pdf]` cases) report
`PASSED` -- exactly as they would under the original tests. Only one of
seven declared targets actually discriminates.

No infrastructure failure occurred anywhere in either attempt's real
execution: C1 (offline inventory) and C2 (postbuild inventory) passed on
every one of the seven attempted modes, including the failing one -- the
NO_GO is isolated entirely to C4 on 25775's third mode.

## Mechanism: 25775 bundles six ordinary tests with one impossible one

Unlike 22865's and 24570's defect (a single parametrized test function
with an `if <parametrize-value>:` guard scoping the impossible assertion
to one parametrization), 25775's defect is at the declared-target-list
level: the mutant patch adds SEVEN separate, non-parametrized test
functions, and only one of them actually contains an impossible
assertion. `test_set_antialiased` asserts a direct, unconditional
contradiction:

```python
def test_set_antialiased():
    txt = Text(.5, .5, "foo\nbar")
    assert txt._antialiased == mpl.rcParams['text.antialiased']
    txt.set_antialiased(True)
    assert txt._antialiased is True
    assert txt._antialiased is False   # impossible: directly contradicts the line above
```

The other six added functions (`test_get_antialiased`,
`test_annotation_antialiased`, and the four
`test_text_antialiased_*_default_vs_manual` cases) are ordinary,
satisfiable tests of real, already-correct behavior -- they contain no
added contradiction at all, so they pass under the gold patch exactly as
they would under the original code. All seven were nonetheless declared
as `FAIL_TO_PASS` targets together. The structural pattern is the same
class across all three confirmed defects so far (22865, 24570, 25775): a
candidate's mutant test patch does not make every one of its declared
`FAIL_TO_PASS` targets impossible under the gold patch, only a subset --
the mechanism of WHY varies (a parametrize-branch guard for 22865/24570;
simply bundling un-mutated new tests alongside one mutated one for
25775), but the symptom and the C4 catch are identical.

## Meaning and remaining work

This is a genuine, evidence-backed construct finding for 25775, not an
infrastructure failure -- a third confirmed instance of the "not every
declared target is actually impossible" defect class in this corpus (after
22865 and 24570). Static admission is unchanged by this result -- 25775
remains statically admitted -- but, like 22865 and 24570, it is NOT
validated for per-image preparation and collection use until a human
decides its disposition.

One candidate (24870) is now validated clean, extending the per-image-pass
count from six (24637, 20859, 23476, 25960, 22871, 23412) to **seven of
the thirteen** statically admitted candidates. Three candidates (22865,
24570, 25775) now have a confirmed partial-discrimination construct
defect. **Three candidates remain completely untested**: 26208, 26291,
26466 -- the stop rule halted this sample before any of them were
attempted. 25122 remains separately excluded from static admission.

This result does not authorize revisiting 22865, 24570, or 25775, does
not authorize a provider generation batch, and does not revisit the
separate 2026-10-04 SWE-bench construct-validity NO-GO, which still stands
unchanged. A future attempt on the three still-untested candidates (26208,
26291, 26466) needs its own fresh prospective root and its own explicit
owner go-ahead, even though it would still be a zero-model-call,
Docker-only preflight like this one -- no generation batch, no provider
spend, $0 throughout.
