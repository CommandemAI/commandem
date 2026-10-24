---
mission_id: m-2823edae
---

# Refuse incomplete Claude transcript feature scans

## Trigger and conviction

The knowledge-graph audit identified a parser admission gap: `ParseSession` could return a successful feature prefix when `bufio.Scanner` had stopped on an oversized token. This unit qualifies that source mechanism on synthetic transcripts and persisted caches; it does not establish that an owner's transcript encountered it.

The preregistered unchanged-source controls completed with three intended failures and five healthy methods. The library control delivered a valid JSON token larger than the configured 8 MiB scanner limit, after a healthy title and two UUID-bearing records. A separately configured scanner witnessed the token error. `ParseSession` nevertheless returned the partial features without an error. Two command-level controls then showed that a current-fingerprint `claude-v2` global inventory entry and a project feature-cache entry could retain those falsely valid features. Normal EOF, the existing 200-UUID prefix, small invalid JSON/title/no-UUID handling, and healthy global/project cache reuse were the five healthy opposites.

The initial matching sample passed all ten selected methods: the original four library controls and six command controls, including two explicit epoch/migration controls. All three additional library controls also passed in the final normal and race runs, pinning the categorical error, zero partial return, parser epoch and unchanged open-error cause. Both final runs passed the same 476 identities and skipped the same two explicitly opt-in synthetic cost checks. Vet, a private CLI build and the documentation Mission-ID guard passed. Exact commands, identities and source pins remain in the root evidence packet. Ordinary commit-hook outcomes are recorded there after the source commit completes.

## Mechanism and change

`internal/sessiongraph/generate.go` previously ignored `Scanner.Err`. Its loop also called `Scan` before checking the record cap. Checking the error alone would therefore introduce a second error: an oversized 201st UUID-bearing token could reject an already accepted 200-record prefix.

The loop now checks the existing record cap before calling `Scan`. If the scanner fails before that prefix is accepted, the function returns exactly `SessionData{}` and the fixed exported `ErrIncompleteSessionScan` value (`sessiongraph: transcript feature scan incomplete`). No partial lineage/similarity fields, transcript path, content or underlying read-error text accompany that categorical error. File-open errors preserve their existing cause. Small invalid JSON remains best effort, and title/model/first-meaningful-prompt behavior is unchanged.

The cap still counts 200 UUID-bearing user/assistant records. It is not a bound on total lines, bytes, elapsed time or all messages: invalid JSON, title rows and no-UUID records do not consume it. The scanner token limit remains 8 MiB, and buffered reads can read ahead. An accepted prefix is not certification of a complete transcript. The separate picker summary parser remains best effort; this change governs Matrix feature admission, not picker metadata.

## Cache compatibility and ordinary refresh

The shared `sessiongraph.ClaudeFeatureParserRevision` is `claude-v3-complete-prefix`. Project feature-cache Get/Put and the global inventory visitor use the same revision instead of three independent `claude-v2` literals. A successful ordinary normal refresh therefore reparses old Claude feature entries rather than admitting their previous successful prefix solely because the source fingerprint still matches. Healthy entries are stored under the current epoch. Codex and Gemini parsing are unchanged.

Global inventory records retain the new parser revision, fingerprint and validity result. A current unchanged invalid record can be a subsequent inventory hit, while `projectMatrixIndex` excludes it from graph input. This does not mean all invalid inputs are warm-memoized: the project gather path skips a failed parse without replacing the old feature-cache value. Repeated project gathers can therefore reparse the same invalid source. This unit adds no negative cache, deletion, eviction or cache-write policy.

Existing compatible historical inventories/projections are not erased or relabeled by this parser epoch change. Cached-only consumers may keep historical admitted features until an ordinary normal refresh reconstructs them. No inventory schema, projection, scorer, link-label or capture-feature revision is bumped; no historical bridge is deliberately invalidated. No owner refresh or owner transcript rescan, provider call, fitting or serving activation occurs in qualification. All refreshes and reparses use finite private synthetic fixtures.

## Measured scope and confidence

The synthetic malformed project fixture's first and repeated refusal observations were 0.002218 s and 0.002863 s. These are informational measurements of that one fixture on the sampled host, not a latency bound, an owner-data estimate or evidence of negative caching. The token/count limits above do not provide a general wall-clock guarantee.

Proven by the preregistered baseline and matching sample: within-window scanner errors were previously admitted as successful partial features, legacy current-fingerprint caches could preserve that admission, the new parser refuses it, and the healthy prefix/cache opposites remain accepted. The final affected normal/race results are qualified; the READY packet records the exact source pins, source-qualified child task and subsequent ordinary commit-hook outcome. This remains SOURCE_READY work while peer auth delivery holds main integration and installation. The sessions.go freshness pin is deliberately pending the future exact integrated hash. No main integration, installed delivery or observed owner incident is claimed.
