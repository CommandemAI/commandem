---
status: verified
mission_id: m-92dee051
---

# Exact preferences coordination exception in the CLI refusal witness

## Trigger, evidence and mechanism

The root's actual full Go acceptance run for Mission 753 failed the inherited
`TestWorkerPoolPreferencesCLIRefusalsDoNotWriteSettings/-1` leaf. Its real CLI
returned exit 1 with the capacity refusal, while the fixture tree changed.
Mission 765's production `MutatePreferences` creates the permanent
`settings.toml.lck` before invoking the validation callback. Creation also
changes its existing support directory's mtime. The original e2e snapshot
counts both as a forbidden settings write. Accepted main `58112689` corrected
only the separate Cobra witness; this actual-binary witness still compares
the entire raw tree.

Source inspection confirms the mechanism; this unit must still reproduce the
registered original actual-CLI leaf before claiming the witness repair works.
The inherited full-run negative remains evidence, not a reason to skip that
control. The fresh workbench starts at whole `a726aa4c`. Root owns the Mission
765 reopening, selected task `t-ebd07a2b`/comment and integration. Implementation is only
`test/e2e/worker_pool_preferences_test.go` and this new design. Production
preferences/support/CLI, shared snapshots, existing Cobra tests and race tests
remain unchanged. Mission 753's candidate stays frozen.

## Criteria written before source or controls

At preregistration, no test, compiler, control, build, hook, commit or land
had run for this unit. Only source authoring and independent read-only review
were permitted until the root assigned the serialized short Go window.

| Criterion | Required healthy result | Discriminating refusal/control |
| --- | --- | --- |
| W1 Original cause | The original registered `-1` leaf executes the actual TestMain-built binary, exits 1 with empty stdout and the expected refusal, and fails only the raw tree assertion | Retain the unchanged source/log/exit; compile failure, provider call, unexpected CLI outcome or missing lock creation is INVALID rather than qualifying RED |
| W2 Narrow coordination allowance | A genuine refused preference mutation may introduce only the exact support/settings.toml.lck empty regular sentinel and its containing directory mtime; normalized witness reports no settings change | Raw snapshots must first prove the expected new sentinel and directory event were actually delivered; an unrelated .lck file must remain visible and fail equality |
| W3 Protected settings and inventory | Unchanged settings and unrelated regular files retain bytes, mode, mtime and presence; directory modes/inventory and all other directory mtimes remain observed | Delivered settings byte/mode/mtime mutation, deletion, new unexpected ordinary file, unrelated .lck creation and an unrelated-directory mtime change each make the normalized witness differ |
| W4 Witness discrimination | Known equal snapshots pass; only the named coordination exception passes after actual filesystem changes | A malformed/nonempty lock-named artifact is not hidden; negative controls run through the same snapshot helper used by existing refusal assertions |
| W5 No dispatch and diagnostics | Actual refusal children never invoke the available provider/service/tool scripts; diagnostics report fixed categories/booleans without file bodies or raw output | Invoke only the available synthetic provider script and prove its existing sentinel records dispatch and the filesystem witness observes it |
| W6 Restored acceptance | Restored registered leaf, all existing worker-pool CLI methods and new witness controls pass with exact source pins | Retain every failed/invalid run; stop on an unexpected failure, never broaden exclusions or alter production; full integration/hooks/immediate land remain root-owned |

Before any execution, retain the original test source privately with its
SHA256. The first authorized command restores that original and selects only
the registered `-1` leaf. After a qualifying actual RED, restore the new
reviewed source byte-exact, run the narrow witness controls and the complete
worker-pool CLI tests. No duplicate preference concurrency study is required.

## Change and exact observation boundary

A new refusal-only snapshot helper builds on the unchanged full fixture tree.
It omits only `filepath.Join(f.support, "settings.toml.lck")`, expressed relative
to that fixture's own home, and only when it is an empty regular file. A
symlink, directory or nonempty file at that name remains an observed entry.
It normalizes mtime only for the existing containing support directory,
retaining that directory's mode and inventory. Nested creation does not change
the home directory's mtime, so that ancestor remains fully observed. No suffix
filter, recursive exclusion or blanket directory-mtime normalization is used.

Only the invalid-value and future-schema refusal snapshots use the helper.
Dry-run, JSON, set/clear, environment/startup and existing generic witness
checks keep their original observers. The regular-file exception applies to
the coordination sentinel itself; every other regular file, including every
other `.lck` path, preserves byte/mode/mtime/inventory checks. Permission and
identity enforcement remain production responsibilities, not a new test policy.

