# Waste detector accuracy (Mission 673.4)

> Auto-generated from `internal/wasteanalysis/accuracy.go` by `TestWasteAccuracy`.
> Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_WASTE_DOC=1 go test ./internal/wasteanalysis/ -run TestWasteAccuracy`).

`commandem waste` flags sessions whose Claude model family OUTRANKS the family commandem's own complexity-aware routing policy would pick for the session's task (`llm.EstimateComplexity` -> `QualityForTier` -> the low/medium/high -> Haiku/Sonnet/Opus tier the router and pricing table already encode). This is a CLAIM about wasted spend, so it is measured before it ships, not asserted.

The benchmark is DETERMINISTIC and HERMETIC: it drives the REAL detector (`Analyze` over a synthetic `tokens.Report`) across a labelled corpus. No model is called, no network, no tokens.

## Ground truth (not a plumbing check)

Each corpus task carries a HUMAN judgment of the lowest Claude family that would do it well (a typo-fix on Haiku; a deadlock debug on Opus). The "this overspent" label is computed from that warrant vs the family actually used -- NOT from what the detector decides. So where the shipped complexity scorer under-rates a task (its documented cheap bias, see router-accuracy.md) and the detector flags a session a human would not call wasteful, it counts here as a measured FALSE POSITIVE rather than being defined away.

## Headline (MEASURED)

- **Accuracy: 84.0%** (21 of 25 corpus rows classified correctly)
- **Precision: 69.2%** (of 13 flagged, 9 are real waste)
- **Recall: 100.0%** (of 9 real-waste sessions, 9 caught)
- **Confusion:** TP=9 TN=12 FP=4 FN=0
- **High-confidence (gap>=2) precision: 100.0%** over 6 finding(s)

## Metric definitions

- **Ground-truth flag:** the actual family outranks the human-warranted family.
- **Precision:** TP/(TP+FP) -- of flagged sessions, the fraction that are real waste. The number that matters most: a waste claim that cries wolf is worse than one that misses some.
- **Recall:** TP/(TP+FN) -- of real-waste sessions, the fraction caught.
- **High-confidence precision:** precision over gap>=2 findings only (Opus on a low-band task), the loudest and least cheap-bias-prone signal.

## Known false-positive mechanisms (honest limits)

1. The task text is only the session's FIRST user message; a session that opens trivially but becomes a deep refactor is a false positive by construction.
2. `llm.EstimateComplexity` is coarse and biased cheap, so contained features scored "simple" make the detector expect Haiku and flag an appropriate Sonnet run. This is the dominant FP class and is represented in the corpus.
3. The dominant-family label can hide a session that used an expensive model for only a few turns.

Because of these, a finding is a lead to review, not a verdict -- which is why `commandem waste` is read-only and never auto-acts.

## What ships (the measurement drove the default)

Overall precision (~69%) is too noisy to present every finding as trustworthy waste unprompted, but high-confidence precision is clean (100% here). So `commandem waste`:

- shows **high-confidence (gap>=2) findings by default** -- the signal that cleared the 90% bar;
- gates the noisier **medium-confidence (gap==1) findings behind `--all`**, with a caveat;
- is **read-only** (never writes, never spends, never auto-acts) at every confidence level;
- always carries the per-finding `confidence` field in `--json` so a consumer can filter.

This is the task's "ship opt-in if it doesn't clear a sane floor" instruction applied per-confidence-tier rather than wholesale.

## Per-case outcomes

| result | prompt | actual | warrant | note |
|---|---|---|---|---|
| TP | fix the typo in the readme | Opus | low | trivial on Opus (gap 2) |
| TP | rename foo to bar | Sonnet | low | trivial on Sonnet (gap 1) |
| TP | summarize this diff | Opus | low | trivial on Opus |
| TP | bump the version to 1.2.0 | Sonnet | low | one-liner on Sonnet |
| TP | reformat this file | Opus | low | mechanical on Opus |
| TP | capitalize the section headers | Sonnet | low | mechanical on Sonnet |
| TP | translate this comment to english | Opus | low | translate on Opus |
| TP | list the files in the registry package | Opus | low | lookup on Opus |
| TN | fix the typo in the readme | Haiku | low | CONTROL trivial on Haiku (a 'flag all trivial' bug flags this) |
| TN | rename foo to bar | Haiku | low | trivial on Haiku (match) |
| **FP** | the app freezes when i switch projects with a chat st... | Opus | high | CONTROL diagnosis on Opus (a 'flag all Opus' bug flags this) |
| TN | refactor the snapshot pipeline to cache per-source re... | Opus | high | CONTROL refactor on Opus (match) |
| TN | design a migration path from json state files to sqlite | Opus | high | design on Opus (match) |
| **FP** | the stream reconnects every 30 seconds and i don't kn... | Opus | high | diagnosis on Opus (match) |
| TN | debug the deadlock in the queue store | Haiku | high | CONTROL underspend: deadlock on Haiku must NOT flag |
| TN | there's a race condition between the runner and kill | Sonnet | high | CONTROL underspend: race on Sonnet must NOT flag |
| TN | optimize the startup time, it takes 3 seconds to firs... | Haiku | high | CONTROL underspend: optimization on Haiku must NOT flag |
| **FP** | add a confirmation prompt before deleting a project | Sonnet | medium | cheap-bias FP risk: contained feature on Sonnet |
| **FP** | add a keyboard shortcut for toggling the sidebar | Sonnet | medium | cheap-bias FP risk: contained feature on Sonnet |
| TP | add a confirmation prompt before deleting a project | Opus | medium | contained feature on Opus (overspend vs Sonnet) |
| TN | add a --json flag to the status command | Other | low | CONTROL unknown family must be skipped |
| TN | --- CONTINUING FROM PREVIOUS SESSION ebd7 ---
keep go... | Opus | high | CONTROL continuation banner must be skipped |
| TN | Caveat: The messages below were generated by the user... | Opus | high | CONTROL local-command caveat must be skipped |
| TN | <browser_instruction>navigate to the page and read it... | Opus | high | CONTROL system/tool preamble must be skipped |
| TN | ## Cross-project lessons (commandem memory)

- [Heart... | Opus | high | CONTROL autopilot --seed memory block must be skipped |
