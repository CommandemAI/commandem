---
mission_ids:
  - m-8feb9153
---

# Mission 617 closure observations and unavailable read refusals

Trigger: coordinator review of the accepted read-lifecycle unit found that an
exact remote closed Issue/local open Mission appears only as a generic status
field change or conflict. That describes baseline deltas, but does not label
the current lifecycle disagreement. Subsequent coordinator review required a
distinct final resource-read uncertainty diagnostic too. Process failures
cannot establish deletion or local completion.

This continuation depends on the complete, verified, not-yet-landed commit
`ce7b7919359101d97041ba042da3dff7dc6dd216`. A new durable workbench fast-forwarded
to that exact commit; its original branch and commit are preserved. No partial
source or foreign primary roadmap edit was imported. The response-URL guard is
a prerequisite and must remain byte-identical. Land the original unit first,
then this one; the foreign primary Mission 610 record must be resolved by its
owner. This unit claims no main integration until an actual land succeeds.

## Criteria recorded before implementation

| ID | Pass requirement | Result indicating a broken design |
| --- | --- | --- |
| C1 closure identity | An exact validated Issue with remote closed and the explicitly mapped local projection open carries the distinct optional `lifecycle_disposition=remote_closed_local_open`. | The disagreement remains unlabeled or is inferred before exact identity/node validation. |
| C2 discriminating controls | Open/open, local projected closed/remote closed, and local projected closed/remote open omit that label. A local status edit that still projects open and a previously closed baseline with current local open still carry it. | All entries get the closure label, the label follows baseline change flags instead of current projection, or local status is guessed from a literal name. |
| C3 baseline conflict independence | Existing per-field unchanged/local_changed/remote_changed/converged/conflict and HasConflicts remain exact; the additive lifecycle label neither accepts a close nor hides a conflict. | Lifecycle classification replaces field verdicts, fabricates acceptance or mutates a stamp. |
| C4 uncertainty and fail-closed errors | Arbitrary reader errors, synthetic 404/410, cancellation, malformed/incomplete/retargeted observations and node mismatches refuse the entire pass without partial entries or lifecycle success. No deletion is inferred. | An error string becomes a typed deletion/unavailable success or earlier entries survive a later failure. |
| C5 delivery and preservation | Injected real gh-reader and actual CLI fixtures log the fixed GET transport; closure previews preserve source, binding/stamp, manifest and complete isolated home bytes/inventory/modes/mtimes. | Condition was not delivered, a local Mission/status/stamp changes, or a remote write occurs. |
| C6 guard discrimination | A before-change test demonstrates the missing label. Compiling omission and overbroad-condition mutants fail at intended closure and open/open assertions; exact restoration is green. The existing URL-guard controls remain green. | A vacuous detector passes or a noncompiling mutant is counted as evidence. |
| C7 full integration | Full unfiltered uncached CLI/e2e run serial, all affected Planning suites and normal commit hooks pass; install hooks explicitly DRYRUN. | Filtered-only checks, changed dependency, skipped mandatory gate, provider call/install/restart/push. |

The label is an observation, not a request, review, authority choice, deletion
proof or apply artifact. Only the explicit status mapping decides whether the
local projection is open; a local `next` may map to closed. The absence of the
optional label means only that this particular verified disagreement was not
observed. Missing baselines stay `baseline_needed` without provider reads or a
lifecycle verdict. Closure-only criteria originally retained opaque refusals;
the criteria-first unavailability supplement below supersedes that scope with
an exact typed refusal reason, never provider lifecycle truth or a success entry.

## Closure-only inventory and verdict ledger

At dependency ce7b7919, `PreviewMissionPoll` already validates the whole selected
batch, bounds/cancels reads, verifies observation identity and stamped node,
classifies field digests, and discards partial success after failures. Existing
tests cover status projection conflicts, exact URL/node/resource admission,
404/410 and cancellation/no-write controls across injected and actual CLI
boundaries. The original closure-only gap was the additive current-closure
label, confined to reconciliation.go. The combined unit also changes the CLI
reader and poll diagnostic boundary as specified below. Source stamp writers,
shared collaboration runtime, provider mutations and Swift remain untouched.

## Reproduction and change

The new before-change test compiled and failed four intended assertions:
remote closed/local now, remote closed/local next with a status conflict,
closed baseline/local reopened, and closure plus title conflict. All seven
non-label controls passed, as did missing-baseline and later-failure uncertainty
checks. The missing affordance was reproduced without changing field semantics.
Log: /tmp/commandem-617-closure-before-change.log.

