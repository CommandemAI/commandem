---
status: draft
mission_id: m-23b76060
---

# Cursor inspections mapped to the portable contract

## Trigger, evidence and mechanism

Mission 752 needs to connect its accepted Cursor source inspections to Mission
751's accepted portable artifact. Accepted base `6ca9268a` contains a bounded
MDC inspection and opaque Markdown inspection, but no mapper. Inspection
results retain actual selected byte hashes and lengths; the portable validator
otherwise checks only declarations. Rebuilding those declarations by guessing
Markdown roles or flattening rule scopes would create unsupported metadata.

The source-only workbench subsequently fast-forwarded to whole accepted main
`81b018f8`, preserving this unit's three new files. The adopted 479 successor
changes do not touch the accepted import contract or Cursor parser sources.

This unit maps explicitly supplied source labels and bytes through the accepted
parsers into `platformimport.Artifact`, then calls the accepted validator. It
requires a caller-reviewed opaque owner, workspace and source-project mapping.
The review flag records a caller declaration, not independent proof of a human
review or filesystem ownership. Project association is an admission prerequisite
and participates in import-local identity; the accepted portable envelope has
no project field and is not extended here. Destination project registration
remains a later caller responsibility.

## Criteria written before implementation or controls

| Criterion | Healthy treatment | Required discrimination |
| --- | --- | --- |
| M1 Reviewed association | Selected opaque owner/workspace/source-project labels reach the real mapper; accepted origin and parser provenance are exact | Unreviewed, missing or malformed mapping refuses with a zero artifact and content-free error; project association is never inferred from source prose |
| M2 Actual preservation | Accepted inspection receives each original byte slice; raw MDC/Markdown, exact relative label, computed SHA-256 and length survive; supplied bytes remain unchanged | Invalid bytes, path, extension, frontmatter and byte bounds refuse through the actual parser; no caller-provided hash can replace computed evidence |
| M3 Source identity | Import-local IDs are deterministic from source ownership, project, kind and label; ordering and content changes do not change a source's ID | Different ownership/project/source labels differ; duplicate selected source labels refuse; IDs do not become native session IDs, titles or timestamps |
| M4 Rule locality and losses | Root project/glob/manual declarations remain distinct and inactive; prefixed source locality survives in exact source path with unknown scope/activation and unverified loss; directories inside `.cursor/rules` do not become nested project roots | Relevance, ambiguous alias and unsupported metadata remain unknown or unsupported/inactive; nested vendor semantics are unverified; explicitly declared global/account/team/cloud categories cannot be promoted into project rules or activated |
| M5 Opaque archive | Markdown remains exact `external_archive` document text, empty title/original ID and no turns; role/order/timestamps/source IDs/tool history/attachments remain unknown with losses | Headings, timestamp-like text, links and tool-like instructions cannot become structured metadata or an execution; actual selected native export qualification remains OPEN |
| M6 Accepted admission and bounds | Every returned artifact passes the accepted `platformimport.Validate`; count and aggregate source caps are bounded before parsing; parent normalized-data bound remains effective | Known synthetic credentials in retained text/identity/path/globs refuse with zero artifact and no payload in errors; above-entry/aggregate limits refuse, not partial output |
| M7 Instrument sensitivity | Named tests log source categories actually delivered through the mapper | Temporarily incorrect scope mapping must produce an actual RED assertion on prefixed MDC locality, then the exact restored mapper must pass the complete package and race |
| M8 No effects | Mapper production call graph contains only parsing, hashing and accepted admission; selected command/link text stays inert | Owned temporary canary and fake-child/resolver instruments must detect injected write/launch/resolver controls before observing the mapper; measurements cover only these exact seams and fixture boundary |

### M9 follow-up criterion, written before its controls

After the completed M1-M8 phase, an independent preview review and mapper
self-audit identified a bounded-rejection issue: mapper preflight looks up
`seen[input.Path]` before calling the accepted lexical `selectedPath` check.
A caller can supply an oversized unmatched label, and a repeated invalid
label reaches duplicate refusal without reaching lexical admission. This is
a named source-ordering mechanism, not measured hashing latency or unsafe
admission. The current tested source remains frozen while the preview worker
owns the compiler slot.

**M9:** lexical source-label refusal must precede deduplication and aggregate
selection work. Deliver two identical labels above the accepted 1024-byte
path cap to the unchanged mapper first: the existing `ErrDuplicateSource`
result must make an expected `ErrPath` assertion actually RED. Then reuse
the existing `selectedPath` helper immediately before the `seen` lookup,
without editing either accepted parser. The same unchanged assertion must
pass, followed by the complete Cursor package and race. The source guard
placement plus discriminating error ordering supports a bounded lexical
admission claim; no hashing-latency or OS-wide performance claim is made.

