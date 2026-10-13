---
status: pending
mission_id: m-b4e341f6
---

# Offline exact-scope CLI capability inspection

## Trigger, evidence and mechanism

Mission 753's exact declaration contract, strict byte decoder and two offline
peer admission controls already shipped. At whole `5839654d`, no production
consumer outside `internal/agentcapabilities` imports that contract. An operator
cannot inspect an explicitly supplied external declaration through Commandem.
The existing `clis` surface checks installed versions and authentication, which
does not answer this offline metadata question and can launch provider probes.

This bounded task `t-5f6ba521` adds a read-only mode to that existing verb. The
request is independently supplied, so its expected scope cannot be inferred
from the declaration it is checking. Existing `Decode`, `Scope.Validate` and
`Declaration.Require` remain the complete declaration/admission authority for
this consumer. Their foundations and fake-peer controls are not repeated or
changed. Supplied evidence is provenance, not authenticated operation authority.

The durable workbench `codex-753-capability-inspector` begins at whole
`5839654d`. Owned paths are new `cmd/commandem/clis_capability_inspection.go`,
its tests, two small platform-specific input readers, new real-binary
`test/e2e/clis_capability_inspection_test.go`, and this design. Shared changes
are only the two `clis` flags/handler registration and early `main`/`execute`
dispatch. Existing normal `clis` behavior remains delegated unchanged. Matrix,
contract, decoder, transport, peers, provider runtime, Swarm and hang/sampling
paths stay untouched. Root owns the roadmap task and final TOML union.

## Frozen input and output contract

Only this syntax is added:

```text
commandem clis --inspect-capabilities DECLARATION --capability-request REQUEST --json
```

Each input is an explicit existing regular file. Exactly one may instead be
`-`, reading bounded stdin; two stdin inputs refuse before reading. No discovery
or inferred default selection exists. Declaration bytes are limited by the
existing 512 KiB decoder cap. Request bytes are limited to 8 KiB, accommodating
the canonical maximum seven 128-byte ASCII identity fields even when escaped.
Unix file opens are nonblocking and refuse a final symlink or special file;
unsupported platforms refuse file reads. This is an explicit-input observation,
not a claim of current filesystem ownership or authenticated evidence.
The selected-file readers are `clis_capability_input_unix.go` with build tag
`darwin || linux` and `clis_capability_input_unsupported.go` with tag
`!darwin && !linux`. Stdin is supported by the common bounded reader on both.

The exact request has three required keys, with no aliases or optional fields:

```json
{
  "scope": {
    "engine": "synthetic-engine",
    "vendor_version": "1.0.0",
    "transport": "fixture-stdio",
    "protocol_version": "1",
    "adapter_revision": "fixture-v1",
    "profile": "fixture-profile",
    "platform": "fixture-platform"
  },
  "capability": "streaming",
  "qualification": "fixture"
}
```

`qualification` is exactly `fixture` or `live`; capability vocabulary is reused
from the existing package. Scope is validated unchanged, with all seven fields
explicit. Request parsing rejects duplicate/unknown/missing/case-aliased keys,
null/wrong types, invalid UTF-8, malformed Unicode identities and trailing JSON.
No invalid request or declaration can yield partial metadata output.

Success returns one versioned JSON observation with the exact decoded
declaration, selected claim and independently supplied request. Its fixed
provenance label states that evidence references/digests were not authenticated;
the fixed authorization value is `none`. Neither the supported grade nor a
caller-declared live basis promotes an engine, route, badge, permission, privacy
mode or provider operation. References are never opened.
The eight response keys are `format`, `schema_version`, `mode`, `request`,
`declaration`, `claim`, `provenance` and `authorization`; their fixed values are
`commandem.cli-capability-inspection`, `1`, `read_only`,
`caller_declared_evidence_not_authenticated` and `none` respectively where
applicable. Declaration, claim and request retain their exact decoded values.

All invocation, input, schema and admission refusals have empty stdout and fixed diagnostics:
`commandem: capability_inspect CATEGORY`. Invocation/request syntax errors use
exit 2; input/declaration/admission/output errors use exit 1. Categories never
carry a caller path, unknown key, query, detail, raw metadata or OS/parser error.
An output writer can fail after accepting bytes; that reports only `output_failed`
and does not claim that an I/O failure retracts previously written bytes.
Inspection help and malformed/mixed inspection invocations dispatch before
normal startup cleanup, preference/dotenv loading, registry or provider probes.
Selected inspection flags without a command verb are also invalid private
inspection invocations; an explicit unrelated verb never selects this mode.
Ordinary `clis` invocations retain their existing path.

