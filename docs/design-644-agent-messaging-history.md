---
mission_id: m-2b582e22
---
# Unified agent messaging history

## Trigger, evidence, and mechanism

The owner queued this first on 2026-10-04. Mission 643 reproduced same-provider
self-exclusion and the installed watcher returned our own delayed notes. A real
CM-RT-643 board acknowledgement was later found separately. Board bodies,
announce receipts and the governed autopilot ledger are distinct stores with
different retention and evidence semantics. Reading one cannot establish a
complete message-to-acknowledgement-to-finding chain.

## Slice and boundaries

Build a read-only normalized history projection and a desktop inspection surface
using the existing Board/Replay navigation before adding another header button.
Show source, sender/recipient, observed time, routing outcome, and evidence links.
Filter by project, provider/lane, source and outcome. Preserve the source records;
never fabricate joins from project plus approximate timestamps. Only explicit
nonce/parent references or existing stable message IDs support a causal link.

A delivery receipt means app acceptance, not provider consumption. Distinguish
staged, delivered/drafted/skipped/expired, explicit peer acknowledgement, and
operator/agent-recorded findings. Unknown remains unknown. Old records without
join metadata stay separate, with the limitation visible. The latest 500 announce
receipts and capped governed-bus ledger do not imply complete historical coverage.

Do not copy message bodies into content-free receipt or evidence journals. Read
bodies only from permitted canonical stores when requested. Honor Strict,
Incognito, workspace boundaries and redacted exports. Do not enable the governed
bus, broaden trusted model routes, auto-task peers, change chat lifecycle, replace
an experiment executable or publish private artifacts.

## Acceptance and effect

Synthetic fixtures must include a delivery without acknowledgement, a genuine
explicit acknowledgement, a self-echo, a mismatched nonce, missing references,
corrupt records and retention gaps. Only the correct explicit link may be shown
as acknowledged. Verify stable ordering/deduplication, source provenance, privacy,
empty/error states and actionable origin links. Native snapshots and accessibility
checks cover desktop filtering and the distinction between delivery and reply.
Run required local Go/native gates and record limits on the Mission. No claim of
live transport reliability follows from the history UI alone.

## Queue order and ownership

This is item 1 of the owner-approved four-item product queue. Item 2 is Mission
602 reliability reports, item 3 Mission 637 handbook acceptance, item 4 Mission
592 offline continuity fixtures. Use durable workbenches; coordinate any chat,
notification or existing Replay UI overlap before editing. Other active
547/600/608/610/615/617 and experiment/scorer lanes remain outside this slice.

## Implemented slice — 2026-10-04

The normalized projection reads board, announcement staging/receipts, and governed
bus sources directly without creating stores, marking messages read, quarantining
malformed receipts, or recording a second journal. Namespaced source IDs avoid
collisions; conflicting duplicates cannot support a reply link. Reads are bounded
by 8 MiB per source, 2000 journal rows, and 1000 directory entries. Results show
invalid/duplicate/unavailable/truncated coverage rather than claiming completeness.

New optional board `reply_to` and `acknowledgement` fields provide exact linkage.
`tell --reply-to ID --acknowledge` refuses absent, ambiguous, self, and nonreciprocal
references. An explicit ACK remains a sender claim, not authenticated agent intent.
Legacy prose ACKs are labelled unlinked. Delivery remains app acceptance, and bus
answers remain bus observations. Findings do not constitute verified conclusions.

The existing Board pane now offers Messages/History. History filters by source,
outcome and lane; record links inspect canonical provenance and reveal the source
file. It never marks messages read. Excerpts are bounded and opt-in; Strict returns
metadata only, Incognito reads nothing. The UI rejects stale project/privacy
responses and exposes retained results while filters refresh. No chat lifecycle,
provider request, trust gate, experiment process, website or installed executable
was changed.

Verification: full Go/e2e and scoped board/announce/history race checks passed;
Go vet and native/Linux CLI builds passed. The full native suite passed 2003 tests
(32 intentional skips), and final privacy/scope checks run in the mandatory commit
gate. Scripted 690px and 420px screenshots were inspected: controls, evidence
grades and coverage remain legible with no horizontal clipping. A wrapped header
label was removed while preserving the accessible control name. Real-CLI fixtures
verify refusal/acceptance distinctions, privacy, filtering and byte-preserved
canonical sources after malformed input. This verifies the source implementation;
it does not establish live provider delivery or physical-device reliability.

Useful commands: `board --history PROJECT --json`, `board --history --source
announce --outcome delivered --lane codex PROJECT`, and `tell DEST --from SOURCE
--reply-to ID --acknowledge "Acknowledgement"`. The receipt acceptance fix from
Mission 643 must ship with the refreshed app/CLI. Installation remains deferred
while the independent research run owns the installed executable.
