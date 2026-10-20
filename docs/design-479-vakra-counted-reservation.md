---
mission_id: m-29777014
---

# VAKRA counted reservations and verified rate-limit rejections

## Trigger and evidence

On 2026-10-20 the owner said “do all of those and approve experimental progress”.
The coordinator assigned this lane code and receiving-fake tests only, then
explicitly approved the count-margin policy, conservative fallback, immutable
historical exposure and verified-direct-429 release rule. The coordinator owns
integration and any subsequent live retry. This unit makes no provider, free
count endpoint, local-model, credential, owner-ledger, install or restart call.

The [historical receipt](data-vakra-wide-screen-retry-20261016.md) records a free
input estimate of550 and declared output512, but the old policy reserved the
entire1M-token context: USD2.00512 for Sonnet. Its first inference returned429;
headers were not retained and the adapter recorded transport_unknown. That
USD2.00512 remains unreconciled exposure. This repair never opens or rewrites
that ledger, retroactively refunds it, or turns its scientific non-result into
a successful sample.

A simple sequence of20 successful550-token serial calls already fits because
each settles to usage. Claiming that control RED would be false. The actual
unchanged-source discriminator uses the real sample's20 logical cells,
138judge calls and10API subject calls, with receiving fakes reporting8000input
and20output tokens. Actual modeled total is USD3.515400; after retaining the
historical USD2.005120, total exposure would be USD5.520520. Under the old full-
context rule, the first Opus reservation cannot fit the USD3.994880 remaining;
the fixture stops after three Sonnet deliveries. A separate presend observer
also sees1M where the proposed padded count for550 is752. These are financial
policy controls, not evidence about actual model quality, count error or spend.

## New explicit policy; historical contracts preserved

COUNTED_MODE is a new counted_estimate_margin contract and schema4 ledger.
Existing strict/schema1, estimated/schema2 and wide/schema3 financial contracts
remain unchanged and cannot be reopened as the new mode. The input reservation
is min(1M, ceil(estimate*1.25)+64); output reservation is exactly the request's
max_tokens under existing role ceilings. Arithmetic uses integer microdollars.

The25% relative headroom accommodates proportional uncertainty;64tokens gives
fixed headroom for small counts. These are transparent engineering choices,
not a fitted confidence interval or a provider-certified upper bound. The
[official counter documentation](https://platform.claude.com/docs/en/build-with-claude/token-counting)
describes an estimate and provides no numerical error guarantee. Consequently
this is an admission rule under a declared estimation assumption, not proof
that invoices or one unexpected response can never exceed USD6. Actual usage
above the reserved input records the full observed cost, holds the run and
blocks further dispatch; it is never clipped to the reservation.

Before every send, admission checks initial exposure plus settled usage plus
current unresolved reservations plus the next reservation against the same
USD6 cap. Initial USD2.005120 is persisted and immutable on reopen. Snapshots
separate that carry, current-run reservations and aggregate exposure; current
reserved0 does not mean historical exposure is resolved. Unknown outcomes
retain their reservation and sticky hold. Invalid bound/model/payload/count
identity refuses. The historical ledger field count_payload_sha remains the full
inference-payload hash, while the counter event's same-named field is the count
subset hash; correlate full payload/model/request ID rather than equating them.
An explicitly absent count uses the full1M context and
actual declared output. A failed free counter remains fail-stop: it does not
silently supply that fallback or bypass scientific input screening.

A new schema5 prepared packet, exact reservation-amendment quote, current code
pins and unchanged tool/local-input bindings are required to activate the new
mode. Prepare/run without this opt-in retain historical behavior; old schemas
cannot smuggle the new policy. The new packet carries the unreconciled exposure
explicitly. Started, summary and CLI projections show policy, carry and total;
prebudget failure leaves aggregate exposure unknown rather than inventing0.
Source/approval records are not authentication or permission for unlimited
future runs. Any further attempt must carry all intervening exposure too.

## Verified429 versus unknown outcome

The [official error contract](https://platform.claude.com/docs/en/api/errors)
names429 as rate_limit_error. The
[official billing policy](https://support.claude.com/en/articles/8977456-how-do-i-pay-for-my-claude-api-usage)
says failed requests are not charged, while warning that a client timeout or
disconnect during a request headed for success can still be charged. This
supports a policy-based no-charge disposition for a verified failed response;
it is not an invoice witness or proof of zero internal processing.

Only the exact direct Anthropic Messages POST429 route can produce the typed
rate_limited outcome. Zero release requires the new counted mode, complete
bounded duplicate-free JSON error envelope, exact rate_limit_error type,
validated response request ID and matching optional body ID, no success/usage
contradiction, correct final URL and successful evidence callback. Its ledger
row becomes rejected with reported cost0 and a fixed policy marker, but the
run stays held as rate_limited. There is no automatic retry, reservation reuse,
call-limit reset or historical reconciliation. Legacy modes retain their full
uncertain reservation even for this new typed classification.

Malformed/incomplete429 is still rate_limited but uncertain. Wrong routes,
server errors, timeouts, evidence failure and credential echo stay general
failures. Count/local429 handling is unchanged and does not gain zero-release
authority. Mutating both caller and send copies cannot bypass the immutable
pre-reserve payload digest. Reopened rejected rows must preserve exact int429,
validated request identity and policy/zero-cost fields.

The [documented rate-limit headers](https://platform.claude.com/docs/en/api/rate-limits#response-headers)
are retained only as validated numeric/time metadata: retry-after and the twelve
fixed requests/tokens/input-tokens/output-tokens limit/remaining/reset names.
Missing, duplicate, malformed and credential-echo values are omitted or refused;
there is no anthropic-* wildcard or raw-header capture. Timing metadata alone
is not billing evidence and never initiates a retry. Existing private body
capture now rejects decoded JSON credential echoes, including Unicode-escaped
strings and keys, before emission; literal-byte protection remains. This does
not claim to detect every possible secret encoding.

## Qualification and limits

Criteria were written before execution in the private reservation packet.
The first Python3.14 loader run failed before tests; a direct diagnostic exposed
its failure-formatter problem. Those incomplete instruments are retained as
INVALID. Existing Python3.13 completed the unchanged-source baseline: the three
budget methods produced four intended failure subcases plus the already-healthy
serial method. The unchanged transport's20methods produced39 intended failed
subcases with no test errors; healthy opposites remained.

Matching budget/transport passed31methods. Actual budget/HTTP integration then
passed six methods: verified and ambiguous429, no retry, persisted/reopen
accounting, generic failures, mutation, legacy modes and malformed ledger
controls. The affected regression passed162methods:154PASS,8explicit private-
archive opt-in SKIP,0FAIL/error. All runs exited naturally with exact source
pins, owned groups absent and no supervisor signals. The skipped full archive/
controller routes and local/native runtime are not qualified by these fakes.
The real CLI policy-binding tests use patched receiving transports and explicit
nonzero carry/aggregate output; they never construct a live endpoint.

The tracker renewal has a separate focused metadata RED/GREEN check. The
historical results path, unknown actual charge, cap6 and consumed earlier
approval remain; the latest owner quote/date/scope/source and fake-only
qualification are appended. Normal commit and source READY are recorded
separately. No live retry, new scientific finding, model identity witness,
latency result, full Go suite or native UI acceptance follows from this unit.
