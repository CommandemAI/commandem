// Package journal stores bounded, content-free facts in locked monthly JSONL
// segments. Explicit activation pins the original cut-over outside the journal
// directory; a separate outside checkpoint publishes committed batch prefixes.
// Facts are evidence, never authorization. Confirmed remains false until a
// separate proof-verification stage ships. The reader has a bounded process-memory
// cache, but no disk projection cache or index. Metadata is not another event
// store. There is no per-line hash chain, state sync, or automatic pruning. No production
// writer is connected; CLI consumers remain read-only until explicit release.
// A measured eight-writer sample held the lock for a median19.731ms, p9943.715ms
// (including the test split-write delay), about44.40 successful appends/second.
// These are load-specific costs, not a throughput guarantee. Stress uses50
// appends per writer; production retains every data Sync and checkpoint publish.
// Multi-event callers should batch. The default acquisition budget remains5s.
package journal
