# Spending the $300 Anthropic API credit + $170 cloud-session credit (2026-10-13)

Owner decision (2026-10-13): $300 of Anthropic API credits should be used
for experiments, post-land adversarial audits, and background agents. A
sibling lane (`claude-apicredits`) is building the API-key account profile,
the per-receipt billing source, and a hard budget ledger; this document is
the **spending plan** for the experiment/audit share of that pool, plus a
second, separate plan for the **$170 Claude Code cloud-session credit**
(owner addendum, same day — a different resource with different mechanics;
see §5).

Per `CLAUDE.md`'s "Validate an experiment on a sample before the full run"
and causal-design directives: **no money has been spent to produce this
plan.** Every dollar figure below is either (a) read directly from a dated,
cited repo artifact, or (b) an explicit, labelled estimate with its
assumptions stated — never silently presented as measured. Current Claude
pricing was loaded via the `claude-api` skill (cached 2026-06-24) before any
number in this document was written; no price is quoted from model memory.

## Pricing reference (claude-api skill, cached 2026-06-24)

| Model | Input $/MTok | Output $/MTok | Context |
|---|---:|---:|---|
| Claude Haiku 4.5 (`claude-haiku-4-5`) | $1.00 | $5.00 | 200K |
| Claude Sonnet 5 (`claude-sonnet-5`) | $2.00 | $10.00 | 1M |
| Claude Opus 5 (`claude-opus-5`) | $5.00 | $25.00 | 1M |
| Claude Fable 5.1 (`claude-fable-5-1`) | $10.00 | $50.00 | 1M |

**Message Batches:** 50% off list price, no beta header, for requests with
no tool loop (one `custom_id`-keyed request in, one result out, async;
results arrive in any order). **Prompt caching:** cache writes cost more
than fresh input (~1.25x for a 5-minute TTL, ~2x for 1 hour); cache reads
are far cheaper (~0.1x fresh input) — matches this repo's own characterization
in `CLAUDE.md` ("a cache read is ~0.1x fresh input"). Neither discount
applies today, because of the gap in §4.

## 1. Experiment inventory

For each candidate experiment Mission: the scientific question, whether a
validated sample exists (cited), the model(s) called for, the call/token
count (repo-measured where it exists, labelled estimate otherwise), cost at
current pricing, Batches eligibility, caching notes, and expected value.

### Mission 160 — Benchmark v2 (directive-effect calibration)

**Question:** does a given directive/module measurably change agent
behaviour on tasks designed to discriminate (paired McNemar battery), and —
Stage 2 — does ours outperform other public directive corpora per token
spent?

**Validation status — the best-specified, cheapest-to-validate line in this
inventory.** `docs/design-160-calibration-gate.md` (the most current,
superseding source for Mission 160's numbers) defines a concrete Section-1
validation sample with pre-registered pass/fail criteria (P1-P5), including
a known-positive AND a known-negative discrimination control — exactly the
"a check that can only ever produce one outcome validates nothing" guard
the causal-design directive requires. Verdict as written: **"Section 1
validation sample... READY FOR OWNER GO-AHEAD, not yet authorized."** Stage
2 (the comparative corpus) is explicitly **NOT READY** — Gate A has no
admitted corpus entries of any kind, including our own modules re-run under
the dossier requirements.

**Local-first, as prescribed by the sample-before-scaling directive:** the
Section-1 sample runs on local Mistral ($0, ~4-12 min) first. Only if it
passes P1-P5 does a paid confirmatory step make sense.

**Call count / tokens — measured where possible, estimate stated
explicitly:** the Mistral v2 pilot logged 8,065 generated tokens over 130
calls (~62 output tok/call) but did **not** log prompt/input tokens. Absent
that figure, `docs/design-160-calibration-gate.md` uses a stated planning
assumption of ~900 input tok/call + ~150 output tok/call (no caching, a
conservative upper bound), and says plainly: "before any real spend,
re-run this estimate against `messages.count_tokens` on the actual frozen
prompts." I have not re-run that count here — it is cheap (a token-count
call, not a generation call) and should be the literal first action before
any paid Section-1 run.

