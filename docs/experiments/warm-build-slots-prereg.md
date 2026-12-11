# Experiment: fixed-path warm app-build workbench slots

**Pre-registered 2026-10-21, before any build command in this workbench
runs.** Owner-approved: "Set up warm app-build workbenches." Written per
the CLAUDE.md "Validate an experiment on a sample before the full run"
directive, in a normal docs workbench (`claude-warmslots`), before the
slot workbenches are built.

## Question

If a workbench lives at a FIXED filesystem path that is reused across
many tasks (never cloned to a new path; `.build` is created once and then
kept, with each new task only moving the SAME working directory's branch
tip via `git checkout -B .../... main` + a rebuild), does a rebuild after
jumping the slot forward across a realistic multi-commit range of main
recompile substantially less than a cold build from scratch -- or does it
behave like a cold build anyway?

## Why this is a different question from the one already answered

`docs/experiments/buildcache-clone-seed-results.md` (committed `037f987b`)
already tested and REJECTED a related idea: cloning a warm `.build` tree
(`cp -c -R`) into a brand-NEW workbench path. That failed for a specific,
diagnosed mechanism: Clang's module cache (four separate directories) and
llbuild's own build database both bake in the ABSOLUTE PATH of the
`.build` directory they were built under. A clone changes the path, so
the module cache hard-errors ("missing required module 'SwiftShims'")
until deleted, and even after deleting it llbuild still treated 91-96% of
the task graph as unbuilt, because the database itself is path-keyed.

This experiment's design removes that exact mechanism by construction:
a slot workbench is created ONCE at a path that never changes again
(`$HOME/Code/worktrees/commandem-claude-slot1`, etc). Moving it
to a different commit is `git checkout -B agent/claude-slot1 main` run
IN PLACE -- no copy, no new directory, no path ever written into a cache
that wasn't already true. So the specific failure mode that killed the
clone-seed idea should not apply here. What this experiment actually
tests is a narrower, previously-unmeasured risk: whether `git checkout`
moving many commits at once (content changes across 18 files, no
`Package.swift` change) causes llbuild to treat the delta as small (the
desired outcome) or, via some other path -- e.g. mtime churn across
rewritten files, or SwiftPM/llbuild re-planning conservatively on a large
jump -- effectively invalidates most of the graph anyway despite the path
being identical throughout.

## Known facts fixed before any run

- Slot commit pair: older main = `59f340f9` (2026-10-21 12:59:54 -0400,
  `HEAD~30` from this prereg's authoring point), current main =
  `175cc597` (2026-10-21 18:58:07 -0400, `HEAD`).
- `git diff --name-only 59f340f9 175cc597 -- menubar/` lists exactly 18
  files (9 under `Sources/CommandemMenuBar`, 9 under
  `Tests/CommandemMenuBarTests`), and **`menubar/Package.swift` is NOT
  among them** -- confirmed by direct diff. This is deliberate: the prior
  experiment's confound (a manifest change forces SwiftPM to re-resolve
  regardless of caching) is avoided here, so a high recompile count in
  this run cannot be blamed on manifest churn the way it legitimately
  could be there.
