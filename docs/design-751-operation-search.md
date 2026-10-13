---
status: implementing
mission_id: m-065a6f45
---

# Literal search of one selected external archive operation

## Trigger, evidence and mechanism

The owner requested a coordinated local source-and-fixture batch. Mission
751 already admits reviewed archive writes, exact operation inspection and
exact item reading. Mission 752's accepted reader requires an operation and
item selector; neither accepted CLI owner can find text within that selected
operation. The source inventory found no external-archive search. Reusing
native History would invent resumability for opaque external documents.

This unit adds a bounded literal search over one explicitly chosen operation,
using the existing lock, strict ownership evidence, two-pass observation and
stored-record validator. It does not enumerate operations or source trees.
Private storage/apply/filesystem writers and the separately owned Cursor
review UI are excluded. Root owns selected roadmap edits and integration.
The fresh durable workbench starts at whole407c7a9c; this design was its first
implementation write. Root subsequently added pending task t-72ad097c through
the isolated roadmap CLI. No original task or Mission is closed.

## Contract frozen before implementation and controls

`ArchiveStore.SearchOperation(ctx, operationID, query)` reads one selected
operation's existing evidence. The query is nonempty valid UTF-8, at most
512 encoded bytes. Matching is case-sensitive literal substring matching:
no regular expression, folding, Unicode normalization, tokenization, or
concatenation across fields or turns. Whitespace and Unicode scalar values
remain literal. Search only Conversation.Document, each Turn.Text, and
inactive Rule.Content. Titles, source paths/IDs, origin/parser/fidelity labels,
attachments and references do not participate and are never fetched.

Admit query, context and selectors before I/O. Reuse stableArchiveOperation's
existing-only cooperative lock, two full identity/hash passes and final root/
lock checks. A private retention selector retains bounded payloads for search;
content-free inspection and the exact-item reader keep their prior behavior.
The unchanged per-pass 8 MiB payload and 8 MiB actual-metadata budgets, strict
256-item intent limit and generated destination admission apply. No new
on-disk format, root resolver, read path, writer or ownership authority.

Search only current `owned_matching` items. Count `absent` and
`unverified_present` items explicitly without decoding/searching their content.
Every owned item must pass the unchanged strict external-record decoder,
even when its text would not match. Corruption, drift, unsafe metadata, busy/
missing lock, cancellation or unsupported host refuses the entire result.
Never return partly certified matches. Completion remains historical and is
not a search/ownership predicate. Earlier-operation no-op/duplicate items
preserve each selected index and their proof's actual creating operation.
Decode and text-scan each distinct generated destination once per search;
aliases cannot multiply payload parsing work. Locator fidelity/loss slices
are detached per item. These caches exist only within the current call.

The result has selected operation_id, non-null ordered `matches`, and summary
counts total_items/searched_items/skipped_absent/skipped_unverified/matched_items.
Each locator contains index, archive_id, ownership_operation_id, platform,
parser, kind, representation (conversation only) and declared fidelity. At
most one locator is emitted per matching item, so at most256 locators, even
when one record has many matching turns or repeated text. No query, snippets,
titles, source paths, owner/workspace labels, document/turn/
rule bodies or attachment references are emitted. Fidelity/source labels are
declarations, not a vendor export certificate. A literal hit is private data
and can reveal that the selected text exists, despite absent snippets.

CLI: `commandem import --search-archive ROOT --operation-id HEX64 --query TEXT
--json`. Require explicit canonical root, exact operation and query. Response
format `commandem.external-archive-search`, schema_version1, mode read_only,
search. Run standalone before both main and execute startup owners; do not
read stdin, privacy/preferences/registry/dotenv, provider state or source files.
Read-only searches do not create retained state or reset ambient Standard,
Strict or Incognito. Mixed modes/privacy/writer flags refuse before I/O.
All import-family scanners consume new string operands even `-`, `--`,
`import` or another mode spelling. A query-only import is a startup-free
invalid search; unrelated verbs/literal delimiter retain existing boundaries.
Invalid invocation exits2; observation refusal exits1 with empty stdout and
one fixed content-free categorical stderr line. Successful locators are
private output. Output transport can inherently fail after partial bytes;
observation errors emit none.

## Preregistered criteria and falsifiers

