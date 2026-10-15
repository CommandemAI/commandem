# Windows presentation polish

Mission `m-eced4d8a`, task `t-22281744`, follows the owner's review of the P3
screenshots. The reported defects are count grammar, different heading/body
insets, an unavailable history button, a distant disabled-action explanation
and locale-dependent absolute times.

## Scope and controls

The immutable baseline is integrated P3 `aa887337`. Actual delivered-data
controls compare count text, native heading/body origins, unavailable and
available older history, the explanation beside the inbox actions, and bound
timestamp tooltips. The availability positive prevents an always-hidden history
button from passing. Native observations and final screenshots are acceptance
gates, separate from source review and portable formatter tests.

One pane wrapper supplies the content inset for all six destinations. Count
labels choose the singular only for one, including the total in progress
fractions. The older-history action stays at the transcript's top and is hidden
when no usable older cursor exists. Needs you explains its read-only preview
limitation beside Approve/Dismiss. That limitation also applies to dispatch
tokens; it does not falsely describe their device scope.

One formatter accepts generated timestamps and complete offset-bearing wire
times. Recent times use just now, minutes, hours or days; times at least seven
days old and future times use an absolute value. Every valid time has an
absolute tooltip in `yyyy-MM-dd HH:mm:ss zzz` format, including its UTC offset.
Missing, invalid and year-one dates display Time unavailable. A general date
parser initially invented missing components for time-only/yearless inputs;
three actual failing controls precede the complete-wire-time guard.

Relative words are computed from original instants whenever a previous
snapshot is presented, including after refresh failures. Inbox cards are
reprojected from their retained generated response. An immutable draft preimage
still caches relative strings; a native fixed-clock control advances five
minutes and forces the actual refresh to fail. It must expose that preimage's
stale just-now/card labels, then qualify the corrected presentation without
waiting for wall-clock minutes. Reset checks invoke the existing data-reset
routine and make no claim about credential removal.

The internal supplied-client composition accepts a `TimeProvider`, defaulting
to the system clock. This controls presentation time for the synthetic native
fixture; it does not change request deadlines, refresh intervals or OS time.
Generated payloads, service behavior and credential handling are unchanged.

Actual receipts and verdicts are recorded in [the validation record](../windows/VALIDATION.md)
and support `orchestration/evidence/codex-windows-polish-20261015/`.
Checkpoint `508b747d` passes 254 fresh Windows VM tests, zero failures/skips.
The ARM64 Debug product and both linked fixtures build with zero warnings/errors.
All five matching native UI controls pass, including the available-history
positive, actual tooltips and common pane origins. The fixed-clock refresh
control passes the previously failing age checks without changing OS time.
Portable formatting controls pass 35 cases; original failures remain retained.

Root and independent reviewers individually view all eight fresh final PNGs;
each decodes to three matching native pixel buffers. Dispatch makes exactly
five synthetic actions, read scope makes zero and disables all six mutators.
The gallery is `orchestration/screens/windows/2fc4938ec8944847979ab05cdf2da959/`.
Source/runtime pins remain stable, owned tasks/processes are closed and the VM
slot is released. These checks use a synthetic API, not a real server/provider.
Actual testhost CPU identity is unmeasured; physical x64 acceptance stays open.

## Remaining parity, ranked by daily-use impact

This is an inventory, not an implementation assignment:

1. Assistant option chips and richer replies. Android/web support selectable
   options; web also has Markdown, expandable tool details and long-message
   folding. Windows currently presents selectable plain text.
2. Project discovery and detail navigation. Replace exact-name typing with
   project selection and a route from attention cards into project context/chat.
3. Pairing and device management. Android exchanges one-time codes; web exposes
   paired devices and scope. Windows securely stores an existing token but
   requires manual entry.
4. Finished-run history and pagination. Android/web expose slice/total and more
   history; web adds receipts. Windows currently lists nonterminal runs only.
5. Roadmap detail and grouping. Web has board/list rollups; Android shows due
   dates and plain status labels. Windows currently provides a single mission
   list with counts.

The source-by-source inventory is retained in
`orchestration/evidence/codex-windows-polish-20261015/independent-parity-policy-inventory.json`.
The existing physical x64 release task `t-727a80d4` remains open and is separate
from this presentation work.
