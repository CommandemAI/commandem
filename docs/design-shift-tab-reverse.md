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
