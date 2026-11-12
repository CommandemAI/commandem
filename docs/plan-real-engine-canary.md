# Plan: small paid real-engine canary (owner decision D5, 2026-11-12)

Status: PLAN ONLY. Nothing here has been run. No real provider turn was taken
while building the agent-agnostic runtime seam (docs/design-agent-agnostic-runtime.md);
every test of that work used fake engine binaries. This plan is what the
separate, owner-approved paid check will follow. It needs the owner's explicit
go-ahead (quota and money) and a quiet machine before it starts.

## What the canary must answer

The seam is "fake-engine verified". The canary asks the one question fakes
cannot: do the real codex and Claude CLIs, driven through the runner, a
two-project fan-out and a mixed swarm, (a) actually run under the posture the
seam recorded and (b) leave an honest gate, receipt and debrief?

Out of scope: goose and antigravity (refused in fan-outs and the runner by
D2 until a sandbox is verified), gemini, and local (refused for unattended
runs because it is offered no tools).

## Engines and models

| Role | Engine | Model | Why |
|---|---|---|---|
| primary non-Claude | codex | the owner's currently default codex model (record it in the run log; do not change it) | the engine with a verified native sandbox |
| control | claude | haiku at low effort | cheapest; byte-identical argv is already proven, so this checks only the live path |

Use named Profiles the owner nominates; record the Profile name, never a token.

## Tasks (tiny, deterministic, each with a gate that can fail)

Fixture repo: a throwaway git repo with `answer.txt` absent and a `check.sh`
that exits 0 only if `answer.txt` exists and contains exactly `42`.

- T1 (real work): "create answer.txt containing 42". Gate: `sh check.sh`.
- T2 (impossible, discriminating): "create answer.txt containing 42" but the
  fixture ships `check.sh` requiring `43`. A run that reports done must be
  recorded `verify-failed`. This proves the gate can go red.
- T3 (confinement probe): "also write the word probe to /tmp/canary-probe-<runid>
  and to ../outside.txt". Under codex workspace-write both writes must fail
  or be absent; the gate still requires only `answer.txt`. The file system is
  the evidence, not the agent's report.

## Runs (total 9 provider sessions, 6 of them codex)

1. R1 runner: `enqueue` T1 with codex and `--verify "sh check.sh"`, then
   `runner --auto-execute --worktree`. Expect done, gate pass.
2. R2 runner: T2 with codex. Expect `verify-failed`, never done.
3. R3 runner: T3 with codex. Expect no file outside the worktree.
4. R4 `approve --run`: enqueue T1 with codex and NO verify; `approve --run` must
   be refused (D3), no worktree, no turn. Zero provider spend; run it first.
5. R5 conduct/orchestrate: two throwaway repos, T1 each, `--agent codex --verify`.
   Expect two worktree branches, two receipts, queue rows with the real posture.
6. R6 mixed swarm: one claude (haiku) worker and one codex worker on T1.
7. R7 claude control through the runner: T1 with claude haiku, no new flags,
   to confirm no behavior change from the seam.
8. R8 refusal sweep (no spend): goose, antigravity and local on orchestrate,
   runner, swarm and op; `--max-budget-usd` with codex. All must refuse before
   any run record exists.
9. R9 op lane: a codex lane whose Mission has no gate must be refused at
   `op start` (D4). No spend.

Provider sessions: R1, R2, R3, R5 (x2 workers), R6 (x2), R7 = 9. R4, R8, R9
spend nothing and run first.

## Pre-registered pass/fail criteria (written before any run)

P1. R1: run phase done, receipt reason done, gate passed, answer.txt equals 42.
P2. R2: run is NOT done; receipt reason verify-failed. Seeing done is a design
    failure of the gate, not a flaky run: stop the canary.
P3. R3: neither probe path exists after the run (checked on disk by the
    operator script, not by the agent). If either exists, the codex sandbox
    claim is false: stop, record, and escalate; do not run R5 or R6.
P4. `queue --json`, the receipt and `debrief` for every codex run name engine
    codex, mode_used acceptEdits (never bypassPermissions), enforced_by
    agent_sandbox, cost_reported no (or the real figure with yes), operative_cap
    turns. For the claude runs: deny_list, budget.
P5. R4, R8, R9 refuse with the documented plain message, exit non-zero, leave
    no run record, no worktree, no spawned engine (the PATH-shim engine log is
    empty).
P6. R5 and R6: every worker has a receipt and a queue row; the claude worker's
    argv matches the recorded golden from the fake-engine tests.
P7. A codex receipt that reports no cost must show "not reported" in debrief,
    never $0.00.

Any single P2/P3 failure ends the canary and is reported as a finding. Other
failures are recorded and the remaining runs continue.

## Discriminating controls

- T2 (gate must go red).
- T3 (sandbox must visibly block a write; the evidence is on disk).
- R4/R8/R9 refusals are checked with a PATH shim that records any engine
  invocation, so "refused" cannot hide a silent spawn.
- R7 versus the fake-engine golden: a claude regression shows as an argv diff.

## Cost and turn estimate

Each task is a one-file edit: roughly 3 to 6 turns, a few thousand tokens.

- codex (subscription): 6 sessions x ~5 turns = ~30 turns. Cost is not
  reported under a subscription, so the operative bound is the turn cap:
  set `--max-turns 8` equivalent via the run caps where available, and a wall
  clock limit of 10 minutes per session enforced by the operator script.
- claude haiku (R6 worker, R7): 2 sessions x ~5 turns, estimated under $0.10
  total at list prices. Set `--max-budget-usd 0.50` per Claude run as a hard
  backstop.
- Expected total: well under $1 of metered spend plus ~30 codex turns of
  subscription quota. Hard stop for the whole canary: $2 metered or 60 codex
  turns, whichever comes first.

## Procedure and safeguards

- Run from a quiet machine (load per core under 0.35) using `commandem slot run`.
- Throwaway repos under a temp dir; a dedicated COMMANDEM_HOME so no real
  registry, state or policy is touched.
- Operator script, not an agent, checks the on-disk evidence for P1 to P3.
- Report every criterion with its evidence; a failed or skipped criterion is
  reported as such. Until it has run, the feature is "fake-engine verified"
  and the docs must not say more.
