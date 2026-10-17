---
mission_id: m-29151c24
---
# Mission 777: permissions reader foundation

## Trigger and observed scope

Bounded child `t-e28439b3` advances original G8 (`t-ba7c7be8`), which requires a Go permissions-report reader and policy
catalog. On base `d5c6209c`, no `internal/setupstate` package or Swift
`PermissionReportWriter` exists. The existing contract is the account wizard
plan, sections 3, 5.1, 5.2 and G8. It assigns detection to the app and policy
to Go; a CLI must not probe Terminal's grants as if they belonged to the app.
The report is only supplied evidence, never permission authorization.

This unit owns new Go projection fixtures and this record only. It
adds no CLI, Swift writer, vocabulary/schema registration, global catalog
wiring, prompt, OS/TCC/profile/Keychain probe, provider call, or report write.
The original G8 and the whole Mission remain open.

## Criteria before source and execution

1. A supplied synthetic fresh report and fresh per-permission observation can
   preserve the reported `granted` state. The same evidence older than 24 hours
   or predating an explicitly supplied app launch must become `unknown` with
   a fixed reason. Missing launch/identity/schema evidence remains unknown;
   report freshness never refreshes an older permission observation.
2. Missing, malformed, unsettled or unsupported typed metadata cannot yield a
   grant. The package performs no filesystem reads or writes and cannot create,
   repair, quarantine, rewrite, or remove an app-owned report. The future writer
   decoder is deliberately not implemented.
3. Policy is source-defined: Full Disk Access is `not_needed` and must never
   become an offered grant; Input Monitoring is `test_only`. Missing report
   data cannot change these policy labels. Catalog callers receive copies.
4. Projection contains authored permission IDs, need/state vocabulary and
   fixed reasons only. Supplied raw signing names, identity fields, free-text
   diagnostics and planted secret-like canaries never reach projected JSON,
   errors or filesystem output. No raw report body is retained in results.
5. Each healthy/negative fixture reaches the same production projector.
   New feature absence is not a historical product defect. Before acceptance, a compiled, explicitly labelled private countercontrol that
   omits freshness/identity refusal must fail stale/prelaunch/unknown cases
   while the fresh healthy fixture remains admitted. A separate output-leak
   omission must fail the canary control. Missing-symbol compilation is not
   a semantic RED and does not qualify these controls.
6. Root serializes focused Go execution and reviews exact source/test pins.
   No tests, builds, provider probes, full/native gates, index or land actions
   run in the author lane before that handoff. Actual results, negatives,
   limitations and any corrected instruments are recorded here afterward.

## Explicit typed boundary (approved before implementation)

The account wizard names report metadata (`schema_version`, `written_at`,
`app_build`, `bundle_id`, signing metadata) and per-permission
`state`/`detected_via`/`checked_at`. No writer fixes the schema number,
permission collection encoding/IDs or designated-requirement hash key.
The coordinator therefore approved a **typed foundation only**, not a JSON or
file parser. `PermissionReport` and `PermissionObservation` are in-memory
inputs; they do not define a new on-disk report encoding. A future adapter must
bind the actual writer contract before supplying these values.

`ProjectPermissions(report, context)` accepts a caller-qualified report and an
explicit `PermissionContext`: current time, current app launch, expected app
build, expected bundle ID and supported producer schema. Missing expectations
cannot grant. Report and observation timestamps must be current, non-future,
not older than 24 hours and not predate the supplied launch. A schema must match
the explicit positive supported version; the foundation chooses no producer
schema version. Build/bundle equality is evidence matching only, not signer,
process, TCC or caller authentication. No signing metadata is interpreted.

The catalog uses the permission names and need classes in the existing wizard
plan. Internal permission IDs are Go policy identifiers, not claimed Swift
wire keys. A projection contains catalog-owned IDs, labels, need/needed-for,
state and reason codes only; it cannot return build/bundle/detection strings.
Unknown permission IDs are not promoted into the catalog. Supplied known
permission states are evidence, never permission authority or a prompt request.
FDA remains `not_needed` regardless of report availability or supplied state.

No speculative raw parser, report format, vocabulary registration or consumer
is added. G8 remains open for the actual producer binding, shared vocabulary,
Swift writer, CLI and app integration.

## Countercontrol recipe (source-ready; not run by the author)

Root owns the serialized Go slot. Use a private Go overlay or private copied
package so canonical source and fixture assertions stay byte-exact. These are
**instrument controls**, not reproductions of a historical permissions bug.

- Weak metadata baseline: replace only `permissionReportReason` in a private
  source copy with a nil-report refusal followed by `return "current"`.
  Run `TestPermissionsFreshReportedGrantAndIndependentUnknown` and
  `TestPermissionsReportStaleIsUnknown` through that same compiled API. The
  fresh control must pass; both stale/pre-launch arms must fail their actual
  metadata/freshness assertions. The missing/unsettled metadata group must
  also fail on this weak control rather than treating it as qualification.