- Machine load at authoring time: `uptime` reported load averages
  `90.76 67.53 58.53` with 4 other lanes already queued on swiftlock.
  Every build in this experiment runs through swiftlock (one Swift
  compile machine-wide at a time, per lane-rules.md) and under load, so
  **all wall-clock timings are supplementary only, never load-bearing for
  a verdict** -- the same principle CLAUDE.md's soak-harness section
  states for exactly this reason ("a soak rate measured on a busy machine
  is not evidence"). Compiled-unit counts and exit codes are the
  evidence; they are determined by what llbuild decides to do, not by how
  fast the machine does it.

## Procedure (fixed before any run)

1. Create `claude-slot1` (`commandem workbench new claude-slot1
   Commandem`), which checks out at current main (`175cc597`).
2. **Warm it**: through swiftlock, run a full `swift build --build-tests`
   in `claude-slot1/menubar` at `175cc597`. This is the one deliberate
   cold build this slot ever pays for.
3. **Rewind**: `git checkout -B agent/claude-slot1 59f340f9` in place
   (same directory, same `.build`), then through swiftlock run the
   project's focused build/test invocation
   (`./swiftpm.sh test --filter '<smoke set>' --jobs 2`, smoke set =
   the five classes `scripts/git-hooks/swift-test-focused.sh` always
   runs: `WireVocabTests|StreamArgumentsTests|RenderStormGuardTests|
   AgentCopyGuardTests|ResetCompletenessTests`). Record its compiled-unit
   count for completeness; this step is not independently graded (it is
   the reverse of the measured transition, included so step 4 measures a
   real forward jump rather than a no-op).
4. **Fast-forward (the measured step)**: `git checkout -B
   agent/claude-slot1 175cc597` in place, then through swiftlock run the
   SAME focused command. This is **C2**'s numerator.
5. **Discrimination control (C3)**: append one comment line to a single
   `menubar/Sources/CommandemMenuBar/*.swift` file already warm from step
   4, run the SAME focused command again through swiftlock, then revert
   the comment. Its compiled-unit count must be small and must name the
   touched file.
6. **Cold control (C5)**: create a brand-new workbench at a path that has
   never held a `.build` (`commandem workbench new claude-slotcontrol
   Commandem`, OR reuse any never-built workbench already on disk if one
   is at `175cc597` -- disclosed either way), run the SAME focused command
   through swiftlock once, with NO prior build. This is the control named
   in the task: proof that a genuinely cold path really is cold, not an
   assumption carried over from the separate clone-seed experiment.
7. **Correctness (C4)**: the focused command's own pass/fail (0 failures,
   exit 0) at step 4 and step 6 is the evidence; no separate run needed.

## Compiled-unit counting method (unchanged from the clone-seed experiment,
for comparability)

Numerator: count of literal `Compiling`-style progress lines naming a
source file or module in the build's verbose log. Denominator, both
reported, verdict uses the stricter (lower) bar:
(a) the terminal `[n/N]` planned-task total SwiftPM/llbuild prints at the
end of the run, and (b) the static proxy: total `.swift` files across
every LOCAL target's `path:` in `menubar/Package.swift` (not the three
vendored dependency packages, which should not recompile at all once
warm since their source never changes across this commit pair).

## Criteria (fixed before any run)

- **C1 -- Builds at all, and NOT via the clone-seed failure mode.** Step 4
  exits 0. Additionally, its log must NOT contain the module-cache
  path-mismatch error string (`was compiled with module cache path`) --
  that failure is structurally impossible here (the path never changes),
  and its presence would mean something unrelated broke, not a reproduction
  of the clone-seed finding.
- **C2 -- Reuse ratio.** Step 4 compiles at most **20%** of the stricter
  denominator. This bar is looser than the clone-seed experiment's 10%
  (chosen to tolerate incidental overhead -- e.g. any files whose content
  is byte-identical across the two commits but whose mtime `git checkout`
  still bumps, plus ordinary transitive recompiles of anything importing
  one of the 18 changed files) while still being decisively far from the
  91-96% this project already measured for the rejected clone-seed
  approach. A result between 20% and the 18-file/796-local-file ballpark
  (~2.3%) is reported as a genuine partial finding, not forced into pass
  or fail.
- **C3 -- Discrimination control.** Step 5's compiled-unit count is small
  (single digits) and includes the touched file by name. This proves (a)
  the counting method still discriminates a real one-file change from
  "everything", and (b), more important for THIS experiment, that the
  slot's `.build` was genuinely still warm after step 4 -- a method that
  can't tell step 5 apart from step 4 would mean the slot never actually
  reached a stable warm state at all.
- **C4 -- Correctness.** The focused smoke-set command exits 0 with 0
  failures at step 4 (the fast-forwarded state) and at step 6 (the cold
  control).