M7 is a deliberate control of this new mapper, not a previously shipped bug.
Criteria precede production or test source and any compiler run. No full-scale
experiment, vendor call, real personal-history scan, native invocation, archive
write or installation is included.

## Exact scope and limits

The owned files are the new mapper, its tests and this ledger. Accepted MDC and
qualification parsers, parent contract/validator, CLI, storage, Swift, shared
master design and roadmap are unchanged in this partition. Root owns roadmap
recording, broad acceptance and normal commit/land after the compiler slot.

Inputs are Go-only structs, not a second wire format. Labels remain lexical
relative source declarations; no file is read, path resolved, symlink checked,
directory discovered, attachment fetched, credential resolved or rule applied.
Global/account/team/cloud rule extraction has no qualified parser in the
accepted source and therefore refuses explicitly. An explicitly declared
unqualified category is never promoted into project MDC. Source categorization
remains a caller declaration, not independently verified vendor ownership.
Declared supported
project MDC activation remains inert even for `alwaysApply: true`.

Pilot admission retains accepted caps: 64 KiB per rule, 2 MiB per Markdown,
8 MiB total selected bytes, 256 entries, 128 metadata lines and 64 parsed glob
patterns. The parent validator independently bounds all represented text and
metadata. Content-derived hashes are source evidence, not filesystem safety,
deduplication storage, conflict resolution or a transaction certificate.

Known credential refusal reuses the parent detector. It is not exhaustive
secret or personal-information detection. Accepted artifacts contain private
content and are not public exports. Relevance is unsupported in the accepted
activation vocabulary; original MDC retains that declaration while portable
activation reports unsupported with an explicit loss. Prefixed MDC location is
retained with unverified semantic scope, never certified vendor activation.

## Actual verdicts

The source-only implementation and independent root source review completed
before a compiler launch. Root then assigned this unit the first narrow Go
slot after the new 479 successor's actual closure. Fresh named compiler/test
and native-fixture censuses were empty at both ends of this owned phase.
These censuses are not a whole-machine quietness or absence-of-effects proof.

All commands used Go 1.27.1 on darwin/arm64, `GOMAXPROCS=2`, `-p 2`, nice 15
and child umask 022. Raw logs were precreated privately with mode 0600 under
a mode-0700 evidence directory. Package times below are Go-reported durations,
not isolated wall-time benchmarks.

1. The intentionally incorrect mapper changed only the prefixed rule's
   `Scope.Kind` from `unknown` to `project`. The real mapper compiled, passed
   parent admission, and failed the intended assertion in
   `TestArtifactMappingNestedLocalityControl` exactly once: actual exit 1,
   package 0.065s. Its log records `resulting_scope=project`, unknown source
   activation and inactive state. There was no compile error or unexpected
   failed assertion. This is sensitivity evidence, not a shipped defect.
2. Exact restoration was verified by the mapper SHA-256 below; test source
   remained byte-identical across control and treatment. Complete unfiltered
   Cursor package treatment exited 0, package 0.924s, with 20 top-level methods
   and 85 named subcases PASS, zero FAIL/SKIP. The new mapper contributes 12
   methods (including an inactive fake-child helper) and 55 named subcases;
   the remaining accepted inspection cases were unchanged.
3. Complete unfiltered Cursor package race exited 0, package 26.402s, with
   the same 20 methods and 85 subcases PASS, zero FAIL/SKIP and no reported
   races. The pinned fake child completed naturally through `Cmd.Run`; both
   package sessions completed naturally and no owned exec handle remained.

| Criterion | Verdict | Actual evidence and limits |
| --- | --- | --- |
| M1 | PASS, caller declarations | Ten unreviewed/missing/malformed/oversized label controls refuse; explicit equal labels are accepted; no source prose or default supplies an absent label; review/authentication and destination association remain caller-owned |
| M2 | PASS, supplied synthetic bytes | Actual accepted parsers feed exact raw CRLF MDC and opaque Markdown/hash/length/path into mapper, Validate and Decode; buffers remain unchanged; malformed path/type/text/frontmatter controls refuse with zero output; accepted parser bounds remain covered by complete unchanged inspection tests |
| M3 | PASS, import-local identity | Repeat and reordered source kinds retain identity/data; changed source text retains ID while its hash changes; changed owner/workspace/project/source label changes ID; duplicate identical and drifted labels refuse; no native or original IDs are manufactured |
| M4 | PASS, conservative source declarations | Eleven locality/metadata fixtures retain root project/glob/manual and unsupported/relevance distinctions; prefixed glob/manual/unsupported metadata retain exact source path/raw bytes but unknown scope/activation and unverified losses; ten explicitly unqualified source kinds refuse; no global flattening or activation occurs |
| M5 | PASS, opaque document only | Heading/tool/code/link/timestamp-like input remains exact document text with empty title/original ID and no turns; all six unqualified fields retain actual inspection losses with unknown grades; real selected export qualification remains OPEN |
| M6 | PASS, bounded parent admission | All returned artifacts reach accepted Validate; seven synthetic credential locations refuse without private content or partial artifact; parsed traversing glob reaches parent scope refusal; exact/one-over per-file and entry bounds discriminate; selected bytes over 8 MiB refuse early and exactly 8 MiB of text plus metadata reaches the parent's independent normalized-data refusal |
| M7 | PASS | Compiled incorrect nested-scope control is actually RED with the intended assertion; exact restored mapper, complete package and complete race are GREEN on unchanged test bytes |
| M8 | PASS, exact fixture boundary only | An actual owned-file write, pinned harmless test-child launch marker and synthetic resolver callback each make their corresponding observation positive; actual mapper under the same observations leaves all three negative; production source call graph contains no I/O/process/provider/resolver operation; no OS-wide absence-of-effects claim |

