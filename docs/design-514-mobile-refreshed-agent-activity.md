---
mission_id: m-9a0ed445
---
# Phase 514 — Agent activity in refreshed mobile chats

## Trigger and evidence

Physical testing proved that a desktop-owned transcript refreshes on the paired
iPhone, but the refreshed copy contains only user and assistant text. A
phone-originated stream already renders provider-exposed thinking summaries and
tool activity through `MobileChatDetail`. The local transcript evidence is
available: Claude persists `thinking`, `tool_use`, and `tool_result` blocks;
Codex persists visible reasoning summaries and correlated tool call/output
items. The read-only `/api/session` projection currently discards them.

## Boundary

Commandem displays only activity explicitly emitted and persisted by the
provider. It does not request, infer, or label private chain-of-thought. Text is
bounded, tool material is secret-redacted, and activity stays collapsed until
opened.

## Change

- Add optional provider-neutral activity details to refreshed assistant
  messages without changing the existing text transcript contract.
- Reconstruct Claude thinking/tool blocks and Codex reasoning summaries/tool
  calls from their bounded local history readers, correlating tool outputs by
  provider ID.
- Add **Show thinking and tools** to mobile settings. It is enabled by default
  and hides both streamed and refreshed activity when disabled.

## Acceptance

Fixtures prove details survive both transcript formats, tool outputs correlate
without becoming fake user messages, secret-like material is redacted, and old
text-only responses still decode. Swift tests and a scripted iPhone transcript
show the activity collapsed by default. A signed build is installed on the
paired phone.