Synthetic controls change one real fixture path/attribute at a time and compare
the same normalized observations. No file contents or raw diagnostics are
printed by new failure paths. The provider script is already available on the
exact tested PATH and writes only its private fixture sentinel; no vendor,
model request, runner, app/native action, install, push or owner-data access.

## Actual verdict

The initial source-only verdict was NOT RUN. The measured closeout below
supersedes that status without discarding the original negative or the
independent review limits.

Independent source review found no implementation-boundary blocker, but caught
a calibration weakness in the wrong-directory lock control: its project
directory clock could independently make the snapshots differ even if a broad
filename filter hid the lock entry. Before any compiled run, that control was
changed to restore its parent clock, matching the existing provider-sentinel
control's isolation. The settings-byte control likewise holds mode/size/mtime
equal. These are source-qualified discriminators, not executed verdicts.

## Same-child cause observation supplement (criteria before execution)

Independent review of the first original RED correctly limits its testimony:
the exact refusal and raw-tree inequality are observed, while no raw original
child tree was retained. The new positive witness directly observes the lock
and clock event in a separate actual child. To bind the cause to the original
RED itself, a private temporary copy of the original test will add observation
only, preserving its original raw-equality assertion. The same `-1` child must
prove the lock was initially absent, then an exact empty regular sentinel was
created and only its containing directory clock changed. Removing only that
entry and restoring only that directory clock from the captured raw maps must
leave all other entries equal. Fixed booleans are sufficient; no bodies or paths
are logged. The unchanged raw-equality assertion must still fail afterward.
A calibration failure is INVALID, not the desired RED. Restore the final
candidate byte-exact before shipping; retain both the unmodified original RED
and the supplemental same-child observation. No production change or broader
snapshot exception is authorized by this supplemental measurement.

## Measured closeout

Final test bytes are `ea70ba4cb48b6133d5e9382ba4d915cc09ec1e8c1b34296d47305d3937017078`.
The workbench adopted whole accepted `0bff76f8`, including `7a587c54`'s
upstream test-settings write guard. This unit changes no production preferences,
CLI, shared snapshot, Cobra or preference-race implementation/test bytes.
All children used a private HOME/support root, cached Go 1.27.2 pinned for both
the parent and nested PATH, two jobs and priority nice 15.

| Criterion | Actual verdict and evidence |
| --- | --- |
| W1 | PASS. Exact unchanged original `ad6a239f` registered `-1` ran the actual binary and naturally failed at its original raw-tree assertion (exit 1, 16.306 s); refusal exit 1, empty stdout and fixed diagnostic matched. The private observation-only supplement `dbd55b83` then naturally failed at the same unchanged assertion (17.882 s). Its same-child four booleans were all true: lock initially absent, exact empty regular lock created, containing clock changed, every other raw entry equal after only those two observations were removed. No calibration failure occurred. |
| W2 | PASS. The genuine lock-creation witness observed the raw sentinel and containing-directory clock change, then the normalized comparison passed. No settings write was hidden. |
| W3 | PASS. Twelve delivered byte/mode/mtime/presence and unrelated-file/directory mutations remained detectable; the byte control held mode/size/mtime equal and the unrelated lock control restored its directory clock. |
| W4 | PASS. Nonempty, symlink and directory artifacts at the lock name remained visible; equal and exactly permitted snapshots passed. |
| W5 | PASS. The available synthetic provider tripwire was calibrated and detected through the same witness, with its directory clock held equal. New diagnostics retain fixed categories/booleans. No real provider was used. |
| W6 | PASS. Three witness methods passed (14 leaves, 6.351 s), then the complete 10-method worker-pool CLI family passed (39 leaves, 3.572 s), zero failures/skips. Complete unfiltered `cmd/commandem` and `test/e2e` passed (4611 test-node passes, six existing skips, zero failures; 130.774 s). `go vet ./...` and `go build ./...` both exited 0. |

The initial original RED alone did not retain its same-child lock artifact;
that attribution was initially inference. The separately preregistered
observation supplement closes that precise evidence gap. It preserves the
original raw assertion and does not use the repaired snapshot helper. The
final candidate was restored byte-exact afterward, so the complete acceptance
run applies to the identical shipping test bytes. All these children ended
naturally and were waited/reaped; no deadline or signal was exercised. Private
logs, source backups and SHA256 receipts are retained. A hypothetical timeout
path in the first prepared runner was not exercised or certified.

Normal mandatory hook and immediate workbench-land receipts are reported on
the scoped Commandem board. This is a bounded witness repair, not a new
preferences concurrency study or permission to normalize other filesystem
changes. The exact sentinel and containing clock remain the only exception.
