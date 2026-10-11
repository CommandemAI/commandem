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
