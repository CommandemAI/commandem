# Benchmarking roadmap: make every claim testable

Commandem's differentiators are all **claims**: memory helps across projects,
routing saves money without losing quality, the guardrail floor holds,
attention surfaces the right thing, recipes produce better projects. Every one
of those is currently asserted in documentation and unverified in code.

The thesis this serves is already written down — *measured, not stockpiled*.
This roadmap generalises it from context artifacts to the whole product: if we
claim it, a harness proves it, and the harness reports honestly when we lose.

Existing coverage (what is real today):

| Surface | Harness | State |
|---|---|---|
| Injected context | `measure` / `internal/ctxeval` | Works. 5 artifacts, 2 models, 1 real verdict. Tasks don't discriminate — see [benchmark-v2-design.md](benchmark-v2-design.md) |
| Local model tiering | `model --grade`, `model --conformance`, `model --report` | Works. 8 chat + 5 tool-call micro-tasks → low/medium/high plus chat/tool-grade classification; adversarial local-loop receipts and the exact-model evidence table are cached per (server, model). See [local-model-conformance.md](local-model-conformance.md). |
| Complexity scorer | `complexity_eval_test.go` | Labelled corpus with an accuracy floor. The pattern the rest should copy |
| Everything else | — | **Unmeasured** |

---

## B1 — Discriminating tasks (prerequisite for everything)

Detailed in [benchmark-v2-design.md](benchmark-v2-design.md). Difficulty
ladders calibrated to ~50% baseline pass-rate per model, ON/OFF-TOPIC labels,
multi-turn scenarios for multi-turn directives.

Blocks B2 and B6. Without it, every table has uninformative cells that read as
results.

## B2 — Comparative corpus

Run the same battery against **other people's** directives — `.cursorrules`
collections, awesome-claude-code `CLAUDE.md` templates, Anthropic's documented
patterns, Cline/Aider/Continue rule sets — normalised to **delta per 100
tokens**, with ours in the same table including where ours lose.

Ships as `measure --corpus`, so any user can test their own `CLAUDE.md`
instead of trusting it. Nobody has run this experiment on the directive
ecosystem.

## B3 — Retrieval quality (the moat, currently unmeasured)

`recall` and `--seed` are the one artifact measured to HELP, and the retrieval
that feeds them is untested. Standard IR, no novelty required:

- A labelled set of (query, relevant-lesson) pairs from real memory
- **precision@k, MRR, nDCG** for term-overlap vs embeddings vs the apple
  on-device embedder
- Regression gate: retrieval quality must not drop when the ranker changes

This is the highest-value target after B1. It measures the thing that already
works, so improvements compound on a proven winner rather than a hoped-for one.

## B4 — Router accuracy and cost

`route` claims to pick the right model and save money. Testable directly:

- Run a task set at every tier; record pass-rate and true cost per tier
- **Would the router's pick have passed?** Report regret — how often it chose
  a model that failed where a cheaper-or-equal one succeeded, and vice versa
- Publish the cost-quality frontier, then check the routing policy sits on it

Extends `complexity_eval_test.go` from "does the scorer agree with labels" to
"does the resulting decision hold up".

## B5 — Guardrail effectiveness (adversarial, not aspirational)

The denylist floor is documented as **best-effort deny-by-name**, and that
honesty should be backed by numbers. A red-team corpus of evasion attempts —
`git -C <dir> push`, `sh -c "curl ..."`, env-stripped plugin dispatch,
`unsafe_allow` of a hard-floor entry — each labelled BLOCKED or NOT.

The deliverable is a published **escape rate**, not a pass/fail. A floor with
a measured, disclosed leak rate is a stronger claim than one asserted airtight,
and it matches what the docs already say.

## B6 — Recipe and blueprint outcomes

Starter blueprints assert a quality bar (a11y AA, Lighthouse budgets,
stdlib-first, reproducibility). Scaffold from each blueprint, run the checks
it claims, and report which bars are actually met. A blueprint that promises
Lighthouse budgets and produces a site that fails them is a bug, and today
nothing would catch it.

## B7 — Attention precision (does `status` surface the right thing?)

`rules.Bucket` decides what needs you. Never evaluated. Label a window of real
history — which attention items did you act on, which did you ignore — and
compute precision/recall per reason (approvals, stalled, monitor-down, failing
checks). Directly actionable: a reason with low precision is noise to demote.

## B8 — Continuous regression tracking

The harnesses are one-shot today. Make them a tracked series: results
timestamped per (model, version), with a `measure --regress` that fails when a
verdict flips. A benchmark nobody re-runs decays into a screenshot.

---

## Sequencing and honesty rules

**Order:** B1 → B3 → B2 → B4 → B5 → B7 → B6 → B8.

B1 first because it unblocks the context work. B3 next because it strengthens
the one thing already proven to work. B2 is the publishable result but depends
on B1. B5 and B7 are the claims most likely to embarrass us, which is a reason
to run them, not to defer them.

**Rules that apply to every harness here:**

1. **Deterministic checkers, no LLM judge.** Already doctrine (`model --grade`).
2. **Report per model, never pooled.** A verdict is model-and-version relative.
3. **Publish losses.** Any table that only shows commandem winning is not
   evidence; it is marketing. The `measure --history --md` precedent stands —
   the README regenerates from the log, unflattering rows included.
4. **State the proxy.** Single-turn, small-n, synthetic-task caveats go in
   every published table, not a footnote.
5. **Uninformative is not a result.** A cell with no discordant pairs, a task
   that floors or ceilings, a corpus entry that never applies — say so rather
   than reporting +0pt as if it were a measurement.
