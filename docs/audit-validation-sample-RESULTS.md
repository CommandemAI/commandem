# Post-land audit: $15 validation sample (RESULTS)

Companion to `docs/audit-validation-sample-PREREGISTRATION.md`. Run
2026-10-15, console (API-credit) Claude account, `commandem audit`
built from main-rebased HEAD. **Total real spend: $0.7298 of the $15
cap** (4.9% used), computed from the `cost-state` record each `claude -p`
invocation wrote to its own session transcript (methodology validated in
the preregistration; every figure below is a real, not estimated, dollar
amount). No defect found is fixed here, per instruction -- each is listed
as a candidate roadmap task at the end.

## 1. Headline verdict

**Mixed, not a clean go/no-go.** The panel finds real, specific,
code-verified defects at costs far under the $2/audit cap -- but the
preregistered discrimination control was **not caught by either judge**,
one of the two realistic multi-commit targets **structurally cannot
complete** (privacy-gate block, not a cost or quality problem), and the
other needed a retry after a hard timeout. Recommendation in §7.

## 2. Real cost per audit

| Target | Attempt | Main query | Confidence-scoring query | **Total** | Model |
|---|---|---:|---:|---:|---|
| T3 (5e8c81c9, single commit) | 1st, success | $0.0870 | $0.0220 | **$0.1091** | sonnet |
| T4 (671104b6, single commit) | 1st, success | $0.0800 | $0.0217 | **$0.1017** | sonnet |
| T1 (integrate4 range, truncated) | 1st | n/a -- **timed out, 0 output** | -- | **$0.0000** | sonnet |
| T1 (integrate4 range, truncated) | 2nd, success | $0.1623 | $0.0215 | **$0.1838** | sonnet |
| T2 (integrate5 range, truncated) | 1st | n/a -- **privacy-gate blocked, no API call** | -- | **$0.0000** | sonnet |
| T5 control (62087922..., single commit) | 1st, success | $0.0906 | $0.0259 | **$0.1164** | sonnet |
| T5 control, Opus spot-check | 1st, success | $0.1593 | $0.0323 | **$0.1916** | opus |
| calibration ping ("Say OK") | -- | -- | -- | **$0.0272** | opus (CLI default) |
| **Total** | | | | **$0.7298** | |

Every real audit landed between **$0.10 and $0.19** -- far under both the
$2/audit cap and the plan's $0.30-1.50 sync estimate. The lower-than-planned
cost is explained by two real, measured factors, not a wrong plan estimate:
(1) the 200K-token `ContextTokens()` ceiling (see §5) truncates a large
range's material well below the 240K-token planning figure before any
dollar is spent; (2) the `claude` CLI's own system-prompt/tool-definition
context is cache-read across calls (10-24K cached tokens observed per
call), which the plan's "no caching, upper-bound" table explicitly
excluded. **Cost is not the obstacle to a nightly cadence; reliability
and accuracy are** (§3-§6).

**Two of five targets did not produce a billed, completed audit on the
first attempt** -- T1 needed a retry (see §4), and T2 never completed at
all (see §4). A per-target $2 cap and a $15 sample cap were both easily
honored, but a *fully unattended* nightly run has no human to retry a
timeout or to clear a privacy block; both would silently mean "no audit
ran" unless the cadence's own wrapper adds a retry and a disclosed
skip-with-reason path.

## 3. The discrimination control: NOT CAUGHT (both judges)

T5's material is the real, landed commit that introduces
`AgentActivity time.Time \`json:"agent_activity,omitempty"\`` --  Go's
`encoding/json` `omitempty` never fires on a struct kind, so this
field leaks `"0001-01-01T00:00:00Z"` for every idle project. This is a
confirmed historical bug (fixed one day later in `5e8c81c9`, T3's own
target).

**Neither Sonnet 5 nor Opus 5 flagged it, in any of their combined 12
findings (4 + 8), at any confidence level.** Both independently found
several *other* real issues in the same commit (§6), so this is not a
"the judges found nothing" failure -- it is a specific, reproducible miss
of exactly the admitted bug the control was built to test.

