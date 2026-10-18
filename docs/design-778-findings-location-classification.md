---
mission_id: m-ad137ec2
---

# Findings locations: absence versus unavailable evidence

Bounded Mission 778 child `t-6ec2ca01`. This is a location-classification unit, **not a bounded Git reader** or a complete Bug hunter workflow.

## Trigger and preregistration

The existing validator converted every per-file `git show` error into “does not exist at HEAD.” That contradicted its infrastructure-error contract when evidence was unavailable. It also counted the text that Git emits for trees and symlinks as source lines. Before baseline, criteria were frozen in `/private/var/tmp/cm-findings-location-classification-20261018/CRITERIA_FROZEN.md`: exercise actual private Git through exported `ValidateAtHEAD`, preserve real regular-file/literal-name and absent-path opposites, remove only a private fixture blob while independently proving its committed tree entry still exists, then distinguish an inability to read evidence from an observed missing location.

## Evidence and mechanism

On unchanged production, actual Git showed the committed `regular.go` entry and its exact object ID after that fixture's loose blob was removed. Reading the object failed, yet the validator returned a per-finding missing-path result with no invocation error. It also accepted a directory's Git listing and symlink payload as valid source line 1. Regular files, literal leading-colon/glob/newline/tab names and genuine absence behaved correctly.

The baseline exited 1: three semantic leaves plus their parent failed; two healthy leaves passed. This was neither a setup nor compile failure. The unavailable-blob error mapping is a reproduced contract defect. Requiring regular blobs and canonical root-relative citations is an explicit, more precise source-location admission rule; it is not evidence that every previously accepted nonregular/alias citation violated an old promise.

## Change and effect

Before reading lines, inspect the exact path at the invocation's already-pinned commit with literal pathspecs and `ls-tree -z --full-tree`. A successful, complete empty selection means absent. Otherwise require one complete NUL record, an exact byte path, a full object ID, and a recognized mode/type pairing. Only ordinary/executable blobs are source files; trees, symlinks and gitlinks are known nonregular locations. Absolute, escaping, dot-alias and NUL-containing citations are invalid locations rather than alternative spellings that could name one entry and read another.

The actual line read still uses the same immutable commit:path, not a new consumed-blob-object adapter. Any failed tree observation, malformed/ambiguous/incomplete tree record or failed blob read is an invocation infrastructure error. No English stderr string decides absence, and raw Git diagnostics/blob bytes are not included in the new infrastructure errors. A genuine absent path still resolves when an unrelated committed blob is unavailable. Parse, the one-commit resolver and per-file cache remain unchanged in purpose; the parser and resolver bodies remain byte-exact.

The same real-Git table passed all six nodes after repair. Additional injected wire tests cover incomplete/extra/wrong-path records, invalid object IDs/mode/type pairs and a failed tree transport, proving fault delivery and that no blob verdict follows. Valid mode/type, executable/gitlink and 64-hex syntax cases are parser-response fixtures, not runtime qualification of those repository types. Noncanonical-path refusal and pre-cancelled context are covered. The existing mixed-revision and committed-versus-dirty-worktree tests remain in the full package checks.

## Qualification and limits

Final frozen source passed all 59 findings test nodes normally and all 59 under the race detector, zero failures/skips. Focused vet and build passed; all outer run groups were waited and absent, without timeout or signals. The earlier 52-node runs precede added injected wire-kind coverage and are retained. Counts and the later normal hook receipt are recorded with the unit under `/private/var/tmp/cm-findings-location-classification-20261018/`; no repository-wide suite or public launch is represented by those focused checks. The real-Git fixtures run on Darwin with SHA-1 objects. Windows runtime is unqualified; the POSIX symlink/response fixtures explicitly skip there. A 64-hex syntactic parser positive is not SHA-256 repository runtime proof.

Existing unbounded `Output` capture, inherited Git configuration/replacement behavior, per-command/process-tree/aggregate resource limits and same-UID repository mutation remain separate work. A trusted successful Git observation is not a namespace transaction or protection from a dishonest Git binary. The library still assumes structurally valid parsed findings (including positive line numbers); a direct caller bypassing Parse is outside this unit's contract. This does not verify bug merit, provision or approve a gate, export curated controls, collect worker reports, launch the flagship, call a provider or install anything. Broad T2 remains pending.