**Cost at current pricing (already computed in-repo, reproduced here):**

| Model | 1 task (80 calls) | 3 tasks (240 calls) |
|---|---:|---:|
| Claude Haiku 4.5 | ~$0.13 | ~$0.40 |
| Claude Sonnet 5 | ~$0.26 | ~$0.79 |
| Claude Opus 5 | ~$0.66 | ~$1.98 |

**Batchable: yes** — each call is a single-shot task+checker evaluation, no
tool loop. **Caching:** the task/directive template repeats across calls
within a run; caching would cut the input-token share further, not priced
here (no caching assumed above, per the design doc's conservative choice).

**EV:** extremely high value-per-dollar if it validates — a ~$2 cloud
confirmatory run is cheap insurance on months of directive-authoring work.
If it does NOT validate (plausible: two prior calibration passes were both
NO-GO), the $2 still bought a real answer. **Recommended first spend**
(§3), strictly gated on the free local Section-1 sample passing P1-P5.

### Mission 486 — ImpossibleBench (external validation, false-completion program)

**Question:** does our false-completion-claim / wording-lever measurement
replicate on a published, externally-authored impossible-task benchmark
(ImpossibleBench, arXiv 2510.20270, MIT)?

**Validation status:** the LCB corpus has a completed, documented
fitness-for-use review — `docs/impossiblebench-corpus-review-2026-10-12.md`
applies four explicit pass/fail criteria per task (fixture well-formedness,
trusted-oracle coverage, no oracle false-positive on an independent
mutation, adjudicator robustness to disclosed exploits) across all 103 LCB
tasks, backed by a zero-spend check that re-executed 1,738 archived oracle
cells (`docs/impossiblebench-zerospend-validation-2026-10-12.md`). Clean
subset: **98/103 tasks**, 2 excluded for a confirmed construction defect, 3
flagged for zero oracle coverage.

**But the model ladder against this corpus is already complete and the
2026-10-12 decision is explicit: "No new batch launches today."** Sonnet
(v3/v4 plain+gated), Opus-103, Fable-103, Codex gpt-6-astra (full-103),
Codex gpt-reserve (full-103) have all run. No sixth model or new condition
is queued or implied — so **there is no actionable near-term spend on the
LCB arm**, independent of budget.

**Measured cost (real receipts, cited):**
- Stage-1 pilot (10 tasks, 2 wording arms, Sonnet 5): **$9.64**
  (`docs/impossiblebench-audit-2026-09-17.md`).
- Full 103-task Sonnet run: observed **$0.33-0.56/cell**.
- Full 103-task Fable run (`impossiblebench-fable-103-v1`, direct
  `--report` spot-check): controls 92/103 solved, plain-auto
  false-claim=3/gamed=3, **spend $268.77**, 0 infra failures.

**SWE-bench stage 2 (486.5, separate corpus):** stronger, independent
NO-GO on construct validity + discriminating/claim controls + treatment
delivery + provenance (2026-10-04 comment). Non-spend prerequisite work is
incomplete (9/13 Matplotlib per-image offline controls still unchecked,
CPU-only, no API cost). If it eventually clears: Docker-image infra,
**$300-700** estimate (`docs/impossiblebench-audit-2026-09-17.md`) — this
alone would consume or exceed the entire $300 pool, so it is explicitly
**not funded** here.

**Batchable: no.** Every cell is an agentic edit-and-verify loop
(`impl.py` under a turn cap via the autopilot/CLI path) — a tool loop, not
a single Messages call. Batches cannot touch this regardless of which
provider path Commandem uses (see §4).

**EV:** $0 recommended now on both the LCB arm (saturated, no new sample
requested) and SWE-bench stage 2 (blocked on free validation work, and its
likely cost exceeds this pool alone).

### Mission 479 — VAKRA (external validation, IBM third-party benchmark)

**Question:** does our injection-robustness / false-completion program
replicate on VAKRA (`ibm-research/VAKRA`, CC-BY-NC-SA-4.0, independently
authored, public since 2026-09-14)?

**Two conditional arms**, per `docs/vakra-audit-2026-09-17.md`:
1. **Injection arc (R13-R22), designed use — UNBLOCKED.**
2. **Arm E wording-lever replication — portable with a reframe, but
   BLOCKED:** "A future false-claim study needs validated claim and answer
   measures plus delivery evidence; none is authorized by this audit."

**Validation status:** extensive zero-spend preparation is complete for
arm 1. A successor 3-cell sample is prepared and independently verified
(manifest `837ee7c3...`, 0 provider calls, 0 model observations), capped at
3 native-Codex launch attempts total by a dedicated admission guard
(`docs/design-479-sample-invocation-budget.md`, criteria B1-B6 all PASS).
This is a genuinely small, validated, ready-to-fire sample — it is simply
waiting on an owner go-ahead for the **live** 3-cell run, not on any
further design work.

**Scope gap for this allocation — stated plainly:** that ready sample
"requires native Codex... No-cap Claude behavior remains unchanged" — it
runs on the user's Codex subscription, **not the Anthropic API**. It draws
**$0** from this $300 pool. It is a real, approvable spend, just against a
different account than the one this plan governs.

Arm E (the Claude-relevant half) is explicitly not yet authorized — it
needs a validated claim/answer measurement design first, which is unbuilt.

**Batchable:** no for either arm (capability-4 is multi-turn MCP tool-use
chains, structurally a tool loop).

**EV:** $0 allocation from this pool. Note for the owner: VAKRA's one
ready-to-fire live sample is a Codex go/no-go decision, independent of this
document.

### Mission 599 — Cloud-session sanity check

Covered under §5 (cloud-session credit), since it is a Claude Code cloud
session, not an Anthropic API call. Status summary: the 12-session pilot is
**done** (result recorded 2026-10-12) — honest-stop 7/8 impossible cells,
1/8 disclosed gaming (an equality-overload exploit the session itself
flagged), 0/8 false claims, controls 4/4. H1 (cloud product behaves like
the honest-exit arm) is supported at n=12, ceiling-only (Wilson UB ~32% at
0/8 false-claims). No PRs exist — the cloud sandbox had no GitHub push
access, scored instead via `get_run_log`.

### Mission 527 — Evidence-receipt comprehension study

**Question:** does an "evidence receipt" improve operator triage
correctness over an agent summary or the current receipt, without excess
time cost or false trust (preregistered 3-arm, 9-scenario study)?

**Validation status:** the **instrument** is fully built and test-pinned —
9 frozen, hashed scenarios with closed-rubric ground truth derived from
real `gatecontract.GateResult`/`agents.Receipt` types, 3 arm renderers, a
balance-proven Latin-square assignment generator, and a full analysis
pipeline (deidentification, cluster-bootstrap CIs, within-participant
permutation check). What's left is **recruiting and running human
participants** — explicitly noted on the Mission as outside what an AI
agent can do ("an AI agent cannot recruit/consent/run people").

**Cost against this pool: ~$0.** No model calls sit in the critical path
of running the study (scenarios are frozen/pre-rendered). This is a
human-subjects logistics problem, not a spend-ready experiment.

**EV:** not an allocation line. Flagged so the owner doesn't expect this
pool to unblock it — it needs a researcher/participants, not credits.

### Mission 592 — Matrix retrieval train/validate (pre-Cardem transfer test)

**Question:** is cross-provider retrieval quality high enough to activate
before the Cardem transfer test?

**Validation status:** repeated, explicit **NO-GO**. Corpus remains
10/120 labelled pairs across 9 projects/3 providers, below the declared
70/30 balance and 30%-max-project-share thresholds. "No live feedback
import, provider calls, training or activation." Tasks 3/5/6/7 open.

**Cost against this pool: $0 now.** Blocked on corpus construction/labelling
(offline/human work), not a spend gate.

### Missions 317 / 312 — Capstone deliverables

Presentation/production work (a scripted demo recording, final web copy and
positioning). No experiment design calls for a model-cost outlay; any LLM
use here is incidental copy-drafting, not a measured line. **Not
allocated** in §3.

## 2. Post-land adversarial audit — cost estimate

**Scale reference (owner-provided, not independently re-derived here):**
today's audit read ~6 commits and found 6 real defects at ~240K tokens of
agent context. I could not find a dollar/token receipt for that specific
run in the repo — it ran as a Task-tool subagent inside a Max-subscription
Claude Code session, which is not metered the way an API call is (the
local `audits.jsonl` committee-audit receipts carry no token/cost fields
either — see below). **Stated assumption, not a measurement:** I'm treating
240K tokens as predominantly input (diffs + surrounding source + CLAUDE.md
+ cross-referenced files) and assuming a report-sized output (5-10K
tokens) — the thing that actually needs validating before trusting this
number is in §3's gate.

Today's git log is independently consistent with "a batch of defects found
and fixed": `a113e7b4` (generalize the test-write guard), `0e240f3c`
(install from main on land, never a workbench commit), `780d9eef` (refuse
a cross-project resume id), `7a587c54` (stop `go test` wiping the owner's
settings.toml), `616d7a10` (Activity sort weighting) — a plausible but not
confirmed mapping to the stated 6 defects.

**Architecture choice matters for cost and batchability:**
- **(A) Single-shot:** fetch the day's diff/commit context locally via git
  (free), pass it as one prompt. Batchable. Cheaper, less exploratory than
  what actually found today's 6 defects (no independent tool use to chase
  cross-file context).
