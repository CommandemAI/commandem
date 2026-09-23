# Audit: Codex product commits of 2026-09-22

Status: audit complete (fable, read-only); fixes are Codex work, each with a
gate that fails without the fix. Owner rule (2026-09-18): every Codex product
chain is audited before it is trusted, because prior chains passed their own
gates while violating render doctrine, spawning slow verbs on poll ticks, and
bloating JSON contracts.

Scope: the 19 code commits between `60261e6f` and `11cd9a44` on `main`. Go
build, vet, and the touched packages' tests are green. The installed CLI is
HEAD; the running app started after the last bundle install, so no
stale-process confusion applies. Swift suite not run (time); test presence
was grepped.

Grades: CONFIRMED = reproduced or measured; PLAUSIBLE = mechanism read in
code, not measured.

## Ranked findings

### 1. CONFIRMED. An app-lifetime 25 s poll now spawns a 7.4 s `gh` fan-out (`d2861805`)

- Evidence: `CommandemApp.swift:633` starts `model.notificationCenter.start(model:)`
  unconditionally at launch. `NotificationCenterView.swift:147-166` loops every
  25 s over `inbox --json` (`InboxView.swift:32`, without `--no-prs`) plus
  `board --unread --json` and `policy audit 20 --json`. Measured against the
  real registry: `inbox --json` 7.54 s / 7.38 s; `inbox --json --no-prs`
  0.04 s; the other two verbs 0.00-0.01 s.
- Mechanism: before today the poll lived in the pane's `.task` and ran only
  while Notifications was open. Badging the tray count moved it to app
  lifetime, so a cross-repo GitHub PR fan-out runs at ~30 % duty cycle to
  update an integer.
- Fix (Codex): pass `--no-prs` on the background cadence (Home's inbox widget
  already does, `HomeCommandCenter.swift:1428`); keep PR fan-out only while
  the Notifications pane is open, on its own cadence, or fold PR review items
  into the badge from the cached `reviews` state instead. Background cadence
  for the badge may be minutes, not 25 s.
- Gate: a unit test that asserts the background argv contains `--no-prs`
  (fails on the current tree), plus a measured note in the commit body of the
  poll's wall time before/after.

### 2. CONFIRMED. Monitor Signals renders 612 composed rows in a LazyVStack (`b1bb4c8f`)

- Evidence: `MonitorDialog.swift:331-332` `LazyVStack { ForEach(visibleSignals)
  { signalRow(signal) } }`; `signalRow` (`:359`) is a method on the pane
  (nested HStack/VStack/Capsule/Button). Real registry today: 612 signals
  (299 health, 200 receipts). `visibleSignals` (`:34`) and `counts` (`:42`,
  which calls `scoped()` eight more times) recompute on every body eval with
  `.lowercased()` over eight fields per signal, and the search `TextField` is
  bound in the same body, so one keystroke = nine filter passes over 612
  rows plus a 612-row relayout.
