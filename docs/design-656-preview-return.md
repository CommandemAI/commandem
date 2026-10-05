---
mission_id: m-5a91bf83
---

# Return from previews to the prior pane

The owner reports that closing a linked file closes the whole second pane.
Source evidence identifies the mechanism: preview requests replace
`secondaryContent` with no return destination, and the file/image close
callbacks call `hideSecondPane()`. That method intentionally suppresses the
companion and clears the layout reservation. The content observer also changes
durable companion/pane preferences, so restoring only the content is incomplete.

Capture the origin of the first preview: optional content, follow mode,
companion visibility and durable encoding. File/buffer/image replacements retain
that origin. The file/image preview Close button restores it; title-bar Hide remains a full
dismissal and discards it. The existing Close Pane or Window command retains
its whole-slot semantics in this slice. Explicit project/Saved View choices discard it too.
Keep existing per-project tab/model/session objects; never call `pinSecondPane`
to restore, because that resets the pane's tab. A following origin tracks sidebar
selection changes; a cross-project pin stays pinned. An implicit companion stays
implicit. Do not restore a stale launch reservation after launch has settled.

Verification: pure transition controls cover explicit/implicit/hidden origins,
replacement files/images, selection changes, persistence echoes and deliberate
hide. An isolated real-window harness opens actual `openFileRequest` previews,
presses their visible Close button with AppKit mouse events, and captures
before/open/closed pixels plus state receipts. Confirm the failure on old
callbacks, then restored content/visibility/preferences/tab/model/chat identity
on the correction. The harness suppresses providers and uses fictional projects,
its own support directory and preference domain. No production registry edits.
Native and visual gates precede one coordinated release installation.

Confidence: source and reported behavior convict the missing return state.
Controls prove only the exercised transitions; a short preview check does not
prove idle chat-registry eviction safety. That is a separate lifecycle concern
unless reproduced. Research preparation runs in an independent lane and makes
zero provider calls; no frozen research input is changed by this UI fix.

The first assembled attempt was BLOCKED, not a behavior result: SwiftUI did
not expose the rendered close button through the in-process accessibility tree.
The open-file receipt and capture are retained in the isolated run directory.
A fixture-only, non-intercepting button-frame probe allows real AppKit mouse
events to hit the visible button; it never invokes its callback as a substitute.
The original callbacks must still fail before the correction is accepted.

The original callback failed with one confirmed real-button press in the
retained `commandem-preview-return.DlHkMa` run: the explicit Preview B pane
became nil, visibility became false, the companion was hidden and durable
encoding became empty. The corrected seven-button sequence passed all exact
return checks in `commandem-preview-return.DtDf5X`.
A subsequent, extra Close Pane or Window check was BLOCKED when no window
consumed the next receipt request. The isolated app had two document windows
before fixture isolation; the existing notification command broadcasts to all
window receivers. A key-state guard did not consume the command in the fixture;
a focused-scene alternative compiled but also failed to produce a post-command
receipt. These are unvalidated command-routing hypotheses, not a delivered fix.
Both alternatives were removed. This slice is limited to the requested visible
file/image Close button and preserves the existing menu/shortcut behavior.
The seven actual button controls and deliberate whole-pane Hide control remain
required. Command routing needs its own causal reproduction before changing it.

The final callback-only source passed all seven actual button presses and all
22 assertions in `commandem-preview-return.eaKpcS`. Before/open/after captures
were inspected: the linked recovery report replaces Preview B temporarily,
then Preview B returns with its independent composer and agent/model choices.
The original callback RED and final GREEN both use the same physical-button
mouse event path. An independent source review found no regression. The native
commit gate and integrated artifact installation are still required; they are
not inferred from this bounded check.

Delivered verification: the mandatory full native/snapshot commit gate passed;
the full Go/e2e pre-push gate passed and source `b174e3d0` reached private origin.
The optimized two-job release build and dependency guard passed. Installed
Commandem 1.1.0 build 3102 has the exact packaged executable/plist and source
stamp; deep/strict certificate signing, the prior designated requirement and
six-component arm64 audit pass. Original app PID 34275 retains its captured
start time and executable identity, and is not a zombie. No relaunch was forced.

The separate CLI preservation check **failed**, and its original failure log
is retained. Prior checksum `8aa19b54` changed to `4a7970a0`; the CLI timestamp
and post-commit ledger attribute it to `agent/claude` commit `68215f2d` at
00:42:32 ET, while this lane was still compiling the app. The app installer
ran later and does not install the Go CLI. The owner clarified that Claude
made the needed fix in VS Code because Commandem's Claude chat was unavailable.
The Commandem coordination note cannot reach that external VS Code session;
delivery or acknowledgement by Claude is not claimed. The product lane was
informed separately. This lane leaves Claude's fix and installed CLI in place
and does not restore the prior binary.
This is app-only acceptance, not whole-tree app/CLI version parity or a claim
that the prior research runtime pin survived. The completed zero-model
preparation sample made no CLI/provider calls, so this change did not alter it.
