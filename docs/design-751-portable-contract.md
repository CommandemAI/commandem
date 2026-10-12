---
status: draft
mission_id: m-065a6f45
---

# Bounded portable import contract

## Trigger, evidence and mechanism

The owner requested migration from Cursor and other coding platforms. The
accepted plan separates an imported archive from a native provider session.
Mission 751's first task fixed the existing project discovery result; no
external archive contract existed at accepted base `36261eb5`.

This unit defines data admission before storage or CLI integration. A generic
JSON decoder would accept duplicate/case-shifted members, unknown runtime
fields and unbounded content without establishing ownership or fidelity.
The mechanism here is a strict, bounded, pure validator, not filesystem access
or an adapter to a vendor database.

## Criteria written before controls

| Criterion | Healthy case | Discriminating refusal/control |
| --- | --- | --- |
| P1 Schema | Version 1 with exact field names decodes once | Unknown/future version, duplicate/case-shifted member, null required member, trailing document and malformed Unicode refuse |
| P2 Provenance | Selected opaque platform/owner/workspace, parser and hashed relative source are retained | Missing owner, malformed hash, absolute/traversing source and conflicting repeated source descriptors refuse |
| P3 Bounds | Exact 2 MiB chat, 64 KiB rule, 8 MiB total and 10,000 turns limits are admitted; structural scanner admits depth 32 | One byte/turn/level above each bound refuses; 257 total entries refuses; strict schema independently rejects foreign nested shapes |
| P4 Archive identity | Structured turns or opaque document remain `external_archive` data | Native kind/resume/runtime/credential/MCP/hook fields refuse; document text cannot fabricate turn fidelity |
| P5 Scope | Global/project/nested/glob/manual source metadata remains distinct and every rule inactive | Active rule, inconsistent scope, traversal and unsupported activation without a loss refuse |
| P6 Fidelity | Every required fidelity field is explicit, missing/partial/unknown fields have categorical reasons | Missing/duplicate/foreign fidelity field, impossible timestamp/source-ID declaration and loss-free degradation refuse |
| P7 Privacy/errors | Known synthetic secret patterns refuse with code and schema pointer only | Injecting a synthetic token into text produces a refusal without including token, title, source ID or input value in the error |
| P8 Delivery/no effects | Actual Decode/Validate paths receive fixture bytes and preserve admitted content/order | Deliberately omitted validation must make the refusal assertions fail; pure API contains no I/O, process, credential or provider seam |

Controls are synthetic Commandem-format artifacts, not vendor-export
certification. Before implementing enforcement, a deliberately permissive
scaffold will be run against the unsafe-admission assertions as an omission
control. Its expected failed assertions are evidence about the test instrument,
not a previously shipped Commandem defect. The same fixtures then exercise
restored enforcement. No scaling or live provider call is part of this unit.

## Public interface and bounds

`internal/platformimport` exposes `Artifact`, `Decode([]byte)` and
`Validate(Artifact)`. Both return content-free `ValidationError` values with a
categorical code and fixed schema pointer; neither performs filesystem reads,
writes, credential resolution, network access or process launch.

The envelope has exact format/version, a selected source platform and opaque
owner/workspace IDs, parser ID/version, conversations and rules. Each entry
has a relative source path, declared source SHA-256 and byte length, and an
optional original source ID. Conversation representation is either ordered
text turns or an opaque document. Opaque Markdown without a qualified turn
grammar is a document with explicit unknown metadata, not invented user and
assistant turns. Rules retain their original text and source activation/scope
metadata, but `active` must always be false.

Pilot limits are frozen at 2 MiB per chat, 64 KiB per rule, 8 MiB of declared
distinct source bytes and of encoded/normalized data, 10,000 turns per chat,
and 32 JSON structural levels. The normalized bound counts all represented
strings, including source IDs, timestamps, scope paths/globs and categorical
metadata, not only body text. This contract additionally limits the envelope
to 256 entries as conservative initial admission protection. This is not a
vendor or full-history product limit. Bounds are fixed constants; callers
cannot silently raise them. Source bytes count once only when all descriptors
for the same path agree in path, SHA-256 and byte length. Per-entry original
session IDs may differ when one physical export contains multiple chats.
Normalized entry text is bounded separately;
JSON escaping can hit the envelope limit before the source-byte limit.

## Honest boundaries

- A syntactically relative path is not a filesystem ownership/symlink proof.
  No path is resolved or traversed here. Later selected-file preview/apply
  owns descriptor safety and source-to-project mapping.
- A valid declared SHA-256 is not verification of source bytes. No original
  file is read. Later preview/apply must bind actual selected bytes and review.
- Fidelity is a parser declaration. Structural consistency is checked, but
  this unit cannot certify a vendor export or discover hidden omitted turns.