## Criteria frozen before source authoring or execution

| ID | Required result and discriminating falsifier |
| --- | --- |
| I1 Actual consumer | The compiled CLI reads both exact selected inputs, returns unchanged declared metadata/claim/request and explicit provenance-only/no-authorization labels. File and one-stdin forms agree; changing selected metadata is reflected in the observed result. Direct registered Cobra execution also routes to this same offline handler. No provider is invoked. |
| I2 Independent exact scope | Changing each of the seven request scope fields refuses with `scope_mismatch`, empty stdout and unchanged inputs/support state. A compiling consumer-only mutant passing `declaration.Scope` instead of `request.Scope` to unchanged Require must cause these seven real-binary refusal assertions to fail. This qualifies argument threading, not the already accepted core equality guard. |
| I3 Qualification and whole-record refusal | Fixture-to-live, undeclared, unknown or degraded requested capabilities refuse; invalid unrelated declaration claims and duplicate raw keys refuse through existing Decode. A supplied live declaration can satisfy metadata's live requirement but never creates operation authority. No partial claim/result escapes. |
| I4 New request/input boundary | Duplicate keys including escaped duplicates, aliases, unknown/missing/null/wrong types, malformed UTF-8/Unicode, trailing data and cap-plus-one refuse content-free. Regular-file, symlink/special-file and one-stdin witnesses distinguish accepted and refused input forms. No selected source file is modified. |
| I5 Startup/privacy boundary | Real inspection success, help and early invalid/mixed flags preserve synthetic preference/legacy/startup/incognito artifacts exactly and cannot call available provider/tool tripwires. A deliberately callable synthetic tripwire must first produce its distinct event/exit. A normal real-binary version opposite must purge its seeded abandoned root. Omitting only the inspection early-main dispatch must fail the same preservation witness; restore exact source before qualification. |
| I6 Regression and closure | Ordinary clis help/registration retain expected behavior; all request/consumer/real-binary tests and appropriate race/static/build gates pass on restored source. Retain every RED/INVALID result, actual source hashes, natural terminals and owned resource closure. No whole-machine-quiet or descendant certification follows. |

Criteria precede all implementation and runs. Source review and root's fresh
serialized Go release precede any compilation/control. A compile/setup failure
or a failure outside the named omission assertion is INVALID; stop rather than
weaken the witness. Restore exact owned source in finally between mutants.
Root coordinates normal integration, hooks and immediate workbench land. No
provider calls, auth-state scan, owner-data scan, native action, install,
restart, quota, push or publication is authorized by this unit.

## Source-ready status before compiled controls

Source and controls authored; review and all execution remain pending. No tests,
compilers, controls, hooks or land have run. This closes only the new bounded
offline inspection task after its
actual gates/integration. The original runtime, vendor, transport-policy,
permission/privacy and live-provider tasks and broad Mission 753 remain open.

## Bounded controls and instrument correction, before I5 retry

All runs used the coordinator's pinned Go 1.27.2 runner with a private absolute
HOME, native support resolution without a global support override, private
cache, offline module resolution, two jobs and nice 15. Every listed Go child
ended naturally, was reaped and had an observed empty owned process group.
These are scoped results; complete CLI/e2e, race, vet/build and normal
integration remain pending.

The original classifier `438a5764` ran against the new missing-verb expectation:
exit 1 in 9.016 seconds, exactly that one leaf and its parent failed, and all
13 other classifier nodes passed. The one-line classifier correction restored
handler `16ef03bc`. All 46 focused unit nodes passed in 5.401 seconds, and all
42 normal real-binary nodes passed in 8.212 seconds, without skips or failures.
The normal startup opposite actually removed the seeded abandoned root, and
the callable provider tripwire delivered one event with exit 97.

I2's compiling self-scope consumer mutant `ace252b0` exited 1 in 5.639 seconds:
exactly the seven independent scope refusal leaves and their parent failed.
Each differing request hash was logged and every actual child returned exit 0
at the refusal assertion. Exact handler restoration occurred in finally; the
same restored selector passed all eight nodes in 2.326 seconds. Core declaration
and admission semantics were unchanged.

