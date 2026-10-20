---
mission_id: m-2f02f6da
---

# Reverse Tab cycling with Shift

The owner reports that Control+Tab and Option+Tab work but adding Shift does
not reverse them. This covers the project MRU switcher (Mission165,
`m-b408eb69`) and the chat-tab shortcut (Mission737).

Before treatment, ten native tests ran with seven healthy passes and three
expected failures. Option+Shift+Backtab was not consumed or dispatched.
Control+Shift+Backtab could not open the switcher. Even an admitted plain
Tab character with Control+Shift advanced forward, rather than reversing.
The failures were exactly nine behavior assertions; admission and customized
binding controls passed. The owned group exited naturally, with source
unchanged and no signals or remaining members.

An unposted CGEvent-to-NSEvent conversion in the same test process observed
Tab (U+0009) without Shift and Backtab (U+0019) with Shift for both modifiers.
Both handlers previously required U+0009. The project switcher also had no
reverse operation. This supports those mechanisms without claiming to have
recorded the owner's physical keyboard or installed app.

The repair accepts Tab and shifted Backtab for the physical Tab key. Option
uses its existing previous/next dispatch. The project switcher traverses the
same frozen MRU snapshot backward when Shift is added, starts a reverse
interaction at its last entry, wraps in either direction, and commits on
release of its original held modifier. Escape still cancels. Shift already
required by a customized binding keeps that binding's forward behavior;
customized non-Tab bindings retain their behavior.

The original handler is exposed internally solely to test the exact path
the installed monitor calls. Tests save and restore preferences and shared
MRU state and use owned off-screen windows with private state roots. No
global input, provider request or live owner tab is used. The same ten tests
pass after treatment, with natural exit, unchanged source pins and owned
process group absent. The subsequent affected gate strengthens the non-Tab
customization control to three entries and an extra-Shift repeat. All 60 affected cycle, MRU, binding and focus tests pass with that stronger
control. Both matching and affected runs exited naturally with source exact
and owned groups absent. Normal hooks, full integration and the handbook
source binding remain pending.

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
