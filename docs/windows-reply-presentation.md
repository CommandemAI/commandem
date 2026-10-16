# Windows assistant replies

Mission `m-eced4d8a`, task `t-a1819960`, follows the owner's ranked parity
review after presentation polish. Integrated baseline `58aa5aeb` shows raw
assistant choice fences and does not project generated tool details. Existing
API controls reproduce both losses before treatment; six healthy cases pass.
Product checkpoint `a5681933` passes 330 fresh Windows tests and zero-warning
ARM64 Debug builds. The final 16 synthetic native screenshots are individually
viewed and matched to native pixel buffers; the qualified dispatch and read
runs retain their own actual fixture/observer bindings.

## Editable choices from message text

One Client parser handles `options` and `options-multi` in the existing
contract text. It recognizes the first complete own-line decision fence,
accepts trailing horizontal whitespace and CRLF, trims nonblank labels and
keeps their order and indexed identity. Choices inside ordinary code, user,
system or tool messages are not actionable. Empty/incomplete fences and later
choices are not silently removed. This is deliberately narrower than the
unanchored regular expressions in Android/web, rather than a claim of identical
grammar. Both peers currently send their selections immediately; this Windows
unit follows the owner's explicit edit-first requirement.

A single choice fills the composer. Multi-selection uses checkboxes and an
explicit Use N selected button; its comma-separated text follows the original
option order, retaining duplicate labels at different indices. Checking,
rendering and expanding never send a request. The user can edit the staged
message before the existing Send action. Read/unknown/revoked scope can edit
local text while the existing permission policy continues to refuse Send.

The controller validates the current generation and exact generated message
reference before staging a choice. An older-page prepend does not transfer
selection to a different row; an ordinary list refresh preserves it. Retired
context, session, connection or message callbacks refuse without replacing the
new draft. Receiving, transcript/session loading, an uncertain retry or pending
confirmation also refuses choice staging. Streamed choices remain disabled
until they belong to a completed history message.

## Native rich text and details

The native renderer supports paragraphs, headings, lists, quotes, emphasis,
inline/fenced code and explicitly activated HTTP(S) links. It creates native
text nodes, with no HTML parser, web view, image loading or arbitrary URI
activation. Unsupported syntax remains text. This is a documented Markdown
subset, not CommonMark. Long bodies fold at 2,000 UTF-16 characters with an
explicit expansion action; the preview avoids splitting a surrogate pair.

Generated `ChatDetail` values render as collapsed thinking/tool sections with
literal input, output, path and failure state. Live tool/result events are
correlated by the existing tool identity and retained when the turn completes.
No wire models or dependencies are added. Original message text and generated
records remain available to validate choices and preserve content identity.

Preregistration, semantic REDs, focused tests, native build/UI results and
graded screenshots are recorded under support
`orchestration/evidence/codex-windows-replies-20261015/` and
[the validation record](../windows/VALIDATION.md). Physical x64 acceptance
remains separate and open. Pairing/device management is the next independent
unit; project discovery, run history and roadmap rollups are deferred.

## Qualification and limits

Portable qualification passes 98 cases (76 new repository cases and 22 private
witnesses). Fresh native qualification passes all prior 254 plus the 76 new
cases, including the owned synthetic Credential Locker round-trip, with zero
failures or skips. Product and linked fixtures build with zero warnings/errors.
Actual testhost CPU identity was not separately captured despite requesting ARM64.

Dispatch `506bdfb7` makes the prior five fake workflow mutations plus one edited,
explicitly sent reply. Read `d7f8bd1d` makes zero across both retained API epochs
and disables all six mutators while allowing local draft edits. Both retain
matching source identity/reset controls. The accepted gallery is support
`orchestration/screens/windows/replies-20261016-final16/`, with per-image hashes
and each run's actual source/runtime manifest. Failed and sample captures are
excluded.

The read run uses a qualified private native observation relay to wait for
completed detail presentation before one user scroll. It changes only the
fixture DLL/PDB, with the remaining 262 fixture artifacts and all production
source/runtime inputs unchanged. The original dispatch result is retained
under its original fixture. Native refusal/positive/collapse/reset controls,
failed visibility attempts and precise reuse limits are recorded in VALIDATION.
No historical timeout-cause or timing-performance conclusion follows.

Final closure verifies clean product source, both fixture inventories, absent
settings and zero owned processes/tasks/compilers, then releases the VM. These
are supplied-API synthetic checks; configured real-server/provider behavior and
physical x64 release acceptance remain separate. Pairing/device management is
next; no implementation of that unit is included here.
