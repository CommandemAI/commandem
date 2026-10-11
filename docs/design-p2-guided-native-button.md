# Guided starter native-button semantics: criteria first

## Trigger and observed baseline

The isolated input diagnostic with source-qualified helper `93a419d` and
artifact `5603f88f` reached the production wizard after the helper's enabled
reading was repaired. New project pressed once; a wrong exact selector pressed
zero times; Cancel pressed once and actually dismissed the wizard; reopening
pressed New once. These controls qualify action delivery independently of the
starter's result.

The exact Documents element was `AXUnknown`, advertised only
`AXScrollToVisible`, and reported genuine enabled Boolean true. Its `AXValue`
read was unsupported (`-25212`). A direct `AXPress` returned success with one
press, but the before/after Next values remained false and the selected value
remained empty. This is an actual nonselection result, not a successful action
claim. Root retains the native snapshots, action replies, exact owned closure
and mutated stage. No Next, creation or capture occurred.

## Candidate mechanism and minimum change

`GuidedNewView.blueprintCard` already constructs a real `Button`; its ordinary
action assigns `selected = b.name`. The type-step Next button is disabled only
while `selected == nil`. After plain button styling, the card applies
`accessibilityElement(children: .ignore)`, then a descriptive label, selection
value, hint and conditional selected trait.

[Apple's child-behavior contract](https://developer.apple.com/documentation/swiftui/accessibilitychildbehavior/ignore)
says ignore creates a new accessibility element without initial properties.
The observed unknown role, absent press advertisement and unsupported value
are consistent with that replacement hiding the native Button semantics. This
is a source-backed candidate; the modifier's removal is not yet a proven fix.

The one-factor candidate removes only
`.accessibilityElement(children: .ignore)` from the existing Button. It retains
the ordinary action, plain style, label, `Selected`/`Not selected` value, hint,
selected trait and every visual modifier. It adds no synthetic action, button
trait, mouse event or selector fallback. Root's isolated native A/B sample
decides whether the native Button becomes actionable.

This candidate supersedes only the held action/trait proposal in
`design-p2-guided-starter-action.md`. Its previous native negatives and hosted
instrument INCONCLUSIVE verdict remain valid; its private-context behavior
and shipping footer tests remain unchanged.

## Criteria before edit, gate or native retry

| Criterion | Required result | Refusal or failed design |
| --- | --- | --- |
| Source treatment | Source diff removes only the synthetic element modifier; artifact receipt binds the candidate source. | A different modifier stack, changed action or stale artifact invalidates attribution. |
| Exact private ownership | Existing admitted private-stage, PID/birth/executable/hash, lock, surface uniqueness and closure gates remain satisfied. | Any missing or changed identity stops before input. |
| Instrument controls | Exact New opens the owned wizard; wrong selector has zero matches/presses; exact Cancel actually dismisses; reopen succeeds. | API success alone or fallback selection does not qualify. |
| Native card semantics | The unique exact Documents card exposes `AXButton`, advertised `AXPress`, genuine enabled true and readable `Not selected`. | Unknown role, missing action, ambiguity or unsupported value leaves the repair unqualified. |
| Selection treatment | Before press, actual Next is false; after one exact Documents press, actual Next is true and Documents reads `Selected`. | An accepted press with unchanged state fails; a preselected fixture cannot qualify. |
| Source regression checks | Existing guided template, private-context and exposed-footer checks plus the normal Swift gate pass. | Any failure is reported; no failing check is silently skipped. |
| Scope and closure | No Next, project creation, owner-app action, capture, provider call, install, restart or permission change; exact owned closure is reported and mutated stage retained. | Unknown descendants, uncontrolled cleanup or owner interaction invalidates this sample. |

The prior hosted offscreen instrument could not materialize the lazy gallery's
accessibility subtree, so it cannot qualify this action repair. No new hosted
starter test or source-text mirror test is added. The existing context/footer
tests are regression checks only; the root-owned direct-AX isolated sample
must supply the actual button and state-transition evidence.

## Ownership, gate and verdict

Owned partition: `GuidedNewDialog.swift` and this new design record. Root owns
the normal commit gate, land, source-qualified artifact and actual Terminal
sample. This lane does not launch a compiler, app, native API or input probe
without a separate gate release.

At criteria creation the source candidate was **NOT APPLIED**. After saving
the criteria, the one modifier was removed. Diff check passes; compile,
focused/full checks and native A/B are **NOT RUN**. The baseline nonselection
is established; the proposed modifier mechanism and repair remain **UNKNOWN**.

## Actual source and native acceptance

The normal unfiltered Swift commit hook passed. The original commit was
`111861f3`; normal land rebased it onto the newer documentation-only trunk as
`afb5e4d3`. No install or restart occurred. The source-qualified frozen debug
artifact was pinned to SHA256
`ee70c04d0eb4a500ce3e14b4f98eedbf50f1ea015ceacc5adfcbfc5f7b70247c`.
Its production source delta from the accepted baseline was the one-line
removal above. The same admitted helper and controller were retained.

One fresh actual private stage ran the comparison through Terminal and exited
0 with `CARD_SELECTED`. All seven preregistered criteria passed:

| Criterion | Actual verdict |
| --- | --- |
| Source treatment | PASS: the artifact's pinned production source changed only the ignored-element modifier. |
| Private ownership | PASS: original stage, PID/birth/executable/hash, lock and exact surface guards admitted the owned client. |
| Instrument controls | PASS: New opened the wizard; wrong selector had zero presses; Cancel dismissed; reopening succeeded. |
| Native card semantics | PASS: Documents exposed `AXButton`, advertised `AXPress`, genuine enabled true and readable `Not selected`. |
| Selection treatment | PASS: one Documents press changed its value to `Selected` and Next from false to true. |
| Source regression | PASS: the full normal Swift hook passed, including existing guided checks. Successful-case counts were not exposed by the hook; no separate focused run is claimed. |
| Scope and closure | PASS: one owned client closed, helpers reaped and observed descendants absent. The changed stage was retained. No Next, creation, capture, provider or owner-app action occurred. |

The earlier `CARD_UNCHANGED` result remains the negative. This matched private
comparison supports the mechanism: replacing the native Button's accessibility
element removed its usable button semantics; removing that replacement
restored role, action, value and selection. Confidence is high for this isolated
Step 1 path. Ordinary Home, full creation, queued-state motion and recording
are not qualified by it. Thirty-one existing owner artifacts remained
hash-identical after the sample. Unrelated Terminal window closure and transient
processes between observations are not claimed.

Before allocation, the new gate log's default mode caused an `unsafe_file`
refusal. It allocated no stage and launched no client. Only that owned log's
mode was corrected to 0600; bytes and admission rules were unchanged. The
negative and successful admission receipts are both retained privately.
