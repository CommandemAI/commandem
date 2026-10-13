---
status: qualified
mission_id: m-b4e341f6
---

# Bounded capability declaration byte decoding

## Trigger, evidence and mechanism

Mission 753 already has an exact typed capability contract, a bounded stdio
JSON-RPC kernel and a fixture-qualified vendor matrix. The accepted contract
design explicitly leaves strict byte parsing to future consumers. Ordinary
JSON decoding can replace malformed Unicode, select the last duplicate key,
match field names without case sensitivity and turn null into a zero value
before the existing typed validator receives the record. This unit supplies
that missing byte boundary; it does not repeat the accepted foundations.

The workbench starts at `407c7a9c`. Its only implementation paths are
`internal/agentcapabilities/decode.go`, `decode_test.go` and
`internal/agenttransport/capability_fixture_test.go`. Existing contract, matrix,
transport and alpha-v1/beta-v1 peer sources remain unchanged. The integration
owner owns bounded task `t-6a732ab5` and all final gates.

## Criteria written before execution

No controls, tests, compilers, commit or land have run for this unit. Source
authoring and read-only independent review precede the root's explicit Go
window. Every actual negative, invalid control and restored run will be kept.

| Criterion | Healthy treatment | Discriminating refusal/control |
| --- | --- | --- |
| D1 Strict structure | Exactly named schema fields, correctly typed and explicitly present, decode one complete declaration | Duplicate keys at root/scope/claim/evidence, escaped duplicate names, case variants, unknown fields, missing fields, null, scalar/array substitutions, malformed/trailing JSON refuse; a compiled duplicate-guard omission must fail its exact assertions |
| D2 Unicode | Valid UTF-8, escaped literal backslashes and correctly paired Unicode escapes preserve the decoded text | Invalid UTF-8 and lone/reversed/broken surrogate escapes refuse before encoding/json repairs them; a compiled surrogate-guard omission must fail its exact assertion |
| D3 Bounded work | The maximum canonical legal metadata and a byte-exact padded boundary fit; all 16 distinct claims and the schema's four container levels fit | Byte cap plus one, claim count plus one and a fifth container level refuse; no silent truncation or partial output |
| D4 Existing semantics | Decoded declarations use the unchanged complete `Declaration.Validate` and exact `Require` | Every scope-field mismatch, undeclared/degraded/unknown capability, invalid whole-record claim and fixture-to-live admission refuse; external archive cannot imply native resume or privacy |
| D5 Real peer delivery | Both independently implemented pinned peers receive the exact synthetic record, return it, and receive an admitted follow-up | Duplicate-field record is exchanged but cannot produce the distinct follow-up; omit only the strict token walk's duplicate-key guard, compile it and require this same peer-log assertion to go RED |
| D6 Closure and honesty | Each exact fake direct child closes/reaps and the owned pipes close using the accepted kernel | RPC error, foreign response ID, malformed frame and failed child cannot become successful declaration admission; no vendor version, auth, retention, sandbox or operation-authority claim follows |

An omission that fails to compile, does not fail the registered assertion or
fails for an unrelated reason is INVALID. Restore exact owned source bytes
between controls. A treatment failure stops acceptance rather than weakening
the criterion. Root schedules complete package/race and CLI/e2e/vet/build
gates only after the narrowed controls and source review clear.

## API, schema and bounds

`Decode([]byte)` returns one whole validated `Declaration`, or a zero value
and a content-free error. It reads no paths, opens no evidence reference,
launches no child and changes no runtime/catalog/provider policy. Every schema
field is required, including explicit empty claims and zero evidence metadata;
null is not an alternative to an object, array, string, integer or boolean.
An unknown/unavailable claim can still carry the existing zero Evidence value
by spelling its four zero fields explicitly. No existing wire consumer exists
whose omission or field-case behavior this new subset could change.

The fixed wire cap is 512 KiB. The typed contract permits at most 16 claims,
each with 1,024 detail bytes and 2,048 evidence-reference bytes. Even canonical
encoding's worst six-byte escape per permitted ASCII byte contributes at most
294,912 bytes across those fields; bounded identity/digest/vocabulary and
structural punctuation fit comfortably in the remaining allowance. Thus the
cap accommodates maximum legal canonical metadata while bounding redundant
escapes and whitespace. Alternate encodings beyond the cap deliberately refuse.
Container depth is four: declaration, claims array, claim and evidence object.
Claim count uses the existing capability vocabulary rather than a new catalog.
These bounds are part of this byte subset, not universal JSON limits.

