# CLI package boundaries and test-cache reuse

Status: design only, 2026-10-30. The preregistered tiny sample qualified the
focused cache boundary; owner approval for migration remains pending. No package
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

One unconvicted hypothesis is that fresh isolated HOME/TMP contexts change
cache-recorded environment or file inputs between broad runs, independently
of the monolithic package. Fresh paths and zero cache hits alone do not prove
that mechanism. The focused sample below held its private HOME/TMP paths fixed;
it controlled this axis without measuring what varying those paths would do.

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
execution; it is not a measured full-suite saving. Broad-suite cache eligibility,
family costs and migration benefit remain unmeasured.

The bookkeeping upper envelope for avoided CLI test execution is roughly
0–254 seconds per relevant run, depending on families moved, dependencies and
cache hits. Zero benefit remains possible. This is an envelope of observed
package execution cost, not an expected wall-time prediction; line counts
cannot allocate runtime, and package scheduling/other slow suites still matter.

## Proposed boundaries and order

1. Keep `cmd/commandem` responsible for startup ordering, root command
   composition, exit translation, and a small root/golden/process contract
   suite. A changed imported family will still invalidate these root tests;
   their residual cost must be measured and kept visible.
2. After the quiet hold ends, propose a separately authorized, preregistered
   fixed-versus-varied HOME/TMP diagnostic before attributing broad cache misses
   to package structure. Hold source, workbench, toolchain, flags and cache
   locations constant; vary HOME and TMP contexts separately, retain unchanged
   controls, and use Go-cache diagnostics plus the installed Go source to name
   the actual changed input or refusal. A miss without that evidence does not
   convict the hypothesis. This diagnostic has not run. After owner approval,
   profile named command families and distinguish pure adapter checks from
   subprocess/process integration tests. Candidate source families include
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
