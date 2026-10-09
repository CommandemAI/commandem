---
mission_id: m-e1b3c0b9
---
# Suggestion ratings and manual-clear abandonment

## Trigger, evidence, and mechanism

Lane A was assigned the explicit suggestion-rating control and immediate
abandonment on manual draft clear. The rating control already exists:
`ChatSuggestionRatingBar` exposes Useful, Distracting, and Stale after a
suggestion-backed human send, and `CommandemChat` publishes a correlation seed
with its text removed. Existing outcome tests cover one rating, dismissal,
replacement, and a later manual send. This unit must not duplicate that control.

The remaining gap is that the native editor's clear does not consume the pending
suggestion seed. The editor debounces draft publication by 450 milliseconds,
and the chat only resolves the seed on send, another selection, or destruction.
A general empty-draft observer would also mislabel programmatic clears while a
model-switch send is waiting in `pendingResend`. Observe an actual native edit
to empty instead, without changing submission or draft persistence.

## Preregistered criteria (before controls or implementation)

1. A mounted production `ComposerField`, bound to a chat with an inserted
   suggestion, receives an actual native edit to empty. Before another pick,
   send, or destruction, the journal must contain exactly one `abandoned` row
   for that suggestion/impression. Record the old missing-hook failure first.
2. Typing nonempty text, repeated clears, and later teardown must not create
   duplicate abandonment. A later unrelated send must not be attributed to
   the cleared suggestion.
3. Programmatic send/restore/flush clears must not be treated as manual edits.
   A deferred human send must still resolve its original suggestion as `sent`.
   An incoherent reused editor must not call another scope's lifecycle hook.
4. Each of the existing Useful, Distracting, and Stale choices must write one
   valid `rated` row joined to the sent suggestion. Dismissal writes no rating.
   The visible rating seed contains no suggestion text; the journal contains
   neither the suggested, edited, nor submitted text.
5. Strict and Incognito suggestion seeds must write no persistent row,
   including manual abandonment and ratings.
6. Removing only the new native-clear delivery call must produce an intended
   semantic test failure, not a compile failure. Restore exactly before gates.
   Full unfiltered Swift commit gates must pass; any negative stays recorded.

## Scope and limits

Only the native editor's optional manual-clear callback, the composer call site,
the chat's pending-seed consumption, tests, this ledger, the outdated Mission
600 foundation paragraph, and selected Mission 600 roadmap evidence are in
scope. Existing rating UI, producer families, send/queue/restart behavior,
notification/voice schemas, and provider/backend behavior are unchanged.
Test windows remain at `(-10000, -10000)` and no provider process is started.
No live user rating, productivity, model-quality, mirrored draft winner, or
whole Mission 600 completion is certified by synthetic controls.

## Actual results

- Baseline: the off-screen production native editor mounted and actually
  became empty. The single test failed its two intended assertions: no immediate
  abandonment, then an unrelated send generated `edited` and `sent` for the
  cleared suggestion. Native treatment delivery itself passed. Raw evidence:
  `/private/tmp/commandem-600-manual-clear-baseline.log` (exit 1, 0.965s case).
- After the correction, all 17 initial outcome tests passed (0.408s), covering
  native delivery, nonempty editing, repeated clear, programmatic flush, queued
  send preservation, incoherent scope, three ratings, and Strict/Incognito.
  `/private/tmp/commandem-600-manual-clear-focused.log` retains that run.
- The compiled omission control removed only the production native callback
  invocation, preserving its signature, hook, and assertions. The same mounted
  test failed the same two semantic assertions (0.764s), not compilation or
  treatment delivery. `/private/tmp/commandem-600-manual-clear-omission.log`
  retains exit 1. The field was restored to its exact pre-control SHA256
  `a625d998704717467d0f9952f93ed15e8e4c25ea6b72fc7118be27934b932ca9`.
- Final controls additionally require exact suggestion/impression IDs and no
  second abandonment at chat destruction. All 42 selected tests passed in
  7.287s: 18 outcome tests, 21 mounted mirror-coordination tests, and three
  rating/chip-height tests. Raw evidence:
  `/private/tmp/commandem-600-manual-clear-restored.log` (exit 0).
  The normal commit's full unfiltered Swift hook then passed, as did the secret,
  roadmap, and workbench gates. Its actual external command exited 0; raw
  evidence is `/private/tmp/commandem-600-manual-clear-commit.log`. The hook
  reports PASS but does not expose a full-suite case/skip count, so this ledger
  does not invent one. Post-commit was explicitly DRYRUN (`go_changed=0`,
  `swift_changed=1`): no app install or restart. This final verdict-only update
  leaves the tested Swift bytes unchanged and uses normal documentation gates.

### Criterion verdicts

| Criterion | Verdict | Actual discrimination |
| --- | --- | --- |
| Native clear delivery and exact identity | PASS | Mounted editor actually empty; old hook missing gave two semantic failures, restored hook emits exact seed IDs immediately. |
| Nonempty edit, duplicate clear, teardown, later send | PASS | No event on nonempty edit; one abandonment despite repeat/teardown; later send has no old suggestion attribution. |
| Programmatic/deferred/incoherent boundaries | PASS | Flush emits none; deferred send later emits `sent`; incoherent native clear emits none. |
| Ratings and content exclusion | PASS | Three valid, single-use categories; dismiss is unrated; text canaries absent from journal and observed rating seed empty. |
| Private retention | PASS | Strict and Incognito manual-clear and rating controls write no persistent suggestion rows. |
| Compiled omission, exact restoration, full gate | PASS | Omission produced intended failures; exact restoration, 42-test rerun and full normal unfiltered Swift hook pass. |

Confidence is high for the delivered local callback and categorical journal
effects. This does not measure live user preference, suggestion quality, every
producer family, physical input, or every queued/mirrored lifecycle. Existing
model-switch seed bookkeeping is preserved rather than redesigned; an already
queued send is not retroactively abandoned by editing a later empty composer.
