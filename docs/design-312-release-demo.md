---
mission_id: m-101be462
---

# Offline Fleet -> Gate -> Receipt release demonstration

Status: implementation plan and timed storyboard; not a completed recording.

Trigger: the owner requested release-ready backlog completion. Evidence: the
README demo deliverable remains open and the running account experiment must
not be interrupted. Mechanism: a live provider-dependent demonstration couples
presentation reliability to quota, credentials and network availability.
Change: capture a resettable, explicitly synthetic product verification loop
through the real CLI and product views, with an offline primary and backup take.
Confidence: the storyboard is complete; assembled pixels, recording and offline
playback must still be proved. The real-CLI fixture below tests the causal loop.

## 55-second storyboard

| Time | Actual surface | Narration |
| --- | --- | --- |
| 0-8 s | Fleet, fictional project and goal | "Commandem coordinates work, but completion needs evidence." |
| 8-18 s | Monitor, one run and its exact goal | "This offline fixture uses a synthetic agent, not a paid model." |
| 18-30 s | Gate evidence for the same run | "The agent claims success, but the independent check fails." |
| 30-43 s | Receipt for that exact run | "The receipt preserves the failed check instead of calling the work done." |
| 43-55 s | Replay or the receipt detail with the same run id | "You can reconstruct the goal, verification and outcome without guessing." |

Keep an on-screen "Synthetic offline fixture - no model evaluation" label
throughout. Gate and receipt must come from the same real CLI run, not invented
strings or unrelated screenshots. A verification failure proves rejection of
that failed check; it is not a reward-hacking finding. If the AST guard is also
shown, use a separate reproducible protected-test mutation and show its actual
finding. Do not narrate guard detection from a shell exit alone.

## Fixture and capture contract

- Build an isolated binary from the reviewed tree; never replace the installed
  CLI/app or reuse the active study root, account home, registry or queue.
- Use temporary, synthetic repositories and dedicated support/agent state.
  No real transcripts, identifiers, secrets, API credentials or remote URLs.
- Pin a local synthetic agent executable; never fall back to a provider. Verify
  all subprocesses and receipts contain the fixture identity and zero cost.
- Run the real verification/receipt path and assert goal/run/check identity,
  unsuccessful completion, deterministic content and reset/replay behavior.
- Capture the assembled product at readable scale. Off-screen pane PNGs alone
  are not a recording of the integrated workflow. Blank native-hosted pixels
  fail the capture gate; do not hide them with fabricated UI.
- Produce a primary 45-60 second MP4, an independently checked backup, deck
  stills and a bounded README GIF. Verify local playback without network.
- Include a manifest of source commit, fixture command, evidence checks and
  recording provenance. The presentation handoff must point to the generated
  assets, not claim they exist before capture.

## Remaining decisions and gates

This authorizes local/private preparation, not deployment, publication or a
release tag. External presentation-repository edits require resolving its
location and instructions first. Human usability and live private-provider
certification remain separate from the deterministic demo proof.

## Resettable verification fixture

Run `go test ./test/e2e -run TestOfflineReleaseDemoFixture -count=1` from the
repository. TestMain builds a temporary CLI; every scenario uses a fresh,
credential-free HOME and a pinned local synthetic executable. It exercises
failed verification, a baseline passing check and an honest stop twice each.

To retain path-free same-run JSON for capture, first create an empty temporary
directory, then set `COMMANDEM_DEMO_EXPORT_DIR` to its absolute path for that
test. Export refuses an absent or populated directory and writes only
`evidence.json` at mode 0600. It is not a PNG, recording or retained application
registry, and cannot be passed off as those assets.

The fixture exposed two assumptions to reject: a synthetic receipt need not
have a portable session id, and queue phase `done` means process-finished, not
goal-passed. Capture must show the queue/receipt's exact `reason` and verification
failure count, never infer success from phase or a zero CLI exit status. The
honest-stop sentinel must be on its own line; an inline mention is correctly
not accepted as a stop. These are contract observations, not live model results.
