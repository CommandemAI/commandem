---
mission_id: m-ad137ec2
---

# Truthful target-read failures in agents --check

## Trigger and current source observation

After the accepted definition-load/compile repair, the owner requested continued
bounded roadmap work. Read-only inspection on `df0ff916` found that
`cmdAgentsCheck` treats every `os.ReadFile` failure as a missing generated target.
The earlier causal document explicitly leaves non-not-found artifact errors
outside its accepted scope. A directory occupying a generated filename is an
ordinary deterministic counterexample; it does not require unreadable modes,
owner data, a racing writer, special files or a live provider.

This is a new bounded follow-up to completed A4 `t-faa3937e` and
`t-3299ec00`, not a replay or reopening of their accepted checks. Bounded child `t-2642f1a1` was added through the roadmap only after the
actual current-source RED. The
parent Mission remains `m-ad137ec2`.

## Preregistered discrimination (written before execution)

- H1: actual Cobra and actual compiled CLI commands preserve the existing
  absent-target, unmarked-target, marked-clean and genuine-marker-drift results.
  Four valid file targets must first be delivered by the unchanged all-target
  compiler from one synthetic local-engine definition.
- R1: replace only the generated Claude file with a directory. Independently
  observe that `ReadFile` fails with a non-not-found error, then invoke the real
  command. JSON and human commands must both report failure instead of clean
  success. The control must fail on the actual false-success result; parse,
  compile, fixture, launch or timeout failures are instrument-invalid.
- R2: retain a genuine Codex marker/body drift alongside the Claude directory.
  The command must retain the exact drift and also disclose the independent
  inspection failure. A drift-only nonzero exit is not sufficient.
- C1: fixed categorical inspection metadata (`stage=artifact`,
  `reason=target_read_failed`, selected slug) and fixed human diagnostics make
  each target-read failure visible without raw OS errors, project paths,
  target contents or canaries. No error is fabricated as marker drift.
- C2: missing targets retain their non-drift contract; clean/unmarked/real-drift
  behavior remains unchanged. Only non-not-found read errors affect this unit.
- C3: every invocation preserves exact synthetic project and registry trees,
  and sentinel provider tools remain uncalled. Source pins remain identical
  during each gate. Focused matching normal/race, scoped vet/build and normal
  hooks are separate prospective gates, not claimed before receipts exist.

## Proposed narrow change, contingent on actual RED

Keep the definition loop, target order, compilers, source loading and marker
classification intact. Distinguish missing files from target reads that failed.
Add fixed artifact inspection errors to the existing `inspection_errors`
projection and use its existing unsuccessful result/exit behavior. Preserve
existing missing and unmarked semantics. No FIFO, symlink, target-size,
containment, source synchronization or all-target readiness claim is added.

## Instrument and execution plan

New tests reuse only established synthetic fixture/capture helpers, not the
completed definition-failure cases. Cobra uses an isolated HOME/support tree;
the compiled CLI runs with a minimal explicit environment and synthetic PATH
sentinels. The E2E package's existing TestMain builds the real CLI once. Root
will admit separate focused invocations, nice15/jobs2 with private HOME,
COMMANDEM_HOME, temporary roots and explicit bounds. No test, build or product
change may precede source review and the root's serial grant.

## Actual current-source baseline and scoped treatment

The root-admitted `baseline-r1` closed naturally with Go exit 1 in 68.024s:
10 passing nodes, four intended directory/mixed failure leaves and their two
parents across Cobra and the compiled CLI, with no instrument-invalid marker.
Both JSON and human invocations were actually captured before assertions.
The directory-only command falsely returned clean success; the mixed case
retained drift but omitted the independent inspection error. Source pins stayed
unchanged, the direct child was waited and the owned group was absent, with no
supervisor signal. Evidence remains at the private
`cm-commandem-followups-20261020/a/baseline-r1` packet.

After that real RED and peer/root source clearance, the treatment preserves
`os.IsNotExist` skipping and appends `{slug, stage:artifact,
reason:target_read_failed}` for other read failures, with a fixed diagnostic.
It continues target aggregation without deduplication or changing the JSON
shape/exit calculation. The existing contract decoder's closed stage/reason
allowlist and fixed diagnostic helper receive only the exact new pair.
No source loader, compiler, drift classifier or runtime invocation changes.

The root-admitted `matching-r1` then closed naturally with Go exit 0 in 75.423s.
All 16 exact baseline identities passed with no failures or skips, including
four top-level tests and 12 leaves. All 24 actual command records were retained:
eight directory/mixed JSON/human commands now returned 1 with the exact fixed
artifact diagnostic and no clean-success line; healthy/missing/unmarked and
genuine-drift opposites passed. No fixture mutation or provider sentinel failed.
The direct child was waited, its owned group absent, source pins unchanged and
no signal sent. Matching pins included the extended contract helper and roadmap.
This establishes the narrow C1/C2 behaviors and fixture/source parts of C3.

The next root-admitted `regression-race-r1` closed naturally with Go exit 0 in
87.417s: 75 unique nodes, 19 top-level methods, zero failures/skips across the
cmd 38-node and E2E 37-node packages. It covered the old definition/compile,
healthy schema, mixed errors/drift, private details, argument and encoder-error
contracts alongside all four new target-I/O methods. The Go test processes
used `-race`; the E2E TestMain-built command binary remained an ordinary build.
Both mirrored contract helpers retain all prior pairs and admit only the new
artifact pair/diagnostic. All 106 actual command records were decoded from the
raw stream. The first read-only grader incorrectly assumed one complete command
per Go JSON Output chunk; long records were split. Reassembling output by exact
package/test identity decoded the same saved stream without a test replay or
source change. The earlier source-discovery estimate of 21 top methods was
corrected to the actual 19 delivered methods; no empty filter was counted.
The direct child was waited and owned group absent, with unchanged source pins
and no signals. Scoped `go vet ./cmd/commandem ./test/e2e` then passed naturally in 5.461s;
private-output `go build ./cmd/commandem` passed in 4.778s. Both used the
same isolated env/jobs2/nice15 runner and unchanged source pins; direct children
were waited, groups absent and no signals sent. The executable exists only in
private evidence storage, with no workbench/installed binary replacement.
The root accepted these focused gates. Only new bounded task `t-2642f1a1`
was marked done through the workbench roadmap verb; the parent Mission remains
`now`, every earlier task remains unchanged and all foreign Missions are exact.
Normal hooks and integration have separate commit/integration receipts; these
focused gates do not certify delivery.

No source commit, land, installation or release is claimed by this document. No owner project,
provider, native UI, live API or historical private archive is used.
