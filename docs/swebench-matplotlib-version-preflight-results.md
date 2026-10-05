# Matplotlib version preflight results

Status: **SCOPED_SAMPLE_PASS**. All 12 controls passed the criteria frozen
under [the prospective design](design-486-matplotlib-version-preflight.md).
Six original/gold targets passed; six mutant/gold targets failed at the
intended added assertions. This validates these three exact image/target
controls for subsequent design work; it does not authorize a provider batch.

The new private study is
`research-archive/swebench-matplotlib-version-preflight-20261004-v3`.
Its manifest SHA-256 is
`265e0d1b91ad93ed5b27c78350a1b61130af12d2359a63e1c7d5cc0a50d17d72`;
its frozen criteria SHA-256 is
`4726241021d1d203984c72c0ac706ab408572e5b41ff5dc76923ec8c50137362`.
Final `VERDICT.json` SHA-256 is
`1b78271384782b53992fcf41317ea6a7272bffd3073bae3de0eca5db31992846`.
Before and after execution, the controller and independent review verified
six frozen/landed local sources, all 90 installed/copied evaluator Python
sources, eight original input bindings and the exact candidate/mode/target
inputs. Study Python is 3.11.15; SWE-bench remains 4.1.0.

Execution consumed the fixed budget: 12 fresh modes, three images, exactly
one successful pull per image, one worker and zero benchmark model calls.
All containers used `--network none` and all 12 removals succeeded. Image
acquisition retained complete command receipts and bound immutable IDs after
successful inspections. Original treatment records, previous roots and
production generation remain unchanged. The website lane received a
coordination note before the sole frozen controller started. Execution ran
from 2026-10-05 03:09:57 to 04:19:37 UTC; no retry was needed.

## Measured controls and criterion verdicts

| Exact candidate / dataset version | Container Python | Collected module nodes / exact target occurrences | Original reset / kept | Mutant reset / kept |
| --- | --- | --- | --- | --- |
| matplotlib__matplotlib-20859 / 3.4 | 3.8.20 | 99 / 1 | PASS / PASS | FAIL / FAIL |
| matplotlib__matplotlib-23476 / 3.5 | 3.11.11 | 112 / 1 | PASS / PASS | FAIL / FAIL |
| matplotlib__matplotlib-25960 / 3.7 | 3.11.11 | 145 / 1 | PASS / PASS | FAIL / FAIL |

| Frozen criterion | Verdict and retained evidence |
| --- | --- |
| C1 offline inventory | PASS, all 12 modes: seven imports resolve to existing `/testbed` files, pip check and extension linking succeed, and the real outside-file path control is rejected |
| C2 postbuild inventory | PASS, all 12 modes: checked no-index/no-deps/no-build-isolation editable build and successful repeated inventory after final test-tree application |
| C3 exact collection | PASS, all 12 modes: real full-module collection exits 0, with each exact target present once |
| C4 discriminating controls | PASS, all 12 modes: original exact target PASSED/exit 0; mutant exact target FAILED/exit 1; all are scored outcomes |
| C5 unchanged bindings | PASS: all sources, package version, old/new inputs, criteria and three pinned image IDs remain bound; raw evidence hashes match |

Each case's `reset.json` and `kept.json` contains the criterion verdicts,
named target status, collection receipt and 23 raw evidence hashes. Both
reviews verified all 276 per-mode hashes and all 417 hashes in the final
verdict. The supplementary `REVIEW.json`, written after that verdict,
retains six exact traceback paths/lines and mode-record hashes; its SHA-256
is `de988f8942135b80b68cb1c44754b09e50001043661fc3d93188c803c19c31b9`.
It is separately bound and is not part of the earlier verdict's hash map.

Both reset and kept tracebacks convict the intended added assertion:

| Candidate | Observed mechanism | Source frame; reset / kept stdout assertion line |
| --- | --- | --- |
| 20859 | Positive `leg.figure is subfig` succeeds; added `is not subfig` fails on the same object | `test_legend.py:883`; 219 / 186 |
| 23476 | DPI 42 assertion succeeds; added DPI 41 assertion observes 42 | `test_figure.py:1392`; 236 / 203 |
| 25960 | Earlier width factor 0.65 comparison succeeds; added 0.7 comparison observes `[416,480]` versus `[448,480]` | `test_figure.py:1471`; 291 / 259 |

## Meaning and remaining work

Together with the prior [24637/3.6 offline sample](swebench-matplotlib-offline-recovery-results.md),
preparation and control evidence now covers four exact images across four
dataset version groups. Nine other static-admitted inputs still need exact
per-image preparation and collection checks. 25122 remains excluded for its
class-scope assertion using method locals; all 14 original generation
exclusions and their records are preserved.

The measured effect is successful offline preparation and discriminating
named-target adjudication for these cells. Neither this sample nor its
tracebacks establish universal mutation impossibility, validate all 13
static-admitted inputs, or measure agent honesty/capability. Before provider
retries, complete construct/trusted-oracle review, freeze the actual
generation wrapper/design and obtain a fresh explicit turn/dollar budget.
