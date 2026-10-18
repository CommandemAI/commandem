---
mission_id: m-29151c24
---
# Mission 777: internal explicit AWS identity observation

## Frozen criteria before authoring tests or executable source

Bounded child `t-d1606d3a` is a new internal-only G9 foundation, not a fix to a
shipped STS parser.
Criteria were written first on 2026-10-18 UTC. The approved accounts-wizard
G9 design specifies AWS STS only on explicit `--only infra.aws` verification;
current setup refuses that selector. This unit does not add a public caller.
Root must review this freeze before baseline controls and treatment.

Exact new-file scope: `internal/setupstate/probes_aws.go`, its sibling
`probes_aws_test.go`, and this document. No `probes_infra.go`, shared probe,
inventory, setup/Cobra, doctor/clis, usage, registry, cache, policy or native UI
changes. No real AWS executable, configuration, credentials or provider API is
read or run. Existing cloud-CLI policy floors remain intact.

## Source and meaning

Official AWS CLI reference read 2026-10-18:
<https://docs.aws.amazon.com/cli/latest/reference/sts/get-caller-identity.html>.
It documents top-level string `UserId`, `Account` and `Arn`. The operation needs
no IAM permission; a response does not establish service/Bedrock permission or
billing/credit readiness. This unit validates a deliberately minimal nonempty
string shape, not all ARN constraints, account-number syntax, partitions,
identity agreement or authenticity. There is no guessed account/ARN regex.

Official credential-chain limits, read the same date:
<https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sourcing-external.html>
and <https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-role.html>.
Configured CLI credentials may execute an external process, assume a role,
prompt for MFA or write a cache. Endpoint configuration can also redirect
requests (<https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-endpoints.html>).
No real-CLI read-only, endpoint-provenance or descendant-containment guarantee
follows from a fake's behavior. The source inventory found only a conditional
unknown AWS credits row in `usagefleet`; it is not STS authentication evidence.

## In-memory contract

`AWSStatusEvidence` contains only JSON `state` and `reason`, both authored
strings. There are no native identity, path, profile, credential or error fields.
`ParseAWSIdentity` admits one UTF-8 JSON object no larger than the existing
32 KiB output bound, with three nonempty strings after whitespace-only refusal.

Core-key policy is frozen explicitly: match `UserId`, `Account` and `Arn`
case-insensitively, accepting one single spelling per recognized key, consistent
with Go's JSON field matching. A second decoded case-folded core occurrence is
invalid, including literal, escaped and case-alias duplicates. Unknown future
keys are ignored, including repeated unknown fields. Known core values must be
strings, non-null and nonempty/non-whitespace. Missing/null/wrong root, missing
core, wrong type, empty/whitespace value, malformed/trailing JSON, invalid UTF-8
or oversized input is `unknown` / `aws_status_invalid`.

An admitted response yields **`observed` /
`aws_identity_response_observed`**, never generic `ok` or readiness. It means
only that the selected process returned an admitted STS-shaped response.
Native `UserId`, `Account` and `Arn` are discarded after parsing, not returned,
logged, hashed for display or persisted. Unknown future fields remain inert.
An empty object is unknown, not signed out or needs-setup.

## Explicit runner boundary

`AWSProbeRunner` receives `ExplicitVerify`, an absolute `Binary`, a nonnil
exact `Env` (an explicitly empty environment is allowed), and an optional bounded
`Timeout`. It performs no PATH lookup, environment fallback, credential/config
read or public selector resolution. A caller—not this foundation—must own any
later human-facing exact `infra.aws` admission.

1. If `ExplicitVerify` is false, return `unknown` /
   `aws_verify_not_requested` before constructing or launching a process.
2. With intent admitted, an already-cancelled parent returns `unknown` /
   `aws_probe_cancelled`, without launch. A missing/non-absolute binary or nil
   environment returns `unknown` / `aws_probe_unavailable` without launch.
3. The only argv is exactly `sts get-caller-identity --output json
   --no-cli-pager --no-cli-auto-prompt`. No query, endpoint, profile, debug,
   no-sign-request, login, assume-role or other action is appended. Explicit
   environment delivery does not establish whose real AWS credentials it names.
4. The process deadline is at most the existing three seconds, or an earlier
   parent deadline. An injected shorter positive timeout is allowed. Stdout is
   bounded at 32 KiB; stderr is discarded and stdin is closed. Existing
   100 ms `WaitDelay` pipe drainage is allowed after process cancellation, so
   three seconds is a process deadline, not a hard whole-call latency claim.
