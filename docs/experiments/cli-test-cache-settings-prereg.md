# CLI test-cache environment experiment

Preregistered 2026-10-31, before all experiment Go invocations. Owner released
execution through the coordinator; no package moves or runner changes.

Select only `./cmd/commandem`, with fixed Go 1.27.2, existing caches and offline
modules. Maximum eight invocations: A1,A2,B1,B2,C1,C2,D1,D2. Each is bounded
1800 seconds, nice15 once, `GOFLAGS=-p=2`, `GOMAXPROCS=2`; record load around
each call. Separate raw JSON stdout, diagnostic stderr, literal exit, process
closure, source head/tree and environment/overlay hashes. No retry or warmup.

- A: stable private HOME/TMP twice. Both must pass and A2 must literally say
  `(cached)`; otherwise STOP before B-D. No cache cleaning or rescue run.
- B: fresh private HOME/TMP each call; source unchanged. Hits and misses both
  valid. This measures joint sensitivity, not separate HOME/TMP effects.
- C: stable A environment; add one log statement to `TestGlyphFor`; all tests
  remain selected. Require actual log marker plus changed cache test identity.
- D: stable A environment, baseline cmd; replace wiretime.Ptr copy/local return
  with returning its by-value parameter address. Require changed test identity;
  no leaf test run. If optimization erases the treatment, STOP unqualified.

Keep argv and overlay/backing paths fixed. Only declared source backing bytes
and HOME/TMP vary; C/D are separate rather than cumulative. Exact frozen
head/tree, binary/cache/environment/runner/parser hashes and overlay postimages
are bound in external `codex-cli-cache-settings-20261030/execution-r1/CONFIG.json`.
The configuration binds this committed preregistration before any Go call.

Offline opposed parser/controller controls must pass and receive one independent
review before execution. Failures, unknown lifecycle/source, malformed output,
timeouts or quota99% stop the cohort. A durable exclusive start record prevents
replay. Cached test events replay old output; use literal package summary, never
RUN counts, as the cache verdict. Per-package cached/ran counts refer to exactly
one selected package. Whole-command time includes unallocated overhead.

A2 reuse is the discriminating validation sample. If it misses, report cache
diagnostics or UNKNOWN: environment versus structure remains unseparated. If
all eight qualify, report each contrast without extrapolated percentages or
robust timing claims under ambient load. Append actual verdict to the package
boundary design; normal qualification and approval precede any land.