I5's early-main omission `bb1bc1c7` is **INVALID as an instrument qualification**.
It exited 1 in 5.410 seconds with the seven selected leaves failing their
success/help/diagnostic checks before the unchanged-tree assertion. Both
opposites ran, but zero named byte-preservation assertions were delivered.
The main file was restored exactly to `19479072` in finally. A verification
script's failed assertion did not prevent an automatically launched restoration
run; that sequencing mistake is retained. The restoration ended naturally with
all eight nodes passing in 2.470 seconds, and its owned group was empty. No
later control or broad gate ran. The child stderr bytes were not retained by
that fixture; its content is not a measured claim.

The corrected I5 instrument is preregistered before any retry: immediately after
each actual CLI result, log only child exit, exact unchanged-tree boolean and
before/after SHA-256 values, then run the original unchanged-tree assertion
before the original JSON/help/stderr assertions. Hash input preserves every
raw content byte, including invalid UTF-8, plus path, mode, mtime and symlink
target. All original assertions stay present. No production logging is
suppressed and raw stderr is neither printed nor treated as evidence. The same
seven startup leaves must fail only the named tree assertion under the same
main omission, with actual version/tripwire opposites delivered. Restore exact
final main in finally; the same selector must then pass. Compile/setup, missing
opposites or any other failure remains INVALID and stops the chain.

I1-I4 have scoped positive results on Darwin; unsupported-platform file refusal
has source coverage only. I5 remains partial until that corrected observation
discriminates. I6 and normal roadmap/integration closure remain pending. Private
receipts, source backups, the invalid control and its accidental restoration
receipt are retained under the coordinated batch's capability-inspection unit.

## Corrected I5 scoped result

The corrected observer first passed all eight startup nodes in 3.561 seconds.
Each of the seven actual children logged its expected exit, unchanged-tree true
and equal exact hashes. The normal version cleanup and tripwire opposites were
both delivered. The same main omission then exited 1 in 1.555 seconds: exactly
the seven named unchanged-tree assertions and their parent failed. Every child
logged unchanged-tree false and differing exact hashes before the failure;
the healthy opposites still delivered. No output/diagnostic/setup assertion
failed before the intended observer. Main restoration in finally matched
`19479072`; the single restored selector passed all eight nodes in 1.508
seconds, including every original JSON/help/stderr oracle. Each run ended
naturally, was reaped and had an observed empty owned Go group.

| Criterion | Bounded verdict and evidence | Limit |
| --- | --- | --- |
| I1 | PASS: focused registered Cobra and real-binary file/one-stdin exact metadata controls. | Supplied evidence remains unauthenticated; no operation authority. |
| I2 | PASS: seven independent scope fields refuse; compiling self-scope omission qualified RED, exact restoration GREEN. | Consumer argument threading only; existing core semantics unchanged. |
| I3 | PASS: qualification and complete-declaration negative consumer witnesses. | No live provider operation or routing promotion. |
| I4 | PASS on Darwin: strict request boundaries, exact cap, selected regular/symlink/FIFO inputs and unchanged source state. | Unsupported file platforms have source coverage only. |
| I5 | PASS: corrected observer GREEN, seven intended byte-witness RED, exact restoration GREEN. | Original INVALID and accidental restoration remain retained; no whole-machine or descendant claim. |
| I6 | PENDING: final source regression/static/build and normal integration below. | No global GREEN or task completion inferred from bounded controls. |

The private `bounded-ledger-v3.json` SHA-256 is
`fea1b3ce17ed7f3c113e48ac8cb1989c2a466a67a2d48c7295201cf159b4e441`.
It retains every receipt and the original invalid observer/control-flow result.
The consumer and early-main production bytes remain unchanged throughout this
fixture correction.

## Final acceptance plan, before compiler release

Root coordinates the next serialized Go window after the current Swift
treatment/control owners actually close. Use the qualified absolute Go 1.27.2
tool and nested PATH pin, private absolute HOME/native support resolution,
private caches, offline dependency resolution, two jobs and nice 15. No global
support override or inherited provider credentials enter the gate environment.

1. Build the actual candidate into the private evidence directory. Run that
   exact binary's `man --json` once in a separate fresh private HOME, retaining
   binary/source/output hashes, exit, natural terminal and owned closure.
   Compare the parsed result to the unchanged `gallery/reference-cli.json`.
   Every schema/verb/name/short/group/project-scoping value must match; a
   difference stops acceptance for source review rather than regeneration.
