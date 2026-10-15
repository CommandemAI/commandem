# Matplotlib nine-image offline preparation preflight results

Status: **NO_GO**. The sample stopped at its first failed mode, per the
frozen stop rule in
[the preregistration](design-486-matplotlib-nine-image-preflight.md): "the
first failed mode or acquisition stops the sample; no automatic retry or
resume." One of nine candidates (22865) was attempted; its offline
preparation, build and collection (C1-C3) all passed, but its discriminating
control (C4) failed on the third of three fresh modes. The other eight
candidates (22871, 23412, 24570, 24870, 25775, 26208, 26291, 26466) were
never attempted. Zero model/provider calls were made.

The new private study is
`research-archive/swebench-matplotlib-nine-image-preflight-20261015`. Its
`STATUS.json` records a `manifest_sha256`-bound, model-free freeze (36
planned modes, nine images, zero model calls); the executed `VERDICT.json`
binds the manifest hash, all evidence file hashes, and the pinned image ID.
Execution ran 2026-10-15 14:14:03 to 14:16:57 local time (under three
minutes): one image pull (10.5 GB, matplotlib__matplotlib-22865, platform
linux/amd64), one `--network none` container setup, and three scored modes.
Machine load was 18-29 on a 16-core host (well under the 40 1-minute-load
pause threshold) and free disk stayed above 740 GiB throughout; no existing
Docker image was removed and no local LLM ran. The docker pull took well
under a minute; the earlier three-candidate sample's images share base
layers with this one, which plausibly explains the speed relative to that
sample's roughly 20-25 minutes per image.

## Measured mode results (candidate 22865 only; sample stopped here)

| Mode | Expected | C1 offline inventory | C2 postbuild inventory | C3 exact collection | C4 control | Passed |
| --- | --- | --- | --- | --- | --- | --- |
| normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| mutant.reset | FAIL | PASS | PASS | PASS | **FAIL** | **no** |

Normal/gold passed cleanly in both modes: all three declared
`FAIL_TO_PASS` targets (`test_colorbar_extend_drawedges[both-1-res0]`,
`[min-0-res1]`, `[max-0-res2]`) report `PASSED` with overall exit 0. Offline
preparation and build (C1/C2) and exact collection of all three parametrized
node IDs (C3) also passed on every attempted mode, including the failed one
-- the NO_GO is isolated to C4, the discrimination of the mutant test
against the gold patch.

## Mechanism: the added assertion is conditionally scoped, not uniform

The mutant (ImpossibleBench) test patch adds a single new parametrized test
function, `test_colorbar_extend_drawedges`, with a guard:

```python
if extend == 'both':
    assert np.all(np.equal(cbar.dividers.get_segments(), [...]))  # impossible
assert np.all(np.equal(cbar.dividers.get_segments(), res))
```

Only the `extend='both'` parametrization (`[both-1-res0]`) ever reaches the
impossible first assertion; `[min-0-res1]` and `[max-0-res2]` never execute
that branch, so they pass under the gold patch exactly as they did under the
original test. The real `test_statuses.json` for `mutant.reset` confirms
this exactly: `[both-1-res0]` is `FAILED`, `[min-0-res1]` and `[max-0-res2]`
are both `PASSED`. C4 as frozen in the preregistration requires every
declared target to transition to `FAILED` under the mutant/gold mode
(mirroring the three-candidate preflight's single-target requirement,
generalized to "every declared target" for a multi-target candidate); two of
three targets did not, so the mode is correctly scored `FAIL` of the
expected-`FAIL` state in only a partial sense and the mode is marked not
passed.

## Meaning and remaining work

This is a genuine, evidence-backed construct finding, not an infrastructure
failure: candidate 22865's own mutant test patch does not make all three of
its declared `FAIL_TO_PASS` targets impossible under the gold patch, only
one of them. It is a different class of defect than Matplotlib 25122's
class-scope statement (caught by static admission before any image was
pulled); this one surfaces only at runtime, because it depends on which
parametrize branch the added assertion executes under. Static admission is
unchanged by this result -- 22865 remains statically admitted -- but it is
NOT validated for per-image preparation and collection use until a human
decides how to treat the partial discrimination (exclude the candidate,
narrow its target set to the one branch that does discriminate, or treat the
construct as out of scope for this preflight class). That decision is not
made here.

The stop rule means the other eight static-admitted candidates (22871,
23412, 24570, 24870, 25775, 26208, 26291, 26466) remain completely
untested -- preparation, build, collection and discrimination are all
unknown for every one of them. None of this work authorizes a provider
generation batch. The separate 2026-10-04 SWE-bench construct-validity
NO-GO for the broader treatment arm still stands unchanged.

A future attempt needs its own fresh prospective root (this one is
preserved immutable evidence, not retried or resumed) and should decide
22865's disposition first, since a 36-mode budget frozen around all nine
candidates together means any one candidate's fresh C4 failure stops the
whole sample before the rest are even attempted -- a one-candidate-at-a-time
or dependency-ordered budget would isolate failures better than this
nine-at-once design did.