UTF-8 and escaped-surrogate checks run before a bounded token walk. The walk
rejects duplicate/unknown/missing keys, enforces exact names and primitive
types, and refuses excessive depth/count. Typed decoding then invokes the
unchanged complete validator; no healthy-looking prefix escapes an error.
Errors use fixed reasons and omit raw keys, text, source paths and decoder
diagnostics. Returned strings and slices are owned by the decoded record.

## Actual fixture path and control boundary

New transport tests use existing `fixturePins`, `startFixture`, peer journals
and closure helpers. Existing `fixture/echo` preserves nested RawMessage
payloads, including duplicate nested capability fields. A transport result is
fed to production `agentcapabilities.Decode`, then unchanged `Require`; only
successful fixture admission sends a distinct `fixture/notify`. Each synthetic
record is hashed. Peer logs prove exact inbound bytes and matching returned
bytes, follow-up delivery or absence, selected executable/cwd/minimal env,
and direct-child closure. Raw fixture metadata stays in private journals; the
new tests print only labels/counts/digests and fixed refusal reasons.

The compiled peer control omits only the strict token walk's duplicate-key
guard. Every other structural check and typed semantic validation remains;
ordinary typed JSON decoding will select the last duplicate value. A duplicate
`level` field whose final value is supported must then produce a forbidden
follow-up and fail the unchanged peer-log assertion. This calibrates the real
send observation, not a mock counter. No result is claimed before those
children actually execute.

Evidence metadata is supplied provenance, not authenticated proof. Reading a
peer result does not trust that peer's claimed capability; this experiment's
fixture requirement and exact synthetic scope are supplied by the test owner.
The follow-up is a synthetic fixture operation, not a provider authorization
grant. Runtime capability/catalog promotion, provider methods, OpenCode export
grammar, native resume, active steering, private retention, owner data,
provider quota, native/app/install/restart/push remain outside this unit.

## Actual verdicts

NOT RUN. Source authoring and review only; the root has not assigned the Go
control window. No task or Mission can be completed from this design record.

## Actual short-window qualification

The preceding NOT RUN paragraph records the source-preparation state. This
appendix records subsequent execution without changing the preregistered
criteria. Root assigned only low-priority narrow controls and restored package/
race checks while another owner's full Swift gate remained active. Full Go
integration, hooks, commit and land remain held for the integration owner.

Before execution, the whole workbench adopted accepted main
`581126894f5c4a83f5ecf975bf228a45ee91dec0`. The exact owned stash
`e841affd655cc625fc6a0994ab011a39168c2f98` was applied and retained as a backup;
the earlier `0f1b569e49757b9c4592fa443107f26e34103888` backup was retained too.
All four reviewed source/design hashes remained byte-identical. Removing only
pending task `t-6a732ab5` from the adopted workbench manifest yielded the exact
whole-main manifest bytes, preserving the incoming foreign Mission 753 comment
and all other records. The initial `407c7a9c` authoring base remains part of
this record; it is not the gate's later integration base. Independent source
review cleared the frozen implementation before execution.

All six Go commands ran serially, each with `GOTOOLCHAIN=go1.27.2`,
`GOMAXPROCS=2`, nice 15, `-p 2`, uncached execution and child umask 022.
The evidence directory is 0700; raw command logs and private peer journals are
0600. The exact root-prepared control variants were diffed before mutation.

1. **Duplicate guard omission RED:** only the duplicate-key predicate was
   omitted. The narrow actual-peer test returned Go exit 1 and exactly two
   intended `forbidden capability follow-up reached peer` assertions: one for
   alpha-v1 and one for beta-v1, each with count 1. The five failing test nodes
   consist only of those two leaves and their three ancestry nodes. Stderr was
   empty; no compile or unrelated assertion failure occurred. Both peers had
   exchanged the duplicate record, crossed the progress barrier and closed/
   reaped before the assertions. The exact original hash below was restored
   before the next command.
2. **Surrogate guard omission RED:** only the escaped-surrogate check was
   omitted, retaining raw UTF-8 and every other guard. The exact `lone_high`
   test returned Go exit 1 with one intended `reason=unicode err=<nil>` refusal
   assertion. Its only failing nodes are the leaf and its parent; stderr was
   empty. This proves that ordinary typed decoding otherwise repairs the
   malformed detail into a valid-looking value. The same original hash was
   restored before treatment.
3. **Complete normal treatment GREEN:** capabilities passed 308 test/subtest
   terminal nodes (276 leaf tests, 24 top-level methods); transport passed 146
   nodes (123 leaf tests, 19 methods). Both commands naturally returned exit 0,
   zero failures/skips and empty stderr. New decoder methods account for 174
   passing nodes and the two new peer methods for 34; the remainder includes
   unchanged contract, matrix and transport regression cases.
