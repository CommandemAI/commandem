---
mission_id: m-1ac6ca67
---

# First-tab behavior without changing conversation identity

The owner asked on 2026-10-20 why the first chat tab behaves differently
from its siblings, then authorized removing that distinction. Source at
ce855661 pins ID 0 during reorder and normalization, hides its close button
with siblings, and routes its keyboard close to the last-tab fallback.
These are policy restrictions, separate from the tab's drawing.

The original conversation keeps its existing namespace (the pane key).
Display position does not determine identity. No session, provider, draft,
account, or process is rekeyed by reordering. Closing follows the same
flush, busy confirmation, bounded undo and provider cleanup as another tab.
Only the last remaining tab uses the existing fallback preference.

## Criteria fixed before treatment

- The real store reorders ID 0 to the end and back; reload preserves order
  and the original namespace. Another tab can be inserted before it.
- Closing ID 0 with siblings selects a neighbor. An additive `rootClosed`
  marker prevents normalization from resurrecting it. Legacy JSON remains
  readable; the existing moved-root marker retains its meaning.
- Undo restores the original ID, order, session pick and draft, including
  after reload. New tabs never reuse that namespace.
- Root preference cleanup must not match sibling/secondary namespaces,
  another project's name, pane-role state or project configuration inherited
  by siblings. Only exact conversation identity records are captured/purged.
- Registry cleanup stops the closed original conversation, while retaining
  the pane's view-state scaffolding. Late writes refuse a closed namespace;
  a conversation moved to another pane remains open.
- Mounted production close endpoints show the usual busy confirmation for
  the original tab, and healthy close/undo preserves sibling data. Strip
  callbacks expose ordinary reorder and close availability for every ID.
- History and pending-draft delivery cannot select a retired ID 0.
- Armed launch dispatch must not allocate/restart a retired root; the
  shared auto-continue setting remains available to siblings. An open or
  moved original conversation remains eligible at that same boundary.
- Incoming content prepares its selected conversation even while it is
  unmounted. Already queued text is merged in order, never overwritten or
  stranded on the retired pane carrier; nothing is automatically sent.
- Saved Views must round-trip the actual displayed configuration order,
  including a reordered original tab and a file-first strip after closure.
  Legacy `extraTabs` records remain readable; no session identity is saved.

The baseline must compile and show semantic failures on unchanged source.
A compilation or environment failure is inconclusive. Matching controls,
affected tab tests, normal commit checks and the full native integration
suite are required before a shipped claim. Offscreen AppKit delivery is
not evidence of a physical pointer gesture or a live-provider interaction.

## Evidence and confidence

The first build preparation used the default Xcode route and was stopped
before any test (91.293 seconds); this is INCONCLUSIVE. The pinned beta
wrapper/native route compiled and executed nine baseline methods: eight
failed as intended, legacy decoding passed (24 assertions, zero unexpected
failures). Five additional isolation/retired-selection methods all failed
on unchanged behavior (27 assertions, zero unexpected failures).

The first matching run passed all ten root identity methods and fourteen
mounted shortcut methods. It remained FAILED: three old click controls used
fixed pixel coordinates that now landed in the widened original chip, and
five local fake-process methods were invalidated by the runner's global
SOAK suppression. Correcting the test coordinates to measured chip identity
and removing global suppression does not establish a passing wider run.
Those original negatives are retained.

The additional launch/delivery discriminator executed four methods: three
intended failures and one healthy open/moved-root control (six assertions,
zero unexpected failures). The corrected affected run then passed 191
methods, including the local fake-process controls. Saved Views reproduced
two further semantic failures before its treatment: a reordered root lost a
sibling's configuration, and a retired-root file-first view lost its file.

The final focused run passed **215 methods, zero failures, zero unexpected
failures**, in 167.043 seconds including build. It includes actual AppKit
close-button delivery, mounted keyboard/gesture close and undo, pending text
in the native composer, identity/persistence boundaries, local fake-process
move continuity, and Saved Views legacy and ordered configurations.

New Saved Views record the entire display order additively. Storage stays
version 1 for legacy-only data and upgrades to version 2 for full ordered
configurations; unsupported version 3 is refused without overwrite. Reading
old version 1 does not rewrite it, and deleting the final ordered view never
downgrades version 2. Saved Views copy configuration, never session IDs; an
existing reused anchor may retain its identity, as before. This is distinct
from reorder and undo, which preserve the exact conversation namespace.

The complete native integration suite and normal commit/integration remain
pending at this source record. They are coordinated as one union batch with
the disjoint focus/reverse-tab fixes. Tests use fictional projects and
isolated support/defaults. No installed application restart, paid provider
call, publication or production preference migration is part of this unit.

The root-only preference matcher conservatively retains identity records for
removed/unknown API profiles. This change does not migrate the historical
unescaped preference-key format or claim to solve every possible ambiguous
project/provider string. Physical HID drag and live-provider interactions
were not performed.

## Union acceptance on 2026-10-20

The later union at `ed844ab7` passed the unfiltered native suite on an unchanged
rerun: **3,730 passed, 54 skipped, zero failures**, across the same 3,784 unique
identities as its first full run. All 1,161 frozen native/package/generated
source pins remained exact. The process exited naturally in 706.624 seconds;
no supervisor signals were sent. The 54 skips include three existing opt-in
appearance-capture cases, which were not exercised by this run.

The first full run failed the pending-option scroll assertion (offset 636 to
401). A subsequent unchanged class run passed that case but failed another
case's initial-bottom assertion. Both negatives are retained. A clean-main
working-source class control passed, and a separate three-arm readiness
instrument passed healthy-follow, scrolled-up and pending controls, but neither
reproduced the original geometry or established its cause. This is not a claim
that those failures were inherited or repaired. Readiness diagnosis remains
open separately; no production scroll logic, assertion tolerance or test
exclusion changed to obtain the passing full run.

The handbook is source-reviewed against the tested union. Its existing 187-file
review coverage is preserved; four existing native contract hashes changed.
The tab-cycle and project-switcher handlers are additionally reviewed here,
but are not claimed as mechanically pinned handbook contracts. Offscreen
native event and mounted-control delivery do not establish the owner's physical
keyboard incident, HID behavior, or live provider behavior. Normal main
integration and no-kill installation are separate stages; their scoped terminal
receipts are required before claiming either complete.

Durable raw evidence, failed attempts, source freezes, exact identity/skip
comparison and post-terminal recorded-PID checks live under
`orchestration/evidence/codex-native-shortcut-union-20261020/`.
The two recorded rerun process identities were absent; the rerun did not record
its Snapshot child, so this is not whole-tree or unobserved-orphan closure proof.
