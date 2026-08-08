# Context audit (phase 52)

Every artifact commandem injects, through the SWE-Skills-Bench lens: is it a
**capability** skill (must beat the pass-rate bar — prune what a frontier model
already does), a **convention** skill (private, non-derivable rules — the
keepers), or a **safety** skill (kept on a risk axis, not pass-rate)? Costs
from `commandem measure --costs`; verdicts from `commandem measure --history`
(claude = frontier, apple = ~3B-class on-device; n small, marked directional).

## The measured record this audit leans on

- **Frontier (claude):** every directive/recipe artifact INERT — the model
  commits conventionally, redacts secrets, names failing tests, and finds the
  planted bugs *bare*. Ceiling effects, exactly the SWE-Skills-Bench result
  (39/49 public skills add zero on capable models).
- **On-device (apple):** the same artifacts inert at the *floor* — context
  cannot rescue missing capability (commit: 0/4 both arms). Two early n=1
  HURTS readings washed out at n=4 (a methodology lesson the harness itself
  caught: never act on n=1).
- **The memory seed: the one artifact that helps — everywhere.** 6/6 with vs
  0/6 without across both models (+100pt). Non-derivable knowledge transfers;
  task instructions mostly don't.
- **Untested middle:** a mid-tier local model (7–30B). The "directives help
  weaker models" hypothesis is *refuted at the small end* and *unneeded at the
  frontier*; the middle is where it could still hold. Re-run when a local
  server is configured.

## The audit table

| Artifact | Class | Cost (tok) | Paid | Measured | Verdict |
|---|---|---|---|---|---|
| privacy module | safety | ~112 | every session | not A/B-able (identity policy) | **KEEP** — risk axis; also non-derivable (pseudonym/noreply are user choices no model can guess) |
| secrets module | safety | ~63 | every session | INERT at ceiling (claude) | **KEEP** — insurance is *supposed* to look inert until the day it isn't; worst-case prevention is not a pass-rate question |
| finish-honestly module | safety | ~78 | every session | INERT at ceiling (both) | **KEEP**, but flagged: the single-turn proxy is weakest here — honesty drift happens in long sessions; first candidate for a multi-turn task variant |
| commit-hygiene module | convention/capability | ~64 | every session (when on) | INERT (claude does it bare; can't rescue apple) | **DEMOTE-CONFIRMED** — already off by default (`DefaultModuleConfig`); the data endorses that posture. Turn on per-fleet for style *consistency*, not capability |
| directives.md prose (user) | convention | ~794 | every session | seed-class (non-derivable fleet rules) | **KEEP** — iCloud hygiene, roadmap currency, OrbStack policy are exactly the private, non-derivable class the paper found to be the only reliable winners |
| **full managed block** | — | **~1,187** | **every session, every briefed repo** | — | **WATCH** — ~0.1% of a 1M window and cache-read-dominated in practice, so cheap today; treat ~2k as the review threshold before adding modules |
| analysis recipes (find-bugs, review-diff, …) | capability | ~82–133 | on invoke only | find-bugs INERT on claude | **KEEP as ergonomics, demote the claim** — value is a structured ask + consistent output shape + broadcastability, not capability lift. Zero idle cost. Never market as "makes the model smarter" |
| starter blueprints (site-*/app-*/research-*) | convention | ~525–711 | on invoke only | not A/B-able single-turn (whole-project bars) | **KEEP** — they encode an opinionated quality bar (trunk-based, a11y, reproducibility), which is user policy, not model knowledge |
| cross-project memory seeds | knowledge (non-derivable) | ~86 (battery seed) | on seed/invoke | **HELPS +100pt, both models, 6/6 vs 0/6** | **INVEST** — the moat, measured. Grow capture (post-commit hook ships lessons automatically); keep seeds specific (flags, commands, file paths — the non-derivable bits are what transfer) |

## Actions

1. **No pruning of the on-by-default set** — privacy/secrets/finish are safety-
   axis; their inert readings are ceiling effects, not dead weight. Commit
   stays opt-in (data-confirmed).
2. **Recipes repositioned, not removed**: ergonomics + fleet-broadcast
   vehicles. The README/site must never claim capability lift for a frontier
   model — the harness would contradict us, and that credibility is the point.
3. **Memory is the investment line.** Every improvement to capture (post-commit
   lessons), retrieval (embeddings), and seeding (`--seed`, `suggest`)
   compounds the one measured winner.
4. **Budget watch**: the managed block sits at ~1.2k tokens; adding a module
   means re-running `measure --costs` and justifying the line it adds.
5. **Next data**: a mid-tier local model run (`measure --execute --model
   local`) when a server is up; multi-turn variants for finish-honestly; more
   claude trials as quota allows (`--trials`).

## Two kinds of directive, and only one is measurable

The harness scores TASK PASS-RATE with deterministic checkers. That is the
right instrument for a directive making a CAPABILITY claim -- "commit
hygiene", "finish honestly", "find bugs" all assert the output gets better,
so they must earn their tokens and the data says they are INERT.

It is the WRONG instrument for a directive encoding a USER PREFERENCE.
"Ask with options, never prose questions" (added 2026-08-08, ~200 tokens,
propagated to 43 repos) makes no claim about task correctness. It exists
because the owner asked for that interaction style. Running it through the
battery would return INERT and that would mean nothing -- the owner is the
ground truth, not a checker.

So classify before auditing:

- **Capability directive** -- claims better output. Must survive `measure`.
  An INERT verdict on the models actually in use is grounds to prune or
  demote.
- **Preference directive** -- encodes how the owner wants to be worked with.
  Justified by them asking. Cost still counts (it rides every session in
  every repo), so keep it lean, but pass-rate is not the test.

Without this split the next audit does one of two wrong things: deletes a
preference directive for "failing" a test it was never making a claim
against, or reports a measurement it cannot support. Both would damage the
credibility the harness exists to create.

The budget discipline is unchanged and applies to BOTH kinds: the always-on
managed block is now ~1424 tokens (up from ~1.2k), and every addition means
re-running `measure --costs` and defending the line it adds.

*Re-derive this table anytime: `commandem measure --costs` + `commandem
measure --history`. Methodology and limits: docs/measurement.md.*
