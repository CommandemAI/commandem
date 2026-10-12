---
status: draft
mission_id: m-065a6f45
---

# Selected-byte preview and reviewed import plans

## Trigger, evidence and mechanism

Mission 751's accepted contract at `6ca9268a` admits bounded inert archives,
but its source hashes are declarations. The accepted migration plan requires
preview to bind selected original bytes and reviewed mappings before later
apply. Calling the existing mutating workspace importer cannot supply that
zero-write boundary.

This unit introduces a pure in-memory preview and plan-admission boundary.
Callers supply the Artifact, exact expected Origin, one explicit ProjectID
mapping per item, selected source snapshots, and explicit destination-state
assertions per item. There is no source discovery, implicit mapping, storage,
provider invocation, filesystem or credential access in this API.

## Criteria written before controls

| Criterion | Healthy case | Discriminating refusal/control |
| --- | --- | --- |
| Q1 Actual bytes | Every distinct selected source's supplied length and SHA-256 matches all SourceRefs | Hash/length mismatch, missing, repeated or surplus snapshots refuse; omitting the byte guard must make the hash refusal assertion fail |
| Q2 Reviewed attribution | Exact Origin and one explicit ProjectID per Artifact item survive | Origin mismatch, missing/surplus/repeated mapping, empty target or conflicting target for one archive identity refuse |
| Q3 Archive identity | Deterministic generated IDs and destinations remain beneath the private external-archive namespace | Caller path/title/source text cannot become a destination; changed content under the same source identity reports a conflict |
| Q4 Destination ownership | Absent target creates once; exact owned ID/hash reimport is already present | Foreign same-content occupancy remains a conflict; missing/surplus/repeated/inconsistent state assertions refuse; omitting ownership must make its assertion fail |
| Q5 Review/drift | Exact reviewed digest admits a plan and exact fresh input rechecks | Wrong digest, changed Artifact/source/Origin/mapping/selected ID/destination assertion refuse; omitting the recheck must make its drift assertion fail |
| Q6 Defensive ownership | Preview/plan values and payload getters are detached from caller slices | Mutating caller nested data, returned lists, summaries or payload bytes cannot rewrite retained preview or plan state |
| Q7 Bounds/determinism | Accepted pilot caps remain fixed; permutations of snapshot/mapping/state order preserve digest | One-over counts/aggregate source bytes refuse before copying; repeated identical archive identities create once, conflicting same identity never overwrites |
| Q8 Content-free/no effects | Summary/errors contain categorical conflict/loss counts and generated hashes only | Synthetic transcript/filename/owner/target canaries do not occur in summary/errors; source call graph has no file/process/network/provider/resolver seam |
| Q9 Bounded auxiliary labels | Exact 4096-byte snapshot paths and 256-byte mapping/state item IDs reach the same valid attribution | Oversized auxiliary labels refuse with `preview_label_bytes` before a Go map lookup; current missing guards must produce wrong-code assertion failures before treatment |
| Q10 Encoded payload cap | A synthetic proposal with exactly 8 MiB of aggregate encoded private payload is admitted | One additional payload byte refuses specifically at `/preview/payloads`, independently of the encoded Artifact cap |

Controls use synthetic private in-memory fixtures. Q1, Q4 and Q5 receive
explicit compiled omission controls before their restored treatment: the
design fails if the intended refusal assertion stays green with its guard
omitted. Each control records actual delivery and exit status. Compiler slots
are coordinated by the root; no test/build begins during the active private
Swift compiler phase. There is no paid, live or full-history run to scale.

Q9 and Q10 were preregistered after the first package/race controls began,
before their new tests were written or executed. Independent source review
identified that auxiliary snapshot paths and mapping/state item IDs reached
Go map-key hashing without a length guard. Oversized unknown labels already
refused as surplus, but only after work proportional to the caller string.
The first complete race run therefore cannot certify these later controls.
Q9's instrument asserts the specific early-bound refusal against the
unmodified missing-limit source, then runs the restored guard treatment.
This establishes dispatch/refusal behavior and a bounded source call order,
not a measured CPU-time or memory-allocation improvement.

## Proposed public API

`ProposedTargets(Artifact, Selection)` is a declaration-only helper returning
generated target index/kind/ID/key. It shares the exact identity generation
and mapping validation used by preview; it neither verifies bytes nor produces
a reviewed digest. Callers can inspect those destinations, supply explicit
state assertions, then build the verified proposal.

