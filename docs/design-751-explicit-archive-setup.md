---
status: accepted
mission_id: m-065a6f45
---

# Explicit single-leaf private archive setup

## Trigger, evidence and mechanism

The owner asked to continue the roadmap. Accepted generic and Cursor import
preview/apply refuse `archive_setup_required` when the selected archive root
does not exist. The archive constructor correctly has zero creation effects;
there is no explicit provisioning owner. Add setup separately, never make
preview or construction silently create directories.

## Bounded contract and rationale (before code and controls)

`commandem import --setup-archive ROOT --privacy standard|strict --json` is an
explicit directory-only action before ordinary startup. It has no source
request, preview token, default support resolver or archive payload. Explicit
path and admitted privacy authorize only one empty leaf creation; import data
still requires a separate fresh preview/review token. Do not add a second
directory-consent token or pretend this is authenticated human consent.

Common API `SetupArchiveRoot(ctx, root, mode) (ArchiveSetupReceipt, error)`
rejects cancelled/nil context and unretentive modes before I/O. Canonical
absolute paths only; root `/`, `.git` leaf, aliases and malformed/known
credential paths refuse. An existing root is read-only `already_ready` only
after unchanged `NewArchiveStore` admission; unsafe occupants are never
chmodded, adopted as importer-owned payloads, truncated, overwritten or deleted.
Readiness certifies directory admission, not contained archive provenance.

For a missing root, select exactly one existing parent and one leaf. Every
ancestor must be ordinary, no symlink or Git marker; freeze identity/mode of
all ancestors and the opened parent. Immediate parent additionally must be
current-user-owned with no group/world-write or special mode bits; ordinary
0755/0750/0700 parents can admit an exact0700 child. Recheck named/opened
identities, Git exclusions, ownership/mode, cancellation and leaf absence
before one descriptor-relative `parent.Mkdir(leaf,0700)`. Never MkdirAll or
change process umask. Raced EEXIST is a refusal, not `already_ready` adoption.

Set `Created=true` immediately after successful mkdir. Check child identity,
current UID/exact0700, sync parent, recheck parent/ancestors and unchanged
archive constructor admission, requiring named/opened identity matches.
Successful outcome is `created`/`already_ready`, `Ready=true`; post-create
failure is `created_not_ready`, `Created=true`, `Ready=false`; other failure
is `not_created`. Do not erase evidence or claim rollback. Restrictive umask
may produce an unusable child; retain it, refuse and report honestly. Receipt
contains categorical outcome/booleans plus opaque binding digest only when
ready, never paths/raw errors. No root handle, journal, archive lock, namespace
or imported data is retained by setup.

The binding digest covers only version and admitted directory device/inode
identity. It is diagnostic, not a reviewed import token, privacy/ancestor
certificate or authorization; import still requires its own fresh review.

CLI has versioned `commandem.archive-root-setup` result, schema1,
`mode:explicit_setup`, real receipt and optional fixed error. Once the API is
called, preserve partial outcomes and nonzero failure; invalid invocation or
privacy refuses with empty stdout before root access. Reuse the existing
environment-only privacy helper (Incognito/unknown/Strict downgrade refuse).
Update all import-family classifiers to consume the setup string operand,
including `-`, `--` or `import`, with existing supported-prefix boundaries.

This is a cooperating-user named/descriptor boundary, not hostile same-UID
race/ABA protection, ACL inheritance/privacy certification, cloud retention
or a multi-file transaction. Existing root readiness does not certify content
ownership. Default location, recursive setup, existing-root repair, data UI
consent, automatic recovery/rollback and live vendor pilots remain separate.
No actual owner root is provisioned in qualification; synthetic temps only.

## Preregistered discrimination and acceptance

