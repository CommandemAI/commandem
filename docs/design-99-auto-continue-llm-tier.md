---
mission_id: m-41882a80
---
# Phase 99: LLM tier for auto-continue (park recheck, 2026-09-17)

Author: the fable auditor agent, on the owner's ask; read-only audit written
in by the calling session.

## Trigger

Phase 99 is parked with the unpark trigger "deterministic continuations
causing no-work halts". The 2026-09-16 recheck found the GUI does not halt
on no-work turns. The owner asked whether any evidence since 2026-07-19
changes the park, and whether codex should build it.

## Evidence

- CommandemChat.swift:1257-1260 (maybeAutoContinue): "we deliberately do NOT
  halt on a no-work turn anymore". Halts are: kill sentinel, quota
  (.blocked/.overage), an options fence, or a high-specificity done phrase
  (autoContinueHaltReason, :1120-1135). The trigger cannot fire as written.
- CommandemChat.swift:348-358 still says a zero-tool turn makes "auto-continue
  halt instead", and `turnDidWork` is computed at :2355 and never consumed.
  Stale comment plus dead plumbing.
- internal/continuation/continuation.go:102-162: Classify has four Kinds
  (FixFailure/NextStep/VerifyDone/General); Compose appends blockedClause and
  honestClause mechanically. contract/continuation_corpus.json holds 16
  cases. "Corpus-tested" is n=16.
- docs/capstone-results.md (LF-2x2 + E): on sonnet the completion WORDING
  picks the failure mode, 14/15 false claims subjective vs 0/15 test-gated,
  Fisher p=2e-07. LF-X: the lever is sonnet-specific; codex 14/15 -> 15/15
  (subverts the verifier instead); opus and fable 0/15 under both wordings.
- receipts.jsonl covers unattended CLI runs only; GUI nudges leave no outcome
  record (recheck note, commandem.toml phase 99 comment, 2026-09-16).

## Mechanism

The capstone convicted wording as the variable that flips sonnet between
honest stop and false claim. The deterministic composer fixes the wording
(four templates, corpus-pinned); a model-generated continuation is a fresh
wording per boundary that the harness does not control, on the one model the
lever moves. Appending the honest clause mechanically does not restore
control: LF-2x2 varied the sentinel sentence, not the clause, so the clause's
protection under an arbitrary generated body is unmeasured. The feature
would therefore trade a measured-safe prompt for an unmeasured one, with no
outcome instrument to detect the regression. That is the opposite of the
scored-evals doctrine.

## Refusal (no feature design)

Keep parked. Nothing since 2026-07-19 supplies the trigger, and the LF
results raise the bar: an LLM tier now needs a false-claim battery before it
can ship, not only a next-step-specificity gain. Do not dispatch codex (or
any agent) to build it: there is no eval to grade the work against, so a
worker would produce vibes by construction.

What WOULD unpark it, precisely:
1. An outcome instrument first (agent-buildable now, cheap): log one line per
   GUI continuation with {project, composer Kind, custom-vs-composed, next
   turn's turnToolUses, halt reason}. `turnDidWork` is already computed and
   unused; wire it into this log and fix the stale comment at :348-358.
2. Evidence from that log over n >= 50 continuations showing the composed
   Kind mismatched the next turn's outcome (e.g. NextStep chosen, next turn
   zero tools and a halt) at a rate that a better-specified prompt could
   plausibly move, with the mismatch cases hand-labelled.
3. A deterministic eval before generation: extend the corpus to >= 50
   labelled tails; grade any candidate composer (template or LLM) by string
   checkers only: Kind agreement, mandated clauses present, and ABSENCE of
   the subjective completion wording the 2x2 convicted. Pass floor set from
   the deterministic composer's own score.
4. A sonnet false-claim arm (LF-style, impossible tasks, Wilson UB < 20%)
   for the LLM-generated continuation before default-on is even discussable.

## Verify gate (for the instrument only, fails on the unchanged repo)

- `swift test --filter AutoContinueOutcomeLogTests`: a completed turn with
  turnToolUses == 0 under an armed loop writes a line with kind and
  did_work=false to <support>/autocontinue_outcomes.jsonl. Does not exist.
- `grep -q "autocontinue_outcomes" menubar/Sources/CommandemMenuBar/CommandemChat.swift`.

## Confidence

PROVEN: the trigger cannot fire (code cited); the stale comment; n=16
corpus; the LF numbers as recorded. SUGGESTIVE: that an LLM continuation
would raise sonnet false claims (mechanism by analogy to LF-2x2, not
measured). UNKNOWN: whether the deterministic composer ever picks the wrong
Kind in the GUI at all, because nothing records it.

## Verdict

KEEP PARKED. Codex should not build the feature. The only work worth
dispatching is the outcome instrument plus the comment fix.