- Timestamps are source strings, retained verbatim after conservative lexical
  RFC3339 and calendar validation: two-digit hour, dot fraction, offset hours
  00-23/minutes 00-59, uppercase `T`/`Z`, at most 64 bytes. Leap-second text is
  declined by the calendar validator, not silently changed. Fractions are not
  rounded in retained output. Explicit UTC parsing avoids the lazy `time.Local`
  timezone/environment/file-loading path. This purity finding is source-chain
  evidence, not an observed OS trace or a claim about a live app.
- Tool-labelled text is inert prose, not proof of tool execution. Structured
  tool history cannot be graded preserved by this text-only contract.
- Rule activation metadata is retained as data. No rule, hook, MCP command,
  startup action, trust grant or credential is activated or migrated.
- Known-token detection reuses the existing deterministic redaction rules,
  independent of display opt-out. It is not an exhaustive secret/PII scanner.
  Errors contain no payload values; accepted artifacts are private content,
  not safe-to-publish exports. Relative filenames and text can still identify
  a user, so future storage/receipts must apply their own privacy boundary.
- No CLI preview/apply, archive storage, collision transaction, rollback,
  UI, native resume, provider certification or broad Mission completion is
  claimed. Those remaining tasks stay open.

## Actual control chronology

Criteria preceded the permissive scaffold and fixtures. All Go runs used
`GOMAXPROCS=2`, `-p 2`, `nice -n 15` and child umask 022, with root-coordinated
serial compiler slots. Actual toolchain was Go 1.27.1 on darwin/arm64. Logs
were retained privately with mode 0600; their values below are package-reported
durations, not isolated wall-time measurements.

1. Initial omission control: the permissive `json.Unmarshal`/no-op validator
   admitted the injected native-session kind. The refusal assertion failed
   exactly once; healthy fixture passed (exit 1, package 0.011s). This is a
   test-instrument omission control, not a shipped product regression.
2. Initial enforcement: 58 PASS, zero failures/skips (0.541s). Further controls
   added total source/text/encoded bounds, shared multi-chat source provenance
   and metadata coverage; that intermediate 62-PASS run (2.741s) is not final
   acceptance of all P3/P6/P7 claims.
3. Independent review and source inventory identified aggregate metadata and
   metadata-token gaps. The whole-string budget and identifier/path/glob token
   checks had been added before the review message arrived. To avoid rewriting
   chronology, explicit post-implementation compiled omissions were tested:
   omitting only the string-budget guard let nine rules with 256 legal
   4096-byte globs each pass despite over 9 MiB of metadata (one intended
   failure, 2.392s). Omitting origin/parser token detection admitted a known
   synthetic credential shape as a syntactically valid owner ID (one intended
   failure, 0.011s). Both omissions were restored.
4. A newly delivered opaque-document counterexample was actually red before
   correction: retained original ID plus `source_ids:missing` was admitted
   (one intended failure, 0.008s). The consistent refusal now applies to both
   document and turn representations. Unknown provenance remains an honest
   conservative declaration.
5. Source review convicted `time.Parse`'s lazy `time.Local` path; explicit UTC
   parsing replaced it. The restored 64-PASS normal run (2.813s) and complete
   64-PASS race run (78.002s) were then closed naturally. Those runs precede
   the final strict lexical timestamp correction.
6. Independent stdlib inspection found that even UTC `ParseInLocation` falls
   back to Go's lax parser. Actual new controls for `+24:00`, `+00:60`,
   single-digit hour and comma fraction produced four intended assertion
   failures, zero unexpected failures (0.010s). Lexical RFC3339 admission now
   precedes UTC calendar validation; no original timestamp is rewritten.
7. Final source: complete package normal **69 PASS** (14 methods and 55
   subcases), zero failures/skips, exit 0, 3.126s. Final focused race on changed
   strict-timestamp/numeric-offset/Unicode paths: **6 PASS** (two methods and
   four subcases), zero failures/skips, exit 0, 1.040s. The prior complete race
   is not a complete-final-source race; proportional final race coverage was
   agreed by the root because the final change introduced no concurrency.