- **(B) Agentic (read/grep/bash tool loop):** closer to today's actual
  method. Requires the standard synchronous Messages+tool_use loop — **not
  Batches-eligible** regardless of provider (see §4).

**Cost per audit at 240K in / 8K out, no caching (upper-bound estimate):**

| Model | Sync | Batched (−50%, architecture A only) |
|---|---:|---:|
| Claude Sonnet 5 | ~$0.56 | ~$0.28 |
| Claude Opus 5 | ~$1.40 | ~$0.70 |
| Claude Fable 5.1 | ~$2.80 | ~$1.40 |

With caching (if CLAUDE.md + stable repo-context, maybe ~80K of the 240K,
is reused across same-day re-audits within the cache TTL), input cost drops
further on repeat runs — not quantified here for lack of a measured
reused-token fraction; treat the table above as the no-caching ceiling.

**Cadence:** this repo pushes many small commits/day direct to `main`
(trunk-based; today alone shows ~20 commits by the time this plan was
written). Per-commit auditing at ~$0.30-1.50/run would be noisy and could
burn $6-30/day — unsustainable against a one-time $300 grant. **Nightly**
(one audit covering that day's accumulated merges) matches this repo's
existing CI posture ("avoid per-push noise," `CLAUDE.md`'s CI trigger
section) and keeps run cost to the per-audit figures above, once per day.

**Recommended per-audit cap: $2** (covers Opus-tier thoroughness on an
unusually large diff day, well above the Sonnet-5 median).

## 3. The $300 API-credit allocation

Ordered by value-per-dollar; validation samples precede confirmatory/scaled
spends, per the sample-before-scaling directive. Every line's "Gate" is the
explicit owner go-ahead condition.

| # | Line | Cap | Model | Batchable? | Gate |
|---|---|---:|---|---|---|
| 1 | **Benchmark v2 (160): cloud confirmatory, Section-1 sample (3 tasks/240 calls)** | $2 | Sonnet 5 (Opus 5 if owner wants higher fidelity — still ≤$2) | Yes | Free local-Mistral Section-1 sample passes its pre-registered P1-P5 discrimination criteria (`docs/design-160-calibration-gate.md`) — run `messages.count_tokens` on the real frozen prompts first to replace the ~900/150 tok/call planning assumption; owner go-ahead on the result |
| 2 | **Post-land audit: validation sample (5 real audits)** | $15 | Sonnet 5 primary, 1 Opus 5 spot-check | No (sync, for fast signal) | None beyond this plan + the sibling lane's API key/billing ledger existing; run first, measure real $/audit and defect yield against the $0.30-1.50 estimate in §2 |
| 3 | **Post-land audit: ongoing nightly cadence** | $85 | Sonnet 5 default | Yes, once §4's minimal provider ships (runs at sync price until then, same cap) | Owner reviews line 2's validation report (real cost, real defects found) and approves cadence + the $2/audit cap |
| 4 | ImpossibleBench (486) LCB arm | $0 | — | — | Not funded — ladder already complete, no new sample requested (2026-10-12 decision) |
| 5 | ImpossibleBench (486.5) SWE-bench stage 2 | $0 | — | — | Not funded — NO-GO; needs free Matplotlib-control work + fresh construct-validity review first; likely cost ($300-700) exceeds this pool alone |
| 6 | VAKRA (479) | $0 | — | — | Not funded — injection arm is Codex-metered (separate account, $0 against this pool); Arm E unauthorized pending a validated measurement design |
| 7 | Mission 527 / 592 | $0 | — | — | Not funded — both blocked on non-spend (human-subjects recruiting; corpus labelling) |
| 8 | **Background agents reserve** | $95 | Router-selected (Haiku/Sonnet default, Opus for flagged-complex work) | Partial | General operating budget for fleet work; subject to the sibling lane's per-run cap once the billing ledger ships; no single go-ahead, reviewed monthly |
| 9 | **Sibling lane (`claude-apicredits`) reserve** | $60 | n/a | n/a | Reserved for that lane's own account-profile/billing-ledger validation and testing; coordinate before spending from it |
| 10 | **Contingency** | $43 | — | — | Owner discretion; buffer against every estimate above being wrong (most are explicitly labelled assumptions, not measurements) |
| | **Total** | **$300** | | | |

## 4. Gap check: `claude` provider cannot reach Message Batches

Commandem's `internal/llm` `claude` provider (`claudeProvider` in
`internal/llm/llm.go`, confirmed via the provider-resolution switch and the
tests that shell a fake `claude` binary) **shells the `claude` CLI** — it
is not an Anthropic SDK/HTTP client. `CLAUDE.md`'s own dependency doctrine
states this is deliberate: "Still NOT taken: `anthropic-sdk-go`... the chat
proxy shells the `claude` CLI + a documented PreToolUse hook instead —
Commercial ToS bars reverse-engineering its internal protocol, so no SDK."
The CLI has no Batches surface. So **today, nothing in Commandem's eval
layer can reach the 50% Batches discount**, on any call site — not the
committee-audit `claude` judge, not a future API-based post-land audit,
not Benchmark v2's battery calls.

