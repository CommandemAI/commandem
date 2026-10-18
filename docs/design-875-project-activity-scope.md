---
mission_id: m-5289c6cc
---

# Exact-project activity selection and bounded local reads

Mission: m-5289c6cc (Roadmap project homepage), task t-7d04b612.

## Trigger, evidence and mechanism

The owner requested a project-specific live news area above each Roadmap. The
existing `activity <project>` looked like the natural source, but its explicit
project branch narrowed only Git configurations. It cleared the workspace
membership filter, while `Gather` still loaded global run/check/deploy events
and applied a global output limit. Run/check sources also retained their last
200 global rows before a possible project selection.

Current-source real-CLI controls reproduced separate failures on pinned Go
1.27.2: an exact project returned two target and two foreign rows; a limit of
one returned only a foreign row; and a limit of 500 returned all 400 retained
foreign run/check rows while both target rows were absent. An empty target
borrowed two foreign rows. The same pipeline's unscoped four-row and unknown
project controls passed. Earlier Go 1.27.1 controls remain recorded separately.
Fixtures used private HOME/support directories, synthetic local records and
non-Git directories, without provider or network calls. Source files remained
unchanged during every baseline.

## Change and scope

The explicit-project CLI branch calls `GatherProject` with the canonical
resolved project. Existing `Gather`, Home, workspace filtering and remote fleet
aggregation are unchanged. The scoped path selects exact `Project` identities
from receipts, check history and deploy records before sorting/output limits;
it does not first retain a global last-200 window. Comments require both an
exact project and a returned event ID. Projectless directive-sync events are
excluded: their multi-project titles are not exact-project news. No new feed
wire model, API endpoint or Roadmap view is introduced.

Four local JSONL stores share finite admission budgets: 8 MiB payload per file
plus at most one counted overflow probe, 24 MiB shared payload plus at most four
probes, 8,192 physical frames per file, 32,768 shared frames, and 256 KiB per
frame including its newline. Blank, malformed and foreign frames consume work.
Nonregular files, malformed records, I/O errors and exceeded limits refuse the
whole scoped result; no successful partial or empty-complete result is emitted.
A missing store is empty. This is local store admission, not a descriptor-bound
archive authorization claim.

The two scoped Git commands use fixed read-only argv, disable pager, optional
locks, color, signatures and notes, and remove inherited `GIT_*` redirects.
Each has a two-second deadline, 64 KiB retained stdout, 8 KiB stderr and a
one-second stdio wait bound; the invocation shares a 128 KiB stdout capture
ledger. Overflow prefixes are not interpreted. A nonrepository, missing
origin, or unborn local repository remains usable. Other unresolved command
failures refuse the result. These are direct-child/capture limits, not proof
of descendant process supervision or bounds on filesystem/kernel latency.

Response admission estimates worst-case JSON string expansion and framing
before repeated comment attachments are assembled. A conservative estimate
above 1 MiB refuses without claiming the actual encoded response was measured
to exceed that limit. An exact indented response/newline check follows. Normal
comments are retained; no silent truncation is used to satisfy the ceiling.

## Validation and limits

Criteria, source pins and receipts are retained under
`orchestration/evidence/codex-project-feed-20261018/`. The first finite resource
sample passed 15 test identities: exact/+1 file/shared bytes, physical frame
counts, frame size, failed-read prefixes, duplicate-ID comment amplification
and normal retention, Git stdout/shared/stderr limits, an owned direct-child
timeout, delivered argv/environment, real nonrepository/unborn/no-origin Git,
and exact event/comment source identity with error-to-zero-row behavior.
The timeout control deliberately cancels its owned direct child. Shell-based
fixtures do not qualify native Windows runtime behavior.

Matching validation on pinned Go 1.27.2 passed all 39 activity-package test
identities normally and under the race detector, and nine real-CLI/design
identities (six CLI arms, their two parents and the stable-Mission document
gate). The identical CLI controls now retain exact-project rows across both
output and global source-window starvation, preserve unscoped behavior, reject
an unknown project and keep an empty target empty. Affected-package vet and an
actual command build passed. Every run completed naturally with unchanged
source pins and no surviving owned process group.

The first complete-package attempt is retained as an INVALID timeout fixture:
its test-only 25 ms deadline expired before the fake child delivered its start
marker. It was not a product RED. The corrected instrument uses the unchanged
production two-second deadline, requires the child's start marker and typed
deadline outcome, and proves the same executable's quick healthy opposite at
that same bound. Both corrected normal and race runs passed. The earlier
finite sample and both Go toolchain baseline receipts remain separate.

These focused results do not claim a full repository test run, native Windows
qualification, normal-hook completion or integration before those steps occur.
The broader project-homepage Mission remains open for generated feed contracts,
freshness/paging semantics and the mounted Roadmap view. Browser permission,
archive privacy authority, provider calls and theme behavior are outside this
unit.
