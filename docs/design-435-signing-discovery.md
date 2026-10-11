---
mission_id: m-bf59a59d
---

# Development-Team discovery from exact certificate evidence

## Trigger, evidence and mechanism

The owner requested continuation of the coordinated batch. Task `t-10ac83c5`
addresses the observed deployment error retained in
`docs/design-mobile-steering-663.md`: the helper selected the Common Name
suffix as a Team, although the actual signing certificate's subject OU matched
the prior app/profile and differed from that suffix. No new live account,
keychain or device inspection is required to reproduce this distinction.

Apple documents the subject OU as the Team identifier in
[QA1886](https://developer.apple.com/library/archive/qa/qa1886/_index.html).
The [OpenSSL x509 name options](https://docs.openssl.org/1.1.1/man1/x509/)
support multiline, numeric-OID subjects: OU is `2.5.4.11`. A display name is
not certificate metadata or a private-key ownership proof.

Scope: `scripts/ios_device.py`, `scripts/test_ios_device.py`, this ledger and
the selected Mission 435 record. Explicit environment configuration and a
unique existing project Team retain precedence. Fallback may inspect public
certificates only, matching exact DER SHA-1 identifiers from the existing
valid code-signing identity query; SHA-1 here is the platform identity locator,
not a newly asserted cryptographic trust scheme. No arbitrary certificate or
name-based match may choose a Team.

## Criteria written before controls

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| S1 | A supported certificate whose CN suffix differs from its OU selects the OU through the real signing_team caller. | Existing caller selects the suffix; compiled test must fail for that reason before treatment. |
| S2 | Only an exact certificate hash listed as a valid Apple Development identity contributes a Team. | An unrelated certificate, malformed identity locator or missing matched certificate supplies a Team or silently removes an unresolved candidate. |
| S3 | Exactly one ten-character uppercase alphanumeric OU is admitted per matched certificate; ambiguity is refused. | Missing/malformed/duplicate OU or unsupported subject presentation is accepted. |
| S4 | Same-Team identities deduplicate; different Teams require explicit selection; explicit/project precedence avoids discovery. | Arbitrary first-Team choice or unnecessary keychain query. |
| S5 | Metadata tool failures are bounded in time and fail with content-free guidance, never certificate/account output. | Failure leaks stdout/stderr or resumes name-based fallback. |
| S6 | Synthetic production-path controls and existing helper/device tests pass; normal applicable hooks and immediate land pass. | Compile-only, mock-only subject evidence or an unverified commit is reported as acceptance. |

Tests generate disposable self-signed fixture certificates with fictional
subjects, discarding the synthetic private key directly to `/dev/null`.
Security commands are fully intercepted; actual `/usr/bin/openssl x509`
parses only those public fixtures. No real certificate/identity query,
provisioning/account change, Apple call, app build, phone action or provider
invocation is authorized by this unit. Pure negative subject controls qualify
the parser separately from the actual certificate-path controls.

Discovery output limits are admission limits after subprocess capture, not a
hard kernel/memory bound. Per-command timeouts do not certify wall-clock
completion under arbitrary machine suspension. Certificate selection does not
verify current provisioning/profile membership or fix the pending phone trust
gate. Whole Mission 435 and installed phone steering remain unaccepted.

## Verdicts

The unchanged caller's actual synthetic control was RED: one test, one intended
assertion (`Z9Y8X7W6V5` selected instead of OU `A1B2C3D4E5`), no unexpected
failure. The same production caller now selects the OU after matching the
exact certificate hash and invoking actual OpenSSL on the synthetic PEM.

| ID | Verdict | Evidence |
| --- | --- | --- |
| S1 | PASS | The qualifying old-caller RED above, then the same differing-CN/OU control GREEN through actual x509 parsing. |
| S2 | PASS within saved discovery evidence | Unrelated and missing exact certificates refuse; a partially unresolved candidate set refuses; non-development identities cannot contribute a Team; hash case stays equivalent. No live keychain/revocation claim. |
| S3 | PASS | Real synthetic missing/duplicate/trailing-space OU certificates refuse. Pure malformed/ambiguous/multivalue/wrong-header/CN-only subject controls also refuse. |
| S4 | PASS | Duplicate identities/certificates deduplicate, multiple certificate Teams refuse, explicit/project selection performs no metadata query, ambiguous project selection refuses. |
| S5 | PASS within command/admission bounds | Nonzero exit, timeout, absent executable and x509 failure produce only fixed guidance; identity/certificate/count limits refuse before certificate parsing. Post-capture limits are not hard memory guarantees. |
| S6 | PASS for local tests/applicable gates | Final 25-test suite passes under system Python 3.9 and installed Python 3.14; py_compile and diff checks pass. Normal secrets/roadmap/workbench gates pass; Go/Swift source hooks are inapplicable. Actual commit/land SHA follows on the scoped board, not inferred here. |

Production changes are confined to metadata discovery. Existing device
selection, signing/project generation and phone commands remain unchanged.
Two previous tests that assumed display-name suffixes were Teams now require
explicit refusal without certificate evidence; they did not certify a real OU.

Retained non-acceptance attempts: an initial module-style Python 3.14 unittest
invocation failed during test loading/traceback formatting before the control
ran. Direct script invocation under the system interpreter supplied the actual
RED. A later new fixture guard compared PEM text including its trailing LF,
while the parser submits the same exact DER certificate without that LF; seven
fixture failures were INVALID product evidence. That guard now compares exact
DER hashes and still allows only the generated synthetic certificates. No
production change was made in response to that fixture mismatch.

The original staged plan `1791695557-0034d7a866b5` was confirmed queued,
unstarted and without a PID, then terminally cancelled as superseded by this
owner-requested manual implementation. No runtime process was stopped. This
prevents a later queue drainer from repeating the completed unit; the Gemini
and mobile recovery entries remain separate, unconsumed plans.