| ID | Pass requirement | Required delivered negative/calibration |
| --- | --- | --- |
| R1 | Explicit privacy and lexical admission before I/O | Private hook/counting observer unchanged for cancelled/Incognito/unknown/malformed/credential input; raw paths absent from output |
| R2 | One-leaf exact private creation and valid existing no-op | Actual0755/0700 parent and exact0700 empty child; no payload/journal/lock, no recursive parents; unsafe existing objects remain byte/mode exact |
| R3 | Frozen parent/ancestors checked before mkdir | Actual parent rename/distinct-inode replacement delivered after descriptor admission; omission of immediate pre-create identity check must make a no-directory-effects assertion RED |
| R4 | Collision and partial stages truthful | Actual late file/symlink/directory collision never adopted; post-create retarget/sync/refusal yields created_not_ready and retained effects; restrictive umask tested in isolated subprocess, no chmod/delete |
| R5 | Standalone no-startup/no-provider boundary | Calibrated dotenv and actual binary tree controls; compiled execute/main omissions produce expected startup-effect RED; mixed flags/known family operands refuse before startup |
| R6 | Metadata errors/receipts content-free | Actual converter and binary failures preserve Created, force Ready false, sanitize errors and exclude path/content canaries; output failure does not undo a created directory |
| R7 | Shipping and integration | Complete affected/new-scope race/full unfiltered CLI/e2e/vet/build at frozen source pins; normal hooks/immediate DRYRUN land, original/foreign roadmap preserved |

Compile errors, bad fixtures and failed preflights are not qualifying REDs;
preserve them separately. Only the bounded new setup task can close after
actual qualification/land; original recovery/rollback/data consent tasks and
Mission remain open.

## Qualification limits and retained initial errors

Independent library/CLI source review found no concrete blocker, including
retarget effects-before-receipt discrimination, late occupants, private
partial receipts and untouched existing roots. A separate test review confirmed
the isolated umask and fixture-cleanup ownership. Core tree snapshots certify
names/modes/bytes, not timestamps/inodes; individual retarget fixtures separately
prove their changed identities. The before-I/O hook counts boundary entry, not
individual system calls. Late collision controls place the occupant before the
final absence check; they do not inject the Mkdir-returned EEXIST branch.
`before_sync` interruption certifies that stage, not a failing Sync syscall.
Only the actual host runtime is qualified; other-platform runtime and ACL
inheritance are not certified by source review or build tags.

Initial CLI author checks contained two fixture mistakes: a calibrated helper
expected status2 while a valid-privacy malformed-root request reached core
status1, and a `.ssh` directory-name fixture was not known credential-shaped
text. Corrected invocation/credential-shaped fixtures then passed; neither
mistake was a production RED. Root's first private frozen command mistakenly
used `-p2` instead of Go's `-p 2`; it selected the no-Go-files repository root
and failed before tests. Its raw log/receipt are retained as invalid
orchestration, not an admission failure. Two preflight refusals launched no
tests. Subsequent commands use explicit `-p 2` and actually branch on refusal.
Final record verification initially used `comments` instead of TOML's actual
`comment` key and stopped before staging; correcting only the verifier allows
the actual prior-comment/raw-outside comparison. This was not a source/test
failure or authorization to replace records.

## Actual qualification, 2026-10-12

Whole accepted base `1a22726c` was adopted before qualification. The owned
stash `f3633dac` is preserved; source, original selected tasks and raw/semantic
outside-751 records were verified after restoration. Fifteen exact code/test
hashes were frozen. Each omission had its own hash map; all final fifteen
hashes were restored before the shipping chain. No source edits during gates.

