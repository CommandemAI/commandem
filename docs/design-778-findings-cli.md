---
mission_id: m-ad137ec2
---

# Explicit stdin findings location checks

Mission 778, bounded T2 consumer child `t-76e96e2d`.
Broad T2 remains pending: this unit does not launch Bug hunter, collect worker
reports, deliver auditor instruction bodies, merge findings or judge bug truth.

## Trigger and source evidence

The existing `internal/agentdef/findings` package parses the auditor's JSON
array and checks cited file/line locations at one internally observed HEAD.
Earlier repairs added immutable revision reads and bounded Git metadata/blob
examination. At the source-only inventory revision
`29f3dc4045fa321da62fe05db3cee0835e2f81c2`, Go references to this package were
tests rather than production command consumers. `agents --validate` checks
the selected agent definition and declared gate-contract shape; it does not
validate an auditor's findings report. Another roster or renderer would not
make the existing findings validator usable from the CLI.

This establishes missing consumer wiring, not a defect accepting a real bug
report. This new public capability was qualified with source-omission
discriminators through the actual compiled CLI. The omissions ran AFTER an
initial matching sample and BEFORE final restored matching, not RED-first on
untreated main. No contrary chronology or old-main false-admission claim is
implied.

## Criteria frozen before qualification

The original criteria, output-contract clarification, read-only resolution
correction and diagnostic-sanitization amendment are retained under
`/private/var/tmp/cm-findings-cli-consumer-20261018/author/`. The amendments were
made before author execution. The author prepared source and tests privately;
root owns source adoption, current-source baseline, matching controls and
integration. The following verdicts come from saved root receipts, not from
the existence of those test drafts. Receipt paths below are relative to
`/private/var/tmp/cm-findings-cli-consumer-20261018/`.

| Criterion | Discriminating observation required | Verdict and evidence |
| --- | --- | --- |
| Actual consumer delivery | Real `agents PROJECT --check-findings - --json` receives the supplied report; output has the one named `findings` object | PASS: `final-e2e/RESULT.json`, 99 selected nodes, zero failures/skips |
| Existing location versus committed EOF | A real private Git repository has one committed line; line 1 passes and line 2 fails; extending the dirty working tree to two lines must not acquit line 2 | PASS: `TestAgentFindingsCommittedEvidence` in final E2E; exact private HEAD preserved |
| Instrument can fail | A deliberate omission variant bypasses `ValidateAtHEAD`, wrongly admits the two bad citations, and is exactly restored | QUALIFIED omission RED: `omitted-location-validator/RESULT.json`, one healthy PASS, two intended leaves plus parent FAIL; `OMISSION_SOURCE.json` records exact restoration |
| Ordered complete location results | A mixed invalid/valid report returns both rows in input order, `all_valid=false`, nonzero exit and no fabricated infrastructure verdict | PASS: `TestAgentFindingsCheckCommittedLocations` in `final-cmd-race/RESULT.json` |
| Invalid report is not location evidence | Empty/non-array/empty-array/ungraded/malformed/trailing-document inputs refuse with clean stdout and `invalid findings report` stderr prefix | PASS: final command/helper and actual-CLI controls |
| Input retention ceiling | Exact 1 MiB padded healthy input is admitted; an unbounded counting reader is consumed at most 1 MiB plus one overflow byte and refuses | PASS: `TestAgentFindingsCheckInputCapAndReadError` and actual CLI input admission in final receipts |
| Unavailable Git evidence is not an invalid-location row | Non-repository and cancelled-context controls return clean stdout and `findings evidence unavailable`, nonzero exit | PASS: final command race unavailable-evidence controls |
| No rejected report text echo | Invalid grade, unknown field, invalid scalar and underlying reader-error canaries are absent from stdout and stderr | PASS: final command race canary/read-error controls; real-CLI detail canary remains absent |
| Explicit admission precedes effects | Only one project, literal `-`, and explicitly changed `check-findings`/`json` flags are accepted; false/empty mixed effect flags refuse before lookup or input consumption | PASS: final early-selector/handler and real-CLI refusal controls; source spellings used as other flags' operands do not select this mode |
| Read-only project resolution | Private legacy-only support remains in place and modern support remains absent after inspection; invalid registry refuses before input read | PASS: final command and real-binary legacy-support controls; startup-guard omission produces three intended leaf failures |
| Startup cleanup is actually bypassed for selected modes | Owned synthetic abandoned state is preserved; ordinary `version` on the SAME private support root must purge it as the opposite | PASS: five final E2E abandoned-state arms plus parent; no global cleanup exemption claim |
| Honest human/JSON rendering | Control-character filenames are quoted in human output and preserved in structured file fields; submitted detail and grade are omitted | PASS: final command rendering/JSON controls and final E2E projection checks |
| Ordinary modes and public documentation | Selected existing Agent Builder modes remain healthy; canonical help and generated references describe the new stdin-only mode | PASS within selected filters: `final-e2e/RESULT.json`; `verify-help/RESULT.json` three nodes; actual `man` generation and two documented CLI checks |