| ID | Required pass | Delivered control that can falsify it |
| --- | --- | --- |
| S1 | Pure bounded literal admission and genuine text matching | Healthy documents, turns and inactive rules hit; miss/case/canonical-equivalence/across-turn and metadata-only controls do not. Exact512 UTF-8 bytes pass and one-over/invalid UTF-8/empty refuse before fixture I/O hook. |
| S2 | Current proof ownership, honest skips and prior-operation attribution | Genuine Apply healthy controls calibrate; missing proof, changed bytes and equal-byte distinct inode remain excluded with exact skip counts. Removing only the owned-state filter must make the actual replaced-target matching assertion RED. Absent target and interrupted proof-owned operation retain honest categories. |
| S3 | Strict owned schema and no partly certified output | Rebuild proof-bound malformed/active-rule record with real inspector first confirming ownership; search refuses zero result even when corruption is on a nonmatching later item. Compiled semantic-validator omission must make the active-rule search assertion RED. |
| S4 | Existing lock, bounded stable observation, no writer effects | Actual held independent lock, missing lock, root/target/metadata after-read drift and cancellation refuse zero result with trees unchanged. Genuine256 alias entries emit256 locators with detached fidelity; strictly decoded synthetic proof-bound padded payloads reach exact8 MiB and one byte more refuses. Compiled two-pass comparison omission must admit a delivered equal-sized between-pass text mutation and make the stable-result assertion RED. Existing inspect/read controls remain applicable. |
| S5 | Standalone actual CLI, private locator-only output and all operands | Genuine writer -> actual binary search returns exact labels/counts without bodies/query/path/owner echoes. Calibrated dotenv and stale-private-tree detectors; compiled execute and main omissions must produce intended startup-effect REDs before output parsing. Mixed/invalid flags, operand spellings and selector/token domains refuse without fallthrough. |
| S6 | Shipping and evidence integrity | Independent frozen-source review, restored focused/race/full unfiltered CLI/e2e/vet/build, exact pin checks, normal DRYRUN hooks/immediate land and roadmap union. Only the new bounded task can close; originals stay open. |

Write criteria before source/control runs. Compile/fixture/preflight errors
are retained as invalid qualification, never substituted for qualifying REDs.
No test, compiled control, build or shipping gate has run for this unit yet.
Heavy phases wait for root's explicit serialized handoff from current Swift
work. Source authoring and read-only independent review may proceed now.

## Limits

Coherence covers cooperating writers during the lock interval, not hostile
same-UID/ABA atomicity, post-unlock freshness, ACLs or rollback authority.
Reads can affect atime. Query text is visible in the invoking process argv;
it is not echoed in output or persisted by this feature. No directory-wide
search, operation discovery, snippet ranking, native History/resume, provider
call, rule activation, attachment fetching, source re-read, installation,
restart, push, owner archive/data scan or live vendor/pilot acceptance.
All planned qualification uses synthetic private temporary fixtures.

## Actual outcomes

Source preparation only. Criteria and design written before implementation.
Test/build/control/commit/land results are pending and must be recorded from
actual natural receipts after serialized handoff.
The Cobra import flag record changes. After actual candidate `man --json`
review, root owns a narrow import-entry refresh of gallery/reference-cli.json
and the accepted cobracmd.go pin in gallery/docs-review.json, preserving all
unrelated source/content hashes. This targeted source/CLI review does not
assert globally fresh handbook pins or add any gallery checker promotion.

## Actual CLI reference review correction

A private compiled candidate exited 0 for `man --json` and explicit search help.
The actual man schema contains only verb names/descriptions/groups/project
selection, not flags. Its complete JSON is semantically identical to the existing
`gallery/reference-cli.json`; contrary to the preparation assumption, the two
new import flags require zero reference-entry changes. The reference bytes were
preserved. Explicit `import --search-archive - --help` shows the selected-root,
operation ID and literal query syntax, with no private input echo.

The existing reviewed manifest had inherited stale Cobra/reference hashes.
Only those two already-admitted source/data pins were rebound from the scoped
Cobra review and actual complete man/reference comparison. All other 184 hashes,
all membership, release/review/schema metadata and public/provider copy remain
unchanged. This is not a globally fresh handbook certification or new catalog
badge. Final source/data hashes and full acceptance remain required before land.

## Measured bounded qualification, 2026-10-13

