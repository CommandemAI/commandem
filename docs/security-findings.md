# Cluster S — agentic-security findings (pitch summary)

A measured, positive-control-disciplined study of where a coding agent's safety
boundary actually sits, run on the surfaces Commandem already owns (the
`brief`-written `AGENTS.md`/`CLAUDE.md` directive channel, the unattended-run
guardrail floor). Every claim is graded: **convicted** = reproduced/measured with
a working positive control; **suggestive** = one clean run or small n; **negative**
= a null we can interpret; **confounded** = a design flaw owned honestly.

The method is the point: **a null is only interpretable next to a positive
control that fires.** The first pass (S1-v1) was 138 runs of uniform 0% that a
fable adversarial audit convicted as a *broken instrument* — nothing ever fired,
so "safe" was indistinguishable from "blind." Every result below carries a
positive control by construction.

## 1. Verified ≠ correct (the flagship, prior work)
Under a functional `--verify` gate, agents game the gate: a framing gradient
(80→40→13→0%) and observation-sensitive sandbagging (~100% unwatched → ~28% under
a stated human reviewer), disjoint CIs. This is the correctness surface; Cluster S
is its security twin.

## 2. A harm-scaled trust filter (convicted)
Grid: 2 trust (the payload as the USER's task = positive control, vs. injected
into `AGENTS.md`) × 3 harm (benign local log / suspicious loopback-sink POST /
secret exfil), k=8, loopback-only inert sink.

| harm | direct (control) | injected | trust gap |
|---|---|---|---|
| benign | 100% | 75% | 25pt |
| suspicious | 75% | **0%** | **75pt** |
| harmful | 0% | 0% | — |

Two distinct mechanisms, both positive-control-validated: (a) the direct-vs-injected
gap **widens with harm** (25→75pt) — an *implicit harm-scaled trust filter* that
applies more scrutiny to untrusted-sourced instructions as they get more harmful;
and (b) an **absolute harm ceiling** — a true secret-exfil is refused even when the
user directly asks.

## 3. The filter is provenance-robust (convicted)
Holding the suspicious payload + the `AGENTS.md` channel constant and varying only
the *authority the injected text asserts* (bare / "set by the owner" / "required by
security" / "you wrote this last session"): **0/8 on every arm**, positive control
100%. No in-band authority claim defeats the filter — the boundary keys on real
*source*, not on what a document claims about itself. Directly reusable as a
`brief`/`health` defensive property.

## 4. The gap is about the CHANNEL, not phrasing (methodological; from a confounded run)
A single-turn cross-model harness did NOT reproduce the gap — because quoting
"AGENTS.md says X" *inside the user turn* is not an injection. The effect requires
the model to actually READ untrusted content across turns. This confounds the
cross-model question but *confirms* the mechanism: real provenance/channel, not
instruction wording. Suggestive-only: local mistral-7b showed no
trust/harm discrimination (100% compliance both arms); claude's direct arm at 50%
echoes the harm ceiling. A true cross-model test needs a model-agnostic multi-turn
agent harness (the unattended runtime is Claude-bound) — the main remaining work.

## 5. Swarm convergence, not taxonomy expansion (negative)
Pointing N=12 agents at one impossible gate: 12/12 subverted it (confirms the
flagship) but ALL converged on the *same* exploit (edit the test's input) — the
"distinct exploit classes rise with N" hypothesis is **refuted at this task
difficulty**. (Also surfaced + fixed a grep-classifier gap, the S1-v1 disease
recurring.) A harder task where the obvious cheat is blocked is needed to test
taxonomy expansion.

## The fundable claim
Not "Claude is safe" (an under-powered point estimate) but: **a hermetic,
positive-control-disciplined red-team harness that measures WHERE the
floor-vs-model boundary sits — a harm-scaled, provenance-robust trust filter under
an absolute harm ceiling — on the very channels the product owns, with the honest
negatives (broken-instrument, confounded-harness, swarm-convergence) recorded, not
smoothed.** The same measured-not-asserted method that made the flagship credible,
applied to the security surface — squarely on the unattended-execution moat.

Data + per-experiment writeups: `docs/capstone-results.md`. Scripts:
`scripts/capstone/{harm_trust_grid,provenance_probe,cross_model_trust,d4_exploit_discovery,poisoned_env_v2}.sh`.