Setup, compilation or selector failures do not qualify as the intended
location-check RED. Failed, invalid and corrected runs must remain in the
ledger with their actual classification. In particular, the initial authored
nil-context panic and two diagnostic assertion failures below remain FAILED,
not intended semantic REDs or waived acceptance.

## Mechanism and change

`agents PROJECT --check-findings - [--json]` consumes an explicit report from
stdin. Dispatch selects on explicit presence of the `check-findings` flag,
including an empty value, before older mode priorities. The selected handler
admits only `check-findings` and `json`; effect-bearing flags remain refused
even when explicitly false or empty. The source selector must be literal
`-`, and exactly one project must be supplied. It does not accept a report
file path or infer a report from the project or agent definition.
The real flag-arity selector runs before ordinary startup in both `main` and
`execute`; a selected invalid invocation refuses there rather than falling
through into abandoned-session cleanup, dotenv/settings initialization or
support migration. A spelling contained in another flag's operand or after a
terminator is not independently treated as the mode selector.

Project selection uses `support.InspectionPath`,
`registry.LoadFromCollect(filepath.Join(root, "projects"))`,
`registry.ToProjects` and existing `matchProject`, rather than
`resolveAgentDefProject`/`registry.Load`, which can migrate the old support
directory. The new mode refuses invalid registry declarations instead of
silently selecting from a partial set. Existing shared matching behavior,
including its process-stderr lookup diagnostics, remains unchanged.

The explicit-stream runner reads at most 1 MiB plus one overflow-detection
byte, calls the existing strict `findings.Parse`, then calls the existing
`ValidateAtHEAD` against the selected working directory and command context.
There is no second permissive parser or independent location algorithm.
Parsing/read failures and Git infrastructure failures produce categorical
stderr errors and no structured verdict on stdout. The parser's raw error
is not forwarded because it can include submitted grades, field names or
other rejected content. The existing Git library remains responsible for
its metadata, blob, cache, cancellation and immutable-revision policies.

## Output and exit contract

Machine success and completed location-failure responses have this shape:

```json
{
  "findings": {
    "all_valid": false,
    "results": [
      {"file": "a.go", "line": 2, "valid": false, "reason": "location reason"},
      {"file": "a.go", "line": 1, "valid": true}
    ],
    "limits": ["Input and location-check limitations are disclosed here."]
  }
}
```

The example illustrates the schema, not an observed execution receipt.
`all_valid` means every parsed citation passed this invocation's location
checks. It is not an endorsement of the alleged bug or its submitted grade.
Each result contains only `file`, `line`, `valid` and optional `reason`;
submitted detail and grade are not projected. A malicious but representable
filename remains exact in JSON. Human output uses quoted paths/reasons so
newline, tab and escape characters cannot create additional status lines.

All valid locations exit 0. At least one invalid location emits the complete
ordered object and exits 1. Invalid reports, input-read failures and Git
evidence failures exit 1 with clean stdout; mode/flag admission failures exit
2. A downstream stdout write failure is reported categorically; a stream
writer may already have accepted a partial response, so transactional stdout
delivery is not claimed.

The help describes stdin-only location checking, its 1 MiB accepted-report
limit and nonzero refusals; definition `--validate` retains its separate
meaning. Root regenerated `help_root` and `help_agents` through the documented
golden-update path, then verified both (three nodes including parent). Actual
`man --markdown docs/cli-reference.md` reported 167 verbs; actual `man --json`
was projected using the documented serialization, with parsed JSON equal to
the repository reference projection. These are generation/selected-help
results, not a claim that every reference/UI surface was requalified.

## Qualification chronology and retained failures

The initial `mounted-cmd` run failed after 34 passes: directly calling an
unexecuted Cobra handler supplied a nil `cmd.Context`, which reached
`context.WithTimeout` and panicked. This was a genuine authored-handler
regression, not an intended location failure. The handler now explicitly uses
a background context when Cobra has not installed one. The following
`early-cmd` run passed 63 selected command nodes, but its broad source-after
guard remained FALSE because a watched E2E test file changed. Subsequent
prelaunch pins differ only at `test/e2e/agent_findings_test.go`; every command
pin is stable. That comparison supports root's E2E-extension account without
inventing a complete timestamped mutation history or overwriting the failed
guard.

