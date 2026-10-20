---
mission_id: m-9a41596e
---
# Archived Codex capacity review

The coordinator requested recovery of four October 15 workbench archives on
October 20. This review compares the complete `claude-codexcap` archive,
including its dirty Swift diff, with main `81d4eb30`. Archive files remain
unchanged under the support directory's `orchestration/workbench-archive/`.
Their hashes, reconstructed file hashes and current file hashes are recorded
in `orchestration/evidence/codex-archive-recovery-20261020/INVENTORY.json`.
No provider call or runtime experiment was needed for this source verdict.

## Committed work: superseded

| Archived files | Main evidence | Verdict |
| --- | --- | --- |
| `internal/agents/agentproxy.go`, `turnretry.go`, `turnretry_test.go` | Main `590949faa` implements explicit rejected/admitted turn admission, with `codex_capacity_retry_test.go` and `turnretry_admission_test.go`. | Superseded; do not restore the broader old retry loop. |
| `internal/agents/transient.go`, `transient_test.go` | Capacity classification is now typed through `CapacityError` and the admission wrapper. Infrastructure classification remains separate. | Superseded for this archive's capacity purpose; absence of the old substring additions is intentional. |
| `internal/agents/codexapproval.go`, `codexguarded.go`, `codexapproval_test.go` | Archived `27fc230a` is patch-equivalent to reachable main `9e027b981`. Later `a228553d`, `1f4585db`, `d50b66f7`, `5da70700` add sandbox, deny-rule, sub-agent and notice hardening. | Already shipped and subsequently hardened. |
| Two `commandem.toml` patches | Current tracker already includes the newer recovery history. | Drop old metadata replay; do not replace newer records. |

The suggested commit `3c83a8a4` itself is **not** an ancestor of main. Its
integrated counterpart is `590949faa`; use that reachable commit for shipped
claims. The archived retry loop allowed session identity to stand in for
input admission. Current code requires matching admission evidence and
refuses unknown admission. Restoring the archive would weaken that boundary.

## Dirty Swift work: drop this implementation

The dirty diff changes `ChatActions.swift`, `ChatModelCapacityBanner.swift`,
`ChatPrefs.swift`, `CommandemChatPane.swift`, `Snapshot.swift` and
`ChatCapacityErrorTests.swift`. Those lower-effort additions are absent on
current main, so they are not described as already shipped.

The draft takes the previous element of an effort array and labels it a
lower effort. Its own test expects `minimal -> default`; current preferences
define default as leaving the choice to the provider. That transition is not
known to lower effort. Catalog availability also does not establish a
relationship between reasoning effort and transient model saturation. The
second added test calls only the existing retry staging primitive, rather
than delivering an effort change and receiving the interrupted prompt.

The coordinator accepted DROP for these six dirty files. Keep the original
idea as unqualified future work: an explicit user-directed effort change may
be useful, but would need a provider/model-specific ordering, honest default
semantics and receiving-side recovery controls. This review adds no such UI
and makes no claim that lowering effort relieves capacity pressure.

Task `t-332f8d72` closes the archive review only. No archived file was deleted,
no old Mission metadata was replayed and no production source was changed for
this verdict.
