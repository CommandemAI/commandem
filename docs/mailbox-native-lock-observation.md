# Native mailbox lock observations

Mission: `m-9ed06925`. This unit instruments the existing native named-mailbox lock. It does not repair contention or identify the historical busy-report holder.

## Trigger and baseline

The CLI and app share a named-mailbox lock, but neither producer originally recorded its own wait and hold duration. A private unchanged-source native baseline called the actual `NamedAnnounceStore.pruneHistory`, with 513 terminal records and one pending record. Both disabled and enabled trace arms passed their storage assertions: the oldest terminal was pruned, 512 remained, and the pending payload stayed byte-exact. The enabled arm failed the prewritten observation criterion specifically with `MAILBOX_LOCK_OBSERVATION_MISSING`. This is a missing-instrument conviction, not a reproduced owner-contention failure.

The baseline used fresh processes, separate regular stdout/stderr files, a frozen workbench and the canonical Swift FIFO. Both native processes exited naturally with their original process groups absent. The independent grade and raw evidence live under orchestration `evidence/codex-mailbox-lock-timing-20261029/native-baseline-run-r1`.

## Observation contract

Only the literal environment value `COMMANDEM_TRACE_MAILBOX_LOCKS=1` enables output. The default remains unobserved. At most 256 attempted schema-1 records per process are emitted as `commandem-mailbox-lock: ` JSON lines on stderr. Fields contain only closed operation/outcome categories, self PID, durations and UTC timestamps. They exclude paths, names, recipients, project/session/account identities, note bodies and raw errors.

The native operations are `prune_history`, `claim_named`, `finish_expired` and `finish_delivered`. Admission remains exactly one nonblocking flock attempt, with the existing safety predicates and thrown refusals. Native contention reports `busy`; it does not borrow the CLI's bounded-retry policy. Storage, claim/terminal semantics and dispatch are unchanged.

Wait ends after successful acquisition. Hold ends after successful unlock returns; failed unlock reports only the lower bound measured before that attempt. Close is attempted in either case. For an acquired lock, the record distinguishes unlock and close failures: failed unlock has no `released_at`, while successful unlock retains that timestamp even when close reports an error. A close-error row does not certify that the descriptor was closed. Before acquisition succeeds, native refusal rows retain `release=not_acquired`; they do not distinguish a failed close attempt from a successful one or certify descriptor closure. This differs from the Go diagnostic's close-error reporting. Encoding and one best-effort stderr write occur after the relevant unlock/close attempts. Diagnostic output may add caller latency after that boundary and is not exhaustive.

The normal app already ignores SIGPIPE during `CommandemApp.init` before starting its announce watcher. This unit does not change process-global signal policy. The native stderr sink's broken-pipe safety is scoped to that initialized app context; arbitrary pre-init or external executable contexts are not qualified by the Go sink's separate closed-pipe result. No owner defaults or mailbox was sampled.

## Qualification

All 12 focused observation methods passed. A subsequent SwiftPM trace-enabled baseline method passed its storage assertions but forwarded its valid observation into captured stdout; the strict stderr classifier refused that attempt, and its outer exit 2 remains unaccepted. Without rebuilding or changing runtime source, two direct XCTest fresh-process arms then passed: tracing disabled emitted no observation; tracing enabled emitted exactly one valid native prune observation on stderr. Combined acceptance covers 14 accepted method executions and 13 unique methods. All 43 existing affected methods subsequently passed, with no failures or skips and tracing disabled. The direct-test artifact's 83 files and the 1,602 source/support inputs were pinned. No pre/post executable hash existed for the earlier SwiftPM matching run, so historical binary identity is not retrospectively claimed.

The first Release preflight stopped in external Python test discovery/error formatting before compilation. The corrected external selector passed the same five existing structural parser controls and refused a missing method. The ordinary Release build then exited zero in 311.718 seconds; the existing Make artifact gate exited zero and verified the current Debug positive witness plus ARM64 Release reserved-namespace and defined-symbol absence. Its wrapper still refused the run because Make printed a Go toolchain download notice to stderr. That original empty-stderr criterion remains failed, with outer exit 2 retained. Independent review and a separate post-failure admission accepted these existing completed receipts for local commit preparation, requiring the byte-exact sole Go notice and all original source, artifact, process and JSON checks. No build or checker was replayed, and no failed packet was relabelled passed. The artifact gate is a bounded namespace check, not full Release runtime proof or a newly compiled leak mutant.

These qualifications use the native source cohort based on `6a77c4c6`; fresh-main integration needs its own current-tree validation. Per-call syscall controls qualify the real wrapper's classification and lifecycle behavior, not an observed production kernel failure. The private 513-terminal-record prune held its lock for about 3.8 seconds, demonstrating a possible long native hold without attributing the historical owner failure or separating CPU and I/O cost. No owner mailbox/defaults invariance, App signing, installation, launch or delivery is claimed. Raw receipts, independent grades and retained negatives are under orchestration `evidence/codex-mailbox-lock-timing-20261029`.

A later contention fix requires actual, deliberately enabled observations and its own causal controls. No reliability improvement is claimed here.

## Current component checkpoint (2026-10-30)

The clean rebased cohort `fd90e5bb` completed a current unfiltered inventory of
5,367 methods: 5,231 PASS, 134 explicit SKIP and two failed methods. Every one
of the 65 required methods passed, including all nine separately repaired
privacy/sentinel tests. Each actual skip matched its unchanged source/reason
anchor and remains SKIP. The two residuals are
`DocMemoCallSiteGuardTests/testEveryDocMemoCallSiteCarriesAGenerationTermAndIsAccountedFor`
(the coordinator-convicted product regression: `2cb` removed the memoized
Campaigns document, reducing the intended four sites to three) and
`WebsiteMediaPrivacyCanaryTests/testInjectedCanaryOverRealFixtureIsCaught`
(required full-sentinel OCR witness absent, followed by cleanup
InvalidTransition). One isolated canary run reproduced the exposure failure;
its rendering/OCR cause remains unknown.

A separate current genuine Swift-building hook discriminator completed one
RUN/PASS without SKIP. The coordinator's explicit component-only acceptance
admits mailbox Release work with those exact residuals; the original full
remains failed and neither residual is repaired or generally waived. Receipts
are under `evidence/codex-mailbox-lock-timing-20261029/`: the current negative
review is `fresh-native-full-coverage-run-r2/CURRENT_FULL_NEGATIVE_REVIEW.json`,
the discriminator grade is `component-discriminator-r1/INDEPENDENT_ACTUAL_GRADE.json`,
and scoped acceptance is `component-acceptance-r1/ACCEPTANCE.json`.

Current ordinary Release, the same five structural controls and existing
Debug-positive/ARM64 Release-absence gate qualified at
`evidence/codex-mailbox-lock-timing-20261029/native-current-release-run-r5/RELEASE_RESULT.json` (SHA-256 `513cfe729fed5a8ad9371019a77c603b835b950b8640e22a67828d9c987acbb6`), independently
reviewed at `evidence/codex-mailbox-lock-timing-20261029/native-current-release-run-r5/INDEPENDENT_ACTUAL_GRADE.json` (SHA-256 `398f9210dac8af500ebde72ba9659d56c8515ebaa0f2c7ea74f2c8318b8d291c`).
This is Release qualification only: no current full-suite PASS, installed
delivery, owner-state invariance or historical contention cause is claimed.
All earlier compile/checker/transport, immediate-group, stderr-notice and
signal-context limitations above remain in force.