- Output-leak omission: in a separate private source copy replace the successful
  observation's fixed `"reported"` reason with `observation.DetectedVia`.
  Run `TestPermissionsProjectionDoesNotEchoIdentityDetectionOrSigningCanaries`.
  Its accepted-grant witness must succeed first, then its real JSON canary
  assertion must fail. The original source must pass the same test.
- Freeze/restore the exact production/test hashes, then run the entire focused
  `internal/setupstate` package once on restored source, with affected race/vet
  only when the coordinator authorizes their serial slots. No full, native,
  provider, Keychain, TCC or filesystem-report probe is part of this unit.

The typed fixture's schema 7 is deliberately synthetic and bound by its explicit
context. Canary signing labels travel in untrusted input strings, never in a
new signing-object grammar. The package has no parser or file API, so malformed
raw JSON, actual app report files and schema producer compatibility are NOT
claimed by these controls. A future adapter must qualify those separately.

## Qualification

The author ran only the coordinator-approved serialized package slot using a
pinned cached Go 1.27.2 executable (SHA256
`516c1fbb53b5f8f4852f0c3c379d45bcff53a1032e5cd1a9ca1738f03ba07cb1`).
Every command used nice 15, GOMAXPROCS=2, `-p=2`, a private HOME/support/temp/build
cache, offline Go settings and an owned process group with a 180-second bound.
The preserved private evidence root is
`/private/var/tmp/cm-777-permissions-esnhe5g7`. PLAN, overlays, exact source copy,
JSON test logs, empty stderr logs, per-run receipts and RESULT are retained.
No command timed out or required a signal; every direct child was reaped and
its owned process group was absent afterward.

| Run | Actual result | Limit |
| --- | --- | --- |
| Weak metadata instrument overlay | Exit 1; healthy grant 1 PASS, exactly 20 intended failing parent/subtest nodes (18 negative leaves), no unexpected failure or skip; 10.025s | Deliberate new-feature instrument, not a historical product defect. |
| Raw-source leak instrument overlay | Exit 1; exactly the JSON canary assertion failed after accepted-grant delivery, no unexpected failure or skip; 0.450s | Deliberately copies detection text into the fixed reason field. |
| Exact restored source, package normal | Exit 0; 45 passing parent/subtest nodes, no failure or skip; 0.183s | Focused package only. |
| Exact restored source, package race | Exit 0; 45 passing parent/subtest nodes, no failure or skip; 13.971s | Go race detector, not OS grant verification. |

Times include their respective command/compilation work; they are not a
performance comparison. Counts include parents and subtests, not independent
samples. The production source remained byte-exact throughout all four runs:
`permissions.go` SHA256
`fd2ce088719cba5c198febeff29f8ddc5b469edbf3d6a1f3617d514ce59fa298`, and
`permissions_test.go` SHA256
`e9e35a093f67a087b2736ff33109fb94ff66f2932ff1a28cd9e0ae46cdda8a8c`.
Only this documentation result record was amended afterward.

| Criterion | Verdict and evidence |
| --- | --- |
| Freshness and qualified typed identity | PASS within supplied fixtures: fresh state remains reported; >24h and pre-launch inputs become unknown; exact 24h remains admitted. Weak metadata controls fail the exact stale/pre-launch and missing/unsettled identity checks. |
| Unknown/malformed/future metadata and nonmutation | PASS for typed inputs, including future schema, missing launch/expectations, invalid UTF-8/control/oversized identity, absent/future timestamps and observations checked after their report. Projection leaves its supplied report unchanged. No raw file/parser/writer exists to certify. |
| Source-owned need policy | PASS: FDA is always not-needed, Input Monitoring test-only, missing evidence cannot change policy, and catalog/projection copies resist caller mutation. |
| Content-free projection | PASS: accepted typed evidence carrying three source/signing canaries and an unknown private permission ID produces none of them in marshaled projection. The separate leak overlay fails that real assertion. |
| Instrument discrimination | PASS: both compiled omission controls give their specified semantic negatives; restored source passes matching controls and the complete focused package. |
| Bounded execution | PASS for the authorized package normal/race commands; resources closed naturally. Vet/full integration, normal commit hooks and land are coordinator-owned and not claimed here. |

No actual app report was decoded, no app/writer producer was authenticated and
no OS grant was probed. No CLI, native/vocabulary/schema integration, provider,
TCC, profile, Keychain, installed-app, full-suite or full-G8 claim is made.
Bounded child `t-e28439b3` is ready for coordinator receipt review; original G8
`t-ba7c7be8` and Mission `m-29151c24` remain open.
