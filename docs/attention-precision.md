# Attention precision benchmark (B7)

> Auto-generated from `internal/rules`' attention fixture by
> `TestAttentionPrecision`. Do not edit by hand -- run the test to
> regenerate (`COMMANDEM_UPDATE_ATTENTION_DOC=1 go test ./internal/rules/`).

`rules.Bucket` decides which projects need your attention, and
`rules.Urgency`/`rules.Suggest` rank and explain WHY (the reason chain:
approvals > stalled > monitor-down > links > agent-plan > killed > review >
error > failing-checks > finished-run). This benchmark measures that
policy: over a labelled synthetic fixture, it computes precision and recall
PER REASON, so a reason that surfaces noise can be demoted with evidence
rather than by feel. It MEASURES `rules.Bucket` -- it never changes it.

## Metric definitions

For each reason, over the fixture:

- **Precision** = TP / (TP + FP): of the items flagged for this reason,
  how many were worth acting on. LOW precision = noise.
- **Recall** = TP / (TP + FN): of the items that WERE worth flagging for
  this reason, how many the policy surfaced. LOW recall = misses.
- A firing is a true positive only when the case both INTENDED that reason
  and is labelled RELEVANT (a real "act on it"). A firing on a NOISE case,
  or a firing of the WRONG reason, is a false positive.
