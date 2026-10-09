---
mission_ids:
  - m-bf5eb082
---

# Desktop recovery inbox

Trigger: Mission 615 task 3 needs a desktop view of the retained retry and
conflict inbox. Evidence: b46f353e exposes schema-1 content-free metadata via
`sync collaboration --inspect-recovery-inbox --json`; the existing desktop
Sync Activity reads the broader catalog and does not consume this projection.
Mechanism: a separate inspection command preserves the no-write startup path
and distinguishes missing state (empty inbox) from unreadable state (failure).

## Affordances and acceptance criteria, written before implementation

- Entry remains available in Collaboration adapters when its catalog read fails.
- One bounded, selectable TextKit document carries retry/conflict identity,
  trigger, mechanism, state, timestamps, attempts/deadlines, local/base/remote
  revisions, proof evidence and explicit unknown fields. No composed scrolled
  rows or per-entry actions are introduced. Existing Sync Activity is unchanged.
- Refresh and Retry loading issue exactly the inspection argv; Close dismisses.
  There is no delivery, conflict resolution, provider call or remote-object link.
- Single-flight reads clear stale evidence on failure. CLI diagnostics and
  malformed response bodies are never echoed. Disconnection is distinguished
  from a valid empty inbox; a failed read offers explicit Retry loading.
- Decode at most 2 MiB; render at most 40 entries per section, 512 UTF-8 bytes per
  field, 8 evidence pairs and 32 unknown names per entry, and 64 KiB overall.
  Truncation is disclosed. Controls and directional marks are escaped for display.
- Probe must mount one read-only, selectable NSTextView in an off-screen window;
  actual document bytes and positive/negative command results are checked.
- Negative controls: future/missing schemas, duplicate identity, negative
  attempts and oversized input fail decoding; a private-body canary is omitted;
  a failed CLI read clears evidence and the same read command recovers it.
- Snapshot cases must visibly include retry evidence, conflict/unknown evidence,
  empty and failed-read/Retry states. New windows stay at (-10000,-10000).
  The full Swift hook gates landing; no live app restart is needed for these tests.

Confidence: these gates establish the source integration and hermetic UI states.
They do not establish live provider health or authorize repair. Mission 615 task
3's repair/bulk retry and notification requirements remain separate work.

## Validation record

The six focused tests pass, including an off-screen mounted selectable,
read-only NSTextView, exact inspection argv on every load, single-flight reads,
explicit disconnected/empty distinction and failed-read recovery. The schema,
duplicate, negative-attempt, wrong-state and oversized-input controls refuse;
the content canary is absent. Four off-screen screenshots were inspected for
retry, conflict/unknown, empty and Retry loading states. The full unfiltered
Swift pre-commit hook gates the commit and landing.

An initial render-limit fixture repeated an 80 KiB combining string 41 times
and correctly hit the separate 2 MiB input refusal. Reducing each field to
8 KiB allowed that test to reach and validate the render cap. No decoder limit
was weakened. Document byte accounting is incremental rather than repeatedly
re-encoding the accumulated attributed text. No live app was restarted.

The separately time-bounded `make snapshots SNAPHANG=180` produced the four
new cases, then timed out after 219 total images. That run is incomplete,
not a full snapshot verdict. The normal Swift hook's SnapshotTests separately
launches the complete harness without this make-target cutoff and must pass.
