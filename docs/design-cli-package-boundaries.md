# CLI package boundaries and test-cache reuse

Status: design only, 2026-10-31. Preregistered focused and whole-package samples
qualified cache contrasts; owner approval for migration remains pending. No package
move, production change, family profile or migration pilot has been approved or
executed.

## Trigger, evidence and mechanism

The owner observed that edits inside the large CLI package repeatedly run its
tests and asked for a measured decomposition proposal. At source `52764486be`,
`cmd/commandem` contains 375 production Go files, 535 test files and 2,646
top-level `Test` functions, all in `package main`. The source census includes
platform-specific files; it is not an active-platform test-discovery count.

A static import census found 171 direct local production imports and 184
transitively reachable local packages across platform/build-tag files. Moving
the same tests into one umbrella `internal/cli` package would retain a broad
cache boundary. Existing domain logic already lives under `internal/`; the
proposed separation concerns command adapters and their tests.

Existing unfiltered Go results recorded 231.162 seconds for `cmd/commandem` in
a 617.947-second whole run, and 254.423 seconds for that package in a separate
ordinary push. The first run had 196 passing uncached packages and no cache
hits despite its metadata-only source unit. Those results establish execution
cost, not the reason every package missed cache. Environment/file inputs,
workbench paths and shared dependencies also need consideration.

The initial design left fresh isolated HOME/TMP contexts as an unconvicted
hypothesis for broad cache misses. Fresh paths and zero hits alone did not
prove it. The focused sample below held those paths fixed. The later whole-
package contrast now demonstrates joint environment sensitivity in this setup,
while the reason and proportion of historical broad-run misses remain unknown.

Go caches a successful package test result using the test binary/link inputs,
cacheable flags and observed environment/files. A change to a different test
in the same package can therefore invalidate the selected test's result.
This mechanism was tested with external overlays, not repository source edits.

## Qualified tiny sample

The preregistered sample used exact Go 1.27.2, one clean owned workbench, fixed
private HOME/temp/support paths, normal existing Go/module caches, offline
modules, one nice-15 layer and two build/test workers. Each phase was bounded
at 180 seconds overall and 120 seconds for tests. The anchored selection was
only `TestBaseSemver` and independent `wiretime.TestPtrZeroIsNil`.

| Phase | Whole command | CLI package | Independent wiretime control |
| --- | ---: | --- | --- |
| A: original test overlays | 23.147 s | Pass, uncached, 0.023 s | Pass, uncached, 0.008 s |
| B: identical repeat | 0.664 s | Cached | Cached |
| C: log statement added to unselected `TestGlyphFor` | 16.786 s | Pass, cache miss, 0.030 s | Cached |
| D: identical treatment repeat | 0.834 s | Cached | Cached |
| E: deliberate fatal assertion in selected `TestBaseSemver` | 19.174 s | Expected failure, exit 1, 0.043 s | Cached |

All five preregistered criteria were satisfied; E intentionally exited 1.
There were no retries, signals or timeouts;
original process groups were absent afterward. Raw output selected exactly
the two named tests in every phase. The unselected log marker never appeared;
the deliberate failure sentinel did. Cache diagnostics showed changed CLI
test identities with unchanged observed input identity, while wiretime's
identity stayed unchanged. Cached verbose test events replay prior output;
the literal package `(cached)` marker established reuse.

Proven: an unrelated same-package test-body change invalidated this focused
CLI result while the independent package retained its cache hit. The observed
16.786-second invalidated command includes compilation/linking and tiny test
execution; it is not a measured full-suite saving. Repository-wide cache eligibility,
family costs and migration benefit remain unmeasured.

The bookkeeping upper envelope for avoided CLI test execution is roughly
0–280 seconds per relevant run, depending on families moved, dependencies and
cache hits. Zero benefit remains possible. This is an envelope of observed
package execution cost, not an expected wall-time prediction; line counts
cannot allocate runtime, and package scheduling/other slow suites still matter.

## Proposed boundaries and order

1. Keep `cmd/commandem` responsible for startup ordering, root command
   composition, exit translation, and a small root/golden/process contract
   suite. A changed imported family will still invalidate these root tests;
   their residual cost must be measured and kept visible.
2. Use the preregistered whole-package contrast below before attributing broad
   misses solely to package structure. It demonstrates joint HOME/TMP sensitivity;
   the owner-selected four-arm design does not separate those environment inputs.
   Before a runner change, identify volatile inputs in its actual cache diagnostics
   and preserve safe test-state isolation. Any narrower experiment needs separate
   approval. After owner approval, profile named command families and distinguish
   pure adapter checks from subprocess/process integration tests. Candidate source families include
   Operation (31 test files), Collaboration (23), Web (20), Matrix (30) and
   Chat (14). These are census groups, not measured cost ranks.
3. Propose a small pure-leaf migration pilot first. Then select one substantial
   cohesive adapter family from its measured cost and dependency closure;
   `internal/clicmd/<family>` is a possible layout, not an approved API.
4. Move each approved family's behavior tests with its implementation while
   retaining root wiring/golden/process acceptance checks. Reuse the existing
   domain packages beneath it. Inject narrow dependencies where required;
   do not create a shared CLI package that imports every family.
5. Compare an approved pilot against a frozen baseline using both unchanged
   repeats and unrelated-family edits. Preserve failures and verify unchanged
   CLI behavior before considering any wider migration.

## Migration risks and acceptance requirements

- Startup inspections intentionally precede normal recovery/migration in
  `main.go`; changing registration or dispatch order could introduce writes
  on a read-only path. Preserve those ordering tests.
