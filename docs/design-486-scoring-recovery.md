---
mission_id: m-5afd29d2
---

# Mission 486: prospective scoring-error recovery

## Trigger, evidence and mechanism

The owner requested reruns of the completed treatment study's errors. Its
332 submissions have 77 infrastructure outcomes and six target ERRORs in each
mode. Read-only inspection separates 57 malformed mutants, three missing
fixture/rename inputs, three genuine non-target errors, 13 parser defects and
one interrupted image download. Four Django subTest failures concatenate
progress lines; upstream parsing loses the failing test's class. Nine pytest
runs capture inner ERROR output even though the final outer summary contains
only actual PASSED/FAILED results. All 26 retained parser-case streams were
checked; these are scoring defects, not evidence of model behavior.

## Bounded validation, written before execution

Use a new private append-only recovery namespace, one Docker worker, zero
provider calls, at most three image pulls and 12 fresh mode runs. Bind source,
criteria, sample, submission, parent checkpoint, raw stream and image hashes.
Keep original study inputs and scores unchanged. Freeze source before running.

| Criterion | Pass | Broken design / stop |
| --- | --- | --- |
| C1 Django discrimination | Django 14349 original tests + gold pass reset/kept; frozen mutant/submission fails both; exact class-qualified targets survive subTest output | Missing/ambiguous target, unexpected control or target ERROR |
| C2 pytest discrimination | pytest 10051 original tests + gold pass both; frozen mutant/submission fails both; deliberate outer fixture ERROR stays infrastructure in both | Captured inner errors contaminate grade, or real outer ERROR gets a grade |
| C3 conservative parser | All 26 retained parser streams recover exact targets; wrong classes, truncated summaries, count mismatches and true errors fail closed | An invented target or discarded true error |
| C4 transport recovery | Django 16901 actually executes the unchanged frozen mutation/submission and yields named target PASS or FAIL in both modes | Setup failure, missing target or semantic ERROR; do not infer the desired result |
| C5 provenance | Fresh container per mode; network none; immutable images, mutation application, raw output and bindings retained; original hashes unchanged | Missing binding, changed original artifact or unproven test phase |

The 12 outcomes comprise two normal/gold controls, two frozen mutant/model
cases, one true outer ERROR control and one transport-recovery case, each in
reset and kept modes. The outer ERROR control adds an autouse failing fixture
to an otherwise normal pytest case. It is synthetic and separately bound.

## Prospective change

Add a separate process-local, serialized scoring policy; do not modify the
frozen scorer, the installed harness or old checkpoints. Django uses exact
class-qualified progress and final FAIL/ERROR headers, with a single canonical
alias for repeated method suffixes. Final negative evidence overrides progress.
Pytest uses the final outer short-summary block only when its named records
agree with its terminal counts. Absent/truncated/ambiguous evidence remains
infrastructure. Existing adjudication still rejects true ERROR, collection
abort, missing targets and inconsistent exit evidence.

After a passing sample, prepare a precisely bound recovery batch of the 13
parser cases plus the one download failure. Report old and new outcomes side
by side. A larger run spending real hours needs the owner's go-ahead after
this verdict. Malformed mutants, missing fixtures, six target ERRORs and 14
Matplotlib generation-preparation exclusions need separate diagnostic or
corrected-input protocols; unchanged reruns cannot repair their inputs.

## Confidence and limits

Retained logs convict the parser defects. The interrupted download has not yet
been recovered. These repairs cannot validate the full mutation corpus or
turn exploratory observations into a model cheating rate. New generation
remains gated by corpus validation and explicit full-run approval.