The additive optional lifecycle_disposition is assigned only after existing
observation/request and stamped-node validation. Its predicate compares remote
closed to the current explicit local open projection. Existing field digests,
dispositions and HasConflicts are untouched. Baseline differences are not the
predicate: a previously closed accepted baseline can still have a currently
open local projection. Conversely, next explicitly mapped to closed gets no
label. No deletion, unavailable-success result, authority rule or mutation path
was added. CLI reference documents the narrow observed meaning.

Focused core (11 projection cases, seven later-failure cases and missing
baseline), five saved-CLI cases and all 12 real-binary lifecycle modes passed.
The actual CLI later-not-found fixture now delivers a closed first Issue before
the absent second Issue, proving no earlier closure result escapes the error.
All 12 modes still preserve the complete isolated home tree and the same
startup sentinel. Saved-CLI controls also verify the current authored source,
explicit changed mapping, exact three GETs and byte-identical source/stamp.

## Instrument discrimination

Both mutants compiled and reached intended assertions through core and actual
CLI pipelines. Omitting the closure assignment (false condition) failed the
four positive core label cases and real-binary closed case. An unconditional
closure predicate failed seven negative core cases and the actual-binary
unchanged/archived open/open cases. Missing baselines and invalid reads continued
to refuse correctly. These failures demonstrate that always-empty and
always-closed outputs cannot satisfy the gate. Logs:

- /tmp/commandem-617-closure-omission-adapter.log
- /tmp/commandem-617-closure-omission-e2e.log
- /tmp/commandem-617-closure-overbroad-adapter.log
- /tmp/commandem-617-closure-overbroad-e2e.log

Exact restored reconciliation.go SHA256:
d82e30796cb976a75416acf50186870be00f9825c0291a62bbbda45e23f6a88d.
At the closure-only stage, the dependency reader's bytes were unchanged with SHA256
1dc3ab5f0dd5b7f4bfb5c148707311f3cfe268b77e139c5af3200288f74bbffc.
All new core and original URL/lifecycle controls passed on restored source:
/tmp/commandem-617-closure-restored.log.

## Criterion verdicts

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| C1 | PASS in local fixtures | Four before-change missing-label failures; exact closed Issue/local open carries the documented JSON label through core, saved CLI and actual binary. |
| C2 | PASS in local fixtures | Eleven projection/baseline controls; open/open, closed/closed and explicit next-to-closed omit the label; reopened local source against a closed baseline still labels the observed disagreement. |
| C3 | PASS in local fixtures | Every expected status field disposition/conflict flag remains exact; title conflict persists with closure; existing reconciliation tests must remain green in affected suites. |
| C4 | PASS in local fixtures | Closed first Issue then seven uncertain/invalid/cancelled second reads discard the entire pass; real binary closed first then 404 second produces empty stdout/nonzero; no error-string deletion inference. |
| C5 | PASS in local fixtures | Five saved-CLI modes log exact three GETs and preserve authored source/stamp bytes; all 12 actual-CLI lifecycle modes preserve complete home bytes/inventory/modes/mtimes; no provider writes. |
| C6 | PASS | Four/one omission and seven/two overbroad intended core/e2e failures; compiling mutants, exact restored green hashes and unchanged URL guard. |
| C7 | Complete test/build PASS; normal hooks enforce commit | Full unfiltered uncached CLI 34.245s then e2e 56.929s run serially; all four Planning suites (0.722/2.770/0.290/0.010s) and go build ./... PASS. Normal mandatory hooks must pass at commit; installation is explicit DRYRUN. |

Complete gate logs are /tmp/commandem-617-closure-cli-full.log,
/tmp/commandem-617-closure-e2e-full.log,
/tmp/commandem-617-closure-planning-full.log and
/tmp/commandem-617-closure-build.log. Normal hook/commit and actual land outcomes
are reported with exact resulting SHAs on the scoped Commandem board. No
workbench SHA is described as main before an actual successful land.

Confidence is limited to deterministic local observations and admission/
preservation. The label is not a deletion or transition policy, accepted
reconciliation, live GitHub certification or a claim about installed clients.
The broader original task 5 and Mission 617 remain now/open. The foreign
primary Mission 610 completion record and source-stamp write owner are outside
this unit and remain untouched. Report actual commit/land outcomes on the
scoped Commandem board; do not infer integration from a workbench commit.

## Unavailability supplement: criteria before implementation

