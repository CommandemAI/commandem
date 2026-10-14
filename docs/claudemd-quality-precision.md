# CLAUDE.md content-quality rubric: per-category precision/recall

> Auto-generated from `internal/claudemdaudit` by `TestClaudemdQualityPrecision`.
> Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_CLAUDEMD_PRECISION_DOC=1 go test ./internal/claudemdaudit/`).

`commandem health`'s `claudemd_quality` check grades a project's CLAUDE.md/AGENTS.md content outside the `commandem brief`-managed block. Three of its seven rubric categories are FUZZY-MATCHING HEURISTICS rather than deterministic structural checks: `stale_path` (does a backtick-quoted token resolve to a real file), `dead_link` (does a markdown link target exist), and `contradiction` (does a sentence's word-overlap with a managed directive suggest it says the opposite). This benchmark measures each one's PRECISION on content GROUNDED in real CLAUDE.md/AGENTS.md across the registered fleet (20 genuinely distinct projects, deduped away from ~150 near-identical git-worktree copies of one document) -- not a controlled, synthetic-only corpus. See `internal/claudemdaudit/corpus.go`'s package doc for exactly how each case was derived and anonymized.

## Headline

- **Overall precision: 15.0%** (TP=3 FP=17)
- **Overall recall: 100.0%** (TP=3 FN=0)
- Categories measured: **3** of 3

## Per-category breakdown

| Category | Scored in grade? | TP | FP | FN | Precision | Recall | Regression floor |
|---|---|---:|---:|---:|---:|---:|---:|
| `stale_path` | no (Informational) | 1 | 13 | 0 | 7.1% | 100.0% | 5.0% |
| `dead_link` | no (Informational) | 1 | 1 | 0 | 50.0% | 100.0% | 45.0% |
| `contradiction` | no (Informational) | 1 | 3 | 0 | 25.0% | 100.0% | 20.0% |

## Why all three are Informational, not tuned

Per the project's standing directive ("scored evals not vibes"): when a measured heuristic falls below its precision floor, the response is to demote it -- not to loosen the matcher until the number looks better. All three categories here measured below an 80% real-world precision floor, so none of them move `commandem health`'s `claudemd_quality` Score/Grade. Each still surfaces as a `Finding` (a genuine hit is still worth a human's attention), marked `informational: true` in `--json` output and rendered with an "(informational, not scored)" suffix in `commandem health`'s message.

- `stale_path` and `dead_link` resolve ONE backtick span or markdown-link target against the filesystem in isolation. Real prose constantly produces shapes that pass the same `contains a '/' or '.'` filter without being a path at all: Go/Swift/Python symbol references (`agents.RunTurn`), API routes (`/api/chat`), absolute system paths (`~/.claude`), domains and emails, glob/brace patterns, bare file extensions, and a bare filename whose directory the surrounding PROSE established but the isolated span didn't.
- `dead_link`'s one real, repeatedly-observed firing (a sibling-project link, correct from a project's PRIMARY checkout) is a worktree-depth ARTIFACT: the same content audited from a `commandem workbench` copy one directory deeper no longer resolves the relative link -- a scan-location problem, not a content defect.
- `contradiction`'s 2-shared-word overlap trigger fires on sentences that merely share common vocabulary ("one", "only") with an unrelated directive, on prose that DESCRIBES compliance rather than violating the rule, and -- because sentence-splitting treats every newline as a boundary -- on fenced code blocks, where each shell-comment line becomes its own candidate "sentence" with no semantic content to contradict anything.

## Scope and honesty

- This corpus measures PRECISION on content GROUNDED in a real fleet scan, not a claim about arbitrary CLAUDE.md content everywhere -- a different fleet's prose style could score differently.
- The real-fleet scan that grounded this corpus found ZERO organic true positives in any of the three categories; each category's Want=true case here is a deliberate construction (so recall is still measurable and the detection mechanism is proven to work at all), not a field-observed hit.
- Four other rubric categories -- `commands`, `secrets`, `size_budget`, and `missing_sections` -- are structural/deterministic rather than fuzzy pattern matches and are out of scope for this benchmark; they stay scored.
