---
mission_id: m-32e2b6b5
---

# Passive local Markdown document tabs

## Trigger and approved boundary

The owner asked to read local documents alongside conversations. Source review
found two reasons not to reuse the existing Markdown file preview unchanged:
it instantiates image resource loaders, and a selected file tab whose original
project disappeared falls back to the currently visible project's directory.
The coordinator approved a Markdown-only, read-only slice on 2026-10-21.
HTML rendering, reply extraction, actionable options and browser handoff remain
outside this unit. This does not close the parent Mission.

## Change and mechanism

Only selected `.md` / `.markdown` chat file tabs enter `PassiveMarkdownPane`.
The retained file project's exact name must resolve uniquely. There is no
fallback to the visible project, and the retained registry root string is resolved again
after asynchronous reading (descriptor identity checks occur inside the reader). A request identity plus generation token rejects
stale A/B/A results; an old document is hidden as soon as its destination changes.

`PassiveMarkdownFile` opens directory components relative to owned descriptors,
using no-follow/nonblocking flags, and admits only a regular leaf. It reads at
most 256 KiB before UTF-8 decoding. That bound is separate from the shared
48K-character `DisplaySlice` layout budget: enough bytes for a full ordinary
Unicode display slice, while preventing a large file from being fully loaded.
NUL/invalid text refuses; an incomplete trailing UTF-8 scalar at the byte cap
is removed, not replaced with fabricated text. Every directory binding and the
leaf metadata are checked again after reading; all descriptors close on exit.
Symlinked roots, including alias spellings such as `/var`, intentionally refuse.

`PassiveMarkdownDocument` applies `DisplaySlice.head` before parsing and bounds
UTF-16 input/output as well, including reference expansion and combining text.
It creates native text attributes only. Links show a label and destination as
text; images show alt text. Code and raw HTML/MDX stay literal. There is no image
decoder, attachment, WebView, external opener, save path or chat action in this
projection. Unsupported syntax remains text; full CommonMark/MDX fidelity is
not claimed. The truncation disclosure says content was omitted, since the
projection can also expand reference destinations.

Find stays local to the loaded displayed document. File tabs retain their
existing shortcut pass-through. An opted-in `PaneTextDocument` responder handles
the ordinary Find selector through a callback to this pane's private field and
UTF-16 match ranges. It does not open NSTextFinder's shared Find pasteboard/bar.
Other document panes keep their existing behavior. The explicit Reload action
rereads under the same checks; there is no watcher. Existing source editing in
the Files surface remains unchanged; the new document tab cannot save even a
complete preview, and never saves a truncated one.

## Qualification and honest limits

The preregistration and candidate backup are retained in
`<Commandem support>/orchestration/evidence/codex-passive-markdown-20261021/`. The baseline fixture
mounts the actual selected file-tab route with missing retained project A and
visible project B containing a distinct same-path sentinel. It must observe
either the foreign sentinel or an explicit refusal before grading; an empty
window or compile failure is an invalid instrument, not the intended RED.
The healthy opposite mounts A's own file. Candidate controls cover the passive
sink, local Find selector, exact path/root identity, regular-file bounds,
Unicode and generation ordering. Native runs and normal commit hooks are
serialized by the coordinator's machine-wide `swiftlock.sh`.

At initial authorship the controls were unrun. The first
runner preflight refused the owner's existing performance marker without
opening the log or launching a compiler. The corrected recipe uses a private
process home and requires Foundation to confirm that home before app allocation.
The coordinator owns snapshots/live-capture, pixel grading and full integration.
A blank off-screen capture is not visual acceptance. Actual run outcomes are recorded below; no source-review claim substitutes for them.

The filesystem checks are endpoint observations, not an atomic filesystem
snapshot or an arbitrary replacement-race guarantee. Registry root strings
cannot prove external account or credential identity, and none is inferred.
The bounded display is not full-file Find. Legacy file views outside the new
Markdown file-tab route retain their existing capabilities. A local-file-handle
symlink calibration and a shared-inline-link attribute calibration are not
runtime proof of zero network requests or image-file reads; such receiving
claims require a separately qualified instrument. No provider acceptance,
installation, restart, release or parent-Mission completion is implied.

## Recorded qualification

The preflight attempt refused before launching. The next attempt compiled zero
tests because the fixture assigned a UInt action tag to an Int property; it is
INVALID, preserved, and corrected only by explicit conversion. On unchanged
`cf603dfd` source, the next two-method baseline observed the foreign project
sentinel and no refusal (one intended failing method, two assertions), while
the retained-project healthy opposite passed. The source overlay was restored
and the enumerated candidate pins matched afterward.

The first candidate run completed 49 methods: 45 passed and four failed
(seven assertions). The reader's nine controls, five request-state controls,
two suspended-reader mounted controls and both original route controls passed.
Three projection methods identified six failures: ordinary backslashes were
consumed, multiline MDX was formatted, and CRLF raw-block detection missed line
boundaries. Those negative results were preserved, followed by narrow parser
corrections. A fourth method's Find AX-identifier assertion remained ungraded
until the separate callback/field diagnostic below.

The next 20-method run passed 17 and failed three (four assertions). It confirmed
ordinary-backslash and multiline-MDX corrections. CRLF content remained literal,
but the parsed prefix contributed an extra blank block; only trailing newline
characters at that block boundary were then removed. The Find diagnostic
witnessed exactly one callback and an actual native text field, with the
requested AX identifier absent. The delivery oracle now checks that same-window,
visible, nonzero native field, preserving the original failed observation.
Separately, the focused document's exact Cmd+F key-equivalent returned false.
The opt-in text-view handler now admits only an exact Cmd+F key-down for its own
window and exact first responder, without an attached sheet. Nil callbacks and
other keys retain native handling. Direct key-equivalent API controls do not
claim physical keyboard or every menu-dispatch-path acceptance.

The receiving loopback control observed one request and response from the
existing image renderer before and after the passive route, zero requests to
that fixture endpoint during the passive route's 511 ms observation, native alt
text mounted, and joined fixture cleanup. This is an endpoint/interval result,
not proof of all-network silence, zero local file-image reads, decoded pixels,
or a global I/O deadline. No shared Find pasteboard contents were inspected.

The numbered-design metadata test passed. The final combined matching run
completed all 52 selected methods with zero failures or skips (6.14 s test
execution, 78.65 s build; 313.38 s command including lock wait). Source pins
matched before and after. It includes the original two route controls, all
projection/reader/generation controls, mounted asynchronous and local-Find
controls, shortcut regressions and the loopback receiving control. The corrected
Find-field oracle and exact key acceptance both passed; the repeated receiver
interval was 504 ms with before/after positive controls and zero candidate
requests. Normal commit hooks and coordinator-owned snapshots/full integration
remain pending at this record. All natural command closures report their recorded owned process groups
absent and no signals; that does not establish whole-machine quiet or absence of
descendants outside those groups.
