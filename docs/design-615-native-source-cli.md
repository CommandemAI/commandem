---
mission_id: m-bf5eb082
---

# Exact native source inspection for saved destinations

## Trigger and observed gap

Mission 615's saved Comment delivery endpoint accepts a supplied Source. The
desktop Comment summary omits visibility, provenance, mentions, attachments,
reactions and thread resolution, and its older export request reconstructs
local/project defaults. Reconstructing a Source from that summary can change
what is reviewed. The accepted `InspectNativeSource` API captures the complete
represented Source from current native state, but no CLI operation exposes it.

This unit is a prerequisite for original destination selection and desktop/CLI
parity tasks. It does not complete either task or the desktop send workflow.
The existing supplied-source delivery endpoint is unchanged.

## Mechanism and bounded change

Add `commandem sync collaboration --inspect-native-source FILE|- [--json]`.
Its request is the existing schema-1 `NativeSourceCaptureRequest`: artifact
kind, artifact ID, exact target, expected revision and optional privacy mode.
DisplayPath is not a selector. Only the accepted `InspectNativeSource` API
reads native state. Do not call recovery `Load`, `ReadThread`, operations
inspection, a binding resolver, a provider or a delivery worker.

The existing strict request decoder enforces a 2 MiB input limit, one JSON
object, exact member spelling, unique members, valid Unicode and bounded depth.
An explicit incompatible flag (including empty strings or false booleans),
wrong sync target or extra argument refuses before request/native access.
`--json` and `--dry-run` are the only additional allowed Changed flags.
Inspection is read-only regardless of the dry-run value.

The JSON response uses the existing schema-1 collaboration envelope, action
`preview`, `collaboration_sync: null`, and one additive `native_source_capture`
field. The accepted capture is encoded unchanged, including the complete
Source, its direct typed SourceDigest, exact-byte StateDigest and both schema
versions. This explicit response contains selected content. Callers must keep
it private and must not use it as ordinary telemetry or a content-free receipt.

Plain output intentionally shows quoted exact identities and digests, not title, body,
display path, provenance text, attachment metadata or unrelated content. It
states that this is point-in-time local inspection, not outbound approval or
future-currentness evidence. Refusals use fixed, allowlisted content-free
diagnostics, stderr and exit 1; usage/flag refusals use exit 2. Neither returns
a partial successful capture. This guarantee covers handler, request-decoder
and API errors. Existing Cobra lexical parsing can still echo malformed flag
names or values before the handler; this unit does not change global parsing.

Omitted/empty privacy mode means Standard. Standard and Strict permit only
the local read; they do not authorize egress. After reading explicit selector
JSON, the handler checks normalized privacy mode before resolving the default
native store. Incognito and unknown privacy are sent to the accepted API with
a nil store so its early refusal does not locate/open native state.

The broader CLI loads preferences/dotenv before dispatch, and the existing
default support locator can migrate a legacy support directory. This unit
does not guarantee machine-wide startup silence or repair global startup.
No-write inventory proofs cover initialized isolated support fixtures and
the inspection operation, not every possible legacy startup environment.

## Criteria written before implementation

1. Authentic missing-operation baseline: the unmodified Cobra/real CLI refuses
   the new operation. Healthy real native Note and Comment fixtures must later
   succeed with exact package/CLI capture parity through file and stdin.
2. Complete represented evidence: preserve all Source fields and direct typed
   integer digests; explicit JSON contains selected content, never unrelated
   content. Plain output contains neither selected nor unrelated bodies,
   titles or attachment/provenance text; exact identities/digests are disclosed.
3. Exact selection: stale revision, wrong kind/target, missing object and
   corrupt/old/future native state refuse without recovery or partial output.
   Default and Strict local inspection remain healthy controls.
4. Privacy and strict input: Incognito refuses on a nonregular/broken native
   path before opening it; unknown privacy and malformed/unknown/duplicate/
   case-aliased/trailing/invalid-Unicode/oversize JSON refuse without echoing
   imported values. Do not claim syscall tracing or hostile namespace safety.
5. Standalone boundary: all incompatible Changed flags, wrong sync targets,
   explicit empty flag values and extra arguments refuse before missing input.
   Healthy native capture still succeeds with unusable operations state.
6. Preservation and no provider work: complete owned fixture inventory,
   bytes, modes, mtimes and links remain equal. Real CLI fixtures include
   available fake provider tools with durable invocation tripwires. No new
   lock, quarantine, binding, destination artifact or operation is permitted
   in those initialized fixtures; global startup is qualified separately.
