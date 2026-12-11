# Results: APFS copy-on-write .build seeding for new workbenches

Companion to `buildcache-clone-seed-prereg.md` (criteria written and
committed first, `247242eb`). All runs below used
`/Users/scarcrux/Code/Commandem/menubar/.build` (~11.2 GB, last built
2026-10-12 05:05:07) cloned via `cp -c -R` into
`$HOME/Code/worktrees/commandem-claude-buildcache-exp/menubar/.build`,
built via the project's own `./swiftpm.sh test --filter
StreamArgumentsTests --jobs 2` (the exact invocation `make menubar-test`
and the post-commit hook use), `nice -n 10`, one Swift build/test active
at a time against the lane's 2-slot cap. Counts and exit codes are the
evidence; all timings below are supplementary only (machine load was
present throughout -- another lane's swift-test/xctest ran concurrently
for part of this).

## Answer to the question, in one line

**No.** A naive `cp -c -R` clone does not get reused -- it makes the
first build FAIL outright (not slow-rebuild) because Clang's precompiled
module cache bakes in the absolute cache-directory path. Working around
that failure still yields a 91-96% full rebuild, because the same
absolute-path dependency extends to llbuild's build database, not just
the module cache. The only thing the clone durably saved was the
dependency git checkouts (skipped network fetch/resolve).

## C1 -- Build succeeds

**FAIL as literally seeded, PASS only with a workaround.**

Run 1 (pure clone, nothing touched): `./swiftpm.sh test --filter
StreamArgumentsTests --jobs 2` exits 1 at the MANIFEST-compile stage,
before any target even begins:

```
error: precompiled file '.../menubar/.build/module-cache/N48ZP3I2LNUD/SwiftShims-....pcm'
  was compiled with module cache path '/Users/scarcrux/Code/Commandem/menubar/.build/module-cache/N48ZP3I2LNUD',
  but the path is currently '.../commandem-claude-buildcache-exp/menubar/.build/module-cache/N48ZP3I2LNUD'
