# Spec: RenderWatch cumulative counts and window tags (Admiral coupling, task 1)

Mission: Commandem@m-e1c2f028 (squadron sq-772945f9, coordinator `commander`).

## Why

Trigger: the Admiral coupling study (task 2) must compare how often each view
body renders across four arms (Admiral closed, open idle, streaming, pollers at
1 s). Evidence: `RenderWatch.counts` (menubar/Sources/CommandemMenuBar/RenderWatch.swift
~line 184, incremented in `tick`) is a per-window-of-time storm counter that is
reset by the sampler, so no cumulative per-view total is ever exported; STALL
and HANG lines carry `pane=` but no window identity, so a stall in a second
window (Admiral chat window vs main) cannot be attributed. Without these the
study cannot discriminate arms. This is an INSTRUMENT, not a fix.

## Change

1. Cumulative counts: keep a separate `cumulative: [String: Int]` beside
   `counts`, incremented in `tick` under the same lock, never reset by the
   sampler. Add `static func cumulativeSnapshot() -> [String: Int]`.
2. Export: write the snapshot atomically (temp + rename) to
   `<support>/diagnostics/renderwatch-counts.json` as
   `{"schema":1,"since":<ISO8601 process start>,"counts":{view:n}}` at most once
   every 5 s from the existing background sampler (never from a render path,
   never on the main thread). Support dir resolution must honor
   `COMMANDEM_SUPPORT_DIR`. Content-free: view names only.
3. Window tag: add `static func markWindow(_ id: String)` mirroring `markPane`
   (same locked-string cost class). Append ` window=<id>` to every persisted
   and logged `render-storm`, `STALL` and `HANG` line (additive; existing field
   order unchanged so current parsers keep working). Default `window=?`.
   Call `markWindow` from the main window and the Admiral chat window's
   existing focus/appear hooks only; no new observers in body.
4. Go side only if needed: if `commandem diagnostics` or any Go parser reads
   these lines, extend it additively with a test; otherwise no Go change.

## Tests (red first, show the red)

- `RenderWatchCumulativeTests`: tick a view N times across a sampler reset;
  cumulative == N while `counts` reset. Must fail before change 1.
- Export test: fixture `COMMANDEM_SUPPORT_DIR` temp dir, trigger the export
  function directly, decode JSON, assert schema and counts.
- Line-format test: STALL/HANG/storm line builders include `window=` after
  `markWindow("admiral")`; a planted control (no markWindow) yields `window=?`.

## Rules

- Workbench slot only; never stash; never `pkill -f`; no land or push.
- Narrow, non-activating Swift tests via
  `commandem slot run --label rw-instrument -- <cmd>` with private dirs passed
  after `--`; no inline COMMANDEM_* env on the commandem command itself.
- One commit, Conventional Commit, body with trigger/evidence/mechanism/
  change/confidence, trailer `Mission: m-e1c2f028`. Verify the commit exists
  (`git log -1`) before reporting READY with the sha and test output.

## Out of scope

Task 2 (four-arm study script + docs/studies/admiral-coupling/PREREGISTRATION.md)
follows this and runs only in the Tart VM or at host load < 8.