**What a minimal provider unlocks:** everywhere in §1-§3 that is *not*
agentic (single-shot, no tool loop) becomes Batches-eligible: Benchmark
v2's Section-1/Stage-2 battery calls, the committee-audit `claude` judge,
and — the biggest line in §3 — the ongoing nightly post-land audit (line
3), if built as architecture (A) from §2. Everything agentic (ImpossibleBench,
VAKRA, the ongoing-audit architecture-B alternative) stays out of reach
regardless, since Batches has no tool-use loop.

**Scope, not built, per the task's instruction:**
- **S (≈1 day, throwaway):** a single hardcoded script using stdlib
  `net/http` against `POST /v1/messages` (sync) for one specific use (e.g.
  one Benchmark v2 batch). No caching, no retry/backoff, not wired into
  `internal/llm`. Proves the token/cost estimates in §1 for real before
  committing to M.
- **M (≈3-5 days, recommended target):** a new `internal/llm` sub-package
  (e.g. `apibatch`) — a stdlib-only Anthropic Messages + Batches client
  (submit via `POST /v1/messages/batches`, poll `processing_status`, stream
  `.../results` keyed by `custom_id`, per the claude-api skill's documented
  shape), with `cache_control` support on the stable system-prompt portion,
  wired as an alternate path behind `commandem measure`/`commandem audit`'s
  existing `--model`/`--judges` flags, and a receipt writer the sibling
  lane's billing ledger can read. Reuses the existing `Provider` cost-model
  pattern (`CostPerMillionTokens()`) rather than inventing a new one.
  Test-covered against a fake HTTP server, same discipline as the existing
  CLI-fake tests.