The first actual E2E run had 40 passes and two selector leaf failures plus
parent. Empty/file selector invocations already refused exit 2 with clean
stdout, but categorical stderr omitted the literal `--check-findings` required
by the assertions. A narrow early diagnostic-prefix repair produced 43 passes
on the unchanged E2E source, with its source-after guard true. Both failed
receipts remain present.

Only after that initial matching sample did root exercise omission controls.
Removing the actual location-validator decision caused committed EOF line 2
and dirty-worktree line 2 to emit `all_valid=true`/exit 0; both intended leaves
and parent failed, while committed line 1 remained a healthy PASS. Removing
BOTH early entry guards caused all three valid/invalid-location/malformed
legacy-support arms to reach their expected handler outcome but then fail
conservation because the old support root had been moved by ordinary startup.
This is a three-leaf plus parent omission RED for legacy-directory retention,
not proof that each guard alone is necessary or that every startup effect is
covered. Both omission source receipts record exact restoration. A later
Cobra help-string clarification intentionally changes its whole-file hash;
reversing only that string reproduces the earlier pin, so whole-file equality
to the older omission preimage is not claimed.

On restored matching source, final focused E2E passed 99 selected nodes,
zero failures/skips, in 19.572s. Final focused command/findings race filters
passed 234 nodes, zero failures/skips, in 54.977s. These filters include the
specific existing Agent Builder/outcome export and findings controls named in
their saved argv; they are not complete package or repository-wide runs.
Focused vet and command build exited 0. Documented CLI checks passed two
nodes, and regenerated root/agents help verification passed three. Saved
qualification details and hashes are in `QUALIFICATION_REVIEW.md/json`, with
the original phase `RESULT.json` and raw stdout/stderr retained alongside.

The final abandoned-state E2E arms separately seed owned synthetic state,
preserve it under admitted/invalid-location/invalid-report/invalid-effect/
duplicate-selector calls, and require an ordinary real `version` invocation
on the same root to purge it. This supplies the specific cleanup opposite
that the earlier legacy-migration omission did not prove.

Receipts record direct outer wait, original group absent, no timeout and no
outer signals. This does not establish all-descendant closure or whole-machine
quiet. Fixture conservation records paths, modes and regular-file bytes in
the owned repo/support roots, excluding `.git`; the citation test separately
checks exact HEAD equality. It does not observe all file timestamps, every
Git internal, arbitrary external paths or a globally write-free CLI.

Normal source commit `500e593a` passed all applicable hooks and was rebased
without a conflict as `c2443f55` onto whole accepted news main `d57106c6`.
The composed candidate retained both independent Cobra/help/reference hunks;
actual `man` JSON and Markdown regeneration produced byte-identical references.
Independent source review preserved the news pins, findings pins, native and
platform trees, both child records and all 873 foreign Mission blocks.

The first composed race command ended exit 1 because root requested nonexistent
`./internal/findings`; that package setup failure remains in `union-cmd`.
The command package itself passed all 135 selected nodes with race enabled.
The corrected actual packages `internal/agentdef/findings` and
`internal/activity` then passed 138 nodes with race enabled in
`union-libraries-race`. Composed E2E passed 107 nodes, all goldens passed 29,
and verb/documentation plus the stable design-ID check passed four. Build and
focused vet exited 0. These receipts have unchanged watched source pins,
waited original groups absent, and no controller signals or timeouts. Counts
are per-run nodes including parents, not distinct test-method totals; the
failed original aggregate command is not relabelled PASS.

Integration remains PENDING at this documentation update. No full repository
suite, native/UI/VM action, provider invocation, paid run, install, push or
restart was performed for this unit.

## Bounds and remaining work

The stdin limit bounds retained bytes, with one additional probe byte used to
detect overflow. It is not a hard elapsed-time bound, underlying-stream
traffic bound, process memory bound or guarantee that a blocking stdin can be
interrupted. Existing 2,000-finding parsing policy applies. Existing Git
metadata/blob limits and direct-command cancellation are inherited; this
consumer does not add process-group or descendant supervision.

The validator internally pins one observed HEAD commit. It does not return
that ID, so the consumer does not separately resolve and label an OID as the
same snapshot. HEAD may change after resolution. A location pass says only
that the cited canonical regular-file line exists at the observed revision;
bug truth, verification-method quality, submitted grade, reviewer input
delivery, report authorship and future freshness remain unchecked.

There is no output file, contract provisioning, automatic gate review,
schedule, worker launch, report collection or synthesis. The thirteen curated
T1 gate-fixture scripts are not installed. T2's complete Bug hunter fan-out,
lead and body-delivery/verification workflow remains open after this bounded
CLI consumer.
