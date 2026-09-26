---
mission_id: m-91a2edcf
---
# Mission 577: evidence-backed, trainable Matrix

Status: draft implementation contract

## Trigger and evidence

The combined Matrix currently maps Claude, Codex, and Gemini sessions across
projects, but its global node action selects only the project. The graph omits
the historical model/runtime, analysis sees titles and similarity scores rather
than causal artifacts, and rebuilding 261 sessions took about two minutes. Its
"GNN-style" label describes deterministic feature-to-edge processing; no model
is trained or evaluated.

## Product contract

1. A session node always retains project, provider, account, and session id.
   Clicking it opens that exact resumable conversation.
2. Model and runtime come only from recorded provider or Commandem artifacts.
   Absence is rendered as `unknown`, never inferred from current settings.
3. Replay, receipts, runs, context manifests, Mission anchors, and explicit
   structured file references are evidence attached to a session. Shell-command
   path guesses are excluded.
4. Unchanged transcript features and embeddings are cached by content digest;
   a warm refresh reports cache hits and measured duration.
5. Analysis receives bounded evidence summaries and must distinguish observed,
   inferred, and unknown claims.

## Learning contract

Learning is local and opt-in. Operator judgments append to a content-free
feedback ledger. A frozen dataset contains pair features, labels, split seed,
and source revisions. The first learned scorer is an interpretable calibrated
link model over semantic score, lineage, explicit shared files/context/Mission,
provider/model identity, and time distance. It is not marketed as a GNN.

A true message-passing GNN may consume the same dataset only after enough
labels cover multiple projects and providers. No learned scorer becomes active
unless a held-out evaluation beats the deterministic baseline, calibration and
minimum-sample gates pass, and the model/version/metrics hash is recorded.
Activation is explicit and rollback restores the deterministic graph without
rewriting evidence or feedback.

## Verification

- Parser fixtures prove model/runtime provenance and unknown behavior.
- Swift tests prove a global node dispatches exact project/provider/account/id.
- Evidence joins are fixture-tested without transcript content leakage.
- Cold/warm benchmark output proves whether caching improved refresh latency.
- Training tests prove deterministic splits, baseline comparison, refusal on
  insufficient or worse data, versioned activation, and rollback.
- The real Matrix snapshot is inspected at its production sheet size.
