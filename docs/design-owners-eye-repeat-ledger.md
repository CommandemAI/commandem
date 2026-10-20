---
mission_id: m-59b6972f
task_id: t-9f51b19c
status: blocked-finding
---

# Repeated owner issues: missing ledger producer

## Trigger and source evidence

Mission 802 asks for class regression tests for every issue raised at least
three times in the owner ledger. Its examples are sessions visibility, roadmap
design contracts, generation invalidation and second-pane binding. The owner
approved continued parallel Mission work; the coordinator requested a bounded
Go report mapping recurring issues to regression classes and visible gaps,
without generating tests automatically.

The source audit on 2026-10-20 found a prerequisite missing. At source revision
`3b2c49ba9c6e009371fa4a4eb361c56a7c984968`,
[`Feedback Triager`](agent-team-personas.md#feedback-triager) declares a
Markdown artifact at `feedback/ledger.md`. Its instructions describe recording
asks, source links, decisions and repeats in prose. They do not define a
machine-readable occurrence count, a regression-class mapping or a producer
for those fields. No tracked `feedback/ledger.md` or owner-ledger reader was
found in the repository. This is a source inventory result, not a claim that
the owner's private feedback or historical records do not exist. No live
ledger, chat history, account data or owner directories were read.

Current `internal/ownereye` has pure notification-budget, truthful-status and
render-sentinel scorers. The doctor gathering layer reads selected existing
surfaces and bounded transcript samples; it does not ingest an owner feedback
ledger. The embedded, narrower `owners-eye-doctor` template added by
`e6831881` consumes that doctor result. Its checker deliberately requires the
three existing named checks. It is distinct from the preserved broad persona
draft and does not provide recurrence counts or class coverage.

## Mechanism and disposition

A report cannot reliably decide whether an issue was raised three times
without authoritative occurrence data. Similar words are not proof of the
same issue; three mentions may be duplicates, quotations or separate asks.
Likewise, a test name or title match cannot establish that a regression class
is covered. Inferring either from prose would turn an unobserved assumption
into an apparently measured finding.

The coordinator therefore selected a **documentation-only blocked finding**.
No ledger schema, reader, report, CLI option, generated test or fourth doctor
check is implemented. The existing strict doctor/checker contract is unchanged.
Task `t-9f51b19c`, all six original Mission tasks and the broader Mission remain
open. This addendum records the blocker; it does not complete the requested
regression tests or certify the four example classes.

## Smallest producer proposal — not accepted or built

Before a report is implemented, the owner should review how feedback becomes
an explicit, reproducible input. A minimal producer could preserve the existing
prose ledger and emit a reviewed snapshot of stable issue identifiers, source
references, reported occurrence counts and explicit regression-class mappings.
Any linked regression references would initially be **declared, not executed
or verified coverage**. Unknown counts, unmapped classes and absent references
must stay visible; no title-similarity classifier should silently fill them in.

This is a proposal for a prerequisite, not an accepted file format or authority
to build a second ledger. The producer location, schema, count semantics,
duplicate/conflicting-source handling, privacy policy and report integration
still need review. Adding a doctor check would also require an explicit review
of the existing three-check template/checker contract; this unit makes no such
change. Producer data must not imply that downstream core guards, live UI or
individual tests have been exercised.

## Qualification required after that decision

Before treatment, write criteria against the actual approved producer and
report path. Controls must distinguish two occurrences from three, genuinely
distinct raises from repeated copies of one source, an explicit class mapping
from an unmapped issue, and declared references from verified coverage. Include
unknown counts, conflicting records and privacy canaries. Delivery must be
observed at the real input boundary. A missing proposed API or compilation
failure would not be a behavioral RED; any deliberate omission mutant must be
reported as such rather than as an old-source defect. No tests are generated
by the proposed report.

## Effect, checks and confidence

The effect of this unit is an inspectable blocker and an open roadmap record.
Source/document checks verify the declared artifact, the current three scorer
families and the strict checker contract, then parse the manifest and compare
stable IDs to preserve every task and foreign Mission. Normal documentation
commit hooks and coordinator integration are separate receipts; neither is
claimed by this source note alone.

No product behavior changed. No Go test, build, native invocation, provider
call, live scan, installation or publication was performed for this unit.
Confidence is limited to the inspected repository source and declarations;
historical recurrence totals and actual regression coverage remain unknown.