- Mechanism: the exact shape CLAUDE.md forbids ("a scrolled region renders as
  a document, never a stack of composed rows"; "a method-built row inherits
  the pane's every invalidation"). Design-522's acceptance item "≥500 live
  signals stays responsive" is unmet and task 7 is open, so the mission is
  honestly `now`, but the shipped view already violates doctrine at real
  scale.
- Fix (Codex): render Signals as ONE document (`SignalsDoc`, the
  `RunTimelineDoc`/`DiffDoc` pattern: one `Text` over an `AttributedString`,
  link runs for Open/inspect, bounded by a byte cap and a row budget) with the
  SELECTED signal spliced in position as the only live row (the roadmap
  `openDocText` precedent). Memoize `visibleSignals`/`counts` on
  (snapshot identity, scope, query) and debounce the query. Write the
  affordance ledger before the code (what stays per row, what moves to link
  runs).
- Gate: a matched-scroll probe test (`AppKitTranscriptProbeTests` pattern)
  over a 10,000-event fixture, a `PaneRowBoundaryTests` case for the one live
  row, and an off-screen snapshot case `NN-monitor-signals` (none exists today:
  `Snapshot.swift` has no Monitor or Plan case, which is itself a design-522
  acceptance gap).

### 3. CONFIRMED. Chat image rows push the transcript back onto the slow SwiftUI path (`46831504`)

- Evidence: `ChatTranscriptViews.swift:1347-1354` `settledSplit` returns
  `min(normal, firstImage)`: every message from the first image-bearing tool
  result onward leaves the TextKit document and renders as composed rows.
  With `maxVisibleCount = 60` (`:1177`) a screenshot early in the window puts
  up to ~59 rows on the 229x-measured slow path. `ToolResultImagePreview`
  (`:75`, `:115`) holds a full-resolution `NSImage` per image in `@State`
  (8 MiB encoded is hundreds of MB decoded, up to four per row) with no
  downsample.
- Mechanism: the design-509 note "once it leaves the bounded display window,
  the six-row path resumes" is only true after 60 more messages; the fix
  moved the document/live split instead of teaching the document to hold an
  image.
- Fix (Codex): keep the document path. Render the image as an
  `NSTextAttachment` thumbnail inside `TranscriptDoc` (downsampled via
  `CGImageSourceCreateThumbnailAtIndex`, max edge ~512 px, decoded once and
  cached by file hash); the full-size open stays an action (Quick Look /
  open in Preview). Remove the `firstImage` term from `settledSplit`.
- Gate: a `ChatMessageRowTests`-style probe asserting `settledSplit` is
  independent of image presence, plus a memory assertion that a 4-image
  8 MiB message decodes under a fixed byte budget.

### 4. CONFIRMED. `observe --json` is unbounded (`9998c12d`)

- Evidence: 555,272 bytes per call, re-fetched every 30 s while Monitor is
  open (`MonitorDialog.swift:112-116`). `observe.go:241/306/490` put the raw
  `run.Task`/`receipt.Task` in `summary` (max observed 5,101 chars, a full
  autopilot prompt); receipts hard-coded to 200; health emits every
  unresolved finding (299). The inspector renders `summary` with
  `fixedSize(vertical: true)`.
- Fix (Codex): `clipLine` the summary (the code already does for
  `evidence`), cap receipts with `-n` (default 50), collapse health findings
  to one signal per (project, check) with a count, and document the caps in
  the JSON contract. Bytes per call should land under ~100 KB on this
  registry.
- Gate: a Go test over a fixture with a 5,000-char task asserting the
  summary is clipped, and an e2e case asserting the payload size bound.

### 5. CONFIRMED. `gate preflight` writes by default and runs contract commands in a login shell (`11cd9a44`)

- Evidence: `cmd/commandem/gate.go:103-110` saves evidence into the repo's
  `.commandem/gates/*.json` unless `--no-write`. `preflight.go:181` runs each
  check via `/bin/sh -lc` with the full `os.Environ()`.
- Mechanism: audit-shaped verbs are dry-run-first (`--apply` writes). A
  login shell sources the user's profile, and the full environment hands
  provider keys to an in-repo, agent-writable command. Mitigated today by
  `agentSelfGate`/the plugin gate refusing `preflight` (`plugin.go:176-177`),
  so only a human runs it.
- Fix (Codex): invert to dry-run-first (`--apply` writes; keep `--no-write`
  as a deprecated alias for one release), run checks with `/bin/sh -c`
  (no `-l`) under the same credential-pinned hardened env the CapBroker uses
  (`internal/capbroker` hardenedEnv), and name that in the contract doc.
- Gate: e2e case that `gate preflight` on a fixture repo leaves
  `.commandem/gates/` unchanged without `--apply`, and a unit test that the
  check env lacks `ANTHROPIC_API_KEY`/`AWS_*` seeded in the parent.

### 6. PLAUSIBLE. Preflight readiness ignores `provenance.reviewed`

- `validate.go:403-425` `Readiness` never consults `Provenance.Reviewed`, so
  an unreviewed contract reaches `preflighted`. Harmless while the runner
  adapter is pending; pin it now so the runner slice inherits it.
- Fix + gate: `Readiness` returns `needs_review` when unreviewed; a fixture
  in `testdata/gate` covers it.

### 7. PLAUSIBLE. Badge count hashes every item per body eval (`e87c2ed5`)

- `NotificationCenterStore.count -> items -> visibleItems` JSON-encodes and
  SHA-256s every item on each read, read from the tray label, window bell,
  and an `.onChange`. Not measured. Memoize on (rawItems, seen) and add a
  `RenderWatch` tick site to the tray label.

## Follow-up verification: notification badge cadence and memoization

The F1 remainder and F7 badge path now use a 120 s app-lifetime cadence
(still `--no-prs`) and an immediate forced PR-inclusive pane refresh followed
by a pane-lifetime 25 s cadence. Previously every count read merged the feed
and hashed each observation. The store now caches visibility and count until
an observed raw-source or seen-ledger mutation, with an observable generation
preserving invalidation for readers that hit the cache. Unchanged reads do
neither merging nor hashing.

Local verification: `cd menubar && ./swiftpm.sh test --skip-update --filter
NotificationCenterTests` passed all 25 tests. The hashing-path counter proves
one hash for a one-item feed across repeated items/count reads, then a fresh
computation after markSeen, undo, inbox changes, and model approval changes.
A cache-hit observation test verifies that consumers still receive changes.
The cadence test pins background >= 60 s and pane < background. No new live
CLI wall-time measurement was taken: this task prohibits Commandem verbs in
the sandbox. Commandem owns the commit and roadmap update outside it.

## Verified non-findings

No Go name collisions (12 new identifiers unique; `sendNotification` is a
legitimate `_darwin`/`_linux` pair). No new cloud-model spend (only `/bin/sh`
and `git rev-parse` subprocesses in new code). `SavePreflight` uses
`store.WithLock` + `WriteAtomic` + compare-and-swap on revision. Tool images
are written 0600 in a 0700 dir with signature, 8 MiB, and 4-count caps.
`retry` refuses fleet/orchestration runs and never rewrites the terminal
record. The ack hash now derives from the full merged snapshot (`c8db7261`).
`ThinkingPresentation` and `readFailure` paths are pure and tested. Roadmap
status matches shipped scope.

Clean commits: `2bce29c3`, `c8db7261`, `629ffa37`, `240782ee`, `fabb3831`,
`04d82eb3` (Go side), `0e3f9be1`, `ff4870f0`, `60261e6f`, `88f22c74`,
`d92d59e3`, `ee712112`.

## Raw wall times (installed `~/go/bin/commandem`, real registry)

- `observe --json`: 1.94 s cold, 0.67 / 0.51 / ~0.5 s warm; 555,272 bytes;
  612 signals; capacity collector 1,932 ms cold
- `inbox --json`: 7.54 s, 7.38 s
- `inbox --json --no-prs`: 0.04 s
- `board --unread --json`: 0.01 s, 0.00 s
- `policy audit 20 --json`: 0.00 s

## A cross-cutting defect found while auditing, not in Codex's diff

Mission numbers are ordinal. See `docs/design-stable-mission-identity.md`.
Commit `27103352` inserted a mission at position 420 today, so every
`Project#N` with N >= 420 written before 10:21 now points one mission early.
This is why `docs/design-5NN-*.md` names lag their missions by one and why
two mission notes cite the wrong numbers.
