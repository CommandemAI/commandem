---
mission_id: m-5d574c56
status: draft
---

# Mission 637: find local workspace starters in the handbook

Status: bounded implementation criteria, frozen before code or sample at SHA-256
`4cb0fed17332499902996a15edea6340446306fac0c0a19bcc71c1dd5c926863`.
The exact four-file partition was acknowledged in retained board
`1791310872637631000-1`; authoring START followed in the isolated
`codex-637-local-starters` workbench. The original criteria bytes are retained
separately. No owner approval stamp is asserted. Original Mission 637 Task 5
`t-60fe6d2c` remains open, including human task finding and screen-reader
acceptance. This bounded slice cannot close it by renaming scripted evidence.

## Trigger, evidence, and mechanism

Trigger: the owner requested progress on the original Mission 637 handbook
verification and semantic source-freshness work. Its first-run guide is an
original deliverable, not a newly invented product capability.

Evidence at clean main `d8fe22f7688ac24f420dfba435891701b341d85a`:

- `gallery/docs.html:45` places provider CLI installation and sign-in under
  the first-project Before-you-start instructions. Its Start procedure offers
  only an existing-folder registration followed by Chat. The landing handbook
  contains none of the supported starter names `documents`, `simple workspace`
  or `blank`, and does not explain local workspace creation.
- `cmd/commandem/new.go:29` lists `documents`, `simple` and `blank` as builtin
  templates. Lines 92-114 select the workspace registration preflight, lines
  158-166 register locally, and lines 189-192 return after explicitly reporting
  that no build setup or automated agent task started. The workspace path uses
  local scaffolding and Git initialization, not a provider sign-in or model
  call. Lines 423-477 describe the blank and document/simple footprints.
- `gallery/guide-first-project.html:13` already says local workspace creation
  does not require provider login or an agent turn. Lines 17-20 provide the
  three supported creation alternatives and their local effects. This detailed
  guide is the consistency reference; no edits to it are proposed.
- `gallery/docs.html:72-88` derives search only from the seven visible
  `section.guide` blocks and matches every query word with `includes`. It does
  not index the linked detailed guides. Consequently, supported starter names
  absent from the Start primer cannot lead a reader to that workflow through
  the landing search. This is a source-backed prediction, not an executed
  browser result; the discriminating browser sample below must test it.
- `gallery/docs.html:7-9` and `gallery/docs-review.json` retain the global
  reviewed source `11249a60`, while the visible notice at line 29 says
  `2b6cc4d7`. That visible notice presents a different primary review baseline
  from the metadata and manifest. Correct the notice to the retained
  `11249a60`; do not promote a partial source review into a global restamp.

Mechanism: the detailed first-project guide was expanded for create-only
workspaces, but the landing Start primer retained the earlier coding/conversation
entry path. Because the index is deliberately derived from visible primer text,
this copy omission also becomes a task-finding omission. The contradictory
visible review SHA is a separate copy provenance defect, not permission to
refresh every pinned source contract.

## Bounded change and exact proposed ownership

The accepted partition owns only these four repository paths:

1. `gallery/docs.html`: change only the Start category/primer as needed to name
   Documents, Simple workspace and Blank, provide their supported local CLI
   alternatives, state local file/registry/Git effects, and separate provider
   authentication as a prerequisite for later agent work. Preserve the seven
   categories, stable `#start` destination, `.html` detailed-guide link,
   installation/public-artifact qualifications, and all other handbook groups.
   Correct the visible primary-source notice to `11249a60` for consistency with
   the retained manifest and meta tags; this is not a claim to restore the page
   literally from that commit. Retain all three metadata values and their
   existing date/release.
2. `gallery/docs-review.json`: update only `sha256["gallery/docs.html"]` after
   deliberate review. Preserve every other hash cell, source `11249a60`, date
   `2026-10-05`, release `pre-release`, schema and coverage set. The parent has
   reported 22 inherited mismatches: 20 source-contract drifts and two content-page
   mismatches. The actual gate is still pending; this draft has not rerun it or
   independently inspected every drifted file. Their existing
   evidence and all unowned pins must remain unchanged and disclosed.