The no-effect instruments cover only the two owned temporary file witnesses
and the explicitly counted synthetic callback. They cannot certify absence of
unobserved OS reads, arbitrary outside writes or unrelated children. The
production mapper has no resolver/launch/file seam; calibration effects are
test-only injections after the actual mapper call. The fake child runs the
exact test executable with a two-variable synthetic environment and writes
only its owned marker. It does not invoke a vendor, application or provider.

## Frozen source and retained evidence

Private evidence directory: `/private/tmp/commandem-752-mapping.GMWqqeYH`.

| Artifact | SHA-256 |
| --- | --- |
| `nested-red.QNbmCiIl` | `605e363745d9e6a42755218cf5da071aab96f27e22a97c923720d4a15826b302` |
| `package-treatment.QEUuZKyC` | `3a1076486c38b1193d5e5bb7b20b26df5dd55d50053a5a16763906ad4907a385` |
| `package-race.7a4KxdKG` | `5ac70565692a25811e0c45d369b1f5a6861c88a11fc5b70fc91c777d15e759af` |
| Incorrect-control `artifact.go` | `003394978b7064e0678542752ee6c66b43bb4d95707b8eb561b007508c22c334` |
| Restored/tested `artifact.go` | `cd2d308b4959f42d598149bec421346c2ccc3f2eba286771661e8e2702fb3ab2` |
| Unchanged control/treatment `artifact_test.go` | `efa214395acd751ae948c7e82208b5669708e82897f43876f72156cf2a19069f` |

Accepted parser/source pins remained exact through the mapper controls:

- `mdc.go`: `07fcd91936b649ecdbd97526b875f7ff0dd341e3091caacc5b23a091f66103e5`
- `qualification.go`: `fb01344426ecb0b77fff855a8c14a0a4b841faa77680abec853fe4b59f11b75f`
- `qualification_test.go`: `b310ec0d454735702ae425d3fd9ed96999c98c19c98be83cee6f309e46f3d012`

This short owned phase is CLOSED. Root full CLI/e2e/vet/build acceptance,
normal hooks and immediate commit/land are NOT RUN in this child partition.
The root-owned pending preparatory task is `t-8c00eef6`; its acceptance cannot
close original task `t-30532e06` or Mission 752. Actual exported-chat schema
qualification, selected-file preview/apply, storage, UI and native continuation
remain open. No personal source scan, vendor call, app install/restart, push,
permission change or archive write occurred.

## M9 qualification and final acceptance gates

The M1-M8 phase above is retained as its original evidence, not replayed.
For the M9 follow-up, the complete workbench adopted whole accepted
`7204f0e7c385a9f6f0e7fd4516650c0971261460`. The three owned files and the
accepted parser/parent pins stayed exact; the manifest retained every parent
byte and semantic record outside the sole pending bounded task.

The unchanged mapper actually compiled and received two identical 1036-byte
Markdown source labels. It returned `duplicate_selected_source`, making the
expected `invalid_relative_path` assertion RED exactly once. The control
exited naturally 1 in 1.133s, with no unexpected failed assertion. This names
the ordering mechanism: preflight deduplication hashes/looks up a label before
lexical admission. Both before and after still refuse the invalid selection;
this is not evidence of unsafe admission or measured hashing latency.

The only production treatment adds the existing `selectedPath(input.Path)`
check immediately after supported-kind admission and before `seen` lookup.
The accepted parsers, parent validator and assertions are unchanged. The same
M9 test then passed, followed by the complete Cursor package and race.

An initial green command supplied an incorrect expected mapper hash. The
private harness refused before child launch, exit 72. That attempt is NOT RUN
and is retained in `m9-green-1.receipt.json`; correcting the expected pin and
new output namespace did not change source or count as another treatment.

