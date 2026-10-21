---
name: commandem-fleet
title: Commandem Fleet
description: >-
  Orient and act across a multi-repo fleet with the commandem CLI. Use when a
  task spans several projects, asks "what needs attention," or needs work
  dispatched/planned across repos. Teaches the observe-first workflow (status →
  health → recall) and the safe dispatch verbs (conduct/orchestrate).
---

# Commandem Fleet

You are working inside a fleet of many repos coordinated by **commandem**. Do not
guess the fleet's state — read it. The CLI is the source of truth and every verb
takes `--json`.

## Orient before you act

1. `commandem status` — attention-bucketed view across every repo. Your first
   move on any "what's wrong / what needs me" question.
2. `commandem health [<project>]` — engineering-hygiene audit (roadmap currency,
   hooks, tests, brief). `commandem repos` / `commandem monitor` / `commandem
   queue` round out the sensor net.
3. `commandem recall "<query>"` — cross-project MEMORY. **Recall before solving a
   recurring problem**: the odds are high it was solved in another repo, and that
   lesson is the point of the fleet.
4. `commandem search "<query>"` — parallel git grep across every repo.

## Dispatch work (bounded, guarded)

- `commandem conduct "<goal>" --all|--group|--tag` — decompose one goal into
  tailored per-project tasks and run each as an isolated worktree agent.
- `commandem orchestrate` — bounded parallel fan-out of explicit sub-tasks.

Both are **dry-run by default**; `--execute` spends. Every run is isolated in a
throwaway git worktree under the guardrail floor, and `commandem kill` stops it.

## Rules

- Resolve a project by a positional pattern (exact → unique prefix → unique
  substring), never a `--project` flag.
- Never push, publish, or make a repo public without explicit human approval.
- Update the project's roadmap (`commandem roadmap <project>`) in the same session
  you finish work — a healthy roadmap always names current work.