3. `test/e2e/site_docs_test.go`: extend the existing actual browser search
   behavior/fixture controls to prove the local-starter task can be found and
   that omitting the primer makes the intended assertion fail. Reuse and, if
   needed, strengthen the existing isolated real CLI workspace examples for
   exact create-only outcomes and zero agent startup. Do not alter shared CLI
   helpers, production source, provider code or unrelated tests.
4. `docs/design-637-local-starter-task-finding.md`: this new causal design and
   its bounded results. Do not modify the original linked
   `docs/design-637-website-documentation-guides.md` or any other Mission design.

No capability implementation, runtime settings, provider authentication, account
root, installed artifact, deployment, publication or roadmap action is included.
The HTML remains plain local-preview-compatible content and existing local
search. New JSON/site metadata mechanisms are outside this slice.

## Criteria registered before implementation or execution

Every sample must report PASS, FAIL or NOT RUN separately for each criterion,
with exact source/test/design hashes and retained logs/captures. An expected
negative result must name its intended assertion; a compile failure, timeout,
missing fixture or early helper exit is not successful discrimination.

### C1. Source and copy agree about the local creation alternatives

PASS requires the Start primer to name all three accepted templates and state
that local creation/registration can precede provider authentication and agent
work. Its literal CLI examples must use current builtin `commandem new` syntax.
State creation is local and may initialize Git; it is not a read-only command.
Retain separate trusted-build, installed-version and later Chat prerequisites.

FAIL if provider login is still a prerequisite for the create-only path, any
starter is invented/omitted, the examples imply automatic agent/build startup,
or a source-only review is described as installed/provider certification.

### C2. The actual landing search can find this task and discriminate omission

Before changing the test/source, retain the original Start/search bytes and
baseline outcomes. Exercise the shipped search initializer on actual page DOM,
not a second implementation of its matching algorithm. Queries `documents`
and `blank` must return the existing `#start` link and meaningful matching
context. Include `simple workspace`, the paired query `blank workspace`, and a
case variant so the accepted starter wording and all-word matching are tested.
Following the link must reach the actual Start section and its detailed
first-project `.html` guide link. Preserve account/multiword/no-result/clear,
query-length/word-bound and search-error positive controls.

Run a private copied-page variant that removes only the new local-starter
primer content while retaining search, anchors and the unrelated controls.
Keep all seven `section.guide` elements and remove the new content before the
real initializer runs; the existing global index-error fixture is not this
control. It must fail the intended local-starter result assertion, while the
unrelated healthy opposite controls continue to pass. Restore exact accepted bytes and
rerun the same selection GREEN. Record which page/source bytes were actually
served and which DOM queries/actions were delivered.

FAIL if a helper produces the expected result without exercising the real
search, the omitted-primer variant stays GREEN, unrelated breakage explains
its RED, the expected assertion never executes, or restored source still fails.
An original baseline with no new queries is coverage evidence, not a RED.

### C3. The literal examples are actual create-only CLI operations

Use only fictional fresh isolated HOME/registry directories and an explicitly
built private CLI. Run the exact documented Documents, Simple and Blank
examples through the real CLI. Each must register the new local folder and
produce its supported footprint. Blank has only manifest and local Git
metadata; document/simple starters preserve their expected shared guidance and
content folders. No commits, remotes, coding toolchain/configuration, active automation/hooks,
queued runs, automated build or agent turn may be created by these examples.
Standard local Git initialization metadata, including inert `*.sample` hook
files, is legitimate and is not evidence of active automation.
Retain the existing source-backed create-only completion assertion and actual
workspace files, rather than judging stdout alone.