The first full end-to-end run found a genuine inherited documentation defect:
`TestNumberedDesignDocsCarryStableMissionID` refused the accepted parent's
`docs/design-479-python314-refusal.md` because it lacked YAML front matter.
The run exited naturally 1 with 700 PASS, one FAIL and six named SKIP in
78.888s. Shipping stopped before vet/build/record/commit/land. No mapper case
failed, no load-based cause was inferred, and this lane did not edit the
foreign document. Its owner subsequently added the required stable-ID header.

After authentic owner gate/commit/land resource closure, this workbench adopted
whole corrected parent `51c5df4be07375b2c7714a8e54d2de027769d897`, including
all intervening accepted source, not only the header. The mapper/test and six
accepted parser/parent pins remained exact. Final CLI/e2e/vet/build were run
serially on that base; the already-qualified M9/package/race controls were
not repeated merely because the parent advanced.

| Actual phase | Exit | Checks / outcome | Wall seconds |
| --- | --- | --- | --- |
| Unchanged M9 | 1 | One intended RED, no unexpected failure | 1.133 |
| Same M9 after lexical guard | 0 | 1 PASS, 0 FAIL/SKIP | 0.753 |
| Complete Cursor normal | 0 | 21 top-level methods + 85 subcases PASS, 0 FAIL/SKIP | 1.299 |
| Complete Cursor race | 0 | Same 106 nodes PASS, 0 FAIL/SKIP; no reported race | 22.384 |
| Initial full CLI | 0 | 2916 PASS, 0 FAIL/SKIP | 61.235 |
| Initial full e2e | 1 | 700 PASS, inherited header FAIL, six SKIP; retained | 78.888 |
| Corrected-parent full CLI | 0 | 2918 PASS, 0 FAIL/SKIP | 82.084 |
| Corrected-parent full e2e | 0 | 701 PASS, 0 FAIL, six named SKIP | 147.681 |
| Repository vet | 0 | Complete `go vet -p 2 ./...` | 7.202 |
| Repository build | 0 | Complete `go build -p 2 ./...` | 1.953 |

The six e2e skips are `TestRouteDeterministic`, `TestSiteDocsBrowser`,
`TestSiteDocs637LocalStarterSearch`, `TestSiteLaunchBrowser`,
`TestSitePolishBrowser` and `TestSiteReferenceOfflineBrowser`. These are
reported suite decisions, not added exclusions; no name-filtered CLI/e2e
acceptance or standalone full `go test ./...` claim is made.

M9 verdict is PASS for bounded lexical admission and categorical ordering.
Each actual child ended naturally, with source pins unchanged and its owned
process group absent. The private wrapper sets Go 1.27.2, GOMAXPROCS 2,
`-p 2`, nice 15 and child umask 022. Logs/receipts are ordinary 0600 in a
0700 directory. Named Go/compiler/link preflights discriminate the coordinated
Go partition; unrelated Swift processes were observations only. Neither those
censuses nor wall times establish whole-machine quietness, native acceptance,
OS-wide absence of effects or isolated performance.

Final private evidence is `/private/tmp/commandem-752-final.RDSjXD3h/`.
Every phase has a new raw log and actual exit/source/group receipt. Principal
raw hashes are:

- M9 RED `d4a5f412e310b6effe4676ae7fc0d2ea76c237e8a8d167797ae35c9811be1987`.
- M9 GREEN `8b1486940283cc4753e1d1599aedbf757edad54f3e72f7b8b33e0ace0f205dc9`.
- Complete normal `239c562c437d32784b0aff44134430a2305e4bd8e5dcf30d1fafef192b78cf28`.
- Complete race `48b0d0944f163c20b12489bdaca6e22b3e0283336a6aac13a025fce3c38236a6`.
- Retained e2e negative `704560ae28b2c78e554427d4e6a8d0668827fea61d1cd65bce78e9a6218d42f7`.
- Final CLI `32eded7931209a9fe74850c767fd4108d04d949119b3a935528cadbf83a728a2`.
- Final e2e `b1c309994e047606c0c28e7a5d7f48e2b84b7b473d781c7d4223578935f52563`.

Final mapper SHA-256 is
`511a939ff51ad7f3dc6e14a2966cec9f1c2d2a3a11d5df0a16f02740577d5ee2`;
unchanged test SHA-256 is
`785de8c308efe189f7a74522a66b009a302dbe5b0929c43626062874bf0e756f`.
Normal mandatory hooks and immediate workbench land remain the shipping gates;
their actual receipts and resulting accepted identity are retained separately.
Only bounded task `t-8c00eef6` is eligible for completion. Original Cursor
export-schema/pilot/import-UI/storage tasks and Mission 752 remain open. No
native continuation, actual vendor export, rule activation, provider use,
installation, restart or push is qualified by this unit.
