# Draft Apple Feedback: XCTest AX logging and simulator quarantine crash

Draft only. This report has not been filed, and no private source or logs have
been uploaded.

## Summary

An iOS Simulator app under XCUITest crashed in Apple's logging quarantine
callback during sustained accessibility queries. The injected XCTest support
emitted default-level messages for individual accessibility attribute fetches.
Suppressing app-process system logging only in the UI-test launch environment
removed that volume while the same UI method still passed.

## Environment observed

- Xcode 27.2, build 27B52.
- macOS 27.0.1 on Apple silicon.
- iOS Simulator 18.2, build 22C150; iPhone 16 simulator.
- SwiftUI app with ordinary XCTest accessibility queries and large-text checks.

These observations cover this combination only; physical devices and other
Xcode/runtime versions have not been tested for this failure.

## Evidence and suspected mechanism

Four retained simulator app crash reports share this stack:

```text
_platform_strcmp$VARIANT$Base
runtime_issue_os_log_fault_callback
_os_log_invoke_callback
_os_log_impl_flatten_and_send
_os_log
_os_log_fault_impl
__LIBTRACE_CLIENT_QUARANTINED_DUE_TO_HIGH_LOGGING_VOLUME__
firehose_client_start_quarantine
firehose_buffer_stream_chunk_install
voucher_activity_trace_v_2
```

The stack also reaches XCTest's
`-[XCTElementSnapshotRequest(PlatformImplementation) accessibilitySnapshotOrError:]`.
The immediate crash is in the callback's string comparison; the source of its
invalid argument has not been established. High AX logging volume and this
stack implicate the quarantine boundary, but do not establish Apple's internal
root cause.

The installed simulator XCTest support framework's `_XCTASDefaultLog` uses
subsystem `com.apple.dt.xctest`, category `Default`. Its attribute-fetch path
emits messages including “Got attributes, transferring to dictionary for
return.” and “Fetching AX attributes … for AX element …”. App source auditing
found no equivalent logging loop.

A historical five-minute crash window contained 319,602 app-process records,
including 312,387 XCTest records. Separately, a paired unchanged UI method
produced 94,567 XCTest records before the test-launch workaround and zero
afterward, with the method passing both times. The latter capture still held
1,824 activity records from the exact treated app process, and inspection
confirmed its launch environment contained `OS_ACTIVITY_MODE=disable`.
The historical 312,387 count is not the paired single-method baseline.

## Reproduction status

The reproduced workload is a private SwiftUI app's XCUITest accessibility-size
method, using normal existence, frame, value and interaction queries. A public
standalone minimal reproducer has not been prepared or verified. Existing
crashes are retained separately from the passing comparison; no crash is
claimed to occur on every run.

## Expected behavior

Accessibility queries should not crash the app through a logging-quarantine
callback. Per-attribute diagnostics should be opt-in or rate-limited, and the
quarantine callback should safely handle its inputs.

## Local mitigation and limits

The UI-test target creates its app with
`app.launchEnvironment["OS_ACTIVITY_MODE"] = "disable"`. This is scoped to
test-launched app processes; production app logging is unchanged. XCTest
runner activities, assertions, result bundles and screenshot attachments remain
enabled. App-process unified-log diagnostics are suppressed in those test
launches, so this is a harness mitigation with a diagnostic tradeoff, not a fix
for Apple's callback. A bounded diagnostic can opt out of the helper's override.

The full iPhone UI run passed 42 methods with zero failures and one existing
regular-width sidebar method skipped on the phone. No new or changed crash
report appeared during that run. Six SwiftUI view-update runtime warnings were
retained; passing tests do not resolve those warnings. This first full run still
emitted 69,412 XCTest records because one gesture-test setup replaced the launch
environment after the helper set it. That setup was corrected to merge its
values. Its separate matching cohort passed all 11 methods with zero failures or
skips, zero XCTest records and 408 other app-process records. Inspection of the
running simulator app confirmed the logging environment was delivered, and no
new or changed crash report appeared. The earlier full run is not being
relabelled as a zero-volume run. The regular-width sidebar method remains
unverified on this phone-only destination.
