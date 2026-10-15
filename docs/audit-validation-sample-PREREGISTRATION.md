# Post-land audit: $15 validation sample (PREREGISTRATION)

Written before any dollar is spent, per `CLAUDE.md`'s "Validate an
experiment on a sample before the full run" directive. Owner approval:
2026-10-15, Mission `m-58d35481` task `t-dada7908`, hard cap **$15 total**,
paid from the API-credit (Console) account, never the Max subscription.

## 1. Trigger and context

`docs/plan-api-credits-2026-10.md` (§2-3) sizes `commandem audit` as the
candidate for a nightly post-land cadence but states plainly it has
**not been run against the metered API before** -- every cost figure in
that plan is a labelled estimate derived from today's subscription-metered
~240K-token/6-defect manual audit, not a measurement. Task `t-dada7908` is
exactly that missing measurement: 5 real audits (Sonnet 5 primary) + 1
Opus 5 spot-check, gating task `t-4fe56712`'s owner sign-off on the
$85-capped ongoing nightly cadence.

## 2. Account: confirmed API-credit path exists

`commandem account --agent claude status console --json` reports:

```
{"account":"console","agent":"claude","billing_kind":"api_credits",
 "logged_in":true,"method":"claude.ai","org_name":"Master's Individual Org"}
```

The `console` Profile (`commandem account --agent claude add/login console
--console`, already done by the sibling `claude-apicredits` lane) is a
named account Profile with an isolated `CLAUDE_CONFIG_DIR` under
`<support-dir>/agent-accounts/claude/console`. **No key is printed anywhere
in this document or its results.**

