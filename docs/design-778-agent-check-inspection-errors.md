---
mission_id: m-ad137ec2
---

# Truthful definition failures in agents --check

This is a bounded follow-up to shipped A4 (`t-faa3937e`), not a reopening of
its original accepted scope. Bounded child `t-3299ec00` was added through the roadmap
before mounting the repair. Broader Agent Builder and native UI work remain open.

## Trigger, evidence and mechanism

On accepted `b9de8602`, `cmdAgentsCheck` prints then discards errors from
`LoadProject` and the default all-target `CompileMany` attempt. Its final `ok`
uses only the genuine marker-drift count. Therefore a failed definition can be
skipped while JSON reports `ok: true`, the human output says `agents: no drift.`,
and the command returns zero.

Criteria were written first in the private check-truth preregistration. Two
new test-only overlays exercised actual Cobra dispatch and the actual E2E CLI,
without production stubs or prospective helpers. C0 passed naturally (Go0,
26.692s): 16 nodes, two packages and 28 actual commands across seven cases per
surface. These preserve empty, valid marked-clean, missing output, unmarked
handwritten output, edited source with self-current old output markers,
readable future versions, and a real marked-body drift opposite.

C1 separately consumed that same-source closed C0 receipt after independent
raw grading. Four deterministic regular-file fixtures per surface delivered:
malformed source, stored-slug mismatch, independently valid ambiguous TOML/JSON
siblings, and a valid definition whose default all-target compile attempt stops
at a Codex engine mismatch. The latter proves its first refusal, not that every
later target was inspected or failed. All eight JSON/human command pairs showed
the corresponding inspection diagnostic alongside the wrong zero exit and clean
result. The tests then failed with `CHECK_INSPECTION_FALSE_SUCCESS_778`.
C1 closed naturally (Go1, 5.271s), with exactly ten failed nodes (eight leaves and
two parents), two failed packages and no unrelated failures or skips. This is
an actual wrong-success RED, not a missing-field or compile-setup failure.

All 5,156 saved source pins, clean HEAD/status and the private packet remained
identical at baseline observations. Direct children were waited and original
owned groups were empty without signals. These observations do not establish
continuous source equality, all-descendant closure or machine-wide quiet.

## Narrow change and compatibility

Preserve `check.ok` and the existing non-null `check.drift` array. Add a non-null
`check.inspection_errors` array of `{slug, stage, reason}`. Each failed recognized
slug has one record: stage `load` with `definition_load_failed`, or stage
`compile` with `definition_compile_failed`. Fixed reasons disclose failure
without copying source text, parser/compiler internals, model IDs or local
paths. Existing directory-enumeration, resolver and encoder errors retain their
inherited behavior; they are not advertised as content-free. The filename-derived slug remains selected local metadata.

Any such error makes `ok` false and exit status one, alongside the existing
failure for genuine drift. Errors are never fabricated as drift. Human output
retains every actual drift line when errors coexist and prints the clean line
only when neither exists. Replace the two legacy raw wrapped-error stderr
messages with fixed per-slug reasons, retaining the diagnostic channel. That
text replacement and the corrected error exit are deliberate compatibility
changes; healthy and genuine-drift behavior remains, plus the additive JSON key.

Keep the existing default target sequence/first-refusal behavior, source loaders,
compilers, resolver, future-reader tolerance and artifact loop unchanged. This
is not source/output synchronization or a model/readiness certificate. Missing
files and unmarked files keep their existing non-drift meaning. Non-not-found
artifact read errors are still ignored by the old loop, so no broad
`inspection_complete` Boolean or full artifact-I/O coverage is claimed.

Only synthetic owned project and registry trees are witnessed. Ordinary CLI
startup remains inherited; this is not a whole-process no-write guarantee.
No agent, provider, schedule, native UI, installation, restart or publication is
invoked. The scoped test/build checks are not a full repository suite.

## Criteria and actual qualification

| Criterion | Evidence | Verdict |
|---|---|---|
| C0 | Seven healthy/opposite cases per surface, including actual drift. | PASS, 16 nodes and 28 commands. |
| C1 | Eight delivered definition failures show actual wrong clean success before the semantic assertion. | PASS discrimination, exact ten failed nodes. |
| C2 | New exact error shape, fixed reasons, deterministic multiplicity/order, mixed errors and genuine drift, content-free output. | PASS, actual output consumers and independently graded raw commands. |
| C3 | Same frozen healthy and failure consumers pass after the minimal repair. | PASS, all 26 original nodes now green. |
| C4 | Focused matching normal/race, relevant existing consumers, scoped vet/build and actual unchanged help/reference contract. | PASS, normal/race, scoped vet/build and final surface guards. |
| C5 | Source/roadmap preservation, normal hooks and normal land with fresh closure. | Source and selected roadmap scope verified; normal commit/land pending. |

The actual current-source RED is the discriminator. An additional artificial
omission is not needed to relabel it. Final candidate and integration claims
remain pending their own receipts; no runtime is inferred from a source review.

Private evidence: `cm-m778-check-truth-prereg-20261018` and
`cm-m778-check-inspection-truth-20261018`. The ambiguous sibling setup was
strengthened before execution to validate both payloads independently; original
private drafts remain retained. No baseline was replayed or altered afterward.

## Actual matching evidence and retained setup failure

The minimal repair passed 434 nodes, 72 selected top-level tests and all four
intended packages, without skips: normal Go0/42.864s and race Go0/46.608s.
This is the unchanged prior 375-node set plus 59 new nodes. All four original
failure fixtures on both surfaces now report failure rather than a clean
success, while all seven healthy/opposite cases remain green. Additional
consumers assert the exact additive shape and closed reasons, three ordered
errors with and without genuine drift, fixed diagnostics and output-error exits.

Independent raw review decoded all 82 new logged JSON/text commands, including
mixed errors and genuine drift. All 434 literal terminal identities and all 82
new command records match across normal and race. Source/model/path canaries
were required in the underlying failure before the actual output-absence
assertions; the extra system-text canary is a source-body guard, not a claim
that raw errors exposed it. The real Cobra closed-owned-writer encoder test
passed but emits no COMMAND record, so its evidence is the frozen real-dispatch
assertion and method PASS, not an invented raw encoder transcript.

Scoped vet (3.418s) and private CLI build (3.443s) passed on the identical
5,161-pin observation set. Test processes used race detection; the nested E2E
CLI is an ordinary non-race build. No full repository suite was run.

The first matching launcher stopped before Popen because its private runtime
parent directory had not been created. It produced no Go child, LAUNCH, RESULT
or semantic verdict. That setup failure and original release remain retained.
Creating only the private directory enabled the separately released actual
`matching-r2`; source, tests, helper and fixtures were unchanged. This is not a
failed candidate test run or a hidden rerun. Final surface guards passed naturally (Go0/5.587s): 48 nodes, 17 selected top
tests and two packages, including non-update golden help, actual typed
`man --json` gallery parity and the stable design-Mission binding. No help,
CLI-reference or gallery bytes changed. Normal commit/land still require their
own actual receipts.
