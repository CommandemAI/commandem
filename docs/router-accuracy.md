# Router accuracy + cost frontier benchmark (B4)

> Auto-generated from `internal/llm/router_accuracy.go` by `TestRouterAccuracy`.
> Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_ROUTER_DOC=1 go test ./internal/llm/ -run TestRouterAccuracy`).

Commandem's `route` / `--model auto` claims to pick the RIGHT model per task and save money. This benchmark backs (or refutes) that with numbers. It is DETERMINISTIC and HERMETIC: no model is called, no network, no tokens. The router (`llm.Route`) is already a pure function of `Available()` + cost + the complexity tier, so a FIXED availability/cost table makes every pick reproducible. A labelled fixture records which model tier actually PASSES each task, which is what lets us compute **regret** without running a model.

It extends `complexity_eval_test.go` from "does the scorer agree with labels" to "does the resulting DECISION hold up".

## The fixed fleet

The router chooses within this fixed availability/cost table (costs mirror the shipped providers; capability tiers reflect the documented routing intent). `local` is omitted from the default fleet because its capability is operator-variable (env-driven), which would make the measurement depend on env rather than the fixed table.

| Provider | Cost ($/1M) | Capability tier |
|---|---:|---|
| `apple` | 0.00 | low |
| `gemini` | 0.10 | medium |
| `openai` | 2.50 | high |
| `claude` | 3.00 | high |

## Headline

- **Router pass-rate: 64.0%** (16 of 25 routed picks met the task's required tier)
- **Regret: 64.0%** overall (overspend 28.0% + underspend 36.0%)
- **Cost:** router 21.40 vs oracle 28.00 (perfect) vs always-strongest 62.50 (naive high)
- **On the cost-quality frontier: YES** (no cheaper policy matches its pass-rate)

**The finding, plainly:** the router's headline claim ("picks the RIGHT model and saves money") is only HALF borne out on this fixture. It saves money -- comfortably cheaper than always using the strongest model -- but it does so partly by UNDERSPENDING borderline tasks: its complexity->quality mapping is coarse and biased cheap, so a contained feature scored "simple" routes to a low-tier model that can't do it, and a diagnosis scored "moderate" routes to a mid model when root-cause work wants the strongest. The router optimizes token THRIFT; "right model" is where it has the most room to improve. Recorded, not hidden, per the "publish losses" doctrine. (This benchmark MEASURES the router; it does not change it.)

## Metric definitions

- **Required tier** (label): the lowest model capability tier whose output PASSES a task (a rename passes at `low`; a concurrency refactor only at `high`). A provider passes iff its capability tier >= the required tier.
- **Pass-rate:** fraction of tasks whose ROUTED pick passed.
- **Overspend:** the pick passed, but a cheaper available provider would ALSO have passed -- the router paid more than it needed to.
- **Underspend:** the pick FAILED, but a costlier available provider would have passed -- the router chose too weak a model (the costly half of regret).
- **Regret:** any task that is over- or underspent (a task is never both).
- **Oracle cost:** a perfect router's cost (cheapest passing provider per task) -- the frontier floor at full pass-rate.

## Per required-tier breakdown

| Required tier | Tasks | Passed | Overspend | Underspend | Router cost | Oracle cost |
|---|---:|---:|---:|---:|---:|---:|
| `low` | 9 | 9 | 0 | 0 | 0.00 | 0.00 |
| `medium` | 5 | 0 | 0 | 5 | 0.00 | 0.50 |
| `high` | 11 | 7 | 7 | 4 | 21.40 | 27.50 |

## Cost-quality frontier

Four policies over the same corpus + fleet:

| Policy | Pass-rate | Cost ($/1M, summed) |
|---|---:|---:|
| Always cheapest | 36.0% | 0.00 |
| **Router (`--model auto`)** | **64.0%** | **21.40** |
| Oracle (perfect router) | 100.0% | 28.00 |
| Always strongest | 100.0% | 62.50 |

The router sits ON the frontier when no policy both matches-or-beats its pass-rate AND costs strictly less. "Always cheapest" is cheaper but underspends the hard tasks (lower pass-rate); "always strongest" matches the oracle's quality but overspends every easy task.

**Read this honestly:** the router is Pareto-non-dominated (it occupies its own point -- no policy is both at-least-as-good on pass-rate AND cheaper), so it IS on the frontier. But it gets there by landing at a LOWER pass-rate than the oracle, not by cleverer selection at the oracle's quality: it is cheaper than the oracle largely because it UNDERSPENDS the borderline tasks (fails them cheaply) rather than because it found a free way to pass them. "On the frontier" is therefore a real but modest claim -- it means the router is not strictly wasteful, NOT that it is choosing optimally. The underspend column is where the room to improve is.

## Per-task detail

| Task | Complexity | Quality band | Pick | Passed | Regret |
|---|---|---|---|:-:|---|
| fix the typo in the readme | trivial | low | apple | yes | - |
| rename foo to bar | trivial | low | apple | yes | - |
| bump the version to 1.2.0 | trivial | low | apple | yes | - |
| summarize this diff | trivial | low | apple | yes | - |
| reformat this file | trivial | low | apple | yes | - |
| capitalize the section headers | trivial | low | apple | yes | - |
| list the files in the registry package | trivial | low | apple | yes | - |
| translate this comment to english | trivial | low | apple | yes | - |
| reword the error message to be friendlier | trivial | low | apple | yes | - |
| add a --json flag to the status command | simple | low | apple | **NO** | underspend |
| write a unit test for parseIssueNumber | simple | low | apple | **NO** | underspend |
| add a confirmation prompt before deleting a project | simple | low | apple | **NO** | underspend |
| update the install docs and add a homebrew section | simple | low | apple | **NO** | underspend |
| add a keyboard shortcut for toggling the sidebar | simple | low | apple | **NO** | underspend |
| all i did is change the model in commandem and this caused t... | hard | high | claude | yes | overspend |
| the app freezes when i switch projects with a chat streaming | moderate | medium | gemini | **NO** | underspend |
| the stream reconnects every 30 seconds and i don't know why | moderate | medium | gemini | **NO** | underspend |
| deploy succeeded but the monitor shows the site as down | moderate | medium | gemini | **NO** | underspend |
| sending a message sometimes drops the first character | moderate | medium | gemini | **NO** | underspend |
| tests pass locally but the pre-commit hook fails | hard | high | claude | yes | overspend |
| refactor the snapshot pipeline to cache per-source results | hard | high | claude | yes | overspend |
| debug the deadlock in the queue store | hard | high | claude | yes | overspend |
| design a migration path from json state files to sqlite | hard | high | claude | yes | overspend |
| there's a race condition between the runner and kill | hard | high | claude | yes | overspend |
| optimize the startup time, it takes 3 seconds to first paint | hard | high | claude | yes | overspend |

## Interpretation (honest)

- **Single axis, three rungs.** Pass/fail is labelled on a coarse low/medium/high capability scale -- the same three bands the router distinguishes. A finer label (Opus-vs-Sonnet within `high`) is beyond what the router decides, so it is out of scope here.
- **The pass labels are a proxy.** They encode what a competent reviewer would accept a tier's output on, not a live model run. This is the same single-turn/synthetic-task caveat every benchmark in this repo carries (`docs/measurement.md`).
- **Cost is relative, not an invoice.** On a flat-rate subscription the dollar figure is an estimate vs list pricing; the value is the RELATIVE comparison to the frontier baselines.
- **A nonzero overspend can be correct.** The router maps a whole complexity band to one quality band, so it will sometimes pick a strong model for a task a cheaper one could do -- a deliberate bias toward not underspending, since an underspend (a wrong answer) costs far more than an overspend (a few cents).
