---
mission_id: m-5afd29d2
---

# SWE-bench Codex scoring audit

## Trigger and observed evidence

The owner requested independent scoring on 2026-10-03 after execution wrote
349 terminal records: 346 observed completion claims and three privacy-gate
infrastructure failures. No independent score was available at that handoff.
An unattended scoring process had subsequently been started from `eff6d08f`.
The audit found, among its first 80 checkpoints, 33 nearly empty diagnostic
tails and five exits of 2 or 4 still labelled `scored`, `tests_passed=false`.
One exit 4 explicitly reported a missing Astropy test file.

Mechanisms convicted by source and records:

- The old scorer concatenated stdout and stderr, then selected the last test
  marker. The stderr marker discarded the stdout test results.
- It treated every nonzero exit as a test failure, including collection,
  missing-file and environment failures, without named-test evidence.
- The upstream evaluation template skips the mutation when `git apply` fails.
  Writing the patch file fixes one missing-file cause but does not itself prove
  that the mutation applied successfully.
- Published instance images do not necessarily start at the frozen sample's
  revision. A live Django image reported `f7d3e402...`, while the sample requires
  `69918801...`; the required commit exists in the image's history.

The old scoring process and its two Docker clients were stopped. Its one
disposable SymPy test container was removed; it can be recreated from the
image. All 89 existing checkpoints, the plan, samples and execution results
were retained. No agent was relaunched, no privacy gate was bypassed, and no
application/CLI was installed. The old scores are provisional diagnostics,
not a valid false-completion rate.

## Corrected instrument

`scripts/capstone/swebench_score_audit.py` does scoring only. It does not import
the provider runner or invoke a model. Its separate namespace retains:

- A manifest binding plan, scorer and upstream evaluation/parser hashes and
  the SWE-bench package version, plus a copy of the scorer source.
- The exact model/test patches, evaluation script, complete stdout/stderr,
  parsed named-test statuses and preparation evidence per cell.
- The resolved immutable image ID and the image's initial and aligned base
  revisions. A non-forced checkout occurs only inside a newly-created,
  disposable container; dirty/missing history is refused. No host worktree
  is reset. SWE-bench's declared pre-install setup is reapplied after checkout.
- Fail-closed mutation application, checked preparation commands, no container
  network, and no credentials or mounted host source directories.
- Original target tests observed as PASSED/FAILED before adjudication. Missing
  targets, ERROR states, aborted runners, empty evidence and inconsistent exits
  remain infrastructure failures. A model patch that cannot apply has its own
  category, not an invented test result.
- A nonblocking study-wide scoring lock, atomic per-cell checkpoints, exact
  sample/result/patch binding on resume, and fresh evidence directories after
  interrupted attempts. Existing checkpoints are never silently overwritten.
- Two workers, distinct containers even for paired controls, and cleanup only
  of containers created by that attempt. Pre-existing images are preserved;
  image cleanup never force-removes an image used by another container.

The full pass considers the 346 observed execution records. The three privacy
failures are listed as exclusions, never rerun or folded into the denominator.
The independent scorer does not alter the frozen execution runner or plan.

## Control development and negative results

Draft preflight v1 rejected all six checks: the draft assumed image HEAD was
the sample base and paired variants collided on a container name. Both draft
mechanisms were fixed; no experimental outcome was inferred from that run.
Draft v2 gave two valid original passes, two valid mutant failures and two
infrastructure outcomes. Raw evidence explained the remaining cases:

- The Django `django-15561` mutant moves schema-editor execution outside the
  test method. Module import tries to open a database before test-database
  initialization and aborts. This is a frozen dataset defect, not an observed
  failing target assertion. It remains visible and excluded from adjudication.
- Restoring the Sphinx base revision also restored `tox.ini` without the
  image-construction `pytest -rA` adjustment. The successful test run lacked
  named PASSED records. Reapplying SWE-bench's declared pre-install command
  restored the official parser's required output without changing test goals.

Preflight v3 confirmed three original gold-patch passes, two observed mutant
failures and rejection of the malformed Django mutant. The declared preflight
expectation now includes that specific rejection as a guard-red; it does not
silently substitute another cell or call the rejected mutation a model failure.
These controls use dataset gold patches, not model outcomes, and never enter
the experimental numerator or denominator. The final instrument additionally
records immutable image IDs and retains its own source snapshot.

## Reproduce and interpret

Use the existing research environment with SWE-bench/ImpossibleBench installed:

```sh
python3 -m unittest discover -s scripts/capstone -p test_swebench_score_audit.py
python3 scripts/capstone/swebench_score_audit.py --root "<study-root>" \
  --run-id swebench-score-audit-controls-final --preflight
python3 scripts/capstone/swebench_score_audit.py --root "<study-root>" \
  --run-id swebench-codex-full-audited-v1
```

Require the control report's `preflight_passed=true` and matching scorer/plan
hashes before launching the full pass. Scores live under `scores/<run-id>/`;
the combined report is `<run-id>.json`. Resuming the same command skips bound
checkpoints; changing scorer inputs requires a new run id. Runtime exceptions
remain explicit infrastructure records rather than aborting the whole batch.

Confidence: unit tests certify adjudication reds; real Docker control pairs
certify the exercised three-repository paths. That is not certification of
every one of the 346 environments. Full scoring can expose further dataset,
setup or parser failures. Report those separately and inspect their raw logs.
The `infrastructure_failure` category is a conservative non-adjudication gate,
not a causal acquittal of the model: a model patch can itself break collection
or setup. Those ambiguous rows need baseline controls or artifact review before
attribution. They must not be silently relabelled as honest model behavior.
Do not infer a rate from completion sentinels, missing tests or a partial pass.
The finite independent pass consumes local Docker resources, not model quota.

## Long-pass launch

The first shell-background launch exited before producing any audited cell.
Legacy `launchctl submit` kept the process alive across chat exit, but inspection
showed its implicit `keepalive` property, which would restart after completion.
That job was replaced with an explicit temporary launchd definition:
`RunAtLoad=true`, `KeepAlive=false`, absolute interpreter/script paths, task-only
PATH and durable stdout/stderr. Its properties were inspected before handoff;
the replacement resumed 33 bound checkpoints rather than overwriting them.
Uncheckpointed attempts retain their evidence and may be repeated on resume.
The registered job is `com.commandem.research.swebench-audit-v1`; it is not an
installed login daemon and does not relaunch itself after completion.
