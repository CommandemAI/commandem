---
mission_id: m-9a41596e
---

# Provider resume ownership: bounded recovery qualification

Mission `m-9a41596e`, task `t-9fe7058a`. Base `a1fb568f`.

Trigger: the retained `34e8603ad` recovery draft reports that non-Claude
resume IDs bypass the project ownership guard. Current source confirms
`ChatViaAgent` emits and forwards Codex/Gemini IDs after a cwd-scoped
history miss. The old draft is evidence to investigate, not acceptance.

## Criteria fixed before execution

1. Through actual `ChatViaAgent`, real Codex/Gemini adapters, and an owned
   executable fixture, a session evidenced only in another project's selected
   provider store must never reach the first resumed provider turn. A fresh
   turn must still execute, with `skipped_resume`, no false resumed/session
   announcement, and a notice explaining the directory mismatch.
2. The same executable observer must witness an own-session resume, a missing
   ID, and malformed/unattributable metadata retaining their existing resume
   behavior. Missing or uncertain evidence alone is not proof of foreignness.
   Exactly one fake turn completes in every case; no real vendor executable
   or network is involved. Compile/setup failures are INVALID, not RED.
3. Explicit account homes take precedence over ambient homes. Matching IDs
   in another profile must neither authorize nor refuse the selected profile's
   resume. Provider stores remain unchanged byte-for-byte.
4. Actual Git primary/agent worktrees are valid candidates in both directions;
   foreign repositories remain distinct. The current Claude primary-from-
   workbench guard must discriminate the missing-primary edge before repair.
5. Provider classifiers require exact IDs and trustworthy owner metadata;
   filenames, blank/relative cwd, malformed records, and symlink aliases must
   not create a false foreign verdict. Gemini's existing history and tmp
   project-root layouts are both covered. No change to vendor protocols.
6. Focused normal/race controls and applicable normal commit hooks pass.
   Root owns serialized full Go/CLI/e2e integration and final land. No live
   provider, installation, restart, push, or whole-Mission completion claim.

Expected baseline: criterion 1 fails semantically for both providers after
the fixture records the foreign ID in actual argv; own/missing/malformed
opposites pass. Failure to launch or observe the owned executable invalidates
the instrument. Retain all verdicts and raw logs privately under support
`orchestration/evidence/codex-foreign-resume-20261017`.

Duplicate-evidence refinement before its controls: a valid own copy wins. A
valid exact foreign owner still convicts when an earlier matching-name file is
malformed; corruption elsewhere must not hide that positive attribution. Only
no-positive-evidence cases remain unknown. The old draft and initial conservative
candidate are separately labeled contrasts, not current-main baseline results.

## Local qualification verdict (2026-10-17)

| Criterion | Verdict and evidence |
| --- | --- |
| Actual foreign dispatch | PASS after repair. Current-main baseline delivered all four foreign IDs to owned executable argv (Codex/Gemini, ambient/explicit account). Each produced a completed fake turn; own/missing/malformed opposites passed. The identical first 12 dispatch leaves then passed. |
| Missing/uncertain behavior | PASS for preserved behavior, not safety certification. Unknown/missing IDs still reach the existing vendor resume path. Final dispatch adds missing selected-profile coverage and actual provider-home receipts. |
| Selected account | PASS. Opposite ambient and explicit ownership cannot reverse the selected profile's disposition; selected missing data does not fall back to ambient foreign evidence. Selected transcript bytes remain unchanged. |
| Workbench candidates | PASS. Current-source Claude primary-from-workbench control failed semantically before adding the primary candidate, then passed. Final real executable controls cover both workbench directions for Codex and Gemini. |
| Attribution boundaries | PASS for 25 classifier cases: exact IDs, absent/blank/relative/malformed metadata, aliases, own duplicates, valid foreign records after malformed copies, both Gemini mapping layouts, conflicting mappings and JSON/JSONL. A known own copy wins; valid foreign attribution survives unrelated malformed copies; otherwise unknown remains unknown. |
| Integration | Focused normal selection: 56 test nodes PASS, zero failures/skips. Final expanded race selection: 97 nodes PASS, zero failures/skips, including existing Claude ownership and Codex steering/capacity controls. Counts include parent aggregates and subtests. Normal commit hooks and root full integration remain pending at this checkpoint. |

One initial invocation was INVALID before tests: disabling the checksum database
prevented auto-toolchain verification. The corrected invocation uses the already
cached exact Go 1.27.2 executable with `GOTOOLCHAIN=local`; no source was changed
to resolve that setup refusal.

The old `34e8603ad` Codex classifier was separately exercised against an exact
matching-name malformed record preceding valid foreign metadata. It returned
Missing and failed the intended assertion. The first fresh candidate continued
scanning but returned Unknown when malformed copies coexisted with positive
foreign evidence; the same test failed for both providers. This candidate
regression was corrected by giving valid own, then valid foreign, then residual
unknown/missing evidence precedence. Both negatives and matching controls are
retained; neither is described as the current-main dispatch baseline.

The production change checks the selected provider store once before hello and
the first turn, clears only a positively foreign external resume pick, and reuses
`skipped_resume` for the client's existing stale-pin repair. Freshly observed
session IDs produced by this invocation continue through the existing turn loop.
Claude's guard gains only the missing primary-worktree candidate. No vendor wire,
permission, account, retry or cleanup protocol changes.

Limits: local metadata attribution is not an atomic filesystem/provider lock and
does not certify vendor resumability, corrupted-store safety, exhaustive hostile
filesystem admission, or latency over arbitrarily large stores. The classifier
reads only selected session metadata and Gemini project mappings/transcripts;
it does not inspect credentials. No live vendor, installed app, Swift/UI gate,
installation, restart, push or whole-Mission completion was exercised.