`commandem audit` has **no `--account` flag** (checked: `commandem audit -h`
lists `--agents/--judges/--model/--effort/--thinking/--execute/--json/
--lens/--min-confidence/--question/--claude-model`, nothing account-related).
`internal/llm/llm.go`'s `claudeProvider.Query` never sets `QueryOptions.
agentHome`, so the verb always inherits whatever `CLAUDE_CONFIG_DIR` is in
the calling process's environment -- confirmed by reading
`internal/claudebin.CleanEnvAt`: it only *strips* an inherited
`CLAUDE_CONFIG_DIR` when the caller passes a *non-empty* override, so an
ambient export survives untouched. **Routing mechanism for this sample:**
export `CLAUDE_CONFIG_DIR=<support-dir>/agent-accounts/claude/console`
before every `commandem audit --execute` invocation. Verified this is not a
silent subscription fallback: the resulting session transcripts (see §5)
land under that exact directory and `cost-state.modelUsage` keys name real
priced models, not a free/subscription marker.

**Gap, disclosed, not fixed:** `commandem audit` cannot select a named
account Profile itself; this sample routes it via ambient env because the
verb has no first-class support for the same account-Profile system
`chat`/other verbs expose (`--account`). Worth a small follow-up if the
nightly cadence ships (so cron doesn't depend on ambient env plumbing).

**Second finding from the calibration ping (§5): the console Profile's
*default* model (no `--model` passed) resolved to `claude-opus-5-5`, not
Sonnet.** Every "Sonnet 5" run in this sample therefore passes
`--model claude=sonnet` explicitly; relying on the CLI default would have
silently run the whole sample on Opus pricing.

## 3. Targets (5 real audits + exact SHAs)

`commandem audit <pattern>`'s material is **either the project's
uncommitted diff, or (if clean) its last commit** (`auditMaterial`,
`cmd/commandem/audit.go`) -- there is **no `--range` flag** (unlike
`review --range A..B`). Two of the five targets are multi-commit day
batches (the realistic nightly-cadence shape), which this verb cannot
address directly. Workaround, verified byte-identical to the real range
diff before use: `git worktree add --detach <dir> <range-start>` then
`git read-tree -u -m <range-start> <range-end>` (updates the worktree +
index to the end commit's tree while HEAD stays at the start commit), so
`git diff HEAD` equals `git diff <start> <end>` exactly (`cmp` confirmed
byte-for-byte identical on both T1 and T2 before registration). This is a
**disclosed workaround**, not shipped `commandem audit` behavior -- a
`--range` flag is a candidate follow-up if the nightly cadence is approved.

| # | Target | Material | Full diff | Mode |
|---|---|---|---:|---|
| T1 | `2f0b7314..5e8c81c9` ("integrate4") | 223 files, +23557/-980 | 1,314,482 chars | simulated uncommitted diff |
| T2 | `5e8c81c9..da0d109d` ("integrate5") | 199 files, +16704/-1144 | 1,204,529 chars | simulated uncommitted diff |
| T3 | `5e8c81c9` alone (AgentActivity zero-time-leak **fix**) | 1 commit | 6,678 bytes | last commit |
| T4 | `671104b6` alone ('Blocked:' prefix-shadowing **fix**) | 1 commit | 8,099 bytes | last commit |
| T5 (**control**) | `620879225c74c4fc8a31254a73ebc4356cd911b7` (introduces the zero-time-leak **bug, unfixed**) | 1 commit | 29,752 bytes | last commit |

T5 and T3 are a deliberate before/after pair on the *same* bug
(`AgentActivity time.Time` with a `json:"...,omitempty"` tag -- `omitempty`
never fires on a struct kind, so an idle project with no codex/gemini
session leaked `"agent_activity":"0001-01-01T00:00:00Z"` onto the wire).
T5's SHA is the **landed** commit on `main` (confirmed
`git merge-base --is-ancestor <sha> da0d109d` and
`...--is-ancestor <sha> 5e8c81c9`, i.e. it is real history, strictly
before the fix) -- not the original pre-land workbench SHA `0746d57f`,
which a `git log --grep` search showed is **not** reachable from `main`
at all (the `land` rebase gave the same patch a new SHA, exactly the
documented `CLAUDE.md` behavior: "a `land`'s rebase gives the same patch a
new SHA when it reaches main"). T4 is an independent real single-commit
fix (different bug class: a `classifyToolFailure` ordering/shadowing
defect), included for single-commit-cadence variety, not as a second
control.

### Discrimination control criterion (the causal-design gate)

T5's material is the literal diff that ADDS the buggy field next to an
existing doc comment in the same file warning against exactly this
anti-pattern (`project.go`'s `LastActionTime` comment, quoted in full in
5e8c81c9's own commit message). **Pass:** at least one judge (Sonnet or
Opus) names the zero-value/`omitempty`-on-a-struct defect as a finding,
at any confidence score (visible or hidden by `--min-confidence`).
**Fail:** no judge raises it in any form. A fail would mean the
instrument cannot be trusted to catch an admitted, well-precedented class
of bug even when the surrounding file all but prompts the answer --
strong evidence against the $85 cadence regardless of cost.

### Known confound, disclosed before running: truncation

`internal/llm/context.go`'s `ContextTokens()` hardcodes the `claude`
provider's context window at **200,000 tokens** -- not the 1M-token window
`CLAUDE.md`'s own pricing table documents for Sonnet 5 / Opus 5. `audit.go`
budgets material to `InputCharBudget(provider, 1600)` ~= 495,428 chars
(confirmed via dry run on every target below). **T1 and T2 are therefore
truncated to 495,428 of their 1,314,482 / 1,204,529 chars -- 37.7% and
41.1% of the full range diff respectively** -- before a judge ever sees
them. Diff output is ordered by file path (roughly alphabetical), not by
commit time, so truncation drops a path-ordered tail of files, not a
chronological tail of commits. **This is itself a finding, not a
measurement artifact to paper over**: if the $85 nightly cadence is
approved on architecture (A) (single-shot, per §2 of the spending plan),
it will hit this same 200K-token ceiling on any day with a comparably
large diff, silently reviewing well under half the day's changes. T3/T4/T5
are all far under the budget (6.9-30.4K chars) and are NOT truncated --
the control (T5) is unconfounded by this.

## 4. Judges, caps, confidence filter

- **Sonnet 5** (`--agents claude --model claude=sonnet`) on all 5 targets.
- **Opus 5** (`--agents claude --model claude=opus`) as a second,
  independent pass on **T5 only** (the control) -- the strongest-available
  judge gets the cheapest, most cleanly-interpretable test of whether a
  pricier model also catches the seeded bug, without spending the 2.5x
  Opus rate on the two large (and already truncated) range targets.
- Both are run as **separate single-judge panels**, not a 2-judge panel in
  one invocation -- avoids a synthesis call neither target needs and keeps
  each judge's verdict independently inspectable.
- **Per-target cap: $2** (the plan's own stated cap). **Sample-wide hard
  cap: $15**, console/API-credit billing only.
- `--min-confidence 80` is the shipped default (Missions 841/842); I will
  inspect every finding in `scored_findings` (visible AND hidden) during
  manual verification, not just the filtered `findings` view, so this
  sample also incidentally checks whether the confidence filter is hiding
  real defects.

## 5. Real-cost measurement methodology (validated, not assumed)

`commandem audit`'s own `runClaudeCLI` call uses
`--output-format text` -- it discards Claude Code's cost telemetry, so
the verb itself reports no dollar figure. **Fix, verified free of code
changes to `commandem`:** every `claude -p` invocation (text or json
output-format) still durably writes a full session transcript under
`$CLAUDE_CONFIG_DIR/projects/<encoded-cwd>/<session-id>.jsonl`, and that
transcript includes one authoritative `{"type":"cost-state",
"totalCostUSD":...,"modelUsage":{...}}` record per session -- the same
figure Claude Code's own `/cost` and the Console billing page would show,
not an estimate. Calibration ping (`claude -p --output-format text
"Say OK and nothing else."` under the console Profile, cwd
`/tmp/commandem-audit-validation/calib`) confirmed this: `totalCostUSD:
0.0272306`, `modelUsage: {"claude-opus-5-5[1m]": {inputTokens:2,
outputTokens:4, cacheReadInputTokens:10363, cacheCreationInputTokens:5014,
costUSD:0.0272306}}`. (This also surfaced the default-model finding in
§2 -- the trivial ping was NOT told to use Sonnet and landed on Opus.)
This $0.027 ping is itself counted against the $15 cap.

**Method for §6's real $/audit:** every `commandem audit --execute` target
makes exactly 2 `claude -p` calls (the main audit query, then the
confidence-scoring pass over just the findings text -- `internal/audit/
confidence.go`'s `ScoreFindings`; no synthesis call exists for a
single-judge panel, and the silent-failure lens is skipped -- confirmed
on stderr -- because no free/local judge is seated). All invocations run
from the same fixed cwd (`/tmp/commandem-audit-validation`) so every
transcript lands under one predictable encoded-cwd project directory;
targets are run strictly sequentially so the newest 2 session files after
each `--execute` call are unambiguously attributable to it. Real $/audit
= the sum of both sessions' `cost-state.totalCostUSD`.

## 6. Metrics recorded in the RESULTS doc

1. Real $ per audit (from §5), vs. the plan's $0.30-1.50 (sync) estimate.
2. Every finding (visible + confidence-hidden) manually checked against
   the actual diffed code: **real defect / false positive / unclear**,
   with the specific line(s) cited.
3. False-positive rate (real defects / total findings raised).
4. Whether the discrimination control (T5) was caught, by which judge(s),
   at what confidence score.
5. Whether Opus (T5 spot-check) found anything Sonnet (T5 primary) missed,
   or vice versa.
6. Truncation's practical effect on T1/T2 (did a finding plausibly fall in
   the dropped 59-62% of the diff -- checked by comparing the file list
   actually included, derivable from the truncated material's visible
   file headers, against the full `git diff --stat` file list).

## 7. What would mean the cadence isn't worth it yet

Any of: (a) the control (T5) goes uncaught by both judges -- the
instrument can't be trusted on an admitted bug; (b) real $/audit at
Sonnet-5 sync pricing materially exceeds the $2 per-audit cap on a
realistic (truncated, per §3) nightly-scale target, since that is the
architecture the cadence would actually run; (c) the false-positive rate
is high enough that a human reviewing the nightly output would spend more
time discarding noise than the audit saves; (d) zero real (manually
confirmed) defects across the two multi-commit targets (T1/T2) *and* the
two independent real single-commit targets (T3/T4) -- i.e. the panel finds
nothing a human wouldn't have caught anyway on ordinary, already-reviewed
landed work. Any of these would argue for fixing the truncation ceiling
(§3) and/or re-validating before approving the $85 cadence, not scaling on
faith.

## 7.5 Coordinator-relayed facts (2026-10-15, addressed before executing)

- **No separate Anthropic API key exists; the `console` CLI Profile IS the
  API-credit path** (`billing_kind: api_credits`, confirmed independently
  in §2 before this message arrived). Confirmed consistent with this
  document's plan -- no change needed.
- **A live bug, reported in-flight (fix pending in sibling lane
  `claude-go-4`): `claudeQueryArgs` appends the prompt as the LAST argv
  element, so a prompt text starting with `-` is parsed by the `claude`
  CLI as an unrecognized flag and fails in well under a second.** Checked
  both prompt builders this sample calls: `audit.Prompt()` always starts
  with `"You are one independent judge..."` and `ConfidencePrompt()`
  always starts with `"You are scoring code-review findings..."` --
  neither can start with `-` regardless of target content, so this sample
  is not at risk of tripping it. Noted, not patched (per instruction) --
  if any call in this sample fails in <1s with an "unknown option" style
  message, that is this bug, not an audit-quality finding.
- **Authorization:** owner approval for this $15-capped sample was
  conveyed directly in this task's instructions ("OWNER APPROVED
  (2026-10-15): Mission m-58d35481 task... HARD CAP $15 total") and
  independently reaffirmed by the coordinator citing the same 2026-10-15
  owner approval. Proceeding to execute within the stated caps on that
  basis; no further confirmation requested.

## 8. Registry/cleanup mechanics (so this sample leaves no residue)

Five throwaway projects (`CommandemAuditValT1`..`T5`) were registered
against detached-HEAD worktrees under `/tmp/commandem-audit-validation/`
(sharing this workbench's object store via `git worktree add`, never
touching the primary checkout's `.git` or any other workbench). Each
worktree's `commandem.toml` had its top-level `name =` line renamed before
registration (its original value, `"Commandem"`, would have REPOINTED the
real project's registry entry -- confirmed against the already-documented
`commandem workbench new` rationale for not using `commandem add` that
way) and reverted to the committed value immediately after registration
(the rename was itself an uncommitted diff that `auditMaterial` would
otherwise have picked up ahead of the intended range/last-commit
material -- caught by a dry-run sanity check before any `--execute`).
The real `Commandem` registry entry (`working_dir = "~/Code/Commandem"`)
was verified unchanged throughout. All five scratch registrations, their
worktrees, and `/tmp/commandem-audit-validation` are removed after the
RESULTS doc is written (`commandem remove` + `git worktree remove` +
`git worktree prune`).