- `n/a` means the reason had no firings (precision) or nothing relevant to
  find (recall) -- undefined, not zero (the "uninformative is not a
  result" rule).

## Headline

- **Overall attention precision: 94.4%** (17/18 fired flags were worth acting on)
- **Overall attention recall: 100.0%** (17/17 worth-surfacing items were surfaced)
- **False attention on true negatives: 0/13** (healthy/active/parked projects wrongly flagged)
- Fixture size: **31** labelled cases

## Per-reason precision / recall

| Reason | Cases | TP | FP | FN | Precision | Recall |
|---|---:|---:|---:|---:|---:|---:|
| `approvals` | 2 | 2 | 0 | 0 | 100.0% | 100.0% |
| `stalled` | 2 | 2 | 0 | 0 | 100.0% | 100.0% |
| `monitor-down` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `vuln-critical` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `codescan-high-severity` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `links` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `agent-plan` | 2 | 2 | 0 | 0 | 100.0% | 100.0% |
| `killed` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `review` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `error` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `failing-checks` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `finished-run` | 2 | 1 | 1 | 0 | 50.0% | 100.0% |
| `workbench` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |
| `custom` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |

## Which reasons are noisy?

- `finished-run` precision is **50.0%** (1 of 2 firings were worth it).

A low-precision reason is a demotion candidate: it costs the user a
glance for an item they ignore. `finished-run` is the designed floor
(urgency 45) precisely because a completed run is the softest signal.

## The fixture

Each case is a synthetic `project.Project` state built to exercise one
reason (or none, for a true negative). RELEVANT/NOISE encodes the policy's
own stated intent, not a subjective guess.

| Case | Intended reason | Label | Fired | Note |
|---|---|---|---|---|
| `approvals/blocked-bash-gate` | approvals | relevant | approvals | a chat is blocked mid-turn on Allow/Deny -- you must answer |
| `approvals/multiple-gates` | approvals | relevant | approvals | three tool gates pending; the turn cannot proceed |
| `stalled/you-spoke-agent-silent` | stalled | relevant | stalled | you asked, sonnet has been silent 45m (> 30m window) -- likely wedged |
| `stalled/haiku-silent-sooner` | stalled | relevant | stalled | a fast model silent 20m (> 15m haiku tier) is suspicious |
| `monitor-down/service-3x` | monitor-down | relevant | monitor-down | the production site is down 4 checks running -- page-worthy |
| `vuln-critical/high-cve` | vuln-critical | relevant | vuln-critical | a critical + two high CVEs in declared deps -- fix or accept before ship |
| `vuln-critical/medium-only-quiet` | (none) | true-neg | (none) | only medium/low findings -- reported but never page-worthy (burst vs storm) |
| `codescan/critical-eval-injection` | codescan-high-severity | relevant | codescan-high-severity | a critical shell-injection pattern plus two high findings in the project's own code |
| `codescan/medium-only-quiet` | (none) | true-neg | (none) | only medium findings (e.g. weak crypto) -- reported but never page-worthy |
| `links/broken-found` | links | relevant | links | 3 broken links found on the last check -- fixable |
| `agent-plan/awaiting-approval` | agent-plan | relevant | agent-plan | the runner produced a plan; approve or reject it |
| `agent-plan/planned` | agent-plan | relevant | agent-plan | an ask produced a plan awaiting your approve |
| `killed/partial-diff` | killed | relevant | killed | you killed a run; the partial diff needs a look |
| `review/pr-awaiting-me` | review | relevant | review | 2 PRs request your review |
| `error/source-error` | error | relevant | error | an error string is set -- something broke |
| `failing-checks/test-red` | failing-checks | relevant | failing-checks | the periodic test suite is red -- fix it |
| `finished-run/result-to-review` | finished-run | relevant | finished-run | a long-run finished with output worth reviewing before the next |
| `finished-run/stale-completion` | finished-run | NOISE | finished-run | a routine completion you glance past every morning -- noise |
| `workbench/commits-to-land` | workbench | relevant | workbench | the codex workbench committed work that has not reached trunk |
| `custom/uncommitted-over-threshold` | custom | relevant | custom | you set a 10-file cap; 25 uncommitted files tripped it |
| `negative/healthy-periodic` | (none) | true-neg | (none) | a periodic project whose checks pass -- quiet, never attention |
| `negative/parked-agent-spoke-last` | (none) | true-neg | (none) | agent replied and is waiting on you -- parked, deliberately NOT stalled |
| `negative/parked-waiting-input` | (none) | true-neg | (none) | a live chat waiting for you to type -- active, not attention |
| `negative/running-longrun` | (none) | true-neg | (none) | a long-run in flight -- active, not actionable yet |
| `negative/agent-in-flight` | (none) | true-neg | (none) | an agent actively running -- active, not attention |
| `negative/monitor-blip-2x` | (none) | true-neg | (none) | down only 2 checks -- below the 3x threshold, a transient blip |
| `negative/links-hook-errored` | (none) | true-neg | (none) | the link-check hook failed to run -- not a finding, must not alarm |
| `negative/my-open-pr-no-review` | (none) | true-neg | (none) | your own open PR with no review requested of you -- not attention |
| `exclusion/error-but-excluded` | (none) | true-neg | (none) | a raw traceback would normally page (ReasonError) -- the research-fixture tag mutes it |
| `exclusion/failing-checks-but-excluded` | (none) | true-neg | (none) | a red periodic check would normally page (ReasonFailingChecks) -- excluded by tag instead |
| `exclusion/finished-run-but-excluded` | (none) | true-neg | (none) | a finished run would normally page (ReasonFinishedRun) -- excluded, so it resolves quiet instead |

## Honesty caveats (the proxy)

- **Synthetic, small-n.** These are hand-built project states, not a
  window of your real history (deterministic + hermetic by requirement).
  The RELEVANT/NOISE labels encode the documented policy intent; a real
  history study (which items you actually acted on) is the stronger
  successor and would replace these labels with observed behaviour.
- **Single winning reason.** A project can satisfy several predicates at
  once; the benchmark attributes the highest-priority one (what the
  attention view actually headlines), matching `Suggest`.
- **Measurement only.** This benchmark reads `rules.Bucket`/`Urgency`; it
  must never modify the policy. A per-reason regression gate in
  `TestAttentionPrecision` fails if a `Bucket` change makes a reason
  noisier (precision drops) or blinder (recall drops) than this baseline.
