---
mission_id: m-065a6f45
---

# Mission 751: truthful agent-history JSON apply

This bounded unit implements Task `t-40c3faa6`. It does not implement the
portable archive, external rules, account migration, history UI, or provider
runtime described in the parent portability design.

## Trigger and hypothesis

The accepted portability plan identifies `commandem import --apply --json`
as an existing truthfulness gap. Inspection at base `c35a4fbe` finds that JSON
output returns before the registration loop and sets `applied` directly from
the flag. Actual behavioral evidence is required before changing production.

The shared registry writer names entries by `Slug(Name)` and overwrites an
existing destination. Moving JSON output past the loop would also deliver that
existing text-mode behavior to JSON callers. Admission must therefore check
existing and within-batch destination collisions before registration; the
shared writer remains outside this unit's scope.

## Criteria written before baseline

These criteria were written before any baseline execution or production edit.
All fixtures use newly created temporary homes, explicit synthetic provider
roots and an explicit temporary Commandem support directory. They contain
only invented cwd/session records, no real account state or transcripts.

| ID | Required verdict and falsifier |
| --- | --- |
| J1 | On base source, a real CLI `import --apply --json` discovers the synthetic cwd and emits `applied: true`, but the expected registry entry is absent. The expected-registry-write regression must fail for that reason; missing discovery or a build failure does not qualify. |
| J2 | Healthy base text apply registers the same kind of candidate, and base JSON/text previews discover it while creating no registry entry. A control that cannot discover its fixture invalidates the design. |
| J3 | Treatment JSON and text apply both register the synthetic candidates as observe-only entries (no checks, processes, run/deploy commands or in-project manifest writes), preserving the existing `{candidates, applied}` success shape. The JSON candidate retains merged source-agent counts. |
| J4 | Treatment JSON and text previews leave the registry absent or byte-identical; a repeated apply returns no candidates and preserves every existing registry byte. Any duplicate or rewritten existing entry fails. |
| J5 | An actual per-item registration failure yields nonzero exit and a contextual stderr error; JSON stdout remains empty. If other candidates were registered, stderr states the partial count and that no rollback occurred. A zero exit or a blanket applied-success claim fails. |
| J6 | On isolated base text apply, an existing entry with the same basename but a different cwd can be overwritten; preserve this as a discriminating old-source collision result. Treatment refuses existing basename collisions, existing slug aliases, and intra-batch slug collisions before writing anything, including an unrelated safe candidate. An occupied exact target (including invalid TOML, a drifted filename, directory or dangling symlink), an unexpected target-stat error or an empty slug also refuses. Existing/unrelated bytes must survive. |
| J7 | Failure to load the existing registry refuses import before writes. Ignoring a load error and proceeding fails. This is a caller admission check, not a shared registry-store rewrite. |
| J8 | Synthetic project files and provider source files are byte-identical after preview/apply. The selected fixture pins fake provider/app launch commands and asserts no launch marker; a direct harmless fake-child control must produce a marker so this detector discriminates. This covers the selected PATH/override commands and filesystem boundary, not a universal process or credential-read guarantee. |
| J9 | Delivery evidence names the executed real CLI command and source revision, confirms discovery and registration read-back from the explicit temporary registry, and records pass/fail for each criterion. Source inspection or an exit code alone is insufficient. |

The full project gates, commit, landing, installation and roadmap mutation
remain with the coordinating parent. Only bounded focused local controls may
run in this lane after coordination. No provider call, real account lookup,
app installation, app restart or public write is part of these controls.

## Intended mechanism and result contract

Discovery, filtering, admission and registration run independently of the
output format. JSON/text selection follows the shared registration loop.
Successful and preview JSON retain `candidates` as an array and `applied` as a
boolean; `applied: true` is emitted only after every candidate registration
succeeds (an empty idempotent apply is successful). Any registration error
returns a failure with clean JSON stdout and contextual stderr. A partial
batch remains on disk and must say how many entries succeeded and failed;
there is no transaction or automatic rollback.

Preflight uses the loaded registry and all candidate destination slugs. It
also examines each exact target with `Lstat`, because registry loading skips
invalid TOMLs and existing filenames can differ from a loaded entry's name.
The write-failure control occupies only a later item's `.toml.tmp` with a
directory: its final target remains free, so admission succeeds and the actual
shared writer fails after a higher-session-count candidate succeeds.
Preflight does not establish atomic exclusion against another process calling the
shared writer after admission. That concurrency limitation is explicit and
unchanged registry locking is not claimed.

