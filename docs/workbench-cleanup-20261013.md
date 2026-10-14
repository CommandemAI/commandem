# Codex workbench cleanup — 2026-10-13

The owner requested retirement of idle workbenches after the hook integration.
The initial inventory found 62 Codex workbenches, including 23 with uncommitted
changes. A dirty directory is evidence of preserved work, not permission to
discard it or proof that its author is still active.

## Completed retirement

Removed 26 clean workbenches with the normal `commandem workbench rm` command.
Each removed HEAD was an ancestor of main. Both its HEAD reflog and newest
tracked source were over one day old; no live process working directory or
needed local evidence artifact was observed. These are bounded idle checks,
not proof of the complete history of read-only access.

The removed clean groups comprise 15 Mission 479 benches, two Mission 663
benches, seven Mission 751 benches, and two Mission 752 benches. Their measured
directory-size sum was approximately 21.68 GiB; this is not an APFS free-space
measurement.

Also retired four obsolete dirty workbenches after preserving exact tracked
patches and changed-file archives in private recovery storage:

| Workbench | Deliberate disposition |
| --- | --- |
| `codex-742-board-find` | Discard leftover draft; delivered feature retained on main. |
| `codex-742-links-find` | Discard leftover draft; delivered feature retained on main. |
| `codex-742-diff-find` | Discard leftover draft; delivered feature retained on main. |
| `codex-history` | Discard generated managed-block drift only; all prose outside the markers was byte-identical to its HEAD. |

The history workbench initially refused restoration because of an empty
index lock. The lock was over nine days old, with no open holder or live Git
process observed. After checking the recovery archive and unchanged source
hashes again, only that stale lock was removed. Restoration then succeeded.

All 30 removals returned success without `--force`; directory absence was
verified. No delivered feature, primary source, provider data, or Git stash
was discarded. Private backups remain outside Git and are not published.

## Preserved work

The completed hook integration remains available for its receipts. Root25's
Agent Builder core, unfinished chat adoption, and three hang-evidence benches
remain protected by their active work and receipt dependencies.

The remaining dirty workbenches were deliberately preserved:

| Workbenches | Reason |
| --- | --- |
| `codex-agentdef-core`, `codex-chat-adoption` | Other lane's active source and evidence. |
| `codex-772-template-audit`, `codex-772-conduct-audit` | Pending queued validation. |
| `codex-752-archive-search-ui`, `codex-752-cursor-review` | Unique unfinished changes. |
| `codex-account-status-billing`, `codex-slack-credential-hygiene` | Recent unfinished changes. |
| `codex-p2-private-app` | Foreign private workflow and evidence dependency. |
| `codex-602-notification-recovery`, `codex-610-batch`, `codex-610-nested-watches` | Historical owner or validation state unresolved. |
| `codex-615-saved-delivery` | Mixed note-delivery and speech changes; individual matching files do not establish whole-draft redundancy. |
| `codex-637-local-starters` | Mixed mobile gesture draft, partly matching main. |
| `codex-663-steering-baseline` | Potential retained negative-control fixture. |
| `codex-coordination-4b1446f3`, `codex-plan`, `codex-ux663` | Unique historical changes; ownership and retirement remain unresolved. |

This closes a bounded cleanup pass, not every dirty-workbench disposition.
There are 18 preserved dirty benches from the initial inventory after the
hook integration became clean and four obsolete drafts were retired. No
untested draft was committed merely to make the inventory look clean.

## Verification and limits

The checks were actual Git state, ancestry, timestamps, local artifact
references, process working directories, backup hashes, normal removal exits,
and directory absence. No product source changed and no product test suite was
replayed for this filesystem maintenance. The cleanup record receives normal
documentation, secret, roadmap, and workbench commit gates. Existing mission
acceptance and experiment results are unchanged.