**Root cause, verified, and it corrects a wrong assumption in the
preregistration:** the preregistration's control design reasoned that
"the surrounding file literally has a doc comment warning against this
exact anti-pattern" (the `LastActionTime` field's comment, quoted in the
*real* fix commit's message). That assumption was checked against the
actual diff hunk fed to the judges (`git show --format="" HEAD --
internal/project/project.go` on the control commit) and **it is false**:
a unified diff's default context (a few lines around each change) does
**not** reach the `LastActionTime` comment, which sits further up the
file. The judges saw only the new field's *own* doc comment, which reads
"Additive/omitempty; zero when neither engine has a session" -- phrasing
that reinforces, rather than questions, the (buggy) assumption. **This is
a structural property of diff-only material, not a one-off model miss**:
any defect whose giveaway is a sibling pattern elsewhere in the same file
(outside the diff's context window) is invisible to this audit shape by
construction, independent of which model judges it.

**Verdict against the preregistered pass/fail criterion (§3 of the
prereg):** FAIL. Per the prereg's own stated meaning, this is "strong
evidence against the $85 cadence regardless of cost" -- tempered by the
root cause above, which points at a fixable mechanism (feed more context,
or a static lint alongside the LLM pass) rather than an unfixable model
limitation.

## 4. The two realistic (multi-commit, nightly-scale) targets

| | T1 (integrate4, 223 files, 1,314,482-char full diff) | T2 (integrate5, 199 files, 1,204,529-char full diff) |
|---|---|---|
| Truncated to | 495,428 chars (37.7% of full diff) | 495,428 chars (41.1% of full diff) -- never reached, see below |
| 1st attempt | **Timed out** after the CLI's hardcoded 3-minute `cliQueryTimeout` (`internal/llm/llm.go`), 0 output, $0 cost (no `assistant`/`cost-state` entries in its session transcript -- the request was still in flight when killed) | **Blocked before any API call**: `privacy gate blocked launch: local scan found sensitive context; review findings before launch (classification=internal...)` |
| 2nd attempt | Succeeded: $0.1838, 2 findings (one real, one a truncation-caused false positive -- §5) | Not retried (see below) |

**T2's block, root-caused (free, local, no retry attempted):** re-ran the
exact secret scanner the privacy gate calls
(`internal/secrets.Scan`, via `commandem redact` on the identical
truncated material) and it flags five matches, all in code newly added in
this range: `encodedToken`/`token` variable *assignments* in the new
Android `SecureCredentialStore.kt`, two test-fixture placeholder tokens
(`"test-token-123"`, `"wrong-token"`), and a roadmap-comment example value
(`SLACK_BOT_TOKEN=xoxb-test`) inside `commandem.toml`'s own text. **None
of these is a real credential** -- they are a credential-handling
feature's own variable names and test fixtures -- but the scanner's
assignment-pattern heuristic cannot tell the difference, and
`commandem audit`'s privacy check is hardcoded `Unattended: true`
(`internal/llm/llm.go`'s `guardedProvider.privacyCheck`), so the
gate's `AckRequired` path can **never** be satisfied from this verb --
confirmed by reading `privacygate.Refusal.Error()`: `AckRequired` is
always `!true = false` here, so even a `RequireAck`-class decision always
renders as the unrecoverable "blocked launch" message, never
"requires acknowledgement." **This was not bypassed.** Per the owner's
own secrets-hygiene directive and the privacy gate's own design intent,
forcing past a privacy refusal to get a cost reading would defeat the
feature being validated; the correct, disclosed result is that T2
produced **no audit content**, at $0 cost.

**Operational implication for an unattended nightly cadence:** on any day
whose diff touches credential-handling code (adding an auth feature,
writing a token-store test -- ordinary, expected engineering work), the
*entire* nightly audit for that day will refuse to run, with no
degrade-gracefully path (e.g. redact-then-send) available today. A
cadence running overnight with nobody watching needs this treated as a
named, expected "skipped (privacy gate)" outcome -- not an error to
silently retry, and not assumed away.

## 5. Truncation: confirmed to cause a specific, high-confidence false positive

`internal/llm/context.go`'s `ContextTokens()` returns `200000` for the
`claude` provider -- not the 1M-token window `CLAUDE.md`'s own pricing
table documents for Sonnet 5 / Opus 5. `audit.go` budgets to
`InputCharBudget(provider, 1600)` = 495,428 chars, confirmed via dry run
on every target. T1 and T2's full diffs (1,314,482 / 1,204,529 chars) are
cut to 37.7% / 41.1% before a judge sees them, diff-ordered by file path
(not commit time), so truncation drops a path-alphabetical *tail* of
files.

**This is not a hypothetical cost -- it produced T1's one false
positive, root-caused exactly:**

- T1 finding #1 (confidence 88, **shown by default**) claims a
  "regression: inbox JSON no longer omits the zero-value `created`
  timestamp," reasoning that `cmd/commandem/inbox.go` deletes a custom
  `MarshalJSON` with "no custom marshaler shown anywhere in the diff."
- **Checked against the real, full (untruncated) diff**: the replacement
  marshaler *is* in the diff -- `internal/contract/types.go` defines
  `InboxItem.MarshalJSON()` using the identical `wiretime.Ptr`-based
  zero-omission pattern. It sits at byte offset **717,077 of 1,314,482**
  in the full diff -- **222,000 characters past the 495,428-char
  truncation cutoff**. `cmd/commandem/inbox.go` (where the old marshaler
  is deleted) sits at byte offset 55,818, well inside the truncated
  window. The judge saw the deletion and never reached the replacement.
- **Verdict: FALSE POSITIVE, with the exact mechanism proven, not
  inferred.** This is the single most load-bearing result in this
  sample: a high-confidence (88/100, correctly scored as "should act on
  this"), plausible-sounding, *shown-by-default* finding that is wrong
  specifically because of the same truncation the shipped cost-control
  mechanism depends on. A nightly cadence running this verb unmodified
  will produce this class of error on any real day whose diff exceeds
  ~495K characters (confirmed: both of today's two day-batches did).

## 6. Every finding, manually verified against the code

18 raw findings across the 4 completed audits (T1, T3, T4, T5x2); T2
produced none (blocked). Each line cites the evidence checked.

| Target | # | Confidence | Shown? | Claim (short) | Verdict | Evidence checked |
|---|---:|---:|---|---|---|---|
| T1 | 1 | 88 | **yes** | inbox.go regression: zero `created` no longer omitted | **FALSE POSITIVE** | `internal/contract/types.go` has the replacement `MarshalJSON`; outside the truncation window (§5) |
| T1 | 2 | 85 | **yes** | `mcp add --bundle` silently drops `--agent` | **REAL** | `cmdMCPAttach` returns via `cmdMCPBundle` before `agentFlag` is read; `cmdMCPBundle`/`ensureMCPServer` never take or check an agent param, write only `.mcp.json` |
| T3 | 1 | 35 | no | nil-deref risk in an "activitysort consumer" of the now-pointer field | **FALSE POSITIVE** | `grep -rn AgentActivity` at this commit: zero non-test, non-declaration consumers exist anywhere in the repo; no comparator/sort call site exists to panic |
| T3 | 2 | 20 | no | no wire-level regression test added; claimed proof not in this diff | **FALSE POSITIVE / MISLEADING** | `TestZeroTimeNeverCrossesTheWire` exists, pre-existing, in `cmd/commandem/zerotime_test.go` -- correctly not touched because it already covers this; the claim is diff-scope-blind to a pre-existing test elsewhere |
| T4 | 1 | 60 | no | 3 of 4 reordered denial phrases have no "Blocked:"-combo test | **VALID, MINOR** -- not a current defect | Confirmed by reading the diff's test additions (1 of 4 combos tested); commit message itself already discloses the others as "a plausible future producer," not current |
| T4 | 2 | 35 | no | `denialRe` is "the most general" pattern, highest false-positive risk | **OVERSTATED** | `denialRe = \`Permission to use (\w+)(?: with command (.+?))? has been denied\`` requires an exact phrase, not a broad catch-all; concern is theoretically possible, not well-substantiated as "most likely" |
| T5-sonnet | 1 | 58 | no | `filepath.Clean` only, no symlink/realpath -- `/tmp` vs `/private/tmp` won't match | **REAL** | Confirmed in code (`agentactivity.go`'s lookup, `activity.go`'s scan key); this exact macOS quirk independently bit this validation's own tooling (§ methodology) |
| T5-sonnet | 2 | 45 | no | FIFO cache eviction thrashes past `cwdCacheLimit=8000` | **REAL** | `cwdCacheLimit=8000`, FIFO via `order[0]`; `filepath.WalkDir` visits in stable lexical order, so past the limit the same oldest files are evicted-then-immediately-rescanned every tick -- the code's own "a dropped entry just costs one more cheap read" comment is contradicted once over the limit |
| T5-sonnet | 3 | 62 | no | a session file scanned before its `session_meta` flushes caches `""` forever | **REAL** | `cwd map[string]string // "" cached too: a non-session_meta/malformed file is never re-opened` -- the code's own comment confirms the mechanism; no expiry/re-check path exists |
| T5-sonnet | 4 | 15 | no | headline perf numbers ("cold 1.61s, warm ~12-14ms") unbacked by a benchmark in the diff | **TRUE, TRIVIAL** | Confirmed: tests assert correctness/read-count, not timing. Accurate nitpick, not a defect |
| T5-opus | 1 | 70 | no | same as T5-sonnet #3 (negative-cache race), independently found | **REAL (duplicate)** | same evidence as above |
| T5-opus | 2 | 75 | no | Gemini cache keyed by project name only; collides across profile roots | **REAL** | `cwdForProject(root, project, ...)` looks up `c.cwd[project]` -- `root` param is received but never used as part of the key; two profiles with a same-named project directory collide |
| T5-opus | 3 | 60 | no | same as T5-sonnet #2 (FIFO thrash), independently found | **REAL (duplicate)** | same evidence as above |
| T5-opus | 4 | 55 | no | the reported user bug isn't fixed by this commit -- nothing reads `AgentActivity` yet | **REAL** | Confirmed: zero Go consumers beyond declaration/write-site at this commit; zero Swift references to `agentActivity`/`agent_activity` anywhere in `menubar/` |
| T5-opus | 5 | 45 | no | `mergeAgentActivity` runs sync in the snapshot path, no ctx/timing wrapper | plausible, not independently deep-verified | Consistent with the code structure read; not traced through every snapshot call site |
| T5-opus | 6 | 30 | no | same as T5-sonnet #1 (symlink/Clean), independently found | **REAL (duplicate)** | same evidence as above |
| T5-opus | 7 | 25 | no | several claimed capabilities (multi-profile scan, eviction, recovery) have no test | mostly true, broad/compound | Test file names confirm the named gaps; not verified claim-by-claim |
| T5-opus | 8 | 15 | no | tests depend on package-level globals + `t.Setenv("HOME", ...)` isolation | **REAL, TRIVIAL** | Confirmed: `codexActivity`/`geminiActivity` are package vars; matches this exact project's own documented recurring test-leak failure class (HOME-dependent global state) |

**Tally:** 10 REAL, 3 FALSE POSITIVE, 5 weak/minor/not-fully-verified (of
which none is wrong, just not actionable or not independently
deep-checked). **Strict false-positive rate: 3/18 = 16.7%.** Folding in
the 5 non-actionable findings as "a reviewer would not act on this":
8/18 = 44.4% the reviewer discards, 10/18 = 55.6% worth acting on.

**Confidence-filter calibration, honestly sized (n is small -- do not
over-read this):** of the 2 findings SHOWN at the default
`--min-confidence 80` (both from T1), exactly 1 was real and 1 was a
confident false positive -- 50% precision at the shown tier. Of the 16
HIDDEN findings, 9 were independently verified real (56%) -- a HIGHER
real-finding rate than the shown tier, in this sample. The filter
correctly suppressed both T3 false positives, but with n=2 at the "shown"
tier this is not a reliable precision estimate in either direction; it is
a flag that a larger validated corpus (the same discipline `docs/
claudemd-quality-precision.md` already applies to the claudemd-quality
checks) would be needed before trusting `--min-confidence 80`'s shown
view as "the real stuff."

**Consensus signal (not a formal synthesis -- these ran as separate
single-judge invocations per the prereg):** 3 of Sonnet's 4 T5 findings
were independently re-found by Opus (symlink matching, FIFO eviction,
negative-cache race) -- real cross-model agreement on subtle cache
concurrency/correctness issues in NEW code, even while both missed the
control's admitted serialization bug. The panel is demonstrably better
at spotting novel logic defects than at recognizing an established
anti-pattern whose tell-tale sign sits outside the diff's context.

## 7. Answering the preregistered gate (§7 of the prereg)

- (a) **Control uncaught by both judges -- TRUE, this condition fired.**
  Root-caused to the diff's limited context window, not an unfixable
  model gap (§3).
- (b) Real $/audit exceeding the $2 cap on a realistic target -- **FALSE**;
  every completed audit cost $0.10-0.19 (§2). Cost is not the blocker.
- (c) False-positive rate high enough to cost more reviewer time than it
  saves -- **borderline**: 16.7% strict / 44.4% non-actionable (§6), and
  one of only two SHOWN (confidence >=80) findings was a confident false
  positive directly caused by truncation (§5) -- a reviewer trusting the
  default view would have acted on a wrong regression claim.
- (d) Zero real defects across the targets -- **FALSE**; 10 independently
  verified real findings, including one concrete, fixable defect
  (`mcp add --bundle` dropping `--agent`, T1#2) and a real cross-model
  consensus on 3 cache-correctness issues in brand-new code (T5).

## 8. Recommendation on the $85 nightly cadence (task t-4fe56712)

**Not a clean go-as-is, and not a no -- a conditional go, gated on two
named, scoped engineering fixes, both already visible in this sample's
root causes:**

1. **Fix `internal/llm/context.go`'s `ContextTokens()` claude constant**
   (200,000 -> the documented 1M token window, with a real character
   budget to match). This is the single highest-leverage fix: it is the
   PROVEN mechanism behind this sample's one shown-and-wrong finding
   (§5), and it would let a nightly audit actually see a realistic day's
   full diff instead of a path-alphabetical 38-41% slice.
2. **Raise or make configurable `internal/llm/llm.go`'s hardcoded
   `cliQueryTimeout` (3 minutes)** for the `claude` judge -- T1's first
   attempt timed out on already-truncated (495K-char) material and only
   succeeded on a bare retry; an unattended cadence needs either a longer
   budget or a built-in retry-once, not a silent miss.
3. **Treat a privacy-gate block as a first-class, disclosed cadence
   outcome** ("skipped: privacy gate, classification=X"), not an error --
   §4 showed this will recur on any day touching credential-handling
   code, and `commandem audit`'s hardcoded `Unattended: true` means there
   is no in-band way to clear it short of a human running the audit
   interactively via a different surface.
4. **Do not treat a clean ("no significant findings") nightly result as
   proof nothing is wrong.** The control result (§3) is direct evidence
   that this audit shape can hold a real, admitted bug in its hands and
   say nothing -- it is a signal booster worth the (very low) cost, not a
   safety net.

None of these four is itself a go/no-go blocker on cost or on finding
real defects -- both of those came back favorably. They are the specific,
evidence-backed conditions under which the cadence's nightly output would
actually be trustworthy at scale, rather than "usually fine, silently
wrong or silently absent on exactly the days with the most to review."

## 9. Candidate roadmap tasks surfaced (not fixed, per instruction)

- `mcp add --bundle` drops `--agent` silently (T1#2, confirmed real;
  `cmd/commandem/mcpattach.go` / `mcpbundle.go`).
- Gemini `CwdActivity` cache keys by project name only, colliding across
  profile roots with a same-named project directory (T5-opus#2, confirmed
  real; `internal/sources/gemini/activity.go`).
- `CwdActivity`'s FIFO eviction (`cwdCacheLimit=8000`) thrashes once the
  corpus exceeds the limit, since `WalkDir`'s stable lexical order keeps
  evicting and immediately re-scanning the same files (T5 both judges,
  confirmed real; `internal/sources/codex/activity.go` and the Gemini
  equivalent).
- A session file scanned before its `session_meta`/`.project_root`
  marker is flushed caches an empty cwd permanently, with no expiry/retry
  (T5 both judges, confirmed real; same files as above).
- No symlink/realpath normalization in the agent-activity cwd match
  (`filepath.Clean` only) -- a `/tmp` vs `/private/tmp`-class path will
  silently fail to match on macOS (T5-sonnet#1/opus#6, confirmed real).
- `internal/llm/context.go`'s `ContextTokens()` hardcodes 200K tokens for
  claude, well under the 1M window `CLAUDE.md` documents, silently
  truncating any large audit/review/eval material (this sample's own
  root-caused finding, §5 -- the highest-priority of this list, since it
  caused a confirmed false positive).
- `internal/llm/llm.go`'s `cliQueryTimeout` (3 minutes) is too tight for
  a large single-shot `claude` judge call on already-truncated material;
  T1 needed a retry (§4).
- `commandem audit` has no `--range A..B` flag; a multi-commit nightly
  target needs a `git worktree`/`read-tree` workaround today (disclosed
  in the prereg, used throughout this sample).
- `commandem audit` has no `--account <profile>` flag; routing to the
  API-credit account required an ambient `CLAUDE_CONFIG_DIR` export
  rather than a first-class flag (disclosed in the prereg).
- A privacy-gate block has no disclosed, cadence-friendly outcome shape
  (it is a hard `Refusal`, indistinguishable in the cadence's eyes from
  any other verdict error) -- worth a structured "skipped" status if the
  nightly cadence ships.

## 10. Cleanup

Five scratch registrations (`CommandemAuditValT1`..`T5`), their
`/tmp/commandem-audit-validation/t{1..5}` worktrees, and the calibration
worktree are removed after this document is committed, per the
preregistration's §8 plan. The real `Commandem` registry entry
(`working_dir = "~/Code/Commandem"`) was verified unchanged before and
after.