4. **Complete race GREEN:** the same complete packages passed exactly the same
   node/leaf/method counts, zero failures/skips and empty stderr, each with
   natural exit 0. Source hashes were checked before every dependent command.

| Criterion | Verdict | Actual evidence |
| --- | --- | --- |
| D1 | PASS | Complete strict-object/type/JSON controls pass after restoration; duplicate omission makes both actual forbidden sends visible |
| D2 | PASS | Pair/literal-backslash/quote/replacement-character controls pass; lone-high omission produces the exact intended RED and restored refusal passes |
| D3 | PASS | Maximal canonical metadata is 299,310 bytes with 16 claims/depth 4; exact 512 KiB padded input passes, byte/count/depth overflows refuse |
| D4 | PASS, fixture metadata only | Decoded exact scope, all seven mismatches, grades, whole-record validation, archive/privacy isolation and fixture-to-live refusal pass |
| D5 | PASS | Both healthy records have recv=1, return=1, barrier=1, followup=1; both restored duplicate records have the same exchange/barrier counts and followup=0, under normal and race checks |
| D6 | PASS, direct child only | RPC/foreign-ID/malformed-frame/failed-child cases refuse; actual Close/Done/Wait/closed-pipe checks pass, with no live matching fixture/package-test process in the scoped terminal census |

Go package elapsed values were capabilities 0.026s and transport 2.585s in the
normal runs, and 1.193s/5.490s with race instrumentation. These are package
elapsed values, not whole-command startup, UI responsiveness or hard limits.
All four command wrapper sessions ended naturally. The resource census is
scoped to these fixtures/package tests; it does not certify another owner's
Swift process closure, a quiet machine or permission to start full Go gates.

Exact tested/restored implementation pins:

| File | SHA256 |
| --- | --- |
| `internal/agentcapabilities/decode.go` | `be8aa619d1928b9a7032ecfab8f3a8bcf54b2128418c4f2f8001d7818bcb08ee` |
| `internal/agentcapabilities/decode_test.go` | `c84096716ad3ff576a9ea9cba68d8b69ba5e80a2786f4c7b99ec2c644f54a719` |
| `internal/agenttransport/capability_fixture_test.go` | `e5c3c95b80e9cd23c7d7e5cfcc717430561a08d98c6cedb5ef1e737a2e1ac745` |

Private evidence root:
`/var/folders/v1/xgbblcwn3b93qpcvjvxqzxvc0000gn/T/commandem-coordinated-batch-79tgviyv/753-capability-decode/`.
Each command has its actual argv/exit/elapsed receipt, verdict and stderr file;
peer journals carry their actual source/executable/request/response pins.

| Raw log | SHA256 |
| --- | --- |
| `duplicate-control.jsonl` | `d0307d7a966c36fc62756fba6c0c2ca9d48b617ba9f74fe1aad1e7c43d3d4004` |
| `surrogate-control.jsonl` | `bf763cb605a4a21dc6c893e11648d11ef2f0072410250f0acc6fe8a176660714` |
| `capabilities-treatment.jsonl` | `c8cf22b39cf17c99c4acefe79f3aab7261e9c2ffa8b9652eab6d22ed6aae1260` |
| `transport-treatment.jsonl` | `e723543c4f4ab24bac5bf40295094795f6452bb546fe45b16a203e9c13812c6c` |
| `capabilities-race.jsonl` | `f7692754b35edf274c7c56967ba0b98e2f9eb6f198ef30df7cb8dfef84b2a020` |
| `transport-race.jsonl` | `02f74c2ba0fec304929dbe28c4329df32e76adf71c7e4f1acbf79411b8e605fe` |

This closes the assigned short control/package/race window only. Full CLI/e2e,
repository vet/build, normal hooks, commit and immediate land have not run for
this unit. Pending `t-6a732ab5` and the Mission remain open. No provider call,
native/app action, installed artifact change, runtime/catalog promotion,
permission grant, owner-history scan or push occurred.


## Echo journal ordering supplement, criteria before repair


No workbench/index/source edits or execution are authorized by this supplement.
Root holds the current full run source-frozen until its natural terminal. This
record preserves original D1-D6 and all earlier qualified/failed/invalid logs;
it adds a bounded fixture observation repair, not a decoder/kernel/peer change.

## Trigger, actual evidence and ordering mechanism