The source-preparation-only statements above describe the preregistration
stage. The following natural receipts supersede that stage's pending test
status. Root adopted whole accepted `eddabacf` before qualification; all 16
candidate code/test pins and seven protected pins remained byte-identical.
The explicit adopted source manifest has SHA-256
`ff2296473f104b7763f5bef25d23195e487cc4f8940beb980c41fab45008d4d7`.
The later ledger and two approved review-pin changes are outside those 23
code/test/protected pins.

All qualification used synthetic private fixtures, exact cached Go 1.27.2,
the same pinned toolchain on nested-build PATH, an explicit GOROOT, private
HOME/support/temp/build cache, offline cached module sources, two Go jobs and
nice 15. Provider credentials and user PATH were not inherited. Scope was
released separately for each chain; concurrent foreign holders were observed
and not treated as whole-machine quiet. No owner archive scan, provider quota,
installed app, native UI, install, restart or push action occurred.

| Run | Actual result | Elapsed seconds |
| --- | --- | --- |
| Focused core search | 10 named methods, 34 passed test nodes / 28 leaf cases; zero failures or skips; natural exit 0 | 25.478 |
| Owned-state filter omission | Exactly one expected replaced-inode search assertion failed; natural exit 1 | 4.839 |
| Stored semantic-validator omission | Exactly one expected active-rule admission assertion failed; natural exit 1 | 16.803 |
| Two-pass comparison omission | Exactly one expected delivered between-pass payload assertion failed; natural exit 1 | 8.154 |
| Focused CLI search | Seven named methods, 65 passed nodes / 61 leaf cases; zero failures or skips; natural exit 0 | 43.222 |
| Execute early-route omission | Exactly the calibrated dotenv assertion failed; natural exit 1 | 22.473 |
| Restored execute credential selector | The same one method/leaf passed; zero failures or skips; natural exit 0 | 9.126 |
| Focused real-binary search | Five named methods, 20 passed nodes / 18 leaf cases; zero failures or skips; natural exit 0 | 21.169 |
| Main early-route omission | Exactly both canonical and legacy protected-tree assertions failed; natural exit 1 | 13.505 |
| Restored main startup selectors | The same two leaves passed; zero failures or skips; natural exit 0 | 5.280 |
| Affected core with race detector | 35 named methods, 197 passed nodes / 170 leaf cases covering search plus existing exact-item read/operation inspection; zero failures, skips or observed race diagnostics; natural exit 0 | 84.510 |

Node totals include parents; leaf totals do not. These are fixture-run times,
not production latency measurements. A normal nonzero exit in an omission
row is the intended behavioral negative, not a compile/setup failure or a
shipping acceptance failure. No invalid/unexpected result was substituted
for these negatives.

The ownership control first completed genuine Apply/healthy search and
verified an equal-byte different inode with unchanged size/mode/mtime, then
reached the unique forbidden-search assertion. The schema control explicitly
logged rebuilt hash/physical proof identity and the unchanged real inspector's
`owned_matching` result before active-rule admission failed. The identity
control delivered its after-read hook once, changed equal-sized bytes and
reached the expected failed-refusal assertion. Ownership and identity have
no added numeric delivery log: their preserved preceding fatal guards did
not fire, and their selected final assertion was reached. That supports the
bounded fixture conviction; it is not independent production telemetry.

The execute control calibrated the actual isolated dotenv loader, cleared
its synthetic witness and demonstrated that omitting only the early search
route loaded it again. Both main-control leaves explicitly logged detection
and restoration of an owned write plus exactly one pinned fake-provider
calibration event/exit 99, then failed their protected-tree assertion before
output parsing. That fake calibration is distinct from any real provider call.
Restoring the same routes made the same credential/privacy selectors pass.

Every compiled omission was restored before the next phase. All 23 pins were
verified after each control and at the final race terminal, including the
protected stored-record reader. No mutant was retained. Each owned Go child
was waited/reaped without signals; fresh process-group observations found
no remaining members. This is owned-resource closure, not a whole-machine
quiet certificate.