| Criterion | Verdict | Actual evidence |
| --- | --- | --- |
| R1 | PASS | Invalid context/retention/lexical cases entered zero filesystem boundaries; healthy actual creation calibrated that observer. CLI invalid/privacy cases kept stdin unread, stdout empty and protected trees unchanged. |
| R2 | PASS | Actual Standard/Strict setup under 0700/0750/0755 parents created one empty exact0700 current-user leaf. Existing populated root was read-only, with foreign content preserved and no importer-ownership promotion. Unsafe/missing/Git/alias occupants refused without repair. |
| R3 | PASS, gate discriminates | Renamed opened parent and equal-mode replacement had distinct inodes. Omitting only the immediate pre-create check caused one intended directory-effects failure before receipt assertions; restored source passed. Ancestor identity control also passed. |
| R4 | PASS within stated limits | Actual late file/alias/private-directory collision, post-create replacement/mode/cancellation/Git changes, and stage interruptions retained truthful outcomes. Isolated process umask0700 created retained mode0000 and returned created_not_ready; no API chmod/delete. Stage/branch limits above apply. |
| R5 | PASS, both gates discriminate | Execute omission compiled and failed one intended credential-startup assertion. Main omission calibrated real binary detector writes plus a pinned fake child, then failed one intended protected-tree leaf (three propagated test entries). Exact-restored unfiltered CLI/e2e suites passed canonical and legacy startup, prefix operands/mixed-mode refusals, and separate fresh generic/Cursor previews after setup. |
| R6 | PASS | Actual partial converter, refusal/error and output-failure checks retained Created, removed readiness/digest on error, excluded private paths/raw faults, and did not roll back the physically created leaf. Binding is diagnostic only. |
| R7 | PASS | Complete affected packages, setup race, full unfiltered CLI/e2e, vet and build all naturally exited0 with exact frozen pins. Normal source hooks passed and immediate normal DRYRUN land exited0; accepted source be631cde is verified against the actual incoming parent, not inferred from test output. |

JSON test entries below include subtest parents, not only leaves:

| Gate | PASS / FAIL / SKIP | Natural wall seconds |
| --- | --- | --- |
| Initial restored setup library/CLI | 129 / 0 / 0 | 9.451 |
| Complete `internal/platformimport/...` | 590 / 0 / 0 | 23.441 |
| Setup library/CLI race | 129 / 0 / 0 | 17.782 |
| Complete `cmd/commandem` | 3401 / 0 / 0 | 48.279 |
| Complete `test/e2e` | 977 / 0 / 6 | 99.301 |
| `go vet ./...` | exit0 | 7.844 |
| `go build ./...` | exit0 | 1.929 |

The six ordinary e2e skips are TestRouteDeterministic and the existing
TestSiteDocsBrowser/TestSiteDocs637LocalStarterSearch/TestSiteLaunchBrowser/
TestSitePolishBrowser/TestSiteReferenceOfflineBrowser gates; no setup test
was skipped. This is not a complete `go test ./...`, Linux/Windows runtime,
live-vendor/data import, default-root/UI setup, existing permission repair,
ACL/privacy certificate or recovery/rollback acceptance.

Raw private logs, natural child receipts, original/final/omission hash maps
and later normal hook/land receipts are retained in
`/private/tmp/commandem-751-setup-evidence.l0BQXe/`. No owner directory,
provider/model call, profile/history, grant, application, installation or
push was changed by this unit. Only synthetic temporary fixtures were used.

## Source acceptance and integration

Source normally landed as `be631cdec756b185ba5efb11cc01be923925864b`
(original pre-land `b1bc7583`). Normal fmt/vet/mod-tidy/secrets/roadmap/workbench
hooks passed in 4.345 seconds; no owned Swift changes, so native/package hooks
naturally skipped. Post-commit was explicitly DRYRUN go1/swift0, installation
not run. Actual normal land exited0 in 0.483 seconds on whole incoming
`6a2bc229`, preserving the accepted ReadingAnchor source and Mission658 record.
All fifteen tested code/test hashes and the qualified design bytes survived.
Actual-parent verification preserved every prior751 task/comment and all
outside751 raw/semantic records. Main and workbench were clean/equal after
source landing; no installation or push was performed.

The wrapper's original seventeen-path post-land freeze returned2 solely
because safe incoming roadmap records changed commandem.toml. Its child
land exit0 and original negative wrapper receipt are both retained; compare
source pins and the actual parent record union rather than mistaking whole
manifest byte identity for source failure. The source commit body also
retained literal newline escapes from message construction; do not rewrite
landed history. The separate normal causal acceptance-record commit carries
an actual `Mission: 751` trailer and this exact source identity. No source
control, gate or test is replayed for either metadata correction.

Only bounded task `t-0ad031de` is done. Original Mission751 tasks remain open;
there is no implicit default, recursive provisioner, existing-root repair,
data consent UI, recovery/rollback, native-history import or live certification.