Zero-agent-startup is currently source-backed only. Feasibility of a safe
positive fake-counter route remains a pending read-only audit; do not infer
that such a route exists or run any real provider path. Dynamic absence
evidence needs a discriminating synthetic instrument.
Explicitly pass controlled executable overrides/environment into the actual
CLI child: the existing `cli.run`/`runStdin` strips ambient `COMMANDEM_*`, so
setting only the parent environment is not treatment delivery. Use the existing
explicit `runEnv` seam or an equivalent local call inside the owned test file,
with task-owned `COMMANDEM_HOME` and `COMMANDEM_NO_DOTENV=1` supplied explicitly.
A provider-free control through the actual CLI must demonstrate that the fake
executable/marker observes the intended attempt, then reset its evidence and
require zero attempts for workspace creation. No real provider executable or
credential may be reached by the control. Report the delivered environment and
marker facts without secret values. If the instrument cannot establish that
routing, report zero agent startup as source-backed only and leave its dynamic
criterion NOT RUN; do not infer it from a missing marker.

FAIL if an example requires real authentication/model output, reaches a real
provider, starts any agent/build/queue, creates a commit/remote/coding scaffold,
uses an unreceived tripwire environment, or writes outside owned temporary
fixture state. A fake counter never seen positive does not validate absence.

### C4. The bounded change preserves review evidence and inherited debt

Capture the original manifest and exact four-path source scope before edits.
The visible notice must identify primary baseline `11249a60`, matching the
unchanged manifest and meta tags. This is a consistency correction, not
literal restoration of the page from commit `11249a60`. Check exactly the primary header `p.notice`
source identity; separate explicitly qualified section source notes remain
valid and must not be mistaken for a global baseline. The original target cell
is `7ee87b56161de367327b55e4303b4a8e7e177ef34cb7503078200199601646b6`.
Only the `gallery/docs.html` content hash may change in
`gallery/docs-review.json`; all 130 other cells and global metadata must remain
byte/value-preserved. The new design is not a publication input.

The notice consistency instrument must discriminate independently of the
byte guard: in a private copy restore only the wrong primary notice SHA
`2b6cc4d7` while leaving correct global metadata intact and recomputing the
allowed target content hash. The new semantic notice assertion must still
produce the intended RED; hash agreement alone must not conceal it. Restore
exact reviewed content and rerun the same selection GREEN. Do not alter any
unowned pin or treat an unrelated error as this negative control.

Run the existing full freshness gate after the scoped correction and retain
its whole diagnostic. Its inherited 22 mismatches (20 source-contract drifts plus two content-page
mismatches) are expected RED, not a failure to be hidden or repaired by this
slice. The actual gate remains pending. Compare against the
retained pre-edit baseline: no inherited error may disappear through an
unreviewed pin/date/source change, and no new handbook-content or metadata
mismatch may be introduced. If the fresh measured count differs from the
parent's prior 22, record the actual delta and cause; do not rewrite the
expectation after observing it or claim exact preservation without comparison.

FAIL if hashes are blindly restamped, global source/date/release is promoted,
coverage shrinks, unrelated SHA cells change, or expected inherited RED is
reported as whole-handbook GREEN. A scoped content check cannot close full
source freshness.

### C5. Local source/build navigation and pixels remain usable

Run the current local site builder/link/fragment fixtures and verifier using
existing explicit publication inputs. Do not publish or install anything.
Require the seven category anchors, Start deep link, detailed `.html` link and
source/built-file navigation to remain valid. A full `make site-verify` may
retain C4's inherited freshness RED; report the earlier build/link components
separately and do not relax the gate to manufacture an all-green result.

Exercise real browser renders at desktop and narrow viewport metrics,
including 1280 and 320 pixels, with the actual Start content and the local
starter search results visible. Inspect the retained pixels for clipped
commands/steps, horizontal overflow, hidden navigation and obscured controls.
Check direct-file source and built previews separately with fresh output paths;
PNG dimension checks alone are not narrow-screen layout proof. Direct-file
captures establish navigation/pixels, not JavaScript search operation or network
confinement. The loopback browser helper is not an OS firewall. Preserve the
existing offline and search-error fallback behavior.

FAIL if source/built bytes or destinations diverge, commands are clipped,
controls become inaccessible under the scripted checks, screenshots are stale,
a viewport is only assumed, or a helper exit is treated as render evidence.

### C6. Reports retain the actual acceptance boundary

