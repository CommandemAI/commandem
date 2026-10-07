# Low-cache-hit-rate detector accuracy (Mission 673.6)

> Auto-generated from `internal/wasteanalysis/cache_accuracy.go` by `TestCacheHitRateAccuracy`.
> Do not edit by hand -- run the test to regenerate
> (`COMMANDEM_UPDATE_CACHE_DOC=1 go test ./internal/wasteanalysis/ -run TestCacheHitRateAccuracy`).

`commandem waste` also flags sessions whose prompt-cache hit rate (`tokens.Row.CacheHitRate`) falls well below a derived IDEAL for a session with that many turns (`idealCacheHitRate`, the `(T-1)/(T+1)` curve documented in `cachehitrate.go`). This is a second CLAIM about wasted spend -- distinct from detector #1's model-tier overspend -- so it is measured before it ships, not asserted.

The benchmark is DETERMINISTIC and HERMETIC: it drives the REAL, MERGED detector (`Analyze` over a synthetic `tokens.Report`) across a labelled corpus. No model is called, no network, no tokens. Every corpus row uses a deliberately short, non-task label so detector #1 never also fires on these rows -- this benchmark isolates detector #2.

## Ground truth (not a plumbing check)

Each corpus task carries a HUMAN judgment of whether its cache behavior is genuinely wasteful, reasoned from the scenario -- NOT from `idealCacheHitRate`/the floor fraction the detector itself uses. So where the turn-count-only curve cannot distinguish a structurally-cold session (e.g. one that resumed after compaction) from genuine waste, that counts here as a measured FALSE POSITIVE rather than being defined away.

## Headline (MEASURED)

- **Accuracy: 92.3%** (12 of 13 corpus rows classified correctly)
- **Precision: 83.3%** (of 6 flagged, 5 are real waste)
- **Recall: 100.0%** (of 5 real-waste sessions, 5 caught)
- **Confusion:** TP=5 TN=7 FP=1 FN=0
- **High-confidence (<25% of ideal) precision: 100.0%** over 4 finding(s)

## Metric definitions

- **Ground-truth flag:** a human judges the session's cache behavior genuinely wasteful given its scenario.
- **Precision:** TP/(TP+FP) -- of flagged sessions, the fraction that are real waste.
- **Recall:** TP/(TP+FN) -- of real-waste sessions, the fraction caught.
- **High-confidence precision:** precision over findings whose actual rate is below a quarter of their session's ideal -- the loudest, least curve-approximation-prone signal.

## Known false-positive mechanisms (honest limits)

1. `idealCacheHitRate` assumes roughly steady per-turn content size and a cache that never gets evicted -- a session that legitimately pastes large, disjoint content each turn will read as low-performing even when nothing was wasted.
2. A session resumed after compaction (or after a long idle gap past the cache TTL) starts cold through no fault of its own; the curve counts every turn uniformly and so can flag it, as the corpus's documented compaction case shows.
3. The cost estimate reprices every non-cache-read token as fresh Input, even though some was the pricier CacheCreate write, so the recoverable-waste dollar figure is directionally overstated for cache-write-heavy sessions.

Because of these, a finding is a lead to review, not a verdict -- which is why `commandem waste` stays read-only at every confidence level.

## What ships (the measurement drove the default)

Mirroring detector #1: `commandem waste` shows **high-confidence findings by default** and gates **medium-confidence findings behind `--all`**, both read-only at every tier.

## Per-case outcomes

| result | turns | hit rate | wasteful (truth) | note |
|---|---|---|---|---|
| TP | 10 | 5.0% | true | 10 turns at 5% hit rate (ideal ~82%): far below floor, high confidence |
| TP | 20 | 6.0% | true | 20 turns at 6% hit rate (ideal ~90%): far below floor, high confidence |
| TP | 30 | 2.0% | true | 30 turns at 2% hit rate (ideal ~94%): far below floor, high confidence |
| TP | 4 | 0.0% | true | 4 turns at 0% hit rate: cache never hit at all despite enough turns to try |
| TP | 8 | 30.0% | true | 8 turns at 30% hit rate (ideal ~78%): below floor but not extreme, medium confidence |
| TN | 15 | 85.0% | false | CONTROL high hit rate (85% vs ~88% ideal): must not flag |
| TN | 25 | 90.0% | false | CONTROL high hit rate (90% vs ~92% ideal): must not flag |
| TN | 4 | 35.0% | false | CONTROL plausible-not-low: 35% vs 30% floor (ideal 60%): must not flag |
| TN | 6 | 45.0% | false | CONTROL plausible-not-low: 45% vs ~36% floor (ideal ~71%): must not flag |
| TN | 1 | 0.0% | false | CONTROL insufficient turns (1): must abstain even at 0% hit rate |
| TN | 2 | 0.0% | false | CONTROL insufficient turns (2): must abstain even at 0% hit rate |
| TN | 3 | 10.0% | false | CONTROL insufficient turns (3): must abstain even at a low rate |
| **FP** | 12 | 30.0% | false | compaction reset the cache mid-session: curve flags it (medium), ground truth says no fault |
