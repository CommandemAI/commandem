# Experiment: APFS copy-on-write .build seeding for new workbenches

**Pre-registered 2026-10-15, before any build command in this workbench runs.**
Owner-approved: "try copying warm build folders into new workbenches, one
test first." This file is written BEFORE C1-C5 are executed, per the
"Validate an experiment on a sample" directive.

## Question

If a new workbench's `menubar/.build` starts as an APFS copy-on-write clone
(`cp -c -R`) of a WARM `.build` from the primary checkout
(`/Users/scarcrux/Code/Commandem/menubar/.build`, ~11 GB, debug config), does
the first SwiftPM build in the workbench reuse it (rebuild only what changed)
or rebuild (near-)everything because SwiftPM records absolute paths?

## Known confound, disclosed before running anything

The primary's `menubar/.build/debug` tree was last built **2026-10-12
05:05:07 -0400** (symlink mtime; `debug.yaml` mtime 2026-10-12 10:04:50).
Main's current HEAD for this workbench is `49b7544b` (2026-10-15 00:30:52),
and **51 commits touching menubar/ landed between the .build timestamp and
HEAD**, touching ~80 `.swift` files, including `110f5299 feat: make
DesignTokens a real shared SwiftPM product`, which changed
`menubar/Package.swift` itself (added a `DesignTokens` library product +
target). A manifest change forces SwiftPM to re-resolve/re-plan regardless
of path rewriting, and 80 changed source files will genuinely need
recompiling no matter how the clone behaves.

This means: a HIGH compile count in this run is expected and NOT by itself
evidence against the clone-seed idea — some of that work is real, owed
content drift, not path-invalidation overhead. The honest reading of C2
requires separating "recompiled because content changed" from "recompiled
because paths are wrong," which a single clone-and-build pass cannot fully
disentangle. Where the numbers are ambiguous, this is called out explicitly
in the verdict rather than resolved by assertion. Per the lane rules, no
build may run in the primary to get a fresher baseline.

## Criteria (fixed before any run)

- **C1 — Builds at all.** A build in the clone-seeded workbench exits 0.
- **C2 — Reuse ratio.** The build compiles at most 10% of the compile units
  a full build compiles. Numerator: count of `Compiling`/`[n/N]`-style
  progress lines naming a source file or module in the seeded build's
  verbose log. Denominator: derived two ways, both reported --
  (a) the terminal `[n/N]` progress total SwiftPM itself prints at the end
  of the seeded build (N is llbuild's full planned-task count for the
  invocation, a fair "what this run considered doing" denominator), and
  (b) a static proxy: total `.swift` source files across every local
  target's `path:` directory in `menubar/Package.swift` (local modules
  only, not the three remote/vendored dependency packages, since those
  ship prebuilt module caches that a path-only clone issue would not
  reasonably touch). Both are reported; the verdict uses the stricter
  (lower) pass bar.
  A FAIL here, given the disclosed confound, is reported with a secondary
  read: does the recompiled-file set look like "the 80 files that
  genuinely changed since 2026-10-12" (expected, not a clone failure) or
  "everything, including files untouched since the warm build" (a real
  path-invalidation signature)?
- **C3 — Discrimination control.** After the seeded build, touch ONE
  source file in `CommandemMenuBar` (append a comment) and run a second
  incremental build. It must recompile that file (count > 0). This proves
  the counting method detects a real, isolated compile — otherwise a "low
  count" in C2 could just mean the counter is broken, not that caching
  worked.
- **C4 — Correctness.** `swift test --filter StreamArgumentsTests` passes
  in the clone-seeded workbench (exit 0, test reported passed).
- **C5 — Disk cost.** The `cp -c -R` clone costs less than 5% of the
  source .build's size in real disk use, measured via `df` free-space
  delta immediately before and immediately after the clone (not `du`,
  which double-counts CoW-shared blocks as if each clone owned them).

## Method notes

- Machine is loaded (other lanes mid-build/mid-test); all timings recorded
  here are supplementary only, never load-bearing for a verdict. Counts and
  exit codes are the evidence.
- `--jobs 2`, `nice -n 10`, respecting the 2-concurrent-Swift-build native
  slot limit.
- Nothing is implemented in `workbench.go` as part of this experiment --
  analysis and recommendation only.