PASS requires the final bounded report to separate actual CLI/browser/scripted
checks and inspected pixels from source-backed predictions and NOT RUN items.
Record initial instrument errors, refuted assumptions and intended negative
results. Original Mission 637 Task 5 remains pending for human task finding,
keyboard/screen-reader acceptance that was not observed, and broader handbook
freshness remains open. Source acceptance is not website publication or an
installed artifact claim.

FAIL if scripted searches or agent inspection are renamed human usability or
screen-reader certification, this slice claims all Mission 637 done, or an
unperformed gate/provider/install/deployment is reported complete.

## Effect and confidence before the sample

Intended effect: an operator can find an already-supported local documents,
simple or blank workspace from the primary handbook without treating provider
login as a creation prerequisite. Visible review identity will match its
retained global baseline rather than imply a newer whole-handbook attestation.

Current confidence: high for the named source/template and static index/copy
mechanisms. Runtime search discrimination, actual CLI treatment/absence proof,
rendered layout and post-change preservation are pending. No runtime PASS,
source acceptance, global freshness, human/screen-reader usability, installation
or publication is claimed by this private criteria draft.

## Retained baseline evidence

At original handbook SHA-256
`7ee87b56161de367327b55e4303b4a8e7e177ef34cb7503078200199601646b6`,
the real source-page search initializer ran in a fresh headless Chrome profile.
All seven guides and an affirmative completion witness were present. Queries
`documents`, `blank`, `simple workspace`, `blank workspace`, and `DoCuMeNtS`
returned no links. In the same page, `accounts` found `#configure` and
`account model` found `#recover`. This measures the predicted omission; the
sample runner's zero exit denotes successful observation, not product PASS.
The private JSON report retains each query/result and exact served/input bytes.
The Chrome group was explicitly terminated/reaped after its complete DOM
witness, then observed empty; natural browser-process completion is not claimed.
DNS/background-network controls are not an OS-level egress proof.

The unchanged full freshness checker exited 1 with exactly 22 reviewed-file
changes, matching the pre-edit byte comparison: 20 production contracts and
two collaboration pages. Its raw log SHA-256 is
`0403b8d0698d766f10ceed905f041da6263d92b929cafdeeeb6a9301300b258d`.
Existing site fixtures passed 51 tests and freshness fixtures passed eight.
These are bounded instrument checks, not whole-site freshness or publication.
All gate groups were empty, pins unchanged, and no provider was invoked.

The first committed-instrument baseline selection exercised real source search
at 1280 and 320 pixels. Both emitted exactly five intended missing-starter
console errors, complete witnesses, seven guides and no unrelated control
failures. The actual obsolete primary notice failed its semantic assertion;
the private healthy/wrong-notice and eight missing/duplicate controls passed.
Raw log SHA-256:
`b2decff72e9dece94e69e177c175c728d268e144444e898336d477773b8d1ab8`.

The same selection calibrated the real CLI route to one synthetic local
executable invocation and one verified zero-cost turn. All three workspace
examples then hit an unexpected fixture RED: macOS child `Getwd` recorded the
physical `/private/var` path while the test expected its `/var` alias. This
convicts the expected-path fixture, not workspace registration. The correction
canonicalizes the fresh fixture working directory before executing the literal
relative examples and constructing their exact expected registration maps.
No production code or equality assertion was weakened. Full post-creation
absence/state checks were not reached in that initial run and are still pending.

The corrected workspace fixture then passed the parent and all three literal
examples (four test outcomes). It observed one invocation and one verified
zero-cost turn during separate synthetic calibration, then zero controlled
executable invocations for creation and inspection in every fresh workspace.
Exact footprints, minimal manifests/registrations, absent commits/remotes/active
hooks and empty runs/receipts passed. This is real CLI and controlled-route
evidence alongside the unchanged create-only source branch, not syscall or
network tracing. Raw log SHA-256:
`e252bfdf83676e1c439d4e34bc27608f49d3202dd31820dd7d9158f88f1bd579`.

