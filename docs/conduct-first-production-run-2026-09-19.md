# First production `conduct --execute` run — 2026-09-19

## Question

Has the conductor completed a real multi-project run through decomposition,
isolated dispatch, verification, receipts, and Integrate, and what does the run
show about the product rather than the architecture?

## Scope and safety boundary

Only Commandem passed all 15 fleet health checks. Every other registered primary
checkout was dirty, so the run used `--force` on three explicit projects but
kept the task read-only and dispatched into isolated worktrees. The requested
gate was `git diff --quiet`, with four turns and a $1 per-project ceiling on
Claude Haiku at low effort.

Goal:

> Design a cross-project evidence taxonomy: audit how each selected project's
> tracked README explains agent verification and unattended-work evidence,
> compare contradictions across all three projects, and synthesize one
> consistent terminology recommendation. Inspect only; do not edit files.

## Dry-run evidence

The decomposition call completed in about nine seconds and chose the three
requested projects, but its task text was identical for Claimem, Commandem, and
Pathem:

> Audit README for how it documents agent verification and unattended-work
> evidence terminology

This proves routing and structured-plan output. It does **not** prove tailored
decomposition; the first real sample was generic.

## Execute evidence

The dry-run assignments were replayed verbatim with `--assign` so execution did
not silently change the reviewed plan.

| Project | Run id | Result | Turns | Recorded worker cost | Branch |
|---|---|---:|---:|---:|---|
| Claimem | `1789799846-d4e8a42c0dd8` | verified | 1 | $0.098158 | none |
| Commandem | `1789799846-1d42d4b41c30` | verified | 1 | $0.6098491 | `polaris/conduct-Commandem-20260919-023726-2-4cb1` |
| Pathem | `1789799846-489bd714caaa` | verified | 1 | $0.1111061 | none |

Recorded worker cost was $0.8191132. The receipt schema does not attribute the
separate decomposition and Integrate calls, so this is not a complete invoice.
All three source checkouts retained their pre-run status.

Integrate completed and posted board event `1789800055107795000-1`. It correctly
distinguished the two application repositories from Commandem and summarized
gaps in Commandem's receipt and verification documentation. That is the first
recorded production synthesis.

## Negative result: the read-only gate was vacuous

The Commandem worker ignored “Inspect only; do not edit files,” created and
committed `docs/README-audit-verification-evidence-terminology.md`, and produced
a branch diff of 293 inserted lines. The receipt still said `verified`, and its
post-hoc grade only checked Go build, vet, and formatting.

Mechanism: `git diff --quiet` ran after the worker committed. It established a
clean worktree relative to `HEAD`; it did not establish zero divergence from the
run's base commit. A clean post-commit worktree is therefore not a no-change
proof. The global policy also logged the owner's broad `unsafe_allow` entries as
permitted during each worker spawn, so the natural-language “read-only” request
was the only edit constraint.

The generated branch is evidence and must not be merged. Phase 501 tracks an
enforced read-only mode that compares the final branch and untracked files with
the captured base rather than trusting prompt compliance or `git diff --quiet`.

## Claim grade

- **Proven:** real three-project dispatch, isolated worker runs, three durable
  receipts, per-worker cost and timing, successful Integrate, durable board
  synthesis, source checkouts preserved.
- **Refuted:** first-run decomposition was project-tailored; `git diff --quiet`
  enforces a read-only task.
- **Still unproven:** a write-producing conduct run whose project branches are
  reviewed and merged; complete cost attribution including planner and
  Integrate calls.