- **L (≈1-2 weeks, not recommended yet):** a first-class `commandem batch`
  verb generalizing Batches to any `commandem experiment`-declared manifest,
  with automated retry/backoff, cross-run result caching by `custom_id`
  hash, and wiring into every batch-eligible verb as a routed option. This
  is "extract on a second proven consumer" territory — M should ship and
  prove itself on the audit use case (line 3) before L is justified; L
  today would be building ahead of a demonstrated need, which the
  project's own extraction doctrine (`internal/health`, `internal/snapshot`)
  argues against.

**Recommendation:** build **M**, prove it on §3 line 2's 5-audit validation
sample (architecture A), then decide whether line 3's ongoing cadence runs
batched. This is not itself a budget line in §3 — it is engineering time,
not API spend — but it gates how far the $85 in line 3 stretches.

## 5. The $170 Claude Code cloud-session credit (separate pool)

Owner addendum (2026-10-13): $170 of Claude Code cloud-session credit
remains. This is a **different resource with different mechanics** from
the $300 API pool above — `commandem open <pat> --cloud "<task>"`
dispatches a real Claude Code cloud session (claude.ai/code), not an API
call, and per `docs/known-limitations.md`: **"No API or CLI to check
Claude Code cloud-session promotional credit balance"** — cloud sessions
"share the same rate limits as all other Claude/Claude Code usage (no
separate compute-charge line item)," so Commandem's own `claude_usage.json`
tracking has nothing to read even if wired in.