2. Only after actual semantic identity, change the one approved
   `cmd/commandem/cobracmd.go` digest in `gallery/docs-review.json`. Verify all
   186 members, all other 185 digests, schema/date/release fields and original
   formatting remain unchanged. Reference JSON bytes and public prose are
   unchanged. This binds the reviewed additive flags and handler/early-execute
   seams; it does not restamp the documentation catalog.
3. On those final bytes, run complete unfiltered `./cmd/commandem` and
   `./test/e2e`, recording all required consumer nodes, failures, skips and
   package counts. Run race coverage for the affected focused consumer/unit
   family, then normal `go vet ./...` and `go build ./...`. The existing core
   declaration/peer packages are unchanged; no broad package race or repeated
   omission is implied. E2E's separately built CLI is not race-instrumented by
   the test harness's race flag. A single whole `./...` regression is an
   additional coordinator decision after final source if needed, with any
   inherited failures reported rather than hidden or globally graded GREEN.
4. Send actual terminal and owned-group closure receipts to root before
   committing. Root updates only the selected task `t-5f6ba521` through the
   canonical roadmap and preserves outside-task semantics. Run mandatory
   normal hooks; no bypass or skip flag is authorized. Commit with installation
   hooks in `COMMANDEM_HOOK_DRYRUN=1`, then immediately normal workbench land
   under the same dry-run policy. Actual hook/commit/land acceptance must be
   recorded before the bounded task is claimed done.

Build/man comparison, approved digest change, full tests/race/vet/build,
mandatory hooks, roadmap completion and land remain **NOT RUN / PENDING** at
this plan's source authoring. No app/native install, restart, provider/auth-state
probe, quota, push or publication follows from acceptance of this offline mode.

## Actual final Go acceptance, before integration

The actual pinned candidate build passed in 1.539 seconds. Its unchanged
private binary SHA-256 was
`d8f6dda1a72f45187a6b933681f153eaa369898abb7a6b55456f082632d09cdc`.
That exact binary's `man --json` passed in 0.090 seconds in a fresh private
HOME, with empty stderr and typed semantic identity to all 162 reference verbs.
The reference bytes remained
`5e7800dbdbb116ef5007ab8042658dca9a61e3f91bb5c830f362e8e7438c7ce5`.
Only then the approved Cobra source digest was updated to `1ffd083c`:
all 186 members, other 185 digests, metadata and every other manifest byte
remained unchanged. The resulting manifest SHA-256 is
`158c7a8ba6a8aebfa78df67054767df45db33d97501cde61fdb4c142223fd1a2`.
Public copy and reference JSON were not regenerated.

On those final source/manifest bytes, complete unfiltered CLI and e2e passed
in 96.923 seconds: 4,830 passing nodes, six skips, zero failures and both
packages passed. All 88 new nodes and their ten required top-level tests
passed. The skips were the existing `TestRouteDeterministic` and five optional
Site browser tests: Docs, Docs637LocalStarterSearch, Launch, Polish and
ReferenceOfflineBrowser. No new inspection node skipped.

Focused affected consumer race coverage passed all 46 nodes in 15.024 seconds,
with zero skips or failures. Full `go vet ./...` passed in 9.240 seconds and
`go build ./...` passed in 2.457 seconds. Each candidate/man/test/race/vet/build
child ended naturally, was reaped and had an observed empty owned process
group. All nine tested owned source/manifest hashes matched before this
documentation-only measured appendix; production and test bytes are unchanged.

I1-I5 remain scoped PASS, and I6's planned Go gates are now PASS. Normal
canonical task completion, mandatory hooks, dry-run commit and immediate
normal land are still PENDING. The whole `go test ./...` suite did not run in
this acceptance unit; no global suite, authenticated evidence, live-provider,
whole-machine-quiet or detached-descendant claim follows. The earlier qualified
RED controls, INVALID observer and accidental restoration remain retained.

The private `final-gates.verdict.json` SHA-256 is
`b08606ce2dc613d2965a20f02927f118ac55e46103c64ecb40ec4951fa8dd86e`.
It includes every natural receipt/hash, required-node proof, exact source pins
and the actual built-man semantic/pin evidence. This appendix advances only
the selected offline inspection task; broad Mission 753 remains open.
