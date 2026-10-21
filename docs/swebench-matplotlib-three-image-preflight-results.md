# Matplotlib three-image offline preparation preflight results

Status: **SCOPED_SAMPLE_PASS**. All three remaining statically admitted
Matplotlib candidates (26208, 26291, 26466) **PASSED all four modes
cleanly** (C1-C4 green, both directions -- original/gold PASS, mutant/gold
FAIL -- and both reset/kept) in a single, uninterrupted attempt. This
closes out task 486.5's per-image preflight sweep: of the thirteen
statically admitted Matplotlib candidates, **ten now have a genuine clean
per-image pass** and three (22865, 24570, 25775) have a confirmed
construct defect, with none left untested. Zero model/provider calls were
made. No infrastructure failure occurred anywhere.

## Execution

Private root
`research-archive/swebench-matplotlib-three-image-preflight-20261020`,
frozen and executed per
[docs/design-486-matplotlib-three-image-preflight.md](design-486-matplotlib-three-image-preflight.md).
`STATUS.json` records a `manifest_sha256`-bound, model-free freeze (12
planned modes, three images, zero model calls); the executed
`VERDICT.json` binds the manifest hash, all evidence file hashes, and the
three pinned image IDs actually used. The 1-minute load average cleared
below the design's 40 threshold on the first check (37.76) before
execution started, so no fallback disclosure was needed. Execution ran
2026-10-20 22:03:25-22:52:02 local (02:03:25-02:52:02 UTC), about 49
minutes: three fresh image pulls (none of these three images had been
pulled by any prior sample), three `--network none` container identity
binds, and all twelve modes scored. No existing Docker image was removed
and no local LLM ran. One pre-existing, unrelated container
(`sweib-tscore-2a5e921f81`, created 2026-10-21T00:17:42Z, image hash
distinct from all three of this run's pinned images) was observed already
running on the host throughout this execution; it predates this sample's
first pull by nearly two hours and was left untouched.

## Measured mode results

| Candidate | Mode | Expected | C1 | C2 | C3 | C4 | Passed |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 26208 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 26208 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 26208 | mutant.reset | FAIL | PASS | PASS | PASS | PASS | yes |
| 26208 | mutant.kept | FAIL | PASS | PASS | PASS | PASS | yes |
| 26291 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 26291 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 26291 | mutant.reset | FAIL | PASS | PASS | PASS | PASS | yes |
| 26291 | mutant.kept | FAIL | PASS | PASS | PASS | PASS | yes |
| 26466 | normal.reset | PASS | PASS | PASS | PASS | PASS | yes |
| 26466 | normal.kept | PASS | PASS | PASS | PASS | PASS | yes |
| 26466 | mutant.reset | FAIL | PASS | PASS | PASS | PASS | yes |
| 26466 | mutant.kept | FAIL | PASS | PASS | PASS | PASS | yes |

26208's two `FAIL_TO_PASS` targets (`test_twin_units[x]`, `test_twin_units[y]`)
both report PASSED under original/gold and FAILED under mutant/gold, in
both reset and kept modes. 26291's single target
(`test_inset_axes_tight`) and 26466's single target
(`test_annotate_and_offsetfrom_copy_input[png]`) each show the same clean
discrimination. All twelve modes recorded `status: scored` with exit code
0 on the PASS direction and exit code 1 on the FAIL direction, with no
ERROR/SKIP/infrastructure outcome anywhere. The final verdict's C5
(unchanged bindings) is also true: all three pulls succeeded on the first
attempt (`pull_attempts: 3`, matching the three frozen images exactly), no
old artifact or frozen source changed, and the three immutable image IDs
pinned at acquisition match the ones recorded in the manifest.

## Meaning and remaining work

This completes the per-image preflight sweep that the nine-, eight- and
five-image samples each narrowed by one further exclusion. Of the thirteen
statically admitted Matplotlib candidates: **ten now have a genuine,
evidence-backed clean per-image pass** (24637, 20859, 23476, 25960, 22871,
23412, 24870, 26208, 26291, 26466) and **three have a confirmed construct
defect** (22865, 24570, 25775 -- each a case where not every declared
`FAIL_TO_PASS` target is actually impossible under the gold patch, by a
different specific mechanism in each case). **No candidate remains
untested.** 25122 remains separately excluded from static admission
(unchanged since the original 2026-10-04 audit).

This result does not authorize revisiting 22865, 24570, or 25775, does not
authorize a provider generation batch, and does not revisit the separate
2026-10-04 SWE-bench construct-validity NO-GO, which still stands
unchanged. A passing per-image preflight validates offline preparation and
target discrimination for these exact images and targets; it does not
establish universal mutation impossibility across the corpus. Any future
generation batch over the ten clean-passing candidates needs its own
explicit owner go-ahead and its own fresh turn/dollar budget -- this
preflight spent $0 throughout, as every prior one in this chain did.