7. Acceptance: focused normal/race controls and independent review precede
   a serialized full Go suite, vet/build, mandatory normal commit hooks and
   immediate dry-run land. Report all failures/skips and any fixture correction.

## Scope and confidence limits

Seven implementation/design/test paths only: three existing CLI wiring files
(`cobracmd.go`, `verbs.go`, `collaboration_sync.go`), a new capture handler,
separate Cobra and real-CLI tests, and this design. No native/store/runtime/
schema/delivery/Swift changes, installation, restart, public deployment,
provider work or research activity.

Capture proves one accepted point-in-time projection, not authenticity,
complete history, future freshness or delivery authorization. Expected native
revision alone does not bind every represented metadata field. A future
desktop send must freshly capture and compare SourceDigest; StateDigest also
changes with unrelated state and formatting and is not interchangeable.
Even that caller check is not a locked apply-time currentness guarantee.

The new flag changes an already-stale handbook contract. Preserve its existing
review baseline and all peer-owned website files. Current root freshness
check fails with 22 inherited changed files; this unit cannot certify whole
handbook currency, `site-verify`, launch readiness or a publication gate.

## Evidence

The original healthy Cobra fixture validated its native captures but both
kind-specific command checks failed before transport. The matching actual
CLI baseline failed all four kind/privacy controls with exit 2 and
`unknown flag: --inspect-native-source`. Their raw hashes are respectively
`11b41e64c8b116bacd796df5c965b54ecfbef30df83f4dedba1c821e5575f0d5`
and `42e46c40dfe6786d20002ef69c90a69fa1f05d28e826b73c0e9ea12bd446a58a`.
Both compiled, finished within their deadlines, kept the production pins
unchanged and naturally closed their owned process groups. The Cobra test
helper suppresses lexical parser errors; the actual CLI supplies the explicit
missing-flag diagnostic. No fixture or test assertion was changed afterward.

After adding the bridge, the first normal focused run passed all 151 named
tests/subtests, zero skips or failures, in 15.754 seconds. Raw hash:
`89653ec9f25dfe18587ba2981951c6c932f4c94aa1a7cc8478a5a0310fc51d2d`.
The completed group was naturally empty and all eight recorded file pins
were unchanged. Three independent source/design/test reviews found no
concrete blocker. One reviewer found only the existing explicit usage text
omitted the new flag; that usage clause was added before final verification.

Source `8d1601a5480453fbd81007247e33fd02e57b6539` is accepted on main.
Final normal and race selections each passed all 151 named cases across 18
top-level methods, with zero skips or failures, in 18.831 and 21.537 seconds.
Their raw hashes are `8d0c9fd25204f2862a303eabe393afbe27129f7acbabf519017cced9b505c3ba`
and `df345dc9157b9ca8680d391b71aee8d69d76d8943fbfe59135ec878ca174ebfe`.
The race build instruments the e2e harness, not its normally built CLI child.

The serialized uncached full Go suite completed in 172.545 seconds: 6,340
named tests passed, 19 explicitly skipped, zero failed; 133 tested packages
passed and six had no tests. All 6,359 named starts had matching terminals.
Raw hash: `7e69fa7447d0c94bd143d948f0497e55bc11efd7188ebdd784c82a1b30935d12`.
Full vet and build passed in 4.086 and 1.708 seconds. Source pins remained
unchanged, owned test/vet/build groups closed naturally, and independent raw
and source/control reviews were clear. These runs used Go 1.27.1 on Darwin
arm64; they do not certify the unchanged minimum toolchain or Linux runtime.

Mandatory normal source hooks passed in 1.687 seconds, followed immediately
by a normal dry-run workbench land in 6.637 seconds. The owned background
post-commit child needed termination and was reaped to an empty group
(`lingering_cleanup=true`); this is not natural child-completion evidence.
The land group closed naturally. The post-commit installer only printed its
dry-run action. No app or CLI was installed or restarted, and no provider,
research, publication or delivery operation ran.

All seven preregistered criteria passed within the stated scope. The copied
whole-manifest roadmap trial initially stopped because the private verifier
assumed all inherited Tasks had IDs. Its corrected optional-ID check passed
without changing the writer, source or manifest expectation; the failed raw
verdict is retained. Trial and real comparisons preserve every prior record
and all unowned semantics, plus raw text outside the managed block.

Only bounded Task 32 is closed. Original destination selection and
desktop/CLI parity tasks, and the whole Mission, remain open. The 22 inherited
handbook freshness failures are retained, not restamped or waived.
