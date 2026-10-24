---
mission_id: m-a3dbd555
---

# Immediate preference persistence: S1

The owner requested ordinary settings to save and apply without a separate
Save action. Text must coalesce for 400 ms and flush on blur or close;
discrete choices must remain immediate. Existing confirmations remain intact.

## Evidence and mechanism

Production baseline 104bd9ee completed ten selected methods in R2. Three
semantic controls failed: continuation text remained unchanged after its quiet
window, profile text published before that window, and snippet text published
on both early edits. Six healthy controls passed. One Add-button observer was
invalid because it did not find the native button; no Add action was delivered.
The earlier R1 did not compile because a new test needed an AnyView wrapper.
Both negatives are retained in the S1 evidence packet.

The coordinator accepted these three semantic failures and six healthy controls
as the baseline, and directed the candidate Add control to call the same
controller action used by the button. Component pixels check that the Add button exists. Assembled-window acceptance
remains coordinator-owned; the action control does not claim a native click.

The existing editors used different persistence boundaries: explicit Save,
AppStorage on every edit, and immediate JSON list replacement. S1 introduces
an editor-owned, revisioned controller with one in-flight writer and a latest
pending value. Timer callbacks check their revision even after cancellation.
A stale completion cannot replace a newer draft. Failed writes retain the draft
and require Retry; closing does not silently retry a failed operation.

## Bounded change

Continuation text, profile names, four appearance strings and prompt-snippet
text share this cadence. Discrete avatar/icon choices and snippet Add/Delete
remain immediate. Blur, scope change, Done and disappearance flush pending text.
Done dismisses the editor; it is not a prerequisite for saving.

Reset deletion and a preset's pending-icon correction are ordered behind any
older owned write. Reset keeps the existing key set and removal semantics. Snippet Delete
keeps its existing one-click behavior. A pending title/body callback for a
deleted ID cannot recreate it. Snippet publication compares the current saved
list with the last accepted list; a real change elsewhere retains the draft
and offers quiet Retry or explicit Reload saved. Unrelated defaults changes
and identical semantic re-encoding do not create conflicts.

Draft observation stays in small editor leaves instead of forwarding each
keystroke into the SettingsWindow parent. Continuation editor identity includes
the project and defaults store, so an old close flush retains its old target.

## Confidence and limits

Three independent static reviews and two independent raw-result reviews are
recorded in the frozen candidate packet.
Candidate R1 compiled and completed 108 methods: 107 passed and one profile
blur assertion failed. Four private component images were delivered and viewed.
A bounded two-arm diagnostic then showed native focus/edit/blur in the same
event turn missed the early flush, while admitting focus before typing passed
before the enforced 400 ms boundary. Both native begin/end sequences were
observed and ordinary debounce worked. This supports a fixture timing repair;
SwiftUI FocusState itself was not directly read. The corrected fixture retains
all original assertions and bounds; matching R2 completed 109 exact methods, all passed with no skips. Four images
were byte-identical to the prior captures and independently reviewed again.
The pre-existing clipped avatar row is separately tracked outside S1. No full-suite, assembled-window, install or owner-data
claim follows from the selected run. UserDefaults API acceptance is not fsync;
the snippet guard is not an interprocess compare-and-swap. Agent, model,
credential, policy and raw-file editors are outside S1.

Evidence: orchestration/evidence/codex-settings-autosave-s1-20261024 under the
Commandem support directory, including immutable baseline-r1 and baseline-r2.