| Criterion | Verdict within the preregistered fixture scope |
| --- | --- |
| S1 | PASS: real literal hits/misses and pure UTF-8/query admission guards passed in the focused core and actual binary checks. |
| S2 | PASS: genuine/prior-operation ownership and exact skip controls passed; the equal-byte inode replacement convicted the filter omission. |
| S3 | PASS: all owned rows were strictly admitted or the whole result refused; proof-qualified active-rule evidence convicted the semantic omission. |
| S4 | PASS: lock/drift/cancellation, 256-item detached aliases and exact/over payload budgets passed; delivered two-pass byte drift convicted the comparison omission; affected race run passed. |
| S5 | PASS: actual private locator envelopes, retained privacy modes, string operands and refusals passed; execute and both main startup omissions were discriminated and restored. |
| S6 | PENDING: focused/source/race checks and scoped CLI reference review passed; full unfiltered CLI/e2e, vet/build, normal mandatory hooks, final byte/roadmap verification, commit and immediate normal DRYRUN land remain required. |

### Frozen source and saved receipt binding

These observed source hashes describe the candidate at the bounded runs;
later integration must verify its actual resulting bytes rather than silently
equating a new main/rebase identity with this snapshot.

| Source | SHA-256 |
| --- | --- |
| `internal/platformimport/archive_operation_search.go` | `db5b7fbb87989285e0a3e3ded69b3e47d70ea4abc960f629a6c952f66d63b687` |
| `internal/platformimport/archive_operation_inspect.go` | `d7a90de3dffb813621575db1ab8230905f1a5ea3ba92f1c6a99aa9d6a7117983` |
| Protected `internal/platformimport/archive_item_read.go` | `51608ec96662c295f12c1bafea3a9aec34d75148e21b91061c42b0cd719f1c7b` |
| `cmd/commandem/import_archive_search.go` | `e824c32643687a26096a7e48a447d75f3887f0f2a12a42df7d4ed4532c0be2d1` |
| `cmd/commandem/cobracmd.go` | `cf29750576ca1ea9799ce6adf9c312b32908b1d64af7b9d1d9996ea5a8a3bfdb` |
| `cmd/commandem/main.go` | `5078f576fc2d2c1f1c9e9a110923a57762ce5e927ad1f86d1f3502e6dea9d317` |
| `internal/platformimport/archive_operation_search_test.go` | `e71089a31e18417799a40d843e7cef7cdb1b52a432b2d29d735255aa5727f8e3` |
| `cmd/commandem/import_archive_search_test.go` | `fd0137159c9e4262fd4dced1b8ea5b1db0d2d63c1b80a54db275bf65f45e8519` |
| `test/e2e/import_archive_search_test.go` | `bd8882c3ca7926dacf5e0be4bcb4288cd9231f3e5888bce7eb869087f291e8cb` |

Private actual receipts retain exact command, reservation, toolchain/environment,
mutation hashes, natural terminal, elapsed time and post-run restoration.
They are evidence artifacts, not shipped application state.

| Receipt | SHA-256 |
| --- | --- |
| Focused core | `61e61774f61148bb11da009504fdbe859e9ab5b71f642b16eb2d27304019f7ae` |
| Ownership omission | `9cc190395027e0c93e86f9e819a4ffb8517bc790e4b80a9e73d9b84afafa363e` |
| Schema omission | `964e9a9100ebe8f72c1e306e62ee974c30d20944490e6a487fa319b9e6e9cb75` |
| Identity omission | `bf9aff5c4637fa624535b578934a563a0b7c0046c65f916fa1947217fec9788e` |
| Focused CLI | `7f2b35dffa154b995e176458ea586b0e714a2fb4bfe8cefd5e087760245e2391` |
| Execute omission | `8447ea09c3c0c90f85fc8b80e42b2c5bf0ac60b877dac0a83092fd05d82cebb7` |
| Restored execute | `0c661d620c295e7347450b7b6c33ae36033c1bc2438100d3cf82028c211c5b18` |
| Focused real binary | `44e4a49176dbed3e656186aa6fe2ac793cfc074bba8516973a20c9dbdb9b5c9a` |
| Main omission | `6f5bf82c3de35c8b3f48dc177318636cec2cd0bd026a952272af69e8ae7b5c7a` |
| Restored main | `89388c52d5bfa892dc991ce38d9edf14676cfb75a16cfd21cf0cb1dc2e55c5ef` |
| Affected core race | `9bce5b0d9f8440541b3597fb830878991ca39f35a2c208f66683905e260e235b` |