error: missing required module 'SwiftShims'
```

Deleting `.build/module-cache` moves the failure one layer in -- target
compilation starts, then hits the SAME error class from a SECOND,
independent cache: `.build/arm64-apple-macosx/debug/ModuleCache/...pcm`.
There are in fact **four** differently-located module-cache directories
under one `.build` tree, each with absolute-path-stamped `.pcm` files:

| directory | size |
|---|---|
| `.build/module-cache` | 88M |
| `.build/out/ModuleCache.noindex` | 54M |
| `.build/arm64-apple-macosx/release/ModuleCache` | 379M |
| `.build/arm64-apple-macosx/debug/ModuleCache` | 455M |

Only after clearing all four does Run 2 reach `Build complete! (600.39s)`,
exit 0. **Verdict: FAIL for the question as posed ("does the workbench
just work"); the idea is not usable without engineering around the
module-cache hard failure.**

## C2 -- Reuse ratio (<=10% of compile units)

**FAIL, decisively, independent of the disclosed staleness confound.**

In the Run-2 (module-cache-cleared) build: final progress `[1677/1678]`,
`1531` of those 1678 lines are literal `Compiling` lines (actual
frontend work), i.e. **~91.2%** of the planned task graph. Local-target
proxy denominator (796 `.swift` files summed across every `path:` in
`menubar/Package.swift`'s own targets, counted via `find`): of those,
**764** show as individually recompiled (349/349 `CommandemMenuBar`
files, 415/415 `CommandemMenuBarTests` files) -- **96%** of local
sources, both stricter and looser denominators land far over the 10%
bar.

The disclosed confound (51 commits / ~80 files changed in
`menubar/Sources/CommandemMenuBar` + a `Package.swift` manifest change
since the warm `.build` was built) could only ever explain recompiling
those ~80 changed local files. It cannot explain the rest of the count:
every VENDORED dependency target also recompiled 100%, with zero content
change (confirmed: the 51 commits since 2026-10-12 touch nothing outside
`menubar/Sources/CommandemMenuBar`, `menubar/Sources/DesignTokens`, and
`menubar/Package.swift` -- never `SwiftTerm`/`CodeEditSourceEditor`/
`CodeEditLanguages`/`swift-collections`):

| dependency module | files compiled | files changed since warm build |
|---|---|---|
| CodeEditSourceEditor | 157 | 0 |
| CodeEditTextView | 92 | 0 |
| _RopeModule / HashTreeCollections / BitCollections / OrderedCollections / DequeModule / InternalCollectionsUtilities (swift-collections) | 312 combined | 0 |
| SwiftTerm | 55 | 0 |
| ContainersPreview / TextFormation / SwiftTreeSitter / Rearrange | 71 combined | 0 |

That isolates the mechanism cleanly: this is path-invalidation, not
content drift. llbuild's `build.db`/`debug.yaml` (and/or the Xcode
build-system's `out/Intermediates.noindex` equivalent) key build nodes
by absolute path the same way the module cache does, so a clone at a
new path reads as "nothing has ever been built here" for essentially
the entire graph, module-cache fix or not.

## C3 -- Discrimination control

**PASS.** After the Run-2 build succeeded, one comment line was appended
to `Sources/CommandemMenuBar/ZoomControl.swift` (reverted after
measurement, workbench left clean) and the SAME `./swiftpm.sh test
--filter StreamArgumentsTests --jobs 2` was run again, now a genuine
in-place incremental build (no new clone). Result: `[9/9]` total planned
tasks, exactly **one** `Compiling` line, naming the touched file:

```
[5/9] Compiling CommandemMenuBar ZoomControl.swift
[6/9] Emitting module CommandemMenuBar
...
Build complete! (174.25s)
```

Tests passed (2/2). This confirms the counting method actually
discriminates -- a real one-file change yields a count of 1 out of 9, not
everything -- so the 91% figure in C2 is a genuine signal, not a counting
artifact or a build that always reports "100% compiled" regardless of
input.

## C4 -- Correctness

**PASS.** `swift test --filter StreamArgumentsTests` (via `swiftpm.sh`)
passed 2/2 in the clone-seeded (module-cache-cleared) workbench, and
again after the C3 incremental rebuild:

```
Test Suite 'StreamArgumentsTests' passed ...
	 Executed 2 tests, with 0 failures (0 unexpected)