| Criterion | Verdict and actual evidence |
| --- | --- |
| P1 | PASS: duplicate and escaped-duplicate keys, exact-case names, unknown fields, missing/null false boolean and loss members, malformed UTF-8/surrogates, trailing JSON and wrong numeric version refuse; valid surrogate pair survives |
| P2 | PASS for declarations: selected IDs and relative path/hash shape checks; five different source-session IDs share one exact physical source and count its bytes once; conflicting byte/hash descriptors refuse; no filesystem/hash authenticity claim |
| P3 | PASS: exact/one-over source, normalized-string and encoded totals; chat/rule body/source caps, turn/entry counts and structural scanner depth; nine-rule metadata omission actually red and restored refusal green |
| P4 | PASS: source kind control red before enforcement, then fixed external archive; document and turns mutually exclusive; native/credential fields unknown; opaque document cannot invent role/order metadata |
| P5 | PASS for inert source metadata: global/project/nested/glob/manual/unknown fixtures admitted without activation; active/inconsistent/traversing declarations refuse; no rule application or vendor scope certification |
| P6 | PASS for internal consistency: explicit field/loss lists, missing/duplicate/foreign fields, timestamps/source IDs, opaque retained-ID/missing declaration, and newly convicted lax timestamps discriminate; tool execution fidelity cannot be preserved |
| P7 | PASS for known detector/payload-free errors: body canary and 13 retained identity/path/glob locations refuse without payload; origin/parser guard omission red; no exhaustive secret/PII guarantee |
| P8 | PASS for this pure contract boundary: fixture logs show actual Decode/Validate delivery and exact content/order retention; omission controls red; source call graph has no file/process/provider/credential operation, including explicit UTC parse; no OS-wide no-effect tracing or implemented preview claim |

## Retained evidence and frozen source

Private evidence directory: `/private/tmp/commandem-751-contract.RKA7YBt7`.
These are raw logs, not invented vendor transcripts.

| Log | SHA-256 |
| --- | --- |
| before.log | 568e22a8217f45890d288bb0f7848e6a24413eb492ddaf45f174d4376ea33fbb |
| treatment-1.log | 128845a6630db3e51b0db4f676abd2c8207fb9d36f88feb0b610bc08644a4a52 |
| treatment-final.log | baafc93b990636db2a89db679aa030e2b7fd28fdf6ea098e12b9ab667132f336 |
| metadata-omission.log | 16999e0857560a4205ec403405105c1e0b4d10f30e03697a1b5185cb753e2cf2 |
| metadata-secret-omission.log | 019c228d54c98aa44388853c6c628b6737e56ed5a259f57e603d4d6a655002dd |
| opaque-identity-before.log | 9d34bb30aee0cc02d34861037f75754e6bb945ba2c5b8a1b95b76aabd374ee40 |
| restored-final.log | fe64de5965b802068fceb716107b9607f14220dfce985d4fa9c893c186eca5b9 |
| race-final.log (pre-lexical) | 2821ff45846497d5928fd5a77d3ac7a154e878fba379529439564a736c962a51 |
| timestamp-before.log | bfec3bcedbaef2fe7569e83fa1783d6face3d9982f18f4dcf899f32c2ef92e4a |
| restored-lexical.log | c4ea00a2fc7d78c2a5127688f05a9493fa2893994ba65cbc383cab094dbf352f |
| race-lexical.log (final focused) | 95bbcae7d77675e7fc0c7fb5f8c93fd4775779e921269785c57d917e824d3f51 |

| Final source | SHA-256 |
| --- | --- |
| contract.go | b155337f1cf161e657fa975f8cb37c37da3df6055578922fad10d829607bd8d3 |
| json.go | ab3b35c5211e68216a87e1bc567b1bf57a1097b6a869cf69587dc3aa5a140f4e |
| validate.go | 98811f45e2257b8f9bb7212b5f90ce2908b1de739d6265c07549b3d725f3b2de |
| validate_test.go | e254bb90cbfc84bede73bf4cf148186dcb41170d7b6e75c113be7ca41046be7d |

All bounded compiler/test processes are closed. Final independent source
review is CLEAR on the four hashes above; root integration results follow.
Normal commit/land remain the shipping boundary. No install, restart, push, provider call,
personal source scan, archive write or broad Mission completion occurred here.

## Root integration acceptance

The complete uncached, unfiltered CLI suite passed (75.463s), followed
serially by the complete uncached, unfiltered e2e suite (137.240s), on whole
accepted parent `3f86b497` with the exact four frozen Go hashes. Repository
`go vet -p 2 ./...` and `go build -p 2 ./...` each exited 0 with empty output.
Ordinary summaries do not reveal individual case/skip counts, which are not
claimed. Repository-wide `go test ./...` was not separately run.

Private logs: `/private/tmp/commandem-751-contract-integration.ZXjcvb/`.

| Log | SHA-256 |
| --- | --- |
| full-cli.log | `4e462ce33ad5f0f3662cdada955135e65bf28f3af634222b8bb5b0c776dabb02` |
| full-e2e.log | `ac9725aa3f6474dfa788e1aa293bbe9185d37882d6175b8886a5193bd87bbef8` |
| vet.log and build.log (empty) | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |

Commands used jobs 2, `GOMAXPROCS=2`, nice 15 and child umask 022. This closes
only contract task `t-5ba0d528`; storage, actual selected-file preview/apply,
rollback, UI and provider qualification remain open. Final normal hooks and
immediate land use install DRYRUN; their actual receipts live on the scoped
project board, not a guessed acceptance result in this ledger.
