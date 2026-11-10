# Gate provenance: event-backed design (S3 part B)

Status: design proposal from the unpaid receipt study. No new authentication
boundary, live signing key, owner review event or external witness was deployed.
Legacy v1 fields remain claims, not authenticated actor evidence.

## Trigger and current evidence

The earlier Textem census found an agent tool write of fields labelled
user-authored/reviewed; independent owner review was unknown. Current
`internal/gatecontract/types.go`, `hash.go` and `validate.go` still define and
validate those authored fields. Mechanical preflight binds their revision and
checks positive/negative controls; it does not recover who wrote them or
observe a human review. Current chat-check wording therefore says a gate is
*marked reviewed*, not owner-authenticated.

The study's real CLI gate fixture can itself write reviewed=true and preflight.
That validates a check, not the identity of an owner. A process environment
flag, claimed provider name, git author or same-user socket connection cannot
by itself establish human review. Keep those facts separate in the UI.

## Proposed events and actors

The tool records a creation/edit observation, rather than copying a caller's
human-authorship assertion into an authoritative label. Each immutable event
carries schema version, event ID, project/root identity, gate ID, semantic
revision, exact authored-blob digest, action, time, previous event reference,
actor observation, assurance level and evidence references. Preflight-only
updates are separate: they do not rewrite authorship or silently renew review.

Actor assurance is explicit:

- self-declared: caller/provider/author text; never an owner-review proof;
- mechanically observed: process/session/lane binding with the observer's
  exact source and limits; still not proof a human acted;
- owner-confirmed: an independently verifiable, revision-bound consent event,
  under a defined signing-invocation and verifier trust policy.

A signing key on disk readable by the same user does not supply the last
level. A non-exportable key is insufficient if an agent may request arbitrary
signatures. A future owner-confirmed action must bind the canonical review
content, project, revision, nonce and action to the displayed request and
actual owner-presence authorization. It proves that consent event, not that
the reviewer understood the gate or that the gate is adequate.

## Review lifecycle and display contract

1. Creation or edit emits a tool observation. Unknown origin stays Unknown.
2. Mechanical preflight records actual positive/negative control executions,
   source/fixture hashes and revision. Passing is not a human review.
3. A review event refers to that exact authored revision, actor assurance,
   control evidence and the reviewer's approve/reject decision.
4. Any authored edit changes the revision and makes the previous review stale.
   An agent cannot restore it by copying reviewed=true. A legitimate owner
   edit also needs a new revision-bound review; owner edit alone is not review.
5. Baseline rejection and changed-candidate pass are distinct outcome events,
   bound to candidate/base/checker identities. Do not infer them from prose.

Display four independent facts: declared source, tool-observed writer,
review assurance and current mechanical readiness. Old payloads can say
"Marked reviewed; independent owner review not recorded". They must not turn
into "Owner reviewed" by absence of a new field. Unsupported evidence remains
Unknown. The old preflight/execution policy is not silently changed by this
design; migration requires an explicit compatibility decision.

Use additive optional event references on the next contract, with bounded
versioned records and preservation of unknown fields. Reject duplicate
critical JSON keys and unsupported authorization semantics. Keep the authored
revision and preflight/result revisions separate, as current canonical hashing
does. Reader verification must compare against a trusted actor/key policy and
retained current-head expectation, not trust a receipt-provided public key.

## Failure-first acceptance before production work

| Case | Required result |
|---|---|
| Agent writes user-authored/reviewed without an owner event | Self-declared, never owner-confirmed |
| Known owner-confirmed event for the current revision | Owner-confirmed, with assurance/evidence visible |
| Agent or owner edits authored check bytes | Review stale; old evidence cannot authorize the new revision |
| Preflight-only refresh with unchanged authored revision | Authorship unchanged; new control observation separate |
| Wrong project/root/revision/key, replayed nonce, future event semantics | Unknown/refused; no inherited authorization |
| Valid signature on a false task assertion | Signature valid, task outcome still unverified |
| Replaced local log/checkpoint or rolled-back valid event | Detected only against an independently retained expectation; otherwise not vouched |

These are design criteria, not passed product tests. Deploying the protected
signer, verifying reader and independently retained anchor is separate work.
No Secure Enclave prompt, account key, remote write or publishing action was
performed in this study. The same-user attacker can replace current unsigned
records and tools; do not describe the proposal as an OS boundary.

## Existing work and scope

This is engineering validation, not a novel cryptographic construction.
[RFC 9162](https://datatracker.ietf.org/doc/html/rfc9162) describes signed tree
heads and consistency/inclusion verification against retained observations.
The earlier literature check also covers in-toto, SLSA and Sigstore; their
use here is conditional on a real trust and verification path. A chain can
show local inconsistency but cannot authenticate a fully replaced history
when every remembered commitment is writable by the attacker.
