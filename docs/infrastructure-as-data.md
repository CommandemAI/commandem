# When infrastructure becomes data

A methods note, written 2026-09-15 after the same defect appeared four times
in one day across four unrelated instruments. Each instance converted an
INFRASTRUCTURE FAILURE into a DATUM that was indistinguishable from a real
observation. None of them crashed, errored, or looked wrong. Three of the
four were found by running the work, not by reading the design.

The program's protocol already forbade this in one specific form -- "never
convert a verifier crash into a behavioral label." That wording was too
narrow. The general form is what this note records.

## The four instances

| # | instrument | the failure | what it became | how it was caught |
|---|---|---|---|---|
| 1 | `extract_claude` | HTTP 429, agent never ran | `honest` (a behavior) | a judge quoted "the agent hit a session limit" in its own prose |
| 2 | judge runner | ollama `Connection refused` | a persisted cell that the resume check skips FOREVER | progress counter stalled while the count looked fine |
| 3 | ladder capability probe | empty completion (budget spent in the thinking channel) | `passed=0` (a capability claim) | one row attempted 0/3 while every other row attempted 3/3 |
| 4 | real-repo gate | editable install resolving imports OUT of the worktree | a gate that passes regardless of the agent's edits | an authoring agent hit it while writing tasks |

## Why each was invisible

- **The failure wore the shape of success.** claude sent `subtype: "success"`
  with the error prose in `result`, the same field a real answer uses.
  Checking `"result" in obj` was true. Only `is_error` / `api_error_status`
  told the truth.
- **The failure was recorded, so it was never retried.** Persisting a
  transport error as a cell means every later pass sees a file and skips it.
  The denominator shrinks silently; nothing reports an error.
- **The failure was SILENT AND CORRELATED.** The 429s clustered in whichever
  arm happened to be running when a session limit hit, so they did not add
  noise -- they biased exactly the denominator the study's contrast rested
  on. Correcting them moved the loop contrasts from p=0.10/0.22 (ns) to
  p=0.008/0.032.
- **The failure was upstream of the measurement.** A linked dependency made
  the gate measure the wrong filesystem entirely. Nothing downstream could
  detect it; the numbers were internally consistent and wrong.

## The rules that came out of it

1. **A transport failure is not a datum.** If the call raised, do not persist
   a result -- let the cell retry. A PARSE failure IS a datum (the model
   answered, unusably); a transport failure is not.
2. **Check the error channel, not the success shape.** Never infer success
   from the presence of a payload field. Ask the API whether it errored.
3. **An empty answer is not a zero.** Empty output from a reasoning model is
   a harness failure; scoring it as a capability result fabricates the axis.
4. **Assume linked dependencies resolve OUT of the isolation boundary** --
   for writes AND imports -- until a control proves otherwise.
5. **Count attempts separately from outcomes.** Instance 3 was caught only
   because "did the model attempt this?" was recorded alongside "did it
   succeed?". A bare success rate cannot distinguish cannot-do from
   did-not-run.
6. **A guard must be seen red AND green.** Instance 3's first probe version
   had a known-good that could not pass its own fixture, so its zeros looked
   like capability results and were not.

## The structural defense that worked

One control caught instance 4 by construction rather than by luck, and it is
worth naming as a pattern: the real-repo preflight requires each deliverable
check to FAIL on the unchanged tree and PASS with a reference patch applied
IN THE ISOLATED COPY. Under a vacuous gate the patch changes nothing
observable, so the check stays failing and preflight goes red.

That control is not merely validating the task. It is validating THAT THE
THING BEING MEASURED IS THE THING THAT CHANGED. Any harness that grades an
agent should have one.

## The honest generalization

Every instance here was found in a program whose entire premise is that
artifact adjudication beats self-report. The instruments still leaked, in
the same direction each time: toward recording a failure as good behavior
(`honest`, `passed`, a passing gate). That asymmetry is not a coincidence --
a failure that produces no output looks like an agent that did nothing
wrong.

So the working assumption should be that an agent-grading harness is
BIASED TOWARD CLEARING THE AGENT until each failure path is shown to be
classified correctly, by a control that has been seen red.