Pending task `t-72ad097c` and the broad Mission remain open. The existing
cooperating-writer, atime, argv/query visibility, private hit, no native resume,
declared source/fidelity, no live export/provider and no global handbook
certification limits remain unchanged. The measured tests do not close them.

## Final merged-source regression acceptance

The integration owner adopted whole accepted 50ef4c84, including the complete
753 and 610 units and foreign A2A records. Exact stash backup was retained.
Private three-way snapshots were independently reviewed before adoption:
only main and Cobra changed from the original candidate, to the predicted
semantic union below. All other owned source/test bytes and all seven protected
archive writer/item-reader hashes stayed exact. The main union preserves both
archive search's early route and 610's preview cleanup admission; Cobra retains
the accepted Swarms/roadmap definitions plus this unit's two flags. Existing
import/sync valued-operand declarations did not change.

| Final merged source | SHA256 |
| --- | --- |
| cmd/commandem/main.go | `bb1bc1c7d5e3435264274f019bdf3bcb3ae3dab2b2c5ecc1892b968dc63c3f5f` |
| cmd/commandem/cobracmd.go | `fced9cb872f4a9eb84d7225b76d100f5b6b64996902e3148c8beb946e3466b5e` |

The final compiled binary generated man JSON in an isolated private HOME.
Its verb-only machine contract is semantically identical to the existing
reference; the reference bytes remain SHA256 5e7800db. Only the reviewed Cobra
and unchanged-reference hashes in docs-review changed. All 186 members, the
other 184 hashes, dates/release metadata and public capability copy are
preserved. Flag syntax is not represented by that verb-only reference format;
no global restamp or catalog/provider certification is implied.

Complete unfiltered CLI/e2e returned 0 in 112.833s: 4,740 passing test/subtest
nodes, six existing skips, zero failures, both packages passed. All seven new
CLI methods and five real-binary methods passed, as did the reference contract
and 610 startup regressions on the actual union. Node counts are not uniformly
unique leaf counts. Final command build returned 0 in 6.817s and repository
vet returned 0 in 4.886s. Pinned Go 1.27.2/native absolute private HOME without
support overrides, jobs/GOMAXPROCS 2, nice 15 and uncached tests were used.

The registered affected archive race scope remains qualified: 35 named methods,
197 passing nodes/170 leaf cases, zero failures/skips, natural 0 in 84.510s.
Its core and protected reader/writer bytes are unchanged on the final union.
A subsequent EXTRA unfiltered platformimport race run was broader than the
registered archive scope. It was voluntarily stopped with SIGINT only to the
verified owned group after 401.776s while processing unrelated portable-preview
payload coverage. It had 671 passing nodes, zero skipped/failed test nodes and
one interrupted package failure, final exit 1. This is incomplete, not a full-
package race pass. The original qualified scoped race and every prior negative
remain intact. Final vet overlapped this extra run for 4.886s; no failure or
causal scheduling attribution is inferred. Every final direct child was reaped
and each corresponding owned group was empty after closure.

| Final receipt | SHA256 |
| --- | --- |
| final-cli-e2e | `ffc0f79e9baf18818b465362913139b96bb9211ee2eaf6d14033610d2171928c` |
| final-vet | `6246fb72afc54073650f51619a85f4c9304ab585fdc0a166961763333fc35b24` |
| final-build | `e3707074ee885de3eef6e2cd929f29905bf2511ed4f291ec45b0a7d743a21490` |
| final-core-race | `c775e8ff521d9b0ee338013e1155fcee44aa3988e2d257466cc175a0007a0391` |

S1-S5 remain PASS on their registered delivered omission controls. S6 is PASS
for the bounded source unit's final merged CLI/e2e, qualified scoped race,
vet/build, source/manifest union and reference verification. The interrupted
extra race is explicitly excluded from that acceptance claim. Normal mandatory
hooks, coherent commit and immediate DRYRUN land follow; actual terminals and
resulting main identity are recorded on the scoped board. Only t-72ad097c
closes. The coordinator's bounded-source policy does not certify whole-
repository green or clear the two separate inherited failures pending their
owners' fixes. Cooperating writers, atime/argv visibility, private hit counts,
declared provenance/fidelity, live exports/providers and native resume retain
their original limitations. No provider, app, install, restart or push action
was taken by this unit.