- **C5 -- Cold control is really cold.** Step 6 compiles at least **80%**
  of its own denominator. If the cold control itself comes in low, this
  experiment's whole comparison is invalid (it would mean something ELSE
  is making builds look warm, e.g. a leftover shared cache), and that is
  reported as a broken design, not papered over.

## What result means the design is broken

If **C2 fails** (step 4 compiles well above 20%, approaching the 91-96%
range the clone-seed experiment measured for a path-mismatched clone)
despite the path never changing, the mechanism this experiment set out to
avoid is not actually what was costing the clone-seed approach its
savings -- something else (most plausibly checkout-driven mtime churn,
or llbuild/SwiftPM re-planning conservatively across a multi-commit jump)
invalidates the graph anyway, and fixed-path slot reuse provides no real
benefit over an ordinary cold workbench. In that case: do not build
`slot.sh`/`land_slot.sh` as a relied-upon optimization, do not add the
WARM SLOTS rule to lane-rules.md, and the three slot workbenches get
documented as a negative result (freed or left idle, owner's call).

If **C1 fails** on the specific clone-seed error string, that would be
the most surprising possible outcome (it implies some other process
wrote stale module-cache state into this slot, e.g. a stray reuse of
another workbench's cache path) and must be investigated before any
conclusion is drawn -- it would NOT confirm the clone-seed finding, since
the triggering condition (a path change) is absent by construction.

If **C5 fails**, the comparison baseline itself is unreliable and no
verdict on C2 can be trusted until a genuinely cold baseline is
established.

## Scope of what gets built, gated on this result

Per the task: only if C1-C5 pass does `claude-slot2`/`claude-slot3` get
warmed and does the WARM SLOTS rule get added to lane-rules.md. The
`slot.sh`/`land_slot.sh` orchestration scripts are infrastructure
(coordinator tooling, not product code) and are written regardless, since
building them is explicitly asked for in the task and they do nothing
destructive on their own (acquire/release/status are inspectable,
land_slot.sh mirrors the already-shipped land_lane.sh). Their *use* as a
standing practice is what is gated on the experiment passing.

## Results so far (recorded before the addendum below)

- Warm (cold-path) build of slot1 at `175cc597`: 1664 compile lines, 1830
  planned tasks, exit 0 (918s, load-confounded, supplementary).
- Rewind to `59f340f9`: exit 0 build, 11 test failures (expected: the old
  commit predates the smoke-set fixes; not graded).
- **Step 4 fast-forward `59f340f9 -> 175cc597`:** 872 compile lines of 882
  planned. By module: 0 of ~790 vendored-dependency units,
  364 of 395 `CommandemMenuBar` sources, 506 of 506 test files. No
  module-cache error. 32/32 smoke tests pass.
  - **C1 PASS. C2 FAIL** (local code ~97%, far above the 20% bar).
    **C4 PASS** for step 4.
  - The failure signature is NOT the one feared (path mismatch or blanket
    invalidation). The dependencies were fully reused.
  - The cost sits in the two local modules: real interface changes ripple
    within `CommandemMenuBar`, and the `@testable` test module rebuilds when
    the app module changes.
- **C3 PASS:** a one-comment touch to `WireVocab.swift` compiled exactly one
  source file plus two plugin stubs, and 32/32 tests passed.
- **C5 NOT YET MEASURED:** the run was terminated twice by session ends
  (last at 890 compile lines).

## Addendum A (2026-10-21, before these arms run): drift curve, cold control, caching probe

Trigger: the owner asked "can we improve it more?" and picked two follow-ups:
a small-jump test plus automatic slot refresh, and a compilation-caching
probe. The owner also paused every other build until this research is done
(enforced by `swift-build.hold` in swiftlock plus `native-hold`).

### Arm S, the drift curve (same slot1, same focused command as steps 3-5)

- **S0 settle:** rebuild at `175cc597`. C3's revert bumped one mtime, so this
  build is expected to recompile one file. Recorded, not graded.
- **S1:** `175cc597 -> c1f43a0e~1` and back. 1 source file differs
  (`SettingsWindow.swift`), 0 test files, no `Package.swift` change.
- **S2:** `175cc597 -> f61794d6~1` and back. 2 source files and 1 test file
  differ.
- **S3:** `175cc597 -> c661c1a6` and back. 4 source files and 3 test files
  differ.
- Each direction is measured with the same counting method.
- **Criterion CS (gates "auto-refresh idle slots" as a relied-upon practice):**
  the S1 forward step compiles at most 20% of the local denominator
  (395 + 506 = 901 local files, so at most 180).
- We also report whether the compile count grows with drift (S1 < S2 < S3,
  all far below step 4's 870). A flat count near 870 at S1 would mean any
  app change rebuilds everything local, and refresh would not help.

### Arm C5, the cold control (as preregistered, unchanged)

A brand-new workbench builds once with no prior `.build`. It must compile at
least 80% of its planned tasks.

### Arm P, compilation caching (Swift 6.4 `-cache-compile-job` / `-cas-path` / `-scanner-prefix-map`)

Hypothesis: content-addressed compile caching with the workbench path
prefix-mapped to a fixed placeholder makes compile results shareable ACROSS
workbench paths. That would remove the path-keying that killed the
clone-seed experiment.

- **P-a toy probe (cheap; gates P-b):** a two-module scratch package is
  built at path A with the caching flags and a shared CAS, then copied to
  path B (fresh `.build`) and built with the same flags.
  - **Treatment:** prefix map `A -> /^src` at A and `B -> /^src` at B.
  - **Control 1 (must differ):** at B with no prefix map; expect cache misses.
  - **Control 2:** a build without `-cache-compile-job`; expect no cache
    remarks at all.
  - **Criterion CP-a:** at least 90% of the treatment's Swift compile jobs at
    B report a cache hit (`-Rcache-compile-job` remarks), and Control 1 shows
    clearly fewer hits.
  - If the flags are rejected under SwiftPM's native build system, P stops
    with a negative result.
- **P-b real package (runs only if CP-a passes):** workbench X (warm-path
  slot) builds menubar cold with the caching flags at `175cc597`. Then a
  fresh workbench Y at the same commit builds with the same flags and shared
  CAS.
  - **Criterion CP-b:** at least 80% of Y's Swift compile jobs are cache
    hits, AND the smoke set passes in both X and Y (the cache must not break
    correctness).
  - Wall-clock is supplementary.
  - Note that SwiftPM forces `--build-system native` here (Metal workaround),
    so the flags pass via `-Xswiftc`.

### What would mean the design is broken

- **S:** if S1 recompiles about 870 files, the hit is per-change, not
  per-drift, and refresh can't fix it.
- **P:** if Control 1 also hits at about 90%, the hit counter is not
  measuring path sensitivity, and CP-a cannot be trusted.

## Arm P-a result (toy probe, 2026-10-21 ~21:50)

Two-module scratch package; logs under the coordinator's private scratch dir.

- **Run 1 (invalid):** `-cache-compile-job` alone printed "cannot be used
  without explicit module build, turn off caching". Caching was silently
  off, with 0 hits and 0 misses. Fix: add `-explicit-module-build`.
- **Run 2 (invalid, my bug):** I mapped `/tmp/...` while SwiftPM resolves
  `/private/tmp/...`. After fixing that, the same-path positive control hit
  9/9, but cross-path still missed 9/9.
  - An argument diff of the same job at A vs B showed the only key
    difference was `-package-name a` vs `b`: SwiftPM names a root package
    after its folder.
  - That is a toy confound. Every real workbench builds from a folder named
    `menubar`.
- **Run 3 (valid; packages at `xA/pkg`, `xB/pkg`):**

  | Build | Hits/misses | Expected |
  |---|---|---|
  | Populate | 0/9 | all misses |
  | Same-path positive control, clean `.build` | 9/9 hits | hits |
  | **Treatment: different path, prefix-mapped** | **9/9 hits** | hits |
  | **Control 1: different path, no map** | **0/9 hits** | misses |

  - Both binaries print the correct result (6).
  - **CP-a PASS** (100% vs the 90% bar; the control discriminates).
  - P-b is therefore run.

## Addendum A results (2026-10-21 21:45-22:36; all other builds paused)

Same focused smoke-set command throughout. Compile = `Compiling` lines.
Local denominator = 901 files (395 app sources + 506 test files).

| Arm | Transition | Changed menubar files | Compiled | Build s | Tests |
|---|---|---|---|---|---|
| S0 | settle at 175cc597 | (C3 mtime) | 3 | 81 total | 32/0 |
| S1 back / fwd | 175cc597 <-> c1f43a0e~1 | 1 src | 12 / 12 | 161 / 155 total | back rc=1 (12 run, 0 fail) / 32/0 |
| S2 back / fwd | <-> f61794d6~1 | 2 src + 1 test | 18 / 18 | 179 / 232 total | 32/11 (old commit) / 32/0 |
| S3 back / fwd | <-> c661c1a6 | 4 src + 3 test | 22 / 22 | 179 / 167 total | 32/11 (old commit) / 32/0 |
| step 4 (earlier) | 59f340f9 -> 175cc597 | 9 src + 9 test | 872 | 421 build | 32/0 |
| C5 cold | new workbench at cfc07e1c (no menubar change vs 175cc597) | all | 1682 of 1830 | 639 build | 32/0 |
| P-b X | slot2 cold, caching flags | all | 1718, 0 hits / 1756 misses | 591 build | 32/**21** |
| P-b Y | slot3 cold, shared CAS | all | 1698, 10639 hits / 1135 misses | 577 build | 32/**21** |

Notes:
- S1's back-step rc=1 ran only 12 tests: the older commit predates two of
  the five smoke classes. Back steps are not graded.
- Load averages were not captured (the probe printed empty), so all times
  are supplementary.

### Verdicts

- **CS PASS.** S1 forward compiled 12 files, 1.3% of 901 (bar: 20%).
  - The cost grows modestly with the files changed (12, 18, 22), not with
    commits jumped. S3 spans 27 commits and still compiled 22.
  - Step 4's 872 therefore came from what those particular 18 files touched,
    most plausibly a widely used declaration. Drift alone did not cause it.
    Which file did it is not identified (unconvicted).
- **C5 PASS.** The cold control compiled 92% of planned tasks (bar: 80%), so
  the baseline is genuinely cold.
- Practical comparison under the same conditions:

  | Build | Build seconds |
  |---|---|
  | Warm slot, one land behind | 130-230 |
  | Fresh workbench | 639 |

  The fresh workbench also clones and resolves 18 packages each time.
- **CP-b FAIL**, on both conditions:
  1. **Correctness:** 21 smoke tests fail under the prefix map. All of them
     locate repo files from their own `#filePath` (contract `vocab.json`,
     source scanners), which became `/^src/...`. Convicted from the error
     text; no product logic failed.
  2. **No reuse where it matters:** every app (396) and test (507) job
     missed.
     - Convicted input: the app module compiles
       `<repo>/contract/gen/swift/*.g.swift`, outside the mapped `menubar/`
       root, so those paths stayed absolute and changed every key in the
       module. The tests depend on the app module, so they missed too.
     - SwiftTerm and CodeEditLanguages also missed, plausibly their
       generated resource accessors (absolute paths); CodeEditSourceEditor
       sits downstream. These are hypotheses, not convicted.
     - The dependency hits (swift-collections etc.) produced no measurable
       wall-clock gain (577 vs 591 s).

### Decision implied by the preregistration

- Fixed-path slots kept near main are supported as a relied-upon practice,
  justified by the drift curve.
- Compilation caching is NOT adopted. A follow-up would need three things:
  1. map the workbench ROOT, not `menubar/`;
  2. make the repo-file-locating tests resolve their root without
     `#filePath`;
  3. show a wall-clock gain that the dependency hits did not show here.
