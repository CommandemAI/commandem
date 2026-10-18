---
mission_id: m-014dd7ae
---

# GateContract selector integrity

Child t-d830469c freezes a narrow ambiguity boundary before baseline. Known scopes are only root format/schema_version/provenance and direct provenance source/reviewed/reviewed_at. Repeated decoded-equivalent recognized members refuse; singleton aliases, unknown additive fields and future-schema inspection stay compatible. Equivalence is encoding/json field folding (bytes.EqualFold, including Unicode SimpleFold), not lowercase-only matching. Existing typed decoding remains authoritative.

The experiment uses the exported decoder, exact canonical-equal projection, an injected downstream callback and separate actual private CLI control markers. It must distinguish parser evidence from real process delivery and must not claim unauthorized review or ACL exploitation: an editor of the gate file can already write a single reviewed=true. EOF and unique future execution barriers already exist and remain unchanged. No generic decoder/hash/preflight/validation/CLI handler change is authorized.

## Trigger and current-source evidence

Source review found that the two existing typed decoder passes interpreted critical selectors through encoding/json without retaining member uniqueness. The decoder's documented case-insensitive/Unicode fold and later-member replace/merge behavior applied before validation and canonical hashing. Existing EOF and future-schema execution barriers already worked; they are not repairs in this unit.

Frozen tests called the EXPORTED `DecodeContract` on complete valid synthetic contracts. The actual baseline exited1 in0.173s:13PASS/23FAIL/0SKIP (counts include parents). Twenty repeated-equivalent selector variants were accepted despite the new refusal criterion: contradictory/equal/null review fields, escaped/case aliases, Unicode long-s source/schema aliases, repeated/split/null provenance, source and schema collisions. The canonical-equal false-prefix/true-final review case produced the SAME actual revision as the unambiguous reviewed contract (`sha256:75410a244caa7e80b53342aacf69ef75e96563d237c70672e8da045a4ee15dff`), passed actual typed validation and `WithRevision`, and reached two injected Preflight callbacks. This disproved the hypothesis that the existing revision layer independently refused that ambiguous raw representation.

A SEPARATE real public-CLI baseline exited1 in2.858s:3PASS/2FAIL. The unambiguous reviewed contract ran its private shell checker twice, delivering negative and positive fixtures. Single unreviewed and unique future-schema files refused with no private marker. The contradictory review file returned zero and wrote the same exact `negative\npositive\n` private marker. The file-tree observer allowed only that explicitly owned marker change; no gate `--apply` was used in these four cases. Thus the parser ambiguity had an observed downstream control-delivery consequence in this fixture, not merely a generic JSON demonstration. This is NOT unauthorized approval, an ACL break or remote exploitation: an editor of the project-owned gate can already set a single reviewed=true member. The issue is contradictory source evidence being silently collapsed before the trust projection.

## Change and bounded policy

Only `DecodeContract` gains a selector audit before its unchanged typed passes. It tokenizes the root and, for its one recognized provenance value, the direct provenance object. It counts recognized decoded-equivalent keys using `bytes.EqualFold`, the equivalence explicitly documented for encoding/json's field-name folding. This includes escaped spellings and Unicode SimpleFold rather than a lowercase-only approximation. Duplicate recognized selectors refuse even when values are equal, null or split across repeated provenance objects. Errors name a fixed canonical selector path, not raw values. A failure returns no accepted contract prefix.

Singleton aliases retain prior interpretation. Unknown additive values remain opaque to this narrow selector audit, including unrelated nested duplicate words such as reviewed. Non-object shapes return to the existing typed decoder checks rather than gaining an alternate acceptance path. The existing `decodeJSON`, result/legacy/preflight decoders, canonicalizers, validation, preflight/evaluation implementation and CLI handlers remain byte-identical. Source comparison against whole496 verifies that preservation. This does not add all-key duplicate rejection, file/FIFO/recursion/byte budgets or a generic strict JSON format.

## Matching, omission and regression verdicts

The unchanged baseline tests then passed36 decoder nodes and5 actual CLI nodes. The ambiguous CLI file now refuses before its private marker and before gate writes; the reviewed true healthy command still actually delivers both controls, and false/future opposites stay undispatched. Two further singleton alias positives and a full zero-prefix assertion were added without changing the frozen policy.

Final selector tests passed38 nodes in each normal and race run. To discriminate the instrument after wiring, an intentional variant omitted ONLY the new selector call:15 nodes passed and the same23 intended failures returned, including actual ambiguous injected callback delivery. Exact source was restored, then the same38 nodes passed. This omission did not change the generic codec or use a copied test decoder.

The complete gatecontract, operation and operationintegrate packages passed244 nodes in each normal and race run (25.102s and30.642s). Focused command Gate/Op/Golden/Help/documentation checks passed147 nodes. The first focused E2E regex matched only the new real preflight cases plus design-ID gate (6PASS); it is not credited with old Op coverage. A separately named exact gate then ran those cases, BOTH existing Op E2E tests and the design-ID gate:8PASS, zero failures/skips. Those preexisting Op controls deliberately dispatch an owned fake backend and apply private fixture preflight evidence; this does not change the no-apply claim for the four NEW selector cases and is not a real provider call. Vet and command build passed.

Existing supported contracts, singleton escaped/case/Unicode aliases and canonical revisions remain healthy. Unknown additive/nested data stays tolerated. Existing trailing-value/garbage and typed failures remain rejected. Unique future contracts remain readable for inspection while `WithRevision` and the actual CLI refuse execution. No test timeout, outer signal or skip occurred; all owned runner groups were waited and absent on closure. Counts include parent/subtest nodes. These are bounded focused/package gates, not a full-repository acceptance claim.

## Limits and evidence

The audit covers only root format/schema_version/provenance and direct provenance source/reviewed/reviewed_at. It does not certify every claim/check/command JSON member, identity authorization, cryptographic owner approval, arbitrary source truth or future schema execution. Direct exported evaluation helper semantics were not changed or presented as a production future-schema bypass; the inspected CLI callers already apply the schema/revision barrier. No real API/model/native app, owner-tree controls, installation, push or land runs in this author lane.

The frozen criteria, source-only proposal, raw baseline, canonical projection witness, injected callback receipts, separate real process markers, omitted-call variant, exact restoration and all matching/regression logs are retained privately under `cm-gate-selector-integrity-20261018`. Final documentation records those observations after the source-pinned gates; the three Go source/test pins are unchanged. Root owns roadmap completion and final composition/integration.
