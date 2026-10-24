---
mission_id: m-2823edae
---

# Matrix lexical-summary coverage observations

Status: source-qualified additive diagnostic, 2026-10-24, recorded before the ordinary source commit. Baseline, original-control matching and affected normal/race acceptance are qualified below. Later READY receipts record hook, commit and integration outcomes. This diagnostic does not claim multilingual support or a scoring improvement.

## Trigger and current mechanism

The knowledge-graph audit found that the lexical session fallback retains only ASCII word characters. Subsequent source inspection confirms that `internal/sessiongraph/generate.go` tokenizes summaries through `wordSet`, retains only ASCII letters/digits, drops short/stop words and requires at least three distinct retained words for lexical overlap. Non-Latin summaries can consequently become empty, while short ASCII summaries can remain too thin to discriminate. The current scorer provenance describes callback and pair decisions, but does not explain retained summary-token coverage.

There is a separate existing behavior this unit deliberately does not repair: `signature` returns an empty string for thin sets, and the existing signature-frequency map counts that value. Three different thin summaries can therefore meet the existing boilerplate threshold. Diagnosing coverage must not misdescribe such inputs as repeated meaningful text. Changing the suppression rule or improving tokenization would be a separate scoring/compatibility unit.

## Additive observation contract

`GenerateWithOptions` includes an optional `lexical_summary_coverage` object under existing scorer provenance. The object has exactly six fields:

| Field | Meaning |
| --- | --- |
| `tokenizer` | Literal `ascii-word-set-v1`, naming the existing tokenizer rather than claiming language coverage. |
| `summaries` | Number of supplied summaries. |
| `empty_word_sets` | Summaries retaining no meaningful words. |
| `thin_nonempty_word_sets` | Summaries retaining one or two distinct meaningful words. |
| `meaningful_word_sets` | Summaries retaining at least three distinct meaningful words. |
| `repeated_meaningful_summaries` | Summaries whose nonempty, meaningful signature recurs at least the current three-summary threshold. |

The three coverage bins are mutually exclusive and sum to `summaries`. The repeated field is an observational subset of `meaningful_word_sets`. It is not the actual number of suppressed summaries or pairs. Existing `skipped_lexical_pairs` remains a separate record of the current pair-level decision.

Counters are derived from the already computed summary word sets and signatures. No text, path, session identity, inferred language label or new source read is included. Counts apply whether the build uses lexical scoring, compatible embeddings or item-local embedding fallback. They describe available lexical coverage, not recommendation quality, semantic understanding or a language detector's accuracy.

The legacy `Generate` API keeps its historical graph shape with no scorer object. Historical serialized graphs whose optional observation is absent remain unknown; absence must not be presented as zero coverage. No cache/feature/parser/scorer revision changes or retrospective owner-data scans are proposed.

## Empty and single-summary behavior

Current `generate` has no early return based on zero or one input summary: it still builds the word-set loop and finalizes explicit scorer provenance. `Annotate` itself returns early for an empty graph, which does not skip scorer finalization. Therefore these safe proposed expectations do not require changing a return path:

- Nil/empty input with `GenerateWithOptions`: tokenizer still named, all five numeric fields zero; no pairs/edges, effective backend remains `not_scored`.
- One empty summary: total one, empty one, all other counts zero; no pairs/edges.
- One meaningful ASCII summary: total one, meaningful one, repeated zero; no pairs/edges.
- An explicitly configured fake embedding callback is attempted once for one summary, or zero times for no summaries, exactly as today. The observation does not imply that any similarity pair was scored.

These endpoint expectations were appended as an explicit R2 preregistration amendment before the first lexical test execution. The R1 draft is retained unchanged. All three endpoint preconditions completed in the baseline; their missing-observation assertions were three of the ten intended semantic failures.

## Preregistered discrimination and source qualification

The external preregistration freezes five literal fixtures: meaningful distinct ASCII summaries with an unrelated IDF anchor; distinct non-Latin summaries; distinct thin ASCII summaries; genuinely repeated meaningful summaries; and mixed disjoint coverage bins. Fake callbacks return either a valid literal vector or a categorical error. No embedding/model provider is invoked.

The new existing-API tests inspect raw scorer JSON so they compile against unchanged production source. Missing coverage metadata must produce the intended missing-observation failures. Separately, legacy healthy controls require the known ASCII edge, existing thin/template no-edge behavior and absent legacy scorer JSON. Compiler or fixture failure is INVALID. Existing legacy-versus-observed graph comparison strips only scorer metadata and requires all nodes, edges, review pairs, roots and annotations to remain equal.

The root's retained `BASELINE_GRADE.json` reports a natural exit 1 in 1.697 seconds on unchanged production source: fourteen terminal identities, one healthy semantic-control method PASS and thirteen FAIL, comprising ten independent missing-coverage cases plus three propagated parent failures. There was no compile failure, invalid fixture, graph-change assertion, deadline or source drift. This convicts the missing observation, not an inaccurate model or language classifier.

Original-byte treatment matching passed all fourteen identities, naturally exiting 0 in 2.813 seconds. Affected normal and race runs each passed the same 153 terminal test-identity/status tuples with zero failures or skips (27.496 and 40.462 seconds), including all fourteen new controls. Existing scorer/embedding, label/corpus and selected command provenance controls were included; no fitter/provider action was selected. Scoped vet and the private CLI build exited 0. All five owned execution groups closed naturally, with no deadline or source drift in their runner receipts. The retained `AFFECTED_TEST_GRADE.json` records exact identities, durations and results.

These measurements qualify source behavior before the ordinary commit. Hook, commit, integration, any subsequent docs gate and delivery outcomes are recorded separately in READY receipts; they are not inferred from the passing matching run. This is not a full Go/native suite or a real-corpus ranking evaluation.

## Scope and limits

This unit adds explainable coverage telemetry only. Tokenization, stop words, boilerplate decisions, pair thresholds, edge weights, review eligibility, learned features, serving models and routing remain unchanged. It adds no alert, modal, privacy review or automatic response to low coverage.

The observation cannot identify why an owner has a thin summary, measure real-corpus prevalence, establish CJK segmentation or improve multilingual ranking by itself. A later tokenizer change requires separate source-bound discrimination, feature/cache/model compatibility review and approval. No owner history, provider call, fitting, activation, native work, refresh, install or publishing ran as part of this source qualification. A later delivery or publication is a separate recorded action.