## Evidence and verdicts

The source baseline is `c35a4fbedbaddf7fff60b7b98091e76144c95652`; its
`cmd/commandem/import.go` SHA-256 is
`d9ef8a5ea95619903a2bda04843bef22ec8a0d68cdfa709b8186951842f6dd06`.
Criteria and both baseline test files existed before production edits.

The first focused real-CLI run used `go test ./test/e2e -count=1 -v` with
an exact filter for `TestImportJSONApplyRegistersAndRepeats`,
`TestImportPreviewAndTextApply`, `TestImportLaunchDetectorControl`, and
`TestImportRefusesExistingBasenameCollision`. Its retained
`baseline-e2e.log` ended at exit 1 in 8.054 s:

- JSON apply decoded one correct synthetic cwd and `applied: true`, then
  independently opening `projects/json-demo.toml` failed because it did not
  exist. This is the required actual old-source RED, not a source inference.
- JSON/text previews and text apply/reapply passed. The direct harmless fake
  child created the expected marker and passed the detector calibration.
- Old text apply admitted the same basename from a different cwd, returned
  success, overwrote the original registry bytes and registered the unrelated
  safe candidate. The preservation assertion correctly went RED.

The first run used the already-authorized short control permission, before
the coordinating parent's `GOMAXPROCS=2`, `-p 2`, `nice -n 15` resource caps
arrived. Every subsequent run used those caps serially. Test declaration
order ran the JSON RED before healthy/calibration cases in the same baseline
run; all controls completed on unchanged production before treatment. A
redundant healthy-only run had already started when the parent instructed
against repeats; `baseline-healthy-ordered.log` passed in 1.353 s. It is
retained as redundant evidence, not a claim of ideal temporal ordering.

The previously unrun in-process three-provider control then returned a
3-session candidate with sorted Claude/Codex/Gemini provenance and
`applied: true`, but `registry.Load()` read zero entries. The qualifying
`baseline-unit.log` ended RED in 0.035 s.

Baseline real-CLI children had fixture-owned HOME, registry and all provider
roots, a fake-only PATH and no inherited provider keys. They inherited the
workbench cwd, and ordinary CLI startup called `support.LoadDotenv`; the new
HOME/support directories contained no trusted owner configuration. Treatment
fixtures additionally use a fixture-owned cwd and `COMMANDEM_NO_DOTENV=1`.
Neither baseline nor the selected-command marker asserts universal absence
of credential reads or arbitrary absolute-path subprocesses.

The production treatment keeps success JSON exactly `{candidates, applied}`,
including non-null empty arrays, and selects text/JSON output after shared
registration. Apply admission protects loaded name slugs and every exact
target, then prevents within-batch slug aliases. Registry-load errors fail
closed. An actual writer error gives clean stdout, exit 1, per-item context,
successful/failed counts and an explicit no-rollback statement. Preview still
returns the discovered plan without collision admission or writes; collision
admission belongs to requested apply.

The first treatment unit passed in 0.043 s. The first expanded real-CLI run
(`treatment-e2e.log`, 10.191 s, exit 1) passed every registration, collision,
occupied-target, writer-failure/retry, load-failure and empty-slug case. Its
new 255-character filename fault fixture failed to deliver the intended
`Lstat` error: an absent parent resolved to `ENOENT` first. The writer later
failed with a filename-limit error after one success and truthfully reported
`registered 1 of 2 project(s); 1 failed` with no rollback. This failed fixture
design is retained; it prompted a test correction, not a production guess.

The corrected fixture creates only its owned empty registry parent and logs
an independently observed unexpected `Lstat` filename-limit error before the
CLI. The corrected focused real-CLI run passed all 9 named groups / 18 leaf
scenarios and 37 CLI invocations in 5.328 s (`treatment-e2e-final.log`). All
were serial, local and synthetic. The unit and e2e build the relevant code;
the coordinating parent still owns full-project acceptance and integration.