On the corrected native-HOME full suite (whole de0995), the actual failing leaf
was TestTwoFixturesCapabilityDecodeDelivery/beta/duplicate_level. Its assertion
was capability_fixture_test.go:179: actual peer exchange/progress evidence
missing: recv=1 return=1 barrier=0. The original duplicate metadata was actually
received and returned. The client's exact barrier Call returned successfully,
because execution reached the later count assertion. Actual fixture cleanup
logs show the barrier request received and its matching response send_attempt,
with no subsequent barrier send completion record. No forbidden-follow-up or
decoder-category assertion had yet failed. be8/c840/e5c stayed exact. The current
full run is still ACTIVE; its eventual terminal verdict remains unclaimed.

The pinned beta peer emitBytes appends send_attempt, writes stdout, then appends
send. Its scanner handles requests sequentially. A successful parent Call can
return after stdout delivery and before the peer's post-write send append. The
new cap fixture immediately calls Conn.Close after the barrier; Conn.stop kills
the direct child. Source ordering and the actual trace identify the vulnerable
journal observation. No production protocol/decoder defect is demonstrated.

## Candidate and criteria

J1: retain this exact original failing trace and frozen e5c source. The candidate
may change ONLY internal/agenttransport/capability_fixture_test.go when root
later applies it. Decoder/tests/kernel/peer pins, original input bytes/scope,
Require/admission categories, follow-up guard, exact barrier result and direct
child Close/Done/ErrClosed checks stay unchanged. No polling, sleep, expanded
timeout, peer/kernel change, weakened equality or missing journal criterion.

J2: after the existing barrier exact reply, request a distinct exact echo fence
with params {capability_decode_journal_fence:true}; require its returned bytes
match exactly. Both peers handle that second request only after synchronously
appending the preceding barrier send journal. After child closure the existing
barrier send count must be1, and the exact fence recv count must be1. No final
fence-send journal criterion is added: its post-write send append can race the
same Close, and the already received exact fence reply supplies that delivery
observation. Exact input send/recv and admitted/forbidden follow-up counts remain.

J3: independent read-only source review must verify the sequential ordering in
BOTH pinned peers and unchanged original assertions, then root applies the exact
candidate only after current full terminal. The private candidate is never
placed in a Go package by this preparation.

J4: before accepting the updated actual-peer witness, root must compile only
the existing duplicate-key guard omission with the updated fixture, run both
alpha/beta duplicate_level leaves, and observe exactly2 intended forbidden
follow-up RED assertions. Each must have passed the prior exact echo-fence,
barrier send/fence receive1 and own closure checks; unrelated/compile/setup
failure is INVALID. Restore exact be8 decoder before dependent treatment.
Earlier Unicode omission remains retained on the unchanged be8 boundary.

J5: updated complete normal and race affected packages run serially on restored
source, with the actual source hashes and node/leaf counts, no hidden failure/
skip and natural owned child/pipe closure. Only after J1-J5 qualify can root
release final full-repository/completeCLI+e2e/vet/build/normal hook acceptance.
Any unexpected failure stops acceptance. Root owns roadmap/commit/immediate
land; broad753 tasks and caller provenance/runtime certification limits stay.

State per J criterion: J1 original failure/source evidence OBSERVED; J2 candidate
SOURCE ONLY; J3 independent review PENDING; J4/J5 compiled controls/treatment
NOT RUN. Full/current descendant closure and final acceptance remain root-owned.

# Private echo-fence proof limit, before execution

This adds a limit to ordering-criteria.md (original SHA256
75dc2e7b80824c3737a1fe0cc7c954c735be744da36405378a53c8fea74d395d)
without rewriting those criteria or candidate c210dbb1. No source/WB/index edit
or compiler/test execution occurs here.

The exact final echo reply proves that the sequential peer completed the prior
barrier's post-write send-journal append before handling the final fence. The
post-closure journal must also contain exactly one matching fence receive and
one prior barrier send. The final fence's own send-journal completion is not a
criterion. This is an observed process-ordering boundary, not a full final-fence
send-journaling or crash/power-loss durability claim. Exact initial exchange,
strict admission, forbidden/admitted follow-up and owned direct-child closure
criteria remain in force. Fixed count/digest/reason logs only; no sleeps, polls,
peer/kernel/decoder changes or timeout expansion.

## Subsequent final qualification and scoped acceptance

This appendix preserves the earlier preregistration and every non-accepting
result. The final fake-peer fixture is c210dbb1: an exact echo fence follows
the original exact barrier reply. Sequential peer processing makes the fence
reply and post-closure fence receive prove that the earlier barrier send
journal append completed before Close. The last fence send journal is not a
criterion; crash or power-loss durability is not claimed.

