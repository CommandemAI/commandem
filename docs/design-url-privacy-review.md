---
mission_id: m-18138eb1
---

# Numeric links and Privacy review

The owner reported that sending a message containing a link required Privacy
review, then Security settings offered no way to approve it. The latest scoped,
content-free Commandem decision recorded `require_ack`, classification
`internal`, and one `financial` finding. No matched value, account identity or
message content was inspected. This does not prove which part of that message
matched, nor whether the match came from carried context.

The source has no generic prohibition on links and does not fetch linked
content. Its payment-card detector applies a 13–19-digit pattern and Luhn
checksum to literal text, including URL paths and query identifiers. Thus an
opaque numeric link identifier can receive the same finding as an entered card
number. Separately, the banner directs every refusal to Security settings,
whose retention/Profile controls are not per-request acknowledgement controls.

## Precision contract and controls, written before execution

An ordinary HTTP(S) path or query identifier is not financial evidence merely
because it passes a card checksum. Recognizing a URL must affect only the
payment-card candidate inside that valid URL. It must not hide credentials,
personal-data detections, operator patterns, or separate payment data elsewhere
on the same line. Explicit payment-bearing URL fields/path context remain
reviewable. Malformed or unsupported URL-like text retains ordinary scanning.

The first control uses the unchanged production scanner and decision function
with twelve constructed inputs at reserved example domains. Four expected
failing cases cover generic path/query identifiers and mixed credential/custom
URLs losing only the spurious financial finding. Eight opposite cases preserve
plain/spaced cards, explicit payment queries/paths, a separate card beside a
link, other sensitive detectors, malformed input and a non-Luhn healthy URL.
The exact input byte count, finding categories/kinds, decision and cause must
agree. No URL is opened, no provider is launched, and no workspace is scanned.

A valid baseline must execute all twelve cases and fail the four precision
cases for their predicted findings/dispositions. Compile/setup failure is an
invalid instrument. The identical assertions must pass after the narrow change;
the existing scanner/precision tests must also pass. This is a product
precision contract, not a measured live false-positive rate or accuracy claim.

## Recovery scope

The desktop currently cannot approve an individual Privacy refusal. Its global
CLI `--privacy-ack` flag is not a safe implementation of a button promising to
send only one message. A future per-request action must bind an immutable,
audited refused payload and its exact target to a consumable occurrence; edits,
replays, target changes, audit failures and automatic sends must not inherit it.
Credentials and other hard blocks remain outside ordinary acknowledgement.

That larger approval seam is separate from this precision change and from the
protected E11 project-override packet. No new grant, automatic retry, settings
writer, provider posture or privacy mode change is introduced here. The UI
dead-end is recorded rather than described as an approval feature.

## Results and limits

The unchanged-source baseline completed all twelve cases: four intended
precision failures and eight healthy controls. The first treatment passed those
twelve, but independent review found boundary regressions: an explicit `Card:`
label, nested payment keys, escaped host byte offsets and fragment numbers.
Seven additional controls executed before repairing them; four failed for those
predicted reasons and three existing refusal boundaries passed. All original
assertions remain.

The corrected implementation parses valid HTTP(S) spans in the original byte
coordinates and considers only path/query identifiers. Explicit payment
context, authority, fragments and malformed inputs retain ordinary scanning.
Only the payment-card candidate filter changes; credential, email, SSN and
operator detectors continue to inspect the full original text. Payment context
recognition is a finite heuristic, not proof that a URL is safe.

Matching qualification passed all nineteen leaf cases (21 identities including
the two parent tests). The affected `internal/privacy` and `internal/privacygate`
race run passed 265 identities with zero failures/skips and no source drift.
Raw baseline, first-treatment boundary negatives and matching evidence remain
under `codex-url-privacy-review-20261022` in the local orchestration evidence
directory. These controlled results do not prove the classification of the
owner's uninspected URL or certify live detection accuracy. Integration,
distribution and actual running-process behavior remain separate.