Before final handoff, review found that J8's direct source-byte checks covered
JSON apply and writer failures, but the preview/text-success test checked only
registry bytes and the launch marker. This coverage gap was reported. The
affected tests gained before/after filesystem snapshots for preview/text apply
and for the merged unit's project plus all three provider roots. Only those
two affected checks ran again: the unit passed in 0.051 s and the real-CLI
preview/text test passed its six invocations in 1.880 s. Their retained logs
are `treatment-unit-source-preservation.log` and
`treatment-preview-text-source-preservation.log`. Production stayed byte-exact
through both the fixture-design correction and the coverage completion.

| ID | Verdict | Delivered evidence |
| --- | --- | --- |
| J1 | PASS | Old CLI decoded the fixture and claimed apply; independent registry target read failed. |
| J2 | PASS | Old previews wrote no registry; old text apply registered and repeated without rewriting. Marker calibration observed a real fake child. |
| J3 | PASS | New unit merges 3 sessions / 3 agents, preserves sorted provenance, reads an observe-only config and checks absence of an in-project manifest. Real JSON/text apply independently decodes actual registry TOML. |
| J4 | PASS | Non-apply previews leave the registry absent; empty previews and repeated JSON/text apply preserve registry bytes. |
| J5 | PASS | Four JSON/text x partial/all-failure cases deliver a real `.toml.tmp` directory write fault, exit 1 with clean stdout and correct counts/no rollback, then retry only the failed candidate while preserving earlier success bytes. |
| J6 | PASS | Old actual overwrite goes RED; treatment basename, loaded-name/filename aliases, batch aliases and invalid/drifted/directory/dangling exact targets refuse before an unrelated safe candidate writes. Empty slug and delivered unexpected stat error refuse. |
| J7 | PASS | A fixture-owned registry-path file makes actual load fail in both preview/apply and JSON/text modes; bytes survive and stdout stays empty. |
| J8 | PASS within the stated fixture boundary | JSON/text previews, successful JSON/text apply and failed apply assert project/Claude source bytes. Retry checks earlier registry bytes and the launch marker, not project/provider bytes again. The merged unit snapshots all three provider roots; every selected real import checks the pinned launch marker and the real-child control proves it can detect a launch. |
| J9 | PASS | Verb/flags and fixture boundaries are logged; registry reads are independent of reported output; source hashes and the qualified failing runs are retained. |

The final scoped controls are reproducible with these filters:

```sh
GOMAXPROCS=2 nice -n 15 go test -p 2 ./cmd/commandem -run '^TestImportJSONApplyMergedObserveOnly$' -count=1 -v
GOMAXPROCS=2 nice -n 15 go test -p 2 ./test/e2e -run '^TestImport(JSONApplyRegistersAndRepeats|PreviewAndTextApply|LaunchDetectorControl|RefusesExistingBasenameCollision|RefusesSlugCollisions|RefusesOccupiedTargets|RegistrationFailureIsTruthful|RegistryReadFailureRefuses|InvalidDestinationRefusesBeforeWrites)$' -count=1 -v
GOMAXPROCS=2 nice -n 15 go test -p 2 ./test/e2e -run '^TestImportPreviewAndTextApply$' -count=1 -v
```

Frozen production/test SHA-256 identities:

| File | SHA-256 |
| --- | --- |
| `cmd/commandem/import.go` | `ed311e8796ff83e67b787ec45e1de9269e07ce686d62dcc04d686d1300e310e8` |
| `cmd/commandem/import_test.go` | `81335f6c95ca5f72bdcf278af76c9a8660f084d09cb43761407c9f6ad5b1111f` |
| `test/e2e/import_json_test.go` | `e8c358f01fc28d1ea5185655de2a012b65012057bb078c5b24cb7caf802e8ddc` |

Raw receipts remain private under the owned temporary evidence directory.
Their identities let the coordinator verify the retained chronology without
committing runtime paths or raw fixture output:

| Receipt | SHA-256 |
| --- | --- |
| `baseline-e2e.log` | `801acd32f490823c8bef44d4f11bc35f481caa160baf6af839aa4a952dee4f06` |
| `baseline-healthy-ordered.log` | `b2918d39d51a82621ccee80d5748df56f37aa975da255d529186641aa1b2dc8d` |
| `baseline-unit.log` | `2ea6352f3184c2d9ca598f6dca77f795eb3f9dac5086fd71f22f41993141287e` |
| `treatment-unit.log` | `d7294a649bc1bc207da365aca5c5a8470f2122b95d8089b298403b4249a9a388` |
| `treatment-e2e.log` | `a4cabef71d078b7689dcc2c11c8ee31db97f3bd7874f9f6cb72fe8bb00cb4e4e` |
| `treatment-e2e-final.log` | `25135b3010df9983f7dee6da92163f23296ec93650c51e69c84d410e2946c06b` |
| `treatment-unit-source-preservation.log` | `42ace72452ece75deca86e296ad579316ada9067aafc1b3ce8f8367ae9899ad1` |
| `treatment-preview-text-source-preservation.log` | `cc5f0ace1b75870a2f7eeb9bec92156be30b7f4d824fa1f07be7e25ffcfbdc6f` |

## Confidence and remaining boundaries

The early JSON return is a proven mechanism: the regression fails on base
source for the required absent registry write, and the same real boundary
passes after moving registration ahead of formatting. Basename overwrite is
also reproduced, with adversarial admission cases passing on treatment.
Partial failure is measured through the actual atomic writer, not an injected
return value. These are local synthetic results, not installed-app, real
account, provider or portable-archive acceptance.

Admission is a registry snapshot and target check. Another writer can change
it before `Register`; this unit introduces no multi-writer lock, transaction
or rollback. An absent parent can also hide a filename-limit stat error until
the writer runs; that later error is reported truthfully and can leave earlier
successful entries. The unexpected-stat criterion covers a delivered stat
error, not a universal filesystem filename-limit admission claim.

Discovery errors and invalid unrelated registry files retain their existing
best-effort reader behavior. This unit changes neither source-reader fidelity
nor shared registry semantics. Tests deliberately skip when their temporary
project path lies beneath `/tmp` or `/private/tmp`, because existing discovery
excludes those paths; the local macOS runs did not skip. Full Go/Swift gates,
normal commit, landing, roadmap recording and any later installation remain
separate coordinator-owned acceptance steps.

## Coordinator acceptance

The final production and test hashes above were unchanged through the
following local coordinator checks. All ran serially with `GOMAXPROCS=2`,
`-p 2` / `GOFLAGS=-p=2`, and `nice -n 15` after the current competing build
phase's actual closure.

| Check | Actual result | Raw log SHA-256 |
| --- | --- | --- |
| Complete unfiltered `go test -count=1 -p 2 ./cmd/commandem` | Exit 0; package-reported 67.024 s | `103b4230b5764b38360eb1fe4e554eba395ea3ace9b0f560169495eed7c0e54b` |
| Complete unfiltered `go test -count=1 -p 2 ./test/e2e` | Exit 0; package-reported 95.449 s | `69baa7e0fdc3ffc7e586338e7118fde23332808f0eeaa10097835a4bf7d780a2` |
| Focused merged-provider import race test | Exit 0; package-reported 1.086 s | `3637af5875282271c9387fa48e0d13f0d49bc931d5e2fea25e59b815d37823b6` |
| Repository `go vet ./...` | Exit 0; empty output | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |
| Repository `go build ./...` | Exit 0; empty output | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |

These package-level logs do not expose individual full-suite test or skip
counts; none are inferred. The full repository test suite `go test ./...`
was not separately run. The complete CLI/e2e suites and repository vet/build
are the acceptance boundary for this CLI-only change; the race result is
not a concurrent-writer or multi-file transaction certificate. No Swift
source changed and no native Swift sample is required by this unit.

The existing shared registry writer, workspace importer, master portability
plan, provider adapters and gallery source bindings remain unchanged.

Source commit `b85889d1` passed the normal fmt, repository vet, module tidy,
secret, roadmap and workbench hooks. The gesture/Swift hooks skipped because
no relevant source changed. Its post-commit action was explicitly DRYRUN
(`go_changed=1`, `swift_changed=0`); it did not install or restart anything.
Immediate normal workbench land returned exit 0, with no conflicts and branch
divergence back to zero. The tested production/unit/e2e bytes were preserved.

Only Task `t-40c3faa6` closes in the same-session acceptance record. Mission
751 stays current and the other portable-import foundation tasks remain
pending. Installation, app restart, push, real-history import and paid
provider work are not included.
