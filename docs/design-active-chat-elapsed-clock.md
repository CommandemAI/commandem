---
mission_id: m-26737983
---

# Active chat elapsed clock

## Trigger and evidence

The owner reports an activity word that changes while its adjacent clock stays
at `0:00`. The clock belongs to the activity strip below the transcript, not to
historical Thinking headings. The turn start is stamped only on a false-to-true
busy transition; reasoning and tool events do not reset it.

Plain and fill-only native hosting controls advanced the SwiftUI timer from
`0:02` to `0:08`. The constraint-quiet hosting control kept it at `0:00`.
That first control also suppressed other painting, so it does not prove every
aspect of the live changing-word symptom. An initial claim that its word
advanced was mistaken and is explicitly withdrawn.

An explicit clock leaf then advanced from `0:01` to `0:07` in passive captures
while the native timer remained `0:00`, with the original start unchanged and
constraint suppression still active. This supports a narrow rendering bypass,
not a global removal of the measured layout protection. Temporary evidence
must use fresh paths and must not replace earlier negative observations.

## Change and boundaries

Replace only the native elapsed Text in ReplyingIndicatorBar with a tiny leaf
that computes elapsed time from the existing turnStartedAt. Update at most once
per second, not at provider-event rate. Compute actual elapsed time on mount and
each wake rather than accumulating tick counts, so remounts and delayed wakes
do not invent a fresh turn or lose elapsed time. Cancel when unmounted or when
the start changes; do not leave a clock running while idle.

Preserve the existing busy and approval visibility behavior, typography,
monospaced digits, and pane constraint guard. Do not add clocks to historical
Thinking rows or change chat start/restart, queue, provider, or quota logic.
Use m:ss and h:mm:ss formatting and clamp future starts to zero.

## Acceptance

The actual ReplyingIndicatorBar was subsequently captured passively inside the
production CountingHostingView. The old native timer remained `1:05` across
3.2 seconds with zero significant changed clock pixels. The explicit leaf
advanced `1:06` to `1:09`, with 213 changed clock pixels above the same 25-pixel
threshold. The crop excludes the spinner and activity word; both clock captures
must contain painted glyphs. Reset displayed `0:06`; idle contained no clock.
The stable source timestamp and active constraint suppression were asserted.
This is discriminating rendering evidence, not a live-provider turn or proof
that every host configuration behaves identically.

Earlier OCR attempts intermittently missed the tiny clock's colon. Those
failures and original captures were retained; they are fixture failures, not
clock regressions. The final same-path native RED and candidate GREEN use
bounded pixel evidence plus inspected glyphs rather than OCR. The 25 focused
tests passed with no failures or skips on October 4, 2026. Full native gates and
installed-artifact verification remain separate acceptance steps.

The mandatory full Swift test/snapshot commit gate subsequently passed, as did
the secret, roadmap and workbench guards. The coherent implementation landed
through the clock workbench; installation is still separate from that source
verification. Independent review found no blocking lifecycle or privacy issue.
Own-window capture can explicitly skip where unavailable; the final focused
run on this host did not skip it. Numeric formatting has deterministic tests
in addition to the inspected pixel progression.

1. A regression fixture using the actual CountingHostingView must reject the
   original frozen native clock and accept the replacement's advancing output.
   Timing observations and rendered output remain distinct evidence.
2. Verify immediate elapsed rendering, second/minute/hour boundaries, unchanged
   start during repeated busy=true and reasoning updates, end/reset behavior,
   and independent chat clocks. Do not weaken the existing constraint tests.
3. Run focused and mandatory full native gates, inspect fresh rendered images,
   and land the coherent source unit through its durable workbench.
4. Coordinate a verified installation without interrupting live sessions,
   replacing study executables, or implying a running app has already updated.
   Record source verification separately if runtime deployment remains held.

## Confidence and scope

The owner symptom is directly reported. The hosting differential and leaf-local
bypass are reproduced in isolated controls. Exact live-process state is not
directly inspected because the diagnostic process lacks accessibility and
screen-capture permission. No model calls, experiment controls, provider
account changes, or study edits are needed.