```

## C5 -- Disk cost (<5% of source size)

**PASS, clearly, measured twice.** `df -k /` free-space delta,
immediately before/after `cp -c -R` (not `du`, which reports the clone's
full 11G logical size regardless of CoW sharing, confirmed: `du -sh`
on the clone printed `11G`, matching the source, exactly the double-count
`df` was chosen to avoid):

| run | free before (KB) | free after (KB) | delta (KB) | % of 11,215,364 KB source |
|---|---|---|---|---|
| clone 1 | 826,620,192 | 826,471,340 | 148,852 | 1.33% |
| clone 2 (fresh `rm -rf` + re-clone) | 826,317,624 | 826,310,988 | 6,636 | 0.06% |

Both comfortably clear the 5% (560 MB) bar; the two measurements differ
by ~20x, most plausibly because APFS space-reclamation from the
intervening `rm -rf` of an 11G CoW tree lags `df`'s accounting (a known
async-reclaim behavior), understating "free before" for clone 2. Either
number is sufficient for a PASS, so this is noted rather than chased
further. The clone wall time itself (18-45s, nice -n 10) is real but
supplementary.

## Verdict table

| Criterion | Result | Headline number |
|---|---|---|
| C1 build succeeds | **FAIL** as seeded; PASS only after deleting 4 ModuleCache dirs | exit 1 -> exit 0 |
| C2 reuse <=10% | **FAIL** | 91.2% of 1678 tasks compiled (96% of local files) |
| C3 discrimination control | **PASS** | 1/9 tasks on a 1-file touch |
| C4 correctness | **PASS** | StreamArgumentsTests 2/2 |
| C5 disk cost <5% | **PASS** | 0.06-1.33% (both clones) |

## Conclusion

The core idea -- clone a warm `.build` so a new workbench's first build
is mostly incremental -- **does not work as proposed**. Two independent,
compounding failures:

1. **Clang module caches (4 locations) hard-fail on a path mismatch**
   rather than silently recompiling. This is the more dangerous failure
   mode: a naive `--warm-build` default would hand a new workbench a
   build that errors out of the gate with a cryptic
   "missing required module 'SwiftShims'" message, which is a strictly
   worse first experience than a normal cold build.
2. **Even past that, llbuild's own build database is absolute-path-keyed**,
   so clearing the module caches only buys back "it builds" -- not "it's
   fast." 91-96% of the task graph recompiles regardless, proven
   independent of the (disclosed, real) staleness confound by the fact
   that untouched vendor dependency source recompiled 100% too.

The ONE thing the clone durably bought: dependency resolution was fully
skipped (zero `Fetching`/`Cloning`/`Resolving` lines in either build log)
-- `.build/checkouts` (108M) + `.build/repositories` (3.3G) were reused as-is,
avoiding a network round-trip for `SwiftTerm`/`CodeEditLanguages`. That is
real value if workbench creation is ever offline or rate-limited, but it
has nothing to do with the compile-time win the owner was hoping to
validate, and it is a small fraction (~3.4G of 11.2G) of what a full
`.build` clone costs to carry around.

## Recommendation

**Do not seed `.build` wholesale on `commandem workbench new`, by default
or behind a `--warm-build` flag, in the form tested here.** It trades a
guaranteed cold build for a build that either hard-fails (unfixed) or
silently does a near-full rebuild anyway (fixed) -- with the fixed path
adding real complexity (four cache directories to locate and exclude, at
sites spread under both the legacy llbuild layout and the Xcode-style
`out/Intermediates.noindex` layout, with no guarantee a future SwiftPM/
Xcode version won't add a fifth) for close to zero realized benefit.

**A narrower variant is worth a follow-up experiment, not implemented
here per instructions:** seed only `.build/checkouts` and
`.build/repositories` (the resolved dependency SOURCE, ~3.4G, no compiled
artifacts, no absolute-path-stamped binary caches) plus the top-level
`Package.resolved`, and let SwiftPM do a genuinely fresh compile from
there. That targets the one win this experiment actually found (skip
network fetch/resolve of SwiftTerm + CodeEditLanguages) without touching
any of the path-poisoned caches, so it should have none of C1's failure
mode. It would NOT make the first build materially faster at the
compile step -- that expectation should be retired regardless of which
variant ships.

**Explicitly considered and rejected, not tested:** pointing a new
workbench's `.build` at the primary's via `--scratch-path` (a real
absolute-path match, so no mismatch) was not run, because it reintroduces
exactly the concurrent-writer hazard `commandem workbench` exists to
eliminate -- `internal/workbench`'s whole premise is "its own lock key,
its own index and working files" per the project's own CLAUDE.md, and a
shared `.build`/build.db across N concurrent workbenches plus the primary
checkout is the `.build`-level analog of the git-index collision that
motivated workbenches in the first place (parallel `swift test` runs
would race the same `build.db`/module cache, not just slow each other
down). Not a cheap variant; a different, worse problem.

If a `--warm-build` flag is added later, it should default OFF, ship the
checkouts-only variant (once separately validated with its own C1-style
pass/fail run), and name the limitation plainly in its help text: it
warms dependency resolution, not compilation.

## Nothing implemented

Per instructions, `cmd/commandem/workbench.go` / `internal/workbench` were
not touched. This is analysis + recommendation only.