Coordinator review accepted the additive closure label, but clarified that the
assigned unavailability half needs a distinct uncertainty diagnostic. The prior
bd1edfe0 unit proves closure and safe opaque refusals, not that missing
affordance. This supplement remains the same coherent unit; preserve its
ce7b7919 dependency and a backup ref to bd1edfe0 before amending only this
unlanded commit. No main history or foreign completion record is rewritten.

| ID | Pass requirement | Broken-design result |
| --- | --- | --- |
| U1 final-stage evidence | Only a final Issue GET executor error/nonzero process result after exact account/repository validation creates private typed unavailable evidence bound to the exact requested Issue. Core verifies that binding before preserving a public fixed reason. | Earlier-stage failure or arbitrary reader error gains the label; evidence belongs to a different target. |
| U2 fixed uncertainty label | Core still returns a zero preview/error. CLI emits exit 1, empty stdout and fixed read_unavailable / deletion_or_access_unknown stderr diagnostic. 404/410/network/auth-like fixture text all yield the same unknown reason. | Success/partial entries, deletion proof, parsed HTTP status or raw error/body data. |
| U3 exclusions and precedence | Pre/during-read/context-error cancellation, oversized stdout/stderr, account/repo mismatches, successful malformed/incomplete/retargeted responses and changed node remain ordinary refusal without the unavailable label. Cancellation and size refusals outrank a nonzero process result. | Invalid observations or cancellation are promoted to resource unavailability/deletion. |
| U4 trustworthy typed boundary | An arbitrary matching error string, a public sentinel returned by an arbitrary reader, a wrapped contentful error or a private typed reason belonging to another Issue stays generic. No raw transport cause is retained in the typed error or public error. | Error wording or a foreign/stale target creates a trusted unavailable diagnostic. |
| U5 preservation and existing semantics | All current baseline-needed, closure, field/conflict, URL guard, no-write and cancellation controls remain green; the later-failure matrix discards an earlier closed entry. Whole isolated home snapshots remain exact for every actual CLI mode. | Any stamp/status/provider write, URL-guard weakening or fabricated partial success. |
| U6 discrimination | Before-change controls fail at the missing typed/CLI reason. A compiling classifier-omission control fails final-stage cases, while a compiling broader-stage classifier fails earlier-stage/size controls. Exact restoration is green. | Control never receives the condition, does not compile or cannot go red. |
| U7 integration | Re-run complete unfiltered uncached CLI then e2e serially, all affected Planning suites/build and normal mandatory hooks before amending/attempting land. Explicit install DRYRUN only. | Certifying from prior closure-only gates, skipped hooks, provider calls or main-history rewrite. |

Nonzero gh reports process failure, not HTTP lifecycle truth. No stderr/body
parsing may distinguish 404/410/network/auth. The diagnostic states only that
this exact final resource read was unavailable after prior identity checks;
deletion, accessibility and transport cause remain unknown. A private typed
error with exact request identity is needed; a public sentinel alone is not
sufficient admission evidence. This changes no successful preview schema or
stamp owner. C1-C6 closure evidence above remains valid; C7/U1-U7 must be
revalidated on the combined final unit. Earlier wording that unavailable reads
need no distinct type is superseded by this explicit owner requirement.

## Combined-unit unavailability verdicts

Before production changes, five final-stage core cases lacked the fixed label
and six actual-CLI cases lacked the fixed stderr diagnostic. The new oversized
successful-stderr control also reproduced an admitted invalid read: stdout was
bounded, but stderr was not checked. Logs:
/tmp/commandem-617-unavailable-before-core.log and
/tmp/commandem-617-unavailable-before-e2e.log.

The reader now separates context interruption, oversized captured stdout or
stderr, and bounded process failure. Only the last category at the final Issue
GET, after exact account and repository admission, creates a private error
containing the exact requested non-secret identity. It retains no transport
cause, output or HTTP classification. Core admits only this direct private
type for the exact selected request, then returns a zero preview and fixed
public refusal sentinel. Public sentinel/text, wrapped errors, nil private
errors and foreign-target evidence from arbitrary readers remain ordinary
refusals. The CLI translates only the sanitized core reason to fixed stderr
and exit 1; it emits no successful or partial JSON.

