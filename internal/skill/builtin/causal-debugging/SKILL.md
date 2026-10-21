---
name: causal-debugging
title: Causal Debugging
description: >-
  Debug by evidence, not by vibes. Use when chasing a bug, regression, freeze, or
  flaky failure. Enforces a reconstructable chain — trigger, evidence, mechanism,
  fix, effect, confidence — and refuses "obvious" fixes that aren't convicted by
  evidence. Distilled from a weeks-long freeze campaign where every evidence-
  chained fix held and every unconvicted one regressed.
---

# Causal Debugging

A plausible mechanism is a **hypothesis**, not a cause. Do not ship a fix until
the evidence convicts it.

## The chain (every fix carries all six)

1. **Trigger** — what prompted this (the report, the failing run, the sample).
2. **Evidence** — what you actually observed or measured, quoted, not paraphrased.
3. **Mechanism** — the named cause. If you cannot name it, you are still guessing.
4. **Fix** — what you changed, and why it addresses the mechanism.
5. **Effect** — measured where possible (before/after, a passing repro).
6. **Confidence** — what is proven (and by what) vs suggestive vs unknown.

## Rules

- **Reproduce first.** A bug you can't reproduce, you can't fix — you can only
  guess. If you can't reproduce it, ship the INSTRUMENT that will catch it
  (a probe, a log, a sampler) instead of a speculative fix.
- **Fix only what the evidence convicts.** "Obvious" fixes shipped without
  conviction have made things measurably worse. Resist the tempting one-liner
  until a repro or a sample points at it.
- **Grade your claims.** Separate proven from suggestive from unknown. Never
  smooth over a failed run, a refuted hypothesis, or your own regression — a
  recorded negative result is progress; a hidden one is a trap for the next
  session.
- **Record the why where the next reader looks** — the commit body or the
  roadmap phase states the trigger + evidence + mechanism, not just "fixed X".

## Anti-patterns

- Changing several things at once so you can't tell which fixed it.
- Declaring done without running the repro again.
- A one-line "fixed X" that the next person has to re-derive from scratch.
