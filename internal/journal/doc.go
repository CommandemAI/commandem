// Package journal stores bounded, content-free facts in locked monthly JSONL
// segments. Facts are evidence, never authorization. Confirmed remains false
// until a separate proof-verification stage ships. The journal is not synced,
// and has no run events, per-line chain, cache, index, or automatic pruning.
package journal