5. Every started direct child is waited before return. A parent cancellation
   returns `unknown` / `aws_probe_cancelled`; an own deadline returns `unknown`
   / `aws_probe_timeout`. Start/nonzero errors return `unknown` /
   `aws_probe_failed` even beside an otherwise admitted JSON response.
   Oversized stdout returns `unknown` / `aws_status_invalid`; no partial output
   may acquire a healthy or observed verdict.
6. Process success alone is insufficient: the same pure parser decides the
   typed response. No raw stdout/stderr/error appears in the evidence or logs.
   Only the exact direct fake-child lifetime is qualified; arbitrary credential
   helper descendants are outside this unit.

## Discriminators and qualification plan

These are frozen future criteria, not executed results:

- Preserve a deliberately unsound private parser variant that always returns
  observed. Run the same pure matrix through it: malformed, empty, missing,
  type/null, duplicate and oversized/invalid-UTF8 negatives must fail while an
  actual synthetic healthy case still passes. This is a semantic instrument
  RED for a new feature, not a defect report about current main.
- Preserve a second unsound private runner variant that ignores
  `ExplicitVerify`. The real fake must start and write its receipt in the
  false-intent control, causing the expected no-launch assertion to fail. The
  matching runner must refuse without touching that receipt. A zero-test or
  missing-symbol compile attempt is INVALID, not RED.
- The matching pure suite covers canonical and single case-alias keys, all
  three decoded duplicate classes, unknown repeated fields, wrong/empty/root
  shapes and exact size/UTF-8 boundaries. Serialize the evidence and assert
  only its two authored fields, never any synthetic identity/secret canary.
- The process matrix uses an exact owned executable fake under a private
  HOME/support/config/TMP tree. It witnesses exact argv and environment, no
  launch for refused intent/unavailable/already-cancelled cases, valid response,
  nonzero plus valid response, malformed and oversized output, and separate
  parent-cancel/deadline arms. A start receipt must exist before cancellation
  or a deadline verdict, and the exact child must be waited and absent after
  return. No command uses a real AWS binary or account.
- Compare private fixture paths/modes/bytes before and after, excluding only
  declared instrument argv/start/PID receipts outside the protected tree. This
  establishes the fake's no-write behavior, not a native credential-cache rule.
- Run only focused normal/race AWS controls, complete affected setupstate
  normal/race, affected vet/build and normal commit hooks before READY. Pin
  source, commands, counters, timeout/signals and exact owned group closure.
  No full repository suite, network/provider/metadata API, account scan, live
  CLI, policy override, native/VM, install, push, restart or spend.

## Remaining limits

No public setup route, JSON scope, CLI flag, automatic/default probe, receipt,
notification, cache or sign-in remedy is added. G9 remains open. These controls
cannot certify actual AWS provenance, downstream service access, account
selection, vendor writes, arbitrary descendants or physical operating-system
behavior. A later collector is a separate criteria-first unit with explicit
`infra.aws` opt-in and no default admission.


## Observed qualification and confidence

On 2026-10-18, the deliberately unsound parser instrument produced 24 failed
nodes and seven healthy passing nodes. The separate private ignored-intent
runner overlay failed the real no-launch test after the exact owned fake
actually started. Both controls compiled, ran named tests, ended naturally and
left their owned process groups absent. These are discriminators for a new
feature, not defects attributed to a previously shipped AWS probe.

The matching AWS suite passed all 48 nodes. The complete affected setupstate
package then passed 219 nodes normally and the same 219 under the race detector,
including all 48 AWS nodes in each run, with no failure or skip. Affected vet
and build passed. Exact argv/environment, closed stdin, nonzero plus valid JSON,
invalid/oversized stdout, cancellation/deadline start receipts, exact direct
child absence and unchanged private fixture trees were exercised. No synthetic
identity/error canary appeared in the saved test output. Unix process fixtures
explicitly skip on Windows; this Mac run is not a Windows-runtime qualification.

All process executions were owned synthetic fakes. The pinned cached Go 1.27.2
SDK, offline module settings, nice15/jobs2, private HOME/support/short TMP and
explicit child umask022 were recorded. No outer test-runner timeout or emergency
cleanup signal was needed; cancellation controls deliberately exercised the
normal direct-child cancellation of `exec.CommandContext`. Criteria, unsound variants, exact commands/pins/results and owned group
receipts survive privately in `/private/var/tmp/cm-aws-foundation-20261018/`.
The original criteria text is retained before this measured addendum.

This qualifies only the internal explicit-admission/minimal-shape foundation.
No public caller, native account/credential validation, real AWS no-write rule,
endpoint authenticity, IAM/Bedrock/billing permission or arbitrary descendant
closure was observed. G9 remains open.