The reviewed HTML candidate was copied byte-for-byte as SHA-256
`39778a274ff48daf0084f9dbea66d1ed5d18040d5740d640abce481a4647f293`.
Only its one content-hash cell changed in the review manifest. Reversing that
exact replacement reconstructs the original manifest bytes; all 130 other
hashes, all 131 keys and global metadata remain unchanged.

The first post-correction focused selection produced 69 test outcomes:
66 PASS and three FAIL (the two omission cases and their parent). Healthy
source/built desktop/narrow search, notice controls, literal CLI examples and
existing browser checks passed. Both omission witnesses still delivered all
five intended failures, seven guides and no unrelated failures. Their oracle
refused the correct diagnostics because `webverify` retains console string
values as JSON-quoted text. Its existing unit contract confirms that behavior.
The test now decodes a valid quoted string once, preserves a plain-string
fallback, and requires the five exact messages as a multiset. Duplicate,
missing, unknown, wrong-kind or omitted diagnostics remain refused. Production
search and browser helpers were not changed. Initial raw log SHA-256:
`79b77d44d37015c30bb2f95ae63c137e6bcc68c9e3dd68ba5f2d6f17de793d3b`.

Actual 1280- and 320-pixel starter captures showed all literal commands, the
copy control and explanatory text without horizontal clipping; commands wrap
at 320 pixels. Healthy-search captures initially showed the navigated Start
section because browser anchor scrolling followed the test's immediate scroll
reset. The dedicated async test listener now waits for that movement, positions
the real search panel and checks its placement before its completion witness.
This corrects evidence capture timing, not site behavior.

Local site build and link verification passed (39 pages). Full freshness after
the correction produced the identical 22-error diagnostic bytes and SHA-256
as the baseline. This preserves disclosed inherited debt; site-verify is not
GREEN and no publication/readiness claim follows from the scoped checks.

## Frozen scoped verdicts

The final affected-search rerun passed all seven test outcomes (six real
browser cases plus parent), with zero failures/skips: package 12.250 seconds,
runner 14.066 seconds. Raw log SHA-256:
`567676c49d55e1b15c02792d752de962679311e671d2e6d1070e89a992531d36`.
Source and built healthy pages returned Start for all five queries at 1280 and
320 pixels; the two omission copies refused exactly those five queries while
all unrelated controls and seven guides remained healthy. Final desktop/narrow
search-result pixels were inspected: result/context/clear control were visible,
with no horizontal clipping. Direct-file built-preview pixels were also inspected
and showed the retained review identity and navigation.

| Criterion | Scoped verdict | Evidence and retained boundary |
| --- | --- | --- |
| C1 | PASS | Three existing local starters and literal commands, conditional later-agent login, unchanged source/template pins and detailed guide. Native picker claims remain source-backed, not a device run. |
| C2 | PASS | Original actual source produced five missing results; corrected source/built pages pass real-initializer queries and exact omission controls, with affirmative witnesses. |
| C3 | PASS | Isolated actual relative CLI examples, exact files/registration and empty automation state; one-turn local fake calibration followed by zero controlled invocations. No real provider or syscall/network tracing. |
| C4 | PASS for preservation; full freshness FAIL | One content pin only, global metadata/130 other pins byte-preserved; independent obsolete-notice and shape controls discriminate with recomputed private pins. Whole freshness retains identical 22 failures. |
| C5 | PASS for scripted preview | Site build, 51 site fixtures, eight freshness fixtures and 39-page links pass; actual desktop/narrow primer/search and direct-file pixels inspected. DOM focus checks and rendering are not human accessibility acceptance. |
| C6 | PASS for reporting | Baseline, fixture REDs/corrections and confidence limits retained. Human task finding and keyboard/screen-reader acceptance are NOT RUN. Original Task 5 and Mission remain open. |

The three scoped agents authored HTML/tests and independently reviewed full
frozen files and byte-preservation controls. Full Go, normal source hooks and
landing are separate acceptance steps after this frozen review; their final
evidence belongs in the source commit body and Mission record. No installation,
app restart, publication, provider turn, research or study action is authorized
by these scripted preview results. Synthetic fake calibration is test-only.
