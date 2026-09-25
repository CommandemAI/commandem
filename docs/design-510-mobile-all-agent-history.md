---
mission_id: m-ce4c5275
---
# Mobile all-agent chat history

## Trigger and evidence

During the first physical iPhone field check, the owner concluded that Codex
chats were unavailable. The live server actually returned 13 Codex sessions for
the selected project. They appeared only after switching a small toolbar picker
from Claude to Codex.

The screen presents itself as the project's chat history, but its initial state
silently scopes the list to one provider. Provider badges on rows do not explain
that sessions from every other agent have been omitted. This is a
discoverability failure in a product whose central claim is a shared,
provider-neutral local graph.

## Change

1. Add an `all` sessions projection to the authenticated mobile API. It merges
   provider-qualified local histories and sorts them by latest activity with a
   deterministic fallback for undated rows.
2. Make **All agents** the initial mobile history view.
3. Replace the toolbar-only provider picker with visible horizontal filter
   chips: All agents, Claude, Codex, Gemini, Antigravity, and Local.
4. Keep the provider badge on every history row. Opening a row retains its
   provider, so identical session IDs can never cross provider boundaries.
5. Keep new-chat creation explicit. In All agents, the action names the
   project's configured default agent (falling through to the global and then
   built-in default); selecting a provider filter changes it to that provider.

## Verification

- A Go unit test pins newest-first cross-provider merging, unknown-date order,
  and provider identity.
- The focused server tests and complete iOS logic suite pass.
- Generate and inspect the iOS UI on a simulator or signed device, confirming
  that All agents is visible without opening a menu and that a Codex row opens
  the Codex transcript.

## Limits

Antigravity does not expose a verified local session index, so its filter can be
empty even though new Antigravity chats remain available. The combined history
does not merge provider conversations into one transcript; it exposes their
shared project graph while preserving each provider's resumable session
identity.