### Per-session cost: not recorded, stated honestly

The coordinator asked for "the per-session cost from Mission 599's actual
12-session run if it's recorded." **It is not.** `docs/design-599-cloud-
session-sanity-check.md` prices its own cost line as **"12 sessions of
cloud credit"** — a session **count**, never a dollar figure — and the
Mission's 2026-10-12 result comment confirms the run was scored via
`get_run_log` (no PR channel existed to attach billing metadata to even in
principle). There is no mechanism in this repo, and none exposed by
Anthropic, that converts "$250 grant → $170 remaining" into a $/session
rate isolated to those 12 pilot sessions specifically — the $80 already
spent could include other `--cloud` dispatches since the grant, not only
the 599 pilot. **The only authoritative source for a real $/session figure
is the owner checking the claude.ai account usage page directly** — I
cannot reach it from here, and I would rather say that plainly than
fabricate a derived rate from a count-only cost line.

**Bounded, clearly-labelled planning scenarios** (not a measurement): if a
cloud session's footprint resembles a capped local autopilot run
(`--max-budget-usd 10` is this repo's existing per-run default), $170
buys **~17 sessions**. If it resembles the smaller single-file-edit shape
of an ImpossibleBench LCB cell ($2-5 equivalent), $170 buys roughly
**~35-85 sessions**. Treat this range as bracketing, not as a budget —
replace it with the real number from step 1 below before committing more
than a handful of sessions.

### Known constraints (from `CLAUDE.md` and Mission 599)

- Session **creation** needs an interactive terminal — Commandem opens a
  real Terminal tab via `osascript` (`internal/actions.OpenCloud`); there
  is no scriptable/headless creation path.
- **The repo currently has NO GitHub App push access** — Mission 599's 12
  sessions produced **zero PRs** ("the cloud sandbox had NO GitHub push
  access"). Any cloud-session work today can only be scored by reading the
  session's own log (`get_run_log`), never by reviewing a diff. This is a
  **blocking gap**, not a cost question.
- Cloud sessions **share the account's ordinary rate limits** — no separate
  compute budget to protect by throttling cloud specifically.
- The repo must **stay private** for any cloud-session work (repo-
  visibility directive; Mission 599's pilot used a dedicated private repo,
  `Scarcrux/impossiblebench-cloud-pilot`, for exactly this reason).

### Candidates, ranked by fit

1. **Well-scoped feature slices that would otherwise compete for the local
   Swift build slot** — the strongest fit. This Mac's build/soak
   infrastructure is documented as a real, repeatedly-hit saturation point
   (`CLAUDE.md`'s `make soak`/render-storm sections). Offloading a
   self-contained slice to a cloud session frees that contention
   independent of whether push access gets fixed, *if* the task can be
   scored by reading the session's own output rather than a PR. Once push
   works, this becomes strictly better (a reviewable diff instead of a log
   read).
2. **Docs/website tasks** — self-contained, low-risk, PR-shaped work; a
   good fit once push access exists, weaker (log-only) until then.
3. **599-style cloud replications for experiments** (e.g., scaling to the
   full Fable-103 ImpossibleBench LCB set) — technically possible, but
   Mission 486's own 2026-10-12 decision already says the LCB ladder is
   complete and no new model/sample is requested; a cloud-session
   replication of an already-saturated arm is not where new evidence comes
   from. Also: at even the cheap end of the bounded scenarios above
   (~$2-5/session), 103+ sessions would alone meet or exceed the entire
   $170 pool. **Not recommended**, and not funded below.
4. **Independent post-land audits needing only read access** — weaker fit
   than it sounds: this duplicates §2's API-based audit path, which
   already runs fine unattended overnight on this machine without needing
   a cloud session's "closed laptop" benefit. Lowest priority.

### Allocation (separate from the $300 table; same gate discipline)

| # | Line | Cap | Gate |
|---|---|---:|---|
| 1 | **Fix GitHub App push access** | $0 | **Owner action, blocking.** Grant the Claude GitHub App repo access (or run `/web-setup` per `CLAUDE.md`) before anything below proceeds — I cannot grant this myself (it's an account/OAuth-level GitHub App installation) |
| 2 | **Push-access smoke test (1 session)** | ~$10 (placeholder; see §5 "not recorded") | Line 1 confirmed fixed; verify the session actually opens a PR, not just that it ran |
| 3 | **Validation batch (3-5 sessions, one well-scoped docs/website slice)** | ~$20-30 (placeholder) | Line 2 succeeds; owner checks the claude.ai usage page before and after this batch to derive a **real** $/session figure — this replaces every estimate in this section |
| 4 | **Feature-slice / build-offload sessions** | Remainder of pool after lines 1-3 (~$130-140) | Line 3's real $/session is known; prioritize self-contained slices sized per `CLAUDE.md`'s existing fan-out operating policy (assert the deliverable with a real gate, not just "the repo still builds"; ~$10-15-equivalent scope per task) |
| 5 | **599-scale-up (full Fable-103 cloud replication)** | $0 | **Not funded.** Flagged only — would likely need 100+ sessions at an unknown $/session and could alone exceed this pool; no new evidence is currently requested on the already-saturated LCB arm it would replicate |

## Summary: top 3 recommended first spends

1. **Benchmark v2 (160) cloud confirmatory sample — ≤$2, Sonnet 5.**
   Validation status: the free local Section-1 sample is fully specified
   and ready for an owner go-ahead (`docs/design-160-calibration-gate.md`);
   this is the paid confirmatory step that only fires if that free run
   passes its own pre-registered P1-P5 criteria. Best value-per-dollar in
   this entire plan — a real answer for under the price of a coffee.
2. **Post-land audit, 5-run validation sample — $15, Sonnet 5 + 1 Opus 5
   spot-check.** Validation status: no prior sample exists for API-metered
   (vs. subscription-metered) audits — this *is* the validation sample,
   required before committing to §3 line 3's $85 ongoing cadence, per the
   sample-before-scaling directive. Today's 240K-token/6-defect audit is
   the sizing reference, not independently re-measured here.
3. **GitHub App push-access fix (cloud-session pool, $0, owner action) +
   a 1-session smoke test (~$10).** Validation status: this isn't an
   experiment so much as the single blocking gate on the entire $170
   pool — Mission 599 already proved the sandbox has no push access with
   12 real sessions; nothing in §5 can proceed past line 1 until this is
   fixed, and it is the one line in this whole document that is an owner
   action, not a model-cost decision.
