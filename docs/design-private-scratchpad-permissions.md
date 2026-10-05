---
mission_id: m-bc37d675
---

# Private scratchpad file permissions

## Trigger, evidence and mechanism

The product roadmap calls Notes private by default. The legacy `notes` append
path passes mode 0644 to the generic append helper, whose containing directories
also use ordinary 0755 creation. Existing permissive files retain their mode.
The newer native content-bearing Notes store already writes 0600. The legacy
path therefore has weaker owner-only file permissions; this does not establish
that another person actually read any Note.

## Narrow change

Only explicit legacy scratchpad append changes: create owner-only 0600 files
and tighten the exact validated existing scratchpad before appending. Validate
the opened target rather than relying only on a path-stat check. Refuse symlink,
non-regular and unsafe aliased targets before chmod/write; preserve all existing
content and the normal timestamped-line format. Do not change generic store
behavior for unrelated callers.

Read, list, JSON and clear semantics remain unchanged. Reading an old file
does not silently migrate or chmod it. No native-store migration, provider
request, shared audience, new persistence layer or recursive permission sweep
is introduced. Permission hardening is a filesystem privacy property, not an
airtight sandbox against a process with the owner's full filesystem authority.

## Acceptance

Retain a failing old-source permission control before the fix. Unit and actual
isolated CLI tests must prove new-file 0600, existing 0644 to 0600 with legacy
bytes preserved, unchanged read/JSON output and read permissions, and refusal
without modifying a symlink's destination or unsupported file. Grade failures
honestly: a failed write may have already tightened the validated file's mode,
but must not erase its previous content.

Run focused tests, full Go/e2e, scoped race, vet/build and Linux cross-build
before landing. This closes one bounded Mission 608 privacy-parity task, not
desktop/mobile migration or the broader collaboration parity task. Keep the
installed research CLI unchanged and suppress only automatic post-commit
installation, never the mandatory verification gates.

## Source acceptance, 2026-10-04

Landed as `e4b708f6`. Original-source Cobra and actual-binary controls were
RED for permissive permissions and aliased writes. The stable implementation
passed five new unit/Cobra controls and two real-binary e2e controls, scoped
Notes race (1.628 seconds), vet, native/Linux builds, and the uncached full
Go/e2e suite (e2e 271.946 seconds). Independent and integration-owner source
reviews accepted the four-file unit. Mandatory commit guards passed.

Explicit append creates or tightens only the validated regular, current-owner,
singly linked scratchpad to 0600. Missing directories use 0700; legacy owned
directories remain acceptable unless group/world writable. Existing bytes and
read/list/JSON/clear behavior are preserved. File/directory symlinks, hardlinks,
FIFOs, unsupported objects and unsafe ownership/directory modes are refused.
The descriptor and named inode are checked before chmod/write, but this is not
an airtight guarantee against a concurrent process with the owner's authority.

Mission 608 Task 12 (`t-54c98118`) is complete at source acceptance. Task 9's
broader migration, desktop/mobile and private-provider parity remains open.
The installed research CLI remains pinned, so installed/runtime delivery of
this append fix is not claimed. No study, provider or app process was changed.