J1-J5 are now PASS within that boundary. The compiled duplicate-guard omission
on the final fixture returned 1 in 62.961s with exactly two intended forbidden
follow-up count-one leaves, after the earlier fence/closure assertions passed.
Exact be8 decoder restoration preceded both complete affected package runs:
normal 0/9.346s and race 0/62.410s, each 454 passing test/subtest nodes, zero
failures/skips and two passing packages. Original surrogate refusal controls
remain qualified on the unchanged decoder. No production transport or peer
source changed; supplied provenance does not establish authenticated authority.

The broader history remains non-accepting:

| Attempt | Actual result | Interpretation |
| --- | --- | --- |
| Unpinned partial | 1/59.170s, voluntarily interrupted | No acceptance |
| Initial pinned full | 1/348.335s | Inherited preference refusal witness; repaired separately |
| Forced support override full | 1/684.882s, 33 failed test nodes/13 failed packages | Runner isolation was invalid; original logs retained |
| Native HOME, original peer fixture | 1/732.033s | Own barrier-journal observation race; led to the exact fence |
| Final-fence whole repository | 1/455.634s, 11,757 passing nodes/21 skips | Two inherited failed leaves; complete capabilities/transport/CLI/e2e passed |
| Later complete CLI/e2e on 4b1a39ad | 1/507.222s, 4,628 passing nodes/6 skips | Cursor deadline and stale roadmap progress wording failed |

The support-override calibration was an actual opposite control: forced
support produced one pass and two intended failures (5.117s); native Darwin
HOME without support overrides produced three passes (4.063s). Raw output and
all prior receipts remain private and retained. Counts are terminal test/
subtest nodes, not uniformly unique leaves. Existing live/browser skips remain
skips. The stale roadmap assertion was independently fixed in accepted
60b70c11; that does not retroactively change the earlier failing result.

Two subsequent vet/build commands returned zero but used a relative temporary
HOME, creating owned Go telemetry directories under the workbench. Those
artifacts were backed up outside the workbench. Only the private runner's output
root was changed to resolve an absolute path, preserving the native-HOME/env/
toolchain policy; those two commands are retained as non-final checks. Final
commands use absolute private output/HOME paths. No product change follows.

The integration owner adopted whole 4cc5c4f5, including the accepted roadmap
assertion fix. Decoder be8aa619, decoder tests c8409671 and final fixture
c210dbb1 remained exact; other roadmap missions were preserved. Current gate
receipts will be appended below after natural termination.

The coordinator explicitly authorized bounded source lands of 753/610/751
with three disclosed inherited leaves (decision 1791889835912862000-1),
superseding the earlier whole-green shipping requirement for these units:
Swarm default_unattended_then_watched, broker stale_nonce, and Cursor exact
source boundary timeout. This does not turn failed runs green, exempt a new
failure, or authorize global-green, push or release. The separate owners hold
Swarm/broker fixes; the one later instrumented Cursor sample did not reproduce
the timeout, so its cause remains unknown. No timeout was expanded or parser
fix guessed.

Only bounded task t-6a732ab5 is eligible after the remaining scoped gates and
normal integration. Mission 753 and its broader provider/consumer/native-
resume/steering/privacy/retention/sandbox objectives remain open. No provider
quota, owner-history scan, native app, installation, restart or push was used.

### Final current-base gate receipts

Complete unfiltered CLI/e2e: exit 0 in 137.796s, 4,630 passing test/subtest
nodes, six existing browser/live skips, zero failures, both packages passed.
The corrected roadmap sync and original Cursor boundary both passed on this
run. This is not a retroactive pass for either retained earlier failure.
Repository vet returned 0 in 1.229s; command build returned 0 in 0.788s.
All used pinned Go 1.27.2, jobs/GOMAXPROCS 2, nice 15, uncached tests, ordinary
child umask and absolute private native HOME without support overrides or
inherited provider credentials. Every direct Go child naturally terminated
and was reaped; each corresponding process group was empty afterward.

| Final receipt | SHA256 |
| --- | --- |
| final-current-cli-e2e | `fe372e331c78d571db1f850f68859a199cefe7cef19d006c9a4db6c74233ddb8` |
| final-absolute-vet | `3a0c582f900402a0f9e594ed5087be8645b89961fefb29cd08253e6dbe35cda4` |
| final-absolute-build | `fff0f6aa7ba28c726cb1ad09eb5d698b8b0957f910064af134ea2cb716059ae1` |

D1-D6 and J1-J5 are PASS within the declared fake-peer/decoder scope.
Bounded final acceptance is PASS. Whole-repository green remains blocked by
the two retained inherited failures until their separate fixes integrate; no
push/release claim is made. Normal hooks, coherent commit and immediate normal
DRYRUN workbench land are the next integration steps; their actual terminal
and resulting main identity are recorded on the scoped project board.
