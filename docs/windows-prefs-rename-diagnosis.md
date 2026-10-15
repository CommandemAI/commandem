# Windows stale-snapshot control: native diagnosis

## Trigger and evidence

Phase A reported intermittent `Access is denied` while the stale-snapshot
negative control replaced settings on Windows. The fixture deliberately calls
unlocked `LoadPreferences` followed by serialized `SavePreferences` from 20
workers. Its intended assertion detects lost updates, not filesystem errors.

On Windows 11 ARM64, a focused native support test binary reproduced failures
in 18/20 original runs, then 13/20 independent matching baseline runs. Every
failure was a settings rename refusal. The locked `MutatePreferences` positive
control passed 20/20 in both samples. No full Go suite was run.

## Mechanism and refuted prediction

The fixture allows its own outer readers to overlap destination replacement.
An actual `os.Open(SettingsPath())` handle held across real `SavePreferences`
deterministically caused Windows errno 5 (`ERROR_ACCESS_DENIED`). The original
destination remained unchanged and the valid candidate `.tmp` remained. Closing
that exact owned handle allowed the same intended save to succeed. With no
reader, the save succeeded.

The initial prediction that adding `FILE_SHARE_DELETE` would allow replacement
was **refuted**: a separately opened delete-sharing reader also caused errno 5.
This negative result remains in the private preregistration and native logs.
The revised diagnostic repeated both held-target cases, close-then-save, and
the no-reader control 20 times successfully, before testing the fixture change.

This matches classic replacement semantics, rather than proving antivirus
involvement. Microsoft's [FileRenameInformation target-open rule](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-fsa/87f86c9b-6c2a-4803-84b7-131a74a434fa)
rejects an outstanding target open. Its separate
[`FILE_RENAME_POSIX_SEMANTICS` flag](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/ntifs/ns-ntifs-_file_rename_information)
explicitly permits replacement with existing handles. Merely allowing delete
sharing is not equivalent to those replacement semantics.

## Change and measured effect

The stale-snapshot fixture now waits for all 20 outer loads to finish before
releasing any saves. It still uses the real writer and checks that updates are
lost. Every worker consequently starts from the same stale snapshot, and every
outer read handle has closed before the first replacement. Errors also signal
the barrier so a failed load cannot deadlock the test.

Matching native results after this test-only change:

| Control | Result |
| --- | --- |
| Stale-snapshot negative control | 20/20 pass; each detects 19/20 lost updates |
| Locked mutation positive control, unchanged | 20/20 pass |
| Held-reader diagnostic | 20/20 parent cases pass, all three arms exercised |
| Matching Darwin stale/locked controls | 20 repetitions each pass |

No sleeps, retries, skipped failures, or production writer changes were added.
The ARM64 test binary was cross-compiled from the actual support package and
executed natively on the VM. Each run isolated HOME, USERPROFILE, LOCALAPPDATA,
APPDATA, support overrides, and temporary paths; the diagnostic also asserted
its resolved settings path. No real settings or provider was accessed.

## Confidence and remaining limit

The owned open-target mechanism is proven by the controlled native contrast.
Its attribution to the original scheduling-dependent flake is supported by the
fixture's source, matching refusal, and barrier treatment. No trace identifies
a conflicting handle in each historical failure, so a particular foreign
process or antivirus cause remains unknown.

Production concurrent-reader replacement remains unsupported by the current
classic rename path. This fixture correction does not repair it. A production
change needs a separate contract and failure-preservation controls; broad
retry, delete-then-rename, share-mode-only, or API substitutions were not
qualified here.

Private receipts and the pre-execution criteria are under
`orchestration/evidence/codex-windows-rename-20261015/` in the support directory.

## Current-main requalification

A fresh count-20 baseline on the current support sources produced nine passes,
eight rename-denied failures and three outer-load/open sharing failures. The
initial expectation that every failing iteration would fail at rename was
false. Only the eight rename failures count as operation-matched fresh RED;
the three read failures remain additional observed filesystem conflicts, with
no trace attributing their handles to a particular owner or antivirus.

All 20 diagnostic parents passed (80 nodes): both held-reader arms returned
errno 5 on each iteration; the no-reader arm and the unchanged locked mutation
control each passed 20/20. The baseline source was frozen at `d0cadeb6` plus
the owned-reader diagnostic, then adopted whole main `d7171583` before treatment.
Those main changes contain no support, file-lock, TOML editor or module delta.
The actual compiler is Go 1.27.1 on Darwin ARM64, targeting Windows ARM64; the
compiled binary executes natively on the VM. These are not native Windows
compilation claims. Full raw baseline outcomes, including the failed
failure-classification criterion, remain in support
`orchestration/evidence/codex-windows-rename-resume-20261015/`.

The matching treatment run passed all **120 native nodes**: 20 diagnostic
parents with their three arms (80 nodes), 20 stale-snapshot parents and 20
unchanged mutation parents. Every stale iteration still witnessed **19/20
lost updates**. The two matching Darwin controls passed 40 parent iterations,
again with all 20 stale iterations witnessing 19 lost updates. There were no
failures or skips. All 27 runtime source pins remained unchanged through each
phase; final native process census was zero. The only support source change
between baseline and treatment is the planned test barrier.

This GREEN does not turn the baseline's failure-classification criterion into
a pass, identify the holder behind each original failure, or qualify a
production rename/retry change.
