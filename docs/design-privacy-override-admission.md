---
mission_id: m-cbf4e861
---

# Frozen project override admission engine

The owner approved override wiring after safeguards `7ee2435c` and `4925619c`
landed and received host acceptance. This first reviewable Go unit is based on
`d701511a`. It adds the optional admission engine; existing callers pass no
authorization and keep baseline policy. CLI/agents origin propagation and the
versioned wire contract are a subsequent Go unit; Swift explicit-owner start,
message origin and visible disclosure are a separate host-validated patch. No
preference writer, settings UI, provider call or runtime capture is added here.

## Authority and security inputs

`CaptureProjectOverride` requires an explicit cooperating owner-start request and
the exact `chat-v1` client contract. Unattended, agent/plugin marked processes and
nonempty attached/unix transport are excluded. These inputs are a trusted-call
contract, not authentication against hostile software sharing the owner's UID.
Only an approved owner CLI/native entry may call this constructor in the later
runtime unit; remote HTTP and generic adapters must retain nil authority.

One inert settings read selects an exact retained name and canonical root.
A narrow support inspection projection returns the actual path used by that
single read, so capture does not resolve a different origin afterward. The
previous reader and its private admitted-read implementation remain unchanged.
Missing/off selections yield nil authority. Stale, duplicate, malformed or unknown
settings fail closed. Manifest identity must equal the requested retained name,
and its root must equal the actual canonical working root. No nearest-parent or
unmanaged-path fallback may construct an override. Profile inspection must
resolve an existing canonical home; supplied source/runtime homes must match
(Incognito keeps source Profile identity distinct from its ephemeral runtime).
Profiles unsupported by agentaccount inspection have no enabling path in v1.

The snapshot copies the separate sensitive-review and classified-posture
Booleans, provider, canonical Profile home, Privacy mode and a structured security
revision. That revision includes the full validated privacy policy, Profile
data-use binding, effective posture fact, provider registry revision, attestation
expiry and opaque-workspace scope. Free-form Reason text is not authority.
Missing/expired bundled policy evidence cannot construct a valid context;
known current policy with unknown account posture remains a distinct condition
that the explicit classification selection can address.

Every use compares current resolved inputs against that snapshot. Observed
identity, home, mode, policy/evidence or owner-settings-location mismatch sticks
for the occurrence, even after restoration. A policy parse/check error also
invalidates it. Preference contents are never re-read to widen the run: later
enabling writes require a fresh explicit owner start. No persisted grant is
created, and a replacement proxy cannot reconstruct one on automatic reconnect.

## Admission and ordered effects

`Check` first computes the unchanged original decision and requires its existing
audit to succeed. Optional override processing retains that original Result and
typed Refusal. `AssessOverride` independently excludes credentials, unsatisfied
Strict, explicit minimum posture and restricted/unknown-origin context. Ordinary
review and classified posture use their separate frozen selections.

A closed owner/owner-start origin and a checked disclosure callback are required
for an eligible lift. Missing, automatic, remote and old-client markers cannot
borrow the snapshot. The later runtime adapter must map owner-start only from
its explicit startup action, never trust that value from a turn's wire marker,
and preserve per-turn/correction identity through disclosure. This engine does
not claim those actual entry routes have already been wired.

For each selected exception, a fresh opaque occurrence is generated. The checked
durable audit records the original decision/cause, route and actual
classification before disclosure. Binding/Profile/policy identifiers use
domain-separated session-local random salt rather than raw paths or names; they
correlate within this authorization and deliberately do not join sessions. This
does not replace future caller authentication or prove a provider received data.
The existing original-decision receipt remains separate and unchanged.

Any durable-audit error preserves the original Refusal and denies admission. A
successful audit is followed by the checked disclosure callback; failure there
also denies, although an authorization audit may already exist. Only then does
Check return nil and an in-memory `Result.Override`, leaving the original
decision untouched. A future compatible native client must request the versioned
contract and render each use; encoded bytes alone are not pixel acceptance. No
send, retry, new first-request latch, retained recovery queue or auto-send is
implemented by this engine. Task t-ab45a914 remains HOLD.

## Causal qualification

The initial current-source Check fixture had three missing-feature lift failures
(ordinary, Confidential, Restricted) while credentials, Strict and ordinary allow
opposites passed. Main had no capture API; this is not an unauthorized-egress
regression claim. The matching test adapter explicitly constructs and passes the
new optional authorization and checked callback; the six original behavioral
assertions are unchanged. No missing-symbol run counts as RED.

Expanded lifecycle tests found a candidate defect: malformed policy returned an
error before the invalidation seam, so restoration re-enabled the occurrence.
Invalidation on Decide error fixes that same failing control. A second candidate
matrix showed context construction accepting missing/expired policy evidence;
the matched known-registry/evidence/expiry admission rejects those states while
preserving its healthy opposite. Both failed candidates remain in evidence.
A further candidate control admitted a regular file as a canonical Profile home;
the resolved-directory check now rejects it, with the actual directory capture
as its healthy opposite. This names an input-validation defect, not an observed
vendor fallback or provider incident.
The final guidance matrix failed all five branches when the engine returned the
generic original refusal alone. It now wraps, without replacing, that Refusal
with the pure helper's fixed category/change-location guidance, including masked
credentials and Strict together. The later chat adapter must project that
content-free guidance rather than raw underlying errors.
A multi-fault control then showed a legacy receipt failure masking observation
of a Profile switch. The engine now observes security inputs before that audit
and revalidates before use; restoring both the receipt and Profile cannot revive
the occurrence. The same failing control is retained for final matching.

Controls cover exact/missing/stale/duplicate/schema, separate selections,
unattended/agent/plugin/transport, remote/automatic/missing origins, frozen
preference broadening, Profile switch/back, mode/policy/root restoration, missing
manifest, audit failure and disclosure failure. A real checked journal is reopened
inside the disclosure witness before the fake provider marker; original decision
and Refusal survive failures. These certify the gate API ordering, not actual
CLI/provider, native rendering or reconnect routing. Those need the next units'
fake runtime and host controls.

Final normal/race identity counts, vet, contract, design gate, normal hooks and
source pins are recorded after completion in support
`orchestration/evidence/codex-privacy-override-admission-20261022/READY.json`.
The usual OS persistence, bounded scanner, cooperative invocation and same-UID
limitations remain. No full repository/native suite, live owner setting, provider
quota, install, restart or push is exercised.