`BuildPreview(PreviewInput)` returns an opaque `Preview` with content-free
`Digest`, `Items` and `Summary` getters. `AdmitPlan(preview, reviewedDigest,
freshInput)` rebuilds the binding and refuses drift/conflicts before returning
an opaque `Plan`; `Plan.Recheck(freshInput)` repeats that admission check.
`Plan.Entries` supplies defensive copies of private archive payload bytes to a
future storage caller. It performs no write. Selection and destination-state
lists must explicitly cover every item; absence is an assertion, not an
observed filesystem fact.

## Honest boundaries

Actual supplied byte hashes can be verified without proving who selected the
bytes, whether a path is a safe descriptor, whether an export parser is
truthful, or whether a destination assertion reflects real disk state. Hash
matching does not re-run or authenticate parser derivation/fidelity: a
fabricated normalized Artifact with matching raw SourceRefs is still only a
caller assertion. These remain caller obligations. No-op requires explicit
matching import ownership marker, ID and payload hash; matching content alone
is insufficient. A marker supplied by a caller does not prove a real ledger
or storage ownership.

The digest conservatively binds all Artifact data, all selected item mappings,
actual source hash/length pairs and all destination assertions. Reordering
mapping/source/state lists is harmless. Reordering Artifact content, changing
parser/provenance or any destination assertion requires renewed review.
Digest review is an in-process caller-supplied token, not authenticated human
consent. Future apply must reacquire and validate safe source/destination
descriptors and perform this recheck under its own transaction/lock boundary.
A successful recheck followed by an unlocked write would leave a race.

Archive identity is a SHA-256 over the version, exact Origin, item kind and
OriginalID when available. Without OriginalID it conservatively uses the
relative SourceRef path and parser-local item ID; moving an unidentified
export or changing that ID cannot be recognized as the same original session.
The project label separately hashes into the destination namespace. Payload
hashes retain source descriptors and parser/provenance; changed exports or
parser metadata can therefore conflict even if the displayed prose matches.
Identical aliases normalize their parser-local IDs to the generated archive
ID and plan one create. Conflicting aliases block the entire plan.

The accepted 2 MiB chat/64 KiB rule/8 MiB aggregate source and encoded Artifact
caps still apply. Preview adds an 8 MiB aggregate encoded payload cap and a
256-entry ceiling for source snapshots, mappings and state assertions.
Declaration-only targets enforce the accepted 256-item limit and the same
mapping bounds. No caller can raise the limits or silently truncate content.

This unit cannot certify zero effects across an operating system: its claim
is limited to a pure source call graph and synthetic in-memory execution.
There are no I/O/process/resolver seams to count or pretend to instrument.
The broader planning criteria for calibrated filesystem/child/resolver
canaries still belong to future selected-file preview/apply integration.
No archive is stored, rule activated, project registered, native session
resumed, operation ledger written or rollback implemented. Task `t-df04cf4e`
and Mission 751 remain open after this bounded slice.

## Actual control chronology

The initial controls below ran in the durable `codex-751-preview-plans` workbench on whole
accepted `81b018f8`, with `GOMAXPROCS=2`, `-p 2`, nice 15 and child umask 022.
The private evidence directory is mode 0700 and its retained logs mode 0600.
Package-reported durations below are not isolated wall-time or performance
measurements. No provider, native application or storage operation was used.

1. The first hash-omission invocation failed to compile: a late-alias
   propagation loop referenced `seen` before declaration. Exit 1, zero
   assertions delivered: INVALID as a negative control. The omitted guard was
   restored byte-exact before correcting loop placement. This development
   compile failure is not a historical product defect or qualifying RED.
2. On corrected source, omitting only the supplied-hash refusal delivered the
   changed equal-length bytes and failed exactly the intended assertion:
   RED 1, exit 1, 0.008s. Omitting only the import-owner predicate delivered
   foreign same-content occupancy: RED 1, exit 1, 0.009s. Omitting only the
   rebuilt-digest comparison delivered changed project mapping: RED 1,
   exit 1, 0.010s. Each omission had zero unexpected assertion failures and
   restored byte-exact source hash `0a69390f668bfddd48e8a36ba7b83bed14e9ecea9a0da99198ee9f31a1701410`.
3. The restored complete package passed 117 checks: 27 top-level methods and
   90 subcases, zero failures/skips, exit 0, 4.080s. Preview contributed 48
   checks (13 methods and 35 subcases). The complete race run passed the same
   117 checks, zero failures/skips, exit 0, 95.143s. Test source was
   `312db0c1e06c828135d549b84ac33edae56170f6d265f74d5529760f8364a0ab`.
   These runs precede Q9/Q10 and are not final-source acceptance.