The size check rejects already captured output; this unit does not change the
shared executor's streaming allocation behavior. No error body or stderr is
parsed as evidence of HTTP status, resource deletion or authentication cause.
The exact response-URL query and admission guard match the dependency bytes;
its original branch remains unchanged. Closure labels, field/conflict
classification, missing baselines and stamp ownership are preserved.

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| U1 | PASS in local fixtures | Five final-stage process causes yield the same exact reason; user/repository process failures and mismatched identities remain generic. Fixed GET logs prove the reached stage. |
| U2 | PASS in local fixtures | 404/410/auth/network/error fixtures produce zero preview; actual CLI final failures emit exactly fixed read_unavailable; deletion_or_access_unknown stderr, exit 1 and empty stdout, including a later failure after a closed first Issue. |
| U3 | PASS in local fixtures | 21 final-stage/exclusion cases include context cancellation and wrapped cancellation/deadline errors, both oversized streams, successful oversized stderr, login/repository mismatch and malformed/incomplete/retargeted/node responses. Existing pre/during-stage cancellation controls stay green. |
| U4 | PASS in local fixtures | 14 trust-boundary cases distinguish direct exact evidence from public sentinel, matching text, wrapped sentinel/private evidence, nil evidence, seven foreign identity variants and cancellation. Returned errors contain no raw cause/canary. |
| U5 | PASS in local fixtures | 23 saved-CLI cases retain accepted source/stamp and support state; all 16 actual-CLI modes preserve whole isolated home bytes/inventory/modes/mtimes and forbid provider mutations. All original closure, URL, field and baseline controls remain green. |
| U6 | PASS | Compiling omission fails five final-stage assertions plus the typed-evidence control and six real-CLI cases; premature repository evidence fails two core/one CLI; removing size precedence fails three core/two CLI; omitting target equality fails seven foreign-target controls. Exact restoration passes. |
| U7 | Test/build PASS; normal commit hooks enforce acceptance | Full unfiltered uncached CLI 34.701s, then e2e 54.649s serially; all four Planning suites 0.706/2.646/0.257/0.009s and go build ./... pass. Own unlanded commit only is amended with explicit installation DRYRUN; actual hook/land outcomes are scoped board evidence. |

Compiling-control logs are /tmp/commandem-617-unavailable-{omission,
early-stage,size-precedence}-{core,e2e}.log and
/tmp/commandem-617-unavailable-target-guard-core.log. Restored green logs are
/tmp/commandem-617-unavailable-restored.log,
/tmp/commandem-617-unavailable-cli-focused.log and
/tmp/commandem-617-unavailable-e2e-focused.log. Full logs use the same prefix
with cli-full, e2e-full, planning-full and build suffixes.

Exact mutant restoration reader SHA256 was
20625b717ee91b9ee1145934ffe3c159e2acb76e0f335b44ff7b6efd4b8f8937;
the final reader changed only a comment afterward, then passed complete gates:
416942e99decdd52695ae94782c56b4b7d299e0cfb664ad8fa197504917102bc.
Final reconciliation.go SHA256:
9334b73bf9eb777f3df12fca8e9e4f3f2dfc3edf81d2771bac83a5c2efc68d14.
Final poll handler SHA256:
2a7bbbd579e81061c50423d8e38f664660a76d57fc14852273c846f69286f92a.

Confidence covers deterministic transport admission and privacy/preservation,
not live GitHub availability, deletion truth, remote acceptance or installation.
Bounded Tasks 14 and 15 are complete in this combined unit; the original Task 5
and Mission 617 remain now/open. Source is not main until a normal land succeeds.

## Independent review and saved-helper scope

Root production review and the independent second full source/test/doc review
are clear within U1-U7 semantics, with no concrete production or blocker-level
test gap. Both reviewed reader416942e9, reconciliation9334b73b and CLI2a7bbbd5;
the production bytes above remain unchanged. Static review supplements the
already completed compiling controls, full serial gates and normal commit;
it does not replace that acceptance evidence or imply main integration.

The zero-object-on-error guarantee is scoped to core PreviewMissionPoll.
The pre-existing saved helper previewSavedMissionPoll assigns HasMore after
receiving the core result, including on error. When the requested binding list
exceeds the selected prefix, its error return may retain HasMore=true; it still
has no successful or partial entries. cmdMissionPoll checks the error before
encoding any response, so the CLI emits exit 1 and empty stdout rather than
publishing that helper object. This unit preserves that helper behavior and
claims no general zero-object guarantee for it. Existing saved-helper tests
assert zero only for their exact untruncated fixture cases. No source fix or
additional control/full-gate replay is requested or justified by this scope
clarification. Only the design/selected617 record changes after a94ddc49;
that verified source commit is preserved by an owned backup before amending
its own unlanded successor. Normal applicable documentation/roadmap hooks and
actual immediate land outcome remain scoped board evidence.
