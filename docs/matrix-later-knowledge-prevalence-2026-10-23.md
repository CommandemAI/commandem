---
mission_id: m-2823edae
---
# Later session knowledge: read-only availability audit

## Trigger and scope

The knowledge-graph audit found that all three provider feature parsers compose graph similarity input from a title and the first meaningful user prompt. Later text already decoded by those parsers is discarded. A proposed explicit-marker extractor was stopped before implementation when its source-availability gate failed. The coordinator then authorized aggregate-only Markdown sensitivity, final-turn discrimination and missing-source metadata checks. No graph behavior, source parser, scorer, model, feedback ledger, cache or owner transcript was changed.

Evidence packet: `codex-matrix-later-knowledge-20261023` in the local orchestration evidence store. Reports contain counts/categories only; transcript text, source paths, session/Profile identifiers and comparison fingerprints were not exported. This document records observations, not permission to fit/activate a model or expand embedding inputs.

## Marker availability: stopped, not shipped

The first counter passed 23 synthetic controls. Of 923 indexed source paths, 237 could be read, and 193 had eligible text in the evaluated provider parser windows: Claude 92, Codex 100, Gemini 1. None contained the preregistered literal line-leading Decision:/Result:/Resolved: syntax. There were 686 missing files and 44 empty/excluded readable sources. This is not a whole-local-population estimate and does not establish absence of natural-language decisions or results.

A separately preregistered sensitivity counter admitted Markdown-equivalent bold, heading and list-prefixed forms. It passed 251 synthetic checks, then re-derived 193 eligible windows from the current indexed cohort. Three windows contained an expanded marker; two met the additional collector bounds, all from Codex. Historical per-source membership was intentionally not retained, so equal aggregate denominators do not prove the exact same sessions or a paired three-session increase. The marker product extractor remains dropped.

## Final-turn discrimination: source diversity, not usefulness

The second counter used the existing Go secrets.Redact before clipping and opaque in-memory comparison keys. It compared first-240-rune final assistant excerpts among sources sharing a redacted normalized first-400-rune opening. A separate normalized title60+opening400 grouping gave the same aggregate group counts; that key is not byte-exact historical Summary.

| Evaluated coverage | Eligible sources compared | Same-opening groups / members | Groups with two or more nonempty assistant excerpts | Groups with distinct assistant excerpts |
| --- | ---: | ---: | ---: | ---: |
| Current parser window | 193 | 28 / 124 | 27 | 24 |
| Full source, confirmed stable EOF | 175 | 23 / 110 | 22 | 19 |

Claude contributed 12/14 diverse current-window groups; Codex 12/14; Gemini had only one eligible source and no per-provider repeated-opening group. Including final user excerpts increased aggregate diverse groups to 26/28 for current windows and 21/23 for confirmed EOF. That describes differing requests/text, not accepted decisions or outcomes.

For 26 of the 175 EOF-complete eligible sources, the redacted bounded final assistant excerpt differed from the current-window final excerpt. Eighteen other eligible sources could not establish full-source finality under the measurement budget. Six eligible sources had no visible final assistant turn. A last-prefix turn is not the final session turn; a differing acknowledgement/chatter excerpt is not necessarily useful knowledge; identical first240 characters can hide later differences.

The run completed naturally in about 28 seconds, read 1,278,310,096 bytes, and retained no source text. Per-file32MiB denial and global-byte checks occur after one bounded readline, so bytes read can overshoot a threshold by one capped line (8MiB Claude/Codex,16MiB Gemini). Over-budget lines were not fed to measurement, and full-source EOF was not invented. The observed global total remained below2GiB and elapsed time below180seconds. These are descriptive counts with incomplete coverage, not a hard-I/O-bound certification or permission to scale.

## Missing-source observations and user-visible consequences

There were 658 missing Claude files and 28 missing Gemini files. All 686 were missing leaves while their immediate parent, recorded provider root and recorded working directory existed. Their current registry associations were ordinary projects, not tagged workbenches. These facts do not identify who removed or moved the files. Proven cause remains unknown; neither cleanup, workbench removal nor project rename was assigned from path spelling.

The global cleanupPeriodDays key was 3650. All missing Claude records were older than30days by indexed modification/activity times, but many present records were too (62/92 by modification time,68/92 by activity). No known indexed timestamp exceeded3650days. The current configured threshold therefore does not explain the missing files; historical settings or other deletion mechanisms remain unknown. Gemini retention was not inferred from Claude policy.

The stored materialized graph contained234nodes. Exact provider/Profile/native-identity correlation found206 with at least one metadata-readable source and28 with only missing sources, all Gemini; none unmatched or ambiguous. Missing inventory entries are not equivalent to visible graph nodes. This is stored projection membership, not a capture of the screen currently displayed.

Source review shows cached global graph admission does not stat transcript paths. Global Matrix opening displays cached data and then requests an ordinary refresh; Reload also requests refresh. A successful complete refresh reconstructs the inventory, removes omitted sources and publishes bounded deletion tombstones. A compatible failed/busy refresh can retain the entire prior inventory. The status stream is not a Matrix cleanup timer. Per-project graph discovery has a separate cache and does not repair the global inventory. Transition planning may use cached identity metadata, but bridge preview/review/delivery re-check source bytes and refuse missing data rather than deliver remembered text.

The index publication timestamp was about25.6days old during the audit. Filesystem timestamps matched that historical publication, and no indexed source timestamp was newer. No successful or failed refresh was executed by this audit. Available state and bounded log checks did not identify why no later publication occurred; no current refresh-attempt ledger established never-attempted versus failure/contention. A lock file's existence or mtime is not proof of a held lock. No fix is claimed without that mechanism.

## Owner-gated next design

An unmarked extractor could append an attributed final visible assistant quote, optionally final user quote, while preserving the opening/title anchor. The owner must choose between current-parser-window coverage (no added transcript read; misses later tails) and an actual-final-session contract requiring separately bounded provider-tail readers. Quotes remain recorded claims, never verified outcomes. The design proposal retains source-bound redaction, explicit partial/unknown coverage and source coordinates; no generated summary or automatic labels.

Any future scoring-input change must preserve valid legacy bridge/display graphs without falsely labeling them as the new representation. It also needs graph-bound learned-feature and review/feedback admission, no old-ledger rewrite, and compatible capture provenance without blindly invalidating historical captures. A heterogeneous generic-opening plus unrelated-final-chatter control must catch spurious similarity cliques; string diversity alone is not validation. No product implementation, provider call, owner reindex, model fitting/activation, native build, install, main landing or push is part of this audit.