4. Independent review identified the unbounded auxiliary map-key labels. Q9
   and Q10 criteria were written before their added tests. The actual Q9
   current-source control failed its three intended wrong-code assertions:
   `snapshot_surplus`, `mapping_surplus` and `destination_surplus` instead of
   `preview_label_bytes`; exit 1, 0.012s, three failing subcases plus the
   aggregate parent, zero unexpected failures. Oversized labels were already
   refused, so this is a rejection-work bound finding, not an admission or
   privacy bypass. The dispatcher now checks 4096/256/256 byte bounds before
   those map lookups. The source order supports the bounded-work claim;
   no CPU delta has been measured.
5. The Q9-before invocation was erroneously started in the same orchestration
   call that printed competing Swift compiler processes. The coordinator was
   told explicitly, the short owned call closed naturally, and further
   compiler phases paused for the new concrete cross-project CI phase. There
   is no clean-machine timing claim or interference-cause inference. Its
   launch is graded a preflight-handling violation, not a clean authorized
   phase. A clean new Q9 omission control is required before final acceptance;
   subsequent launch commands must branch on a nonempty named census and
   exit before starting a compiler, rather than merely printing the census.

The A/B/C alias counterexample is preserved in `RepeatedIdentity`: A's first
content creates, B's identical content duplicates, and C's differing content
conflicts. One-pass classification already blocked the entire plan but left
B labelled duplicate. Conflict propagation now gives all three the same
conflict category; this is a narrower summary correction, not a previously
admitted write. Root reviewed the corrected loop placement and this claim.

## Retained evidence

Private logs: `/private/tmp/commandem-751-preview-controls.Jw3OWu`.

| Log | SHA-256 |
| --- | --- |
| hash-omission.log (INVALID compile) | 2a24bd07ece76fb64d30b441bcfae5f2414fedfcb0e97d4dd7dd9070ffb26d0e |
| hash-omission-2.log | 5af2e4091e512f37b977185f03f1de6b4f445125cf03e40f906eba614e8cd660 |
| ownership-omission.log | 8be3421399f32beef999eb38663c50be3caddd11dfb3dc1b82bc4da96d7b0829 |
| recheck-omission.log | 19ad26e71e99b3add5ea53192d8b7218581e4c3bd69f5fccaed10b5e45af419a |
| restored-package.log (pre-Q9/Q10) | 362544b1fc3310b7a7a2d35b65ff90730da5477e3a3c0f7b8352228620e2b4bd |
| race-package.log (pre-Q9/Q10) | 518de97d93809828a83d0c978e3910c35649bdda1562cbcdff034693f1f3c71b |
| label-before.log | 975b816efc189f0ac7e3d63aeb46ffe0573fcc459a4c04fd16dc62901be5f72f |

At the end of initial source preparation, current-source treatment/full/race
acceptance of Q9/Q10 and wide CLI/e2e/vet/build gates were pending. Source-only
preparation did not count as a passing result. The separately coordinated
final qualification below supersedes that pending state, without removing
the invalid launch or earlier negative receipts.

## Final qualification on the accepted parent

The actual Mission 479 handoff was board `1791790664916351000-1`: its source,
acceptance and owned resources closed on whole `71ef0aeb`. The candidate was
fast-forwarded onto that complete parent while preserving the sole pending
task `t-19738ef0`, all raw/semantic parent roadmap data, and these exact pins:

- `preview.go`: `e7ff33abd3ade94b8c98d19b2ffd496afc34432ac8691173833f6b210c1f55dd`.
- `preview_test.go`: `0642485f8077464b95f0cdbe17b68dd4dd297e5818129a5e355b4540388e4c8f`.

Every compiler launch first ran a caller admission check that parsed named
`go`, `compile` and `link` processes and actually refused before invoking the
runner when any was present. The first new Q9 admission refused on another
workbench's Go process: exit 2, no compiler or assertion delivery. Its
temporary omission was restored byte-exact. Unrelated Swift observations
were retained, not used as failure-cause or quiet-machine evidence. After
the observed Go process ended, fresh admission allowed a new output identity.

