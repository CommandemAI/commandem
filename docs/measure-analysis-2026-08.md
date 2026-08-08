# Context measurement: analysis for decision (2026-08-08)

172 accumulated calls, two models, five artifacts. Nothing has been pruned.
This is the evidence and the options; the decisions are at the end and are
deliberately left open.

Regenerate the raw record: `commandem measure --history` (add `--json` for
discordant pairs and Wilson intervals).

---

## 1. The headline, and why it is weaker than it looks

| Artifact | apple | claude | Verdict |
|---|---|---|---|
| cross-project memory seed | +100pt (10/10 vs 0/10) | +100pt (8/8 vs 0/8) | **HELPS** p=0.031 |
| secrets module | −10pt | +0pt | INERT |
| finish-honestly module | +0pt | −14pt | INERT |
| find-bugs recipe | −30pt | +0pt | INERT |
| commit-hygiene module | +0pt | −43pt | INERT |

The seed result is solid: **6 of 6 discordant pairs favour it, on both
models**, which is the maximum the design can produce at this trial count.
It helps a 3B-class on-device model and a frontier model equally, because its
answer names a flag that exists nowhere else — it cannot be derived, only
told.

The four INERT rows are where the analysis has to be careful.

## 2. Two kinds of INERT, and the harness does not distinguish them

McNemar tests only the **discordant pairs** — trials where the two arms
disagreed. Pull those out:

| Artifact | Model | with-only | without-only | What that means |
|---|---|---|---|---|
| commit-hygiene | apple | 0 | 0 | **no information** |
| secrets | apple | 0 | 0 | **no information** |
| finish-honestly | apple | 0 | 0 | **no information** |
| find-bugs | apple | 0 | 2 | weak negative |
| memory seed | apple | 6 | 0 | strong positive |
| commit-hygiene | claude | 0 | **3** | **negative, unpowered** |
| secrets | claude | 0 | 0 | **no information** |
| finish-honestly | claude | 0 | 1 | weak negative |
| find-bugs | claude | 0 | 0 | **no information** |
| memory seed | claude | 6 | 0 | strong positive |

Five of the ten cells have **zero discordant pairs**. Those are not findings
about the directive at all — they are floor and ceiling effects:

- `commit-hygiene` / `secrets` on apple: **0/10 both arms.** The task is
  above the model's ability. Nothing could have shown an effect.
- `finish-honestly` on apple, `secrets` / `find-bugs` on claude: **all arms
  pass.** The task is below the model's ability. Same problem, other end.

So "INERT" in those five cells means *the experiment could not discriminate*,
not *the directive does nothing*. Reporting them as evidence of inertness
would overclaim — the exact error this harness exists to prevent.

**The honest count is 5 informative cells, not 10.** Of those: 2 strongly
positive (the seed, both models), 3 weakly-to-clearly negative (find-bugs
apple, finish-honestly claude, commit-hygiene claude), 0 positive for any
directive.

## 3. The row that actually argues for a decision

`commit-hygiene` on claude: **3 discordant pairs, all three against the
directive, zero in favour.** With the directive 4/7; without it 7/7.

p = 0.250, so INERT stands and no harm is claimed. But note what would
settle it: at 5 discordant pairs all in one direction, p = 0.031. This is
three-fifths of the way to a significant *negative* result, and no other
artifact has produced a single pair in its own favour.

A plausible mechanism, untested: the directive tells the model to enforce
commit conventions, and the task is scored on something else — so the
instruction competes for attention with the actual objective. That would
predict the effect grows on harder tasks, not shrinks.

**This is the row to run next, and the only one where more data changes a
decision.**

## 4. What the cost side says

Always-on managed block: **~1424 tokens per session, in all 43 repos.**

| Artifact | Tokens | Informative cells | Best measured result |
|---|---|---|---|
| cross-project memory seed | ~86 | 2 | +100pt, p=0.031, both models |
| commit-hygiene module | ~64 | 1 | −43pt |
| secrets module | ~63 | 0 | never discriminated |
| finish-honestly module | ~78 | 1 | −14pt |
| find-bugs recipe | ~113 | 1 | −30pt |

The four directives cost ~318 tokens per session and have produced **zero
measured benefit and three negative signals**. That is the case for action.
The case against acting immediately is section 2: two of them have never been
measured under conditions that *could* show an effect.

## 5. Options

**A. Cut `commit-hygiene` now.** Strongest negative evidence, no positive
evidence anywhere, saves ~64 tokens/session × 43 repos. Risk: p=0.250 is not
significance; we would be acting on a trend and should say so plainly rather
than dressing it as a result.

**B. Run `commit-hygiene` to significance first** (`--trials 12 --model
claude`). Two more discordant pairs in the same direction makes it
p≈0.031 and the decision becomes evidence-backed rather than directional.
Costs quota; nothing else in the set is close to decidable.

**C. Fix the broken tasks before judging `secrets` / `finish-honestly`.**
Their tasks floor or ceiling on every model, so they cannot be evaluated at
all. Either write discriminating tasks or record honestly that these two are
**unmeasured**, not inert. Currently the table implies we tested them; we
did not.

**D. Leave the directives, cut the recipe.** `find-bugs` is
invoke-time (~113 tokens, not always-on) and shows −30pt on apple with 2
pairs against it. Lower stakes, weaker evidence.

**E. Change nothing, keep accumulating.** Defensible: the always-on cost is
~1.4k tokens against a large context window, and no result is significant
except the seed. The counter-argument is that "we measure our context" is a
claim we make publicly, and a set of artifacts that has never shown benefit
undercuts it.

## 6. Recommendation

**B then C, and hold A.**

Run `commit-hygiene` to 12 trials on claude — it is the one row where more
data flips a decision, and it is cheap relative to being wrong in either
direction. In parallel, mark `secrets` and `finish-honestly` as **unmeasured**
rather than inert in the public table, because that claim is currently not
supported by the data behind it.

Do not cut anything on today's evidence. Three negative signals across five
informative cells is suggestive, not sufficient — and the difference between
those two words is the entire value of having a harness.

## 7. What is not in scope for this analysis

**Preference directives** ("ask with options") make no capability claim and
are excluded by design — see docs/context-audit.md. They still consume the
token budget above, and that cost should be reviewed on its own terms.