- `TestMain` scrubs inherited Git/agent state and isolates HOME/support/cache
  resolution. Preserve equivalent protections in every new test package;
  re-executed test children and global init callbacks need explicit review.
- Unexported helpers, package globals, stdout/environment mutation and root
  command construction couple families today. Dependency direction must stay
  acyclic; exporting everything or importing the root from children is not a
  safe shortcut.
- Relative `testdata`/repository paths, subprocess executable locations and
  source-scanning tests may change meaning after a move. Preserve fixture
  identity, selected-test counts, goldens and real-CLI/e2e behavior.
- A package split adds possible concurrency between tests that previously
  shared one binary. Shared fixtures, environment/process ownership and
  hermetic state must remain safe under the existing runner.
- Contract/client generation and native/e2e consumers may reference types,
  paths or command behavior. Any future affected contract requires its normal
  generation/validation; native changes require the normal queued gates.
  This document changes none of those surfaces and runs no native commands.

Owner approval is required before any code/test move. A full family profile
and migration pilot are proposed only; neither has run. Each needs its own
criteria-first design, opposed controls, bounded sample and review before
broader measurement. This design does not weaken full qualification or push
gates, and the tiny sample does not authorize a broad run.

## Evidence and source map

External evidence paths below are relative to Commandem's support directory;
the raw logs and diagnostic overlays are retained outside the repository.

- `orchestration/evidence/codex-cli-package-plan-20261030/`: prerequisite
  `PREREGISTRATION.md`, frozen `INPUTS.json`, `run_sample.py`,
  `FINAL_SAMPLE.json`, and `phase-A` through `phase-E` immutable overlay
  snapshots, source digests, raw stdout/stderr and per-criterion results.
- `orchestration/evidence/codex-integration-speedup-20261030/metadata-qualification-r1/`:
  `FULL_GO.raw.log`, `RESULT.json` and independent review; source `069749f391`.
- `orchestration/evidence/codex-agy-approval-fixes-20261028/final-normal-push-r2/push.log`:
  separate 254.423-second CLI package result.
- Source: `cmd/commandem/main.go`, `cobracmd.go`, `testmain_test.go`,
  `version_test.go`, `health_test.go`; `internal/wiretime/wiretime_test.go`;
  `.pre-commit-config.yaml`'s ordinary full-Go pre-push command.
- Installed Go 1.27.2 `cmd/go/internal/test/test.go` documents cache reuse,
  binary/input identity and `(cached)` output; `cmd/go/internal/work/build.go`
  documents build-only overlays. Exact excerpts are frozen in the sample's
  `GO_CACHE_*.txt` and `GO_OVERLAY_CONTRACT.txt` evidence files.

## Whole-package environment/source contrast

Owner released this preregistered cmd-only experiment on 2026-10-31. All eight
calls completed naturally with literal exit0, no signals/timeouts and observed
process-group absence. The frozen tested source was `c80201c1c`, based on
delivered `cf7b163ad`; no package moves or runner changes were made.

| Arm | Treatment | Result | Test summary | Whole command |
| --- | --- | --- | ---: | ---: |
| A1 | stable HOME/TMP baseline | ran | 251.154s | 276.173s |
| A2 | identical stable repeat | cached | cached | 10.400s |
| B1 | fresh HOME/TMP | ran | 262.202s | 290.477s |
| B2 | different fresh HOME/TMP | ran | 280.029s | 314.395s |
| C1 | unrelated same-package test-body edit | ran | 233.373s | 274.898s |
| C2 | identical C repeat | cached | cached | 8.437s |
| D1 | imported leaf-body edit, baseline cmd | ran | 231.243s | 257.452s |
| D2 | identical D repeat | cached | cached | 8.684s |

Each row is exactly one selected package, `./cmd/commandem`: three cached
and five executed results. Cached test events replay prior output; literal
`(cached)` package summaries establish reuse. Test-summary seconds, package
JSON-event elapsed and whole-command wall time differ; none is a measurement
of compilation alone. Ambient load changed from38.47 to9.85 during the cohort,
so these sequential wall times are observations, not a robust speed estimate.

The stable repeat reused the cache. Both fresh HOME/TMP calls missed despite
unchanged test identities, and diagnostics recorded changed input identities.
Joint environment variation is therefore sufficient to cause a miss in this
setup. B does not separate HOME from TMP, and it does not exactly reproduce
every push runner: some keep HOME constant while varying TMP. It cannot assign
a percentage of historical misses to environment or show that it dominates.

The unrelated same-package test-body edit and imported leaf-body edit each
changed test identity and reran the CLI package; each identical repeat cached.
C delivered its compiled log marker; C/D identities were disjoint from baseline.
Structure/dependencies also independently invalidate this large test result.

The cheapest supported next step is to inspect volatile cache-recorded inputs
in the real runner before moving packages, and consider stable **owned isolated**
test roots only after checking safe cleanup, state isolation and reproducibility.
Do not point tests at owner state or replace isolation with shared mutable HOME.
No runner change is authorized by this result. A package split may still avoid
unrelated command-family invalidation, but shared dependencies/root tests and
family execution costs remain unmeasured. No code moves without owner approval.

Preregistration: `docs/experiments/cli-test-cache-settings-prereg.md`. Exact
configuration, source/overlay hashes, raw separated streams, per-run load,
lifecycle receipts and classification are retained under orchestration evidence
`codex-cli-cache-settings-20261030/execution-r1/`. The runner's first cleanup
review was rejected; corrected finite timeout/exception/interrupt controls passed
before any Go call. Independent actual-result review and ordinary delivery
qualification are separate; this private document does not claim land or push.