Removing only the three Q9 auxiliary-label guards produced exact source
`0a69390f668bfddd48e8a36ba7b83bed14e9ecea9a0da99198ee9f31a1701410`.
The compiled control delivered the oversized labels and failed exactly three
intended wrong-code leaf assertions, with their aggregate parent also marked
failed: natural exit 1, no compilation or unexpected assertion failures.
The candidate was restored byte-exact before all remaining gates. Earlier
Q1/Q4/Q5 omission controls were not repeated.

| Final gate | Actual verdict | Package-reported seconds |
| --- | --- | --- |
| Clean Q9 three-guard omission | Qualifying RED: three intended leaf failures | 0.007 |
| Restored Q9, exact labels and Q10 | 6 PASS, 0 FAIL, 0 SKIP | 17.458 |
| Complete `platformimport` | 123 PASS, 0 FAIL, 0 SKIP; 30 methods, 93 subcases | 19.216 |
| Complete `platformimport` race | Same 123 PASS, 0 FAIL, 0 SKIP | 508.118 |
| Full uncached CLI | 2,916 PASS, 0 FAIL, 0 SKIP | 68.361 |
| Full uncached e2e | 701 PASS, 0 FAIL, 6 named SKIP | 104.184 |
| Repository vet/build | Both natural exit 0 | Not a test-duration report |

The race wrapper closed naturally in 515.181 seconds within its original
600-second bound, without signals or timeout; no assertion or cap was
weakened. The final payload control's delivery log states that actual encoded
payloads totalled exactly 8 MiB and were admitted, then one additional byte
reached `/preview/payloads` while the encoded Artifact remained below its own
cap. Package timings above are metadata, not isolated performance results.

Before the wide gates, the same frozen source/tests were fast-forwarded onto
whole `7be8ba9a`, preserving its accepted Swift crash-orphan unit and all
parent records. No Go or project-guide change was introduced by that parent.
Full CLI/e2e ran without name filters; vet/build ran serially afterward. All
used `GOTOOLCHAIN=go1.27.2`, `GOMAXPROCS=2`, `-p 2`, nice 15 and child umask
022. Logs remained private 0600 under a 0700 evidence directory.

The six e2e skips were `TestRouteDeterministic`, `TestSiteDocsBrowser`,
`TestSiteDocs637LocalStarterSearch`, `TestSiteLaunchBrowser`,
`TestSitePolishBrowser` and `TestSiteReferenceOfflineBrowser`. No test source,
skip condition or selector was changed to obtain these outcomes. This is not
a browser, installed application or live provider acceptance claim.

Q1-Q7 PASS on the named controls and complete final-source suites. Q8 PASS
is limited to categorical output tests and the reviewed pure call graph,
not operating-system-wide effect certification. Q9 PASS follows the clean
compiled omission and restored delivery; it proves refusal ordering, not a
measured CPU improvement. Q10 PASS follows exact/one-over encoded payload
delivery. The bounded task `t-19738ef0` records this qualification only;
Mission 751 and original tasks `t-df04cf4e`/`t-99456ff0` remain open for real
selected-file storage/apply, ownership/consent integration and rollback.
Normal hooks, commit and land remain the next integration steps at this
ledger freeze; they are not inferred from the passing gate receipts.

### Final retained evidence

Private directory: `/private/tmp/commandem-751-final-acceptance.ttyOIU`.
Each run has a separate actual admission and terminal receipt. The initial
admission refusal is retained as `q9-omission-1-admission.json`; it is NOTRUN,
not a qualifying RED. All final code/test pins match before and after gates.

| Log | SHA-256 |
| --- | --- |
| q9-omission-2.jsonl | 120819015a2ff26c4625b876c7e92f517adbe40a1fe7f2a1c0ad97a803f720df |
| restored-controls-1.jsonl | 3d2a577215f9acdf8a3d1210baf541954fb29a7fc78f4a0e6f2e69fb6641b3e1 |
| package-normal-1.jsonl | 81c535e32a4b21174cc23f9f0778170022a2b03ab58358ac4ba5ad9ebb48c2ca |
| package-race-1.jsonl | a6035be7c7cdf6265baad22d08b43fea732a9f47aebf43314ab1abc235e7d491 |
| full-cli-1.jsonl | 83cc851d103ad7f2b07d283e7cb910b9aa054890f04d3a45e1e0d0759c455d3c |
| full-e2e-1.jsonl | de08543d060d2088d0e792eb78404814d4be311c7eddd334eede38bb4fa494f9 |

The source-only caller/runner were privately reviewed before use. Exact
manifest-only adoption stashes were retained by immutable identity rather
than popped from the shared stack. No provider/model, native UI, installation,
restart or push was part of this qualification chain.
