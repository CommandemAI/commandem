---
status: implementing
mission_id: m-7aaf3a41
task_id: t-e07d9c28
---

# Coherent Mission 772 template audit unit

## Trigger, evidence, mechanism and scope

The interim handoff queues the complete A5 candidate
`be31fd10c2520dd92b446254de36cfd819dd517a` for coherent Mission 772
integration. Source review against accepted main
`a07171a3fbaf8714ec9e430c48300ca38388b780` found no upstream change in
`internal/swarmtemplate` since the candidate's whole `4ba5b478` parent.
The candidate changes five files together: store/history/list behavior,
rendered custom parameters, and the corresponding existing/new tests.
`Store.History` changes from two returns to three, so its caller migrations
must travel with the production files. Current main and the queued S11
web/MCP/queue candidate contain no template CLI or `History` consumer.

The exact source mismatch is in the candidate's new recipe custom-parameter
path. Template parameter/placeholder matchers admit hyphens. `renderTask`
accepts a declared `review-team` token but delegates to `recipe.Render`,
whose matcher excludes hyphens. A recipe containing `{{review-team}}`
therefore reaches a successful return with the token still present. The
existing `audience` test does not exercise this accepted parameter shape.
At source review this was a reconstructable static finding; the later
qualifying compiled RED is recorded below.

The fresh durable workbench is `codex-772-template-audit`. It will preserve
the original candidate branch and apply its complete five-file committed
delta without committing. Its additional scope is one new delivery test
file, this causal design and one selected bounded pending Mission 772 task.
The existing shared recipe renderer, CLI dispatch, S11, accounts, providers,
Swift, owner settings and other workbenches are outside scope. No treatment
may precede the new control's actual qualifying compiled RED.

## Criteria written before new controls or execution

| ID | Required observation and discriminating control |
| --- | --- |
| C1 | A declared hyphenated parameter must reach the actual `TaskFor` recipe getter once and produce the exact resolved task in the requested destination context. The candidate's expected negative is a successful return containing the original hyphen token; Parse/Render/getter/destination setup failures are INVALID. |
| C2 | The same declared parameter must work through an explicit roster and the actual `WorkerTask` path. A shared-recipe underscore parameter is a second known-working control. These must pass while C1 fails, so a broken general pipeline cannot masquerade as the hyphen defect. |
| C3 | A recipe parameter containing quotes, newlines, TOML-looking worker tables, nonidentifier literal braces and a literal `{{project}}` remains one opaque supplied value. The recipe's own destination `{{project}}` resolves separately. No recursive interpretation, new roster, target mutation or second parsing pass is introduced. This follows the current recipe engine's single replacement pass. |
| C4 | The complete five candidate file pins remain exact during baseline preparation; the new controls use current candidate APIs. The shared renderer is unchanged. Only the delivered wrong task string qualifies the new RED; compilation, source mismatch, unsupported schema, getter non-delivery or failed positive controls is INVALID. |
| C5 | Retain natural terminal, private logs and actual per-criterion verdicts. No Go, provider, native, baseline, treatment, hooks, commit or land is authorized by this source-only packet. Future compiled RED, treatment, restored affected/full gates and serial landing need explicit root coordination. |

## Candidate mechanisms and limits retained

The candidate stages exact 0600 bytes, syncs/closes them, and uses exclusive
hard-link publication before syncing directories. It also preserves named
unsupported versions, quarantines empty legacy versions, and exposes per-version
problems while retaining usable history/list entries. These are candidate
source mechanisms, not new runtime or crash-durability acceptance claims.

`TestTemplateSaveIsAtomic` manually writes a hidden staging filename which the
old filename scanner also ignored. It does not interrupt `Save` or establish
a discriminating negative for the changed publication order. Preserve that
test and its narrower staging/history/permissions evidence; do not report
its name as a measured crash-durability result. Future template CLI work must
handle the third `History` result and `Summary.Problems`/zero usable version
explicitly. The current queued S11 candidate adds no such caller.

## Actual status

The criteria were written first. The exact whole five-file candidate was
adopted without a commit and its original branch is preserved. The selected
pending task is `t-e07d9c28`; canonical isolated roadmap edits preserve every
other task, comment and Mission field. P1 account draft/private accepted RED
and the archive-search work remain frozen.

### Actual baseline: qualifying compiled RED

The root-released short baseline compiled only the two new registered methods
using the absolute cached Go 1.27.2 toolchain, jobs 2, nice 15, offline module
resolution, a curated credential-free environment and short physical private
native HOME/TMPDIR. It ended naturally at 2026-10-13T17:59:34.981999Z with
exit 1 after 2.126 seconds. The sole leaf failure was the shared recipe hyphen
case: `For {{review-team}} in alpha at /fixture/alpha` was returned instead of
`For reviewers in alpha at /fixture/alpha`.

C1 passed its setup and delivery guards: the declared plan value was present,
the actual recipe getter ran once, no error was returned, and exact destination
context reached the text before the wrong-task assertion. C2's worker-hyphen
and shared-recipe underscore controls both passed. C3's actual recipe getter
ran once and the exact opaque payload, unchanged roster/target and separate
destination substitution passed. C4 had no compile, Parse/Render, getter,
context or other INVALID failure, with all twelve scoped/protected pins and
the empty index unchanged. C5 retained natural terminal, private raw JSON,
empty stderr, waited/reaped direct child, empty group and no observed matching
owned start identities. Process observation is partial, not proof of every
OS process's absence. There were three healthy test nodes and zero skips.

Root read the actual receipt, raw wrong-text assertion and opposite PASS
witnesses and accepted this as the qualifying compiled RED before treatment.
The raw stdout SHA-256 is
`9c53de6caa154755d9bfe888b5ab0565228736eb5a70ad099d5788d7ce0ccae4`.
Exact pre-fix whole-candidate source, controls and private negative receipts
remain preserved. No timing comparison, global machine quietness, store crash
durability, future CLI acceptance or full Mission completion is inferred.

### Narrow treatment and actual matching GREEN

The local `renderTask` bridge now maps each declared hyphen key to an unused
identifier understood by the unchanged recipe matcher. It copies the custom
map only when a bridge is required, avoids collisions with declared keys and
other temporary identifiers, and rewrites only original placeholder tokens.
Parameter values enter only the recipe engine's single replacement pass, so
their braces cannot be interpreted recursively. The original plan/parameter
map is unchanged; reserved variables still use the recipe engine's cached
context, unknown keys retain refusal, and task bounds/roster semantics remain.

The recipe rendering function and all treatment test sources remain unchanged.
On 2026-10-14 the root released one bounded source-adoption and matching-control
chain. Normal WIP commit hooks passed Go format, vet, tidy, secret scan, roadmap
and workbench gates; no-source gesture and Swift hooks skipped. The own pending
WIP `f5a3a7b3` rebased conflict-free onto whole accepted main `beb231f4`, producing
clean own branch `7531423f`. This preserves pending work; it is not a final
acceptance commit or a land receipt. Seven owned non-roadmap files stayed
byte-exact, all other Missions and every accepted Mission 772 task/comment were
preserved, and task `t-e07d9c28` remains pending.

The old protected whole-file recipe pin must not be carried forward as unchanged:
accepted main's YAML front-matter decoder changes `internal/recipe/recipe.go`.
Its rendering function is outside that accepted diff. The adopted whole-file
SHA-256 is `797aca082f0c4ebde216feb0d07f57e59038c0cdcd4516993c7cb8df93441b37`,
replacing old-base `80217d68503df4c2651d2fe93f7ea486b5bde894fd0bf47e03b0d6f2c4492334`.
The A5 render treatment still hashes to
`19ea3d9b57dc480c5e10346fd50f5c668669b00625058af4fab41185861f61f7`.
No shared recipe change was made by this unit.

The exact same two named control methods, with all test bytes unchanged from
qualified RED, then completed naturally at 2026-10-14T14:35:06.292066Z. Actual
receipt `fg-1ad4058f` records exit 0, two parent methods and five PASS test nodes,
zero FAIL/SKIP, and unchanged source/HEAD/status. The jobs-2, parallel-1, nice-15
invocation used the pinned cached Go 1.27.2 toolchain, fresh private HOME/TMPDIR,
offline module resolution and explicitly recorded child umask 022. The actual
recipe-getter, destination and opaque-literal witness logs, not exit 0 alone,
qualify the treatment. Go leader 9047 was joined and absent on a named check;
escaped descendant closure was not established. No whole-machine quietness,
performance comparison, crash durability or public CLI/runtime claim follows.

| Criterion | Actual bounded verdict | Evidence / limit |
| --- | --- | --- |
| C1 declared hyphen recipe delivery | PASS after qualified RED | Before: actual getter once and destination context followed by successful unresolved `{{review-team}}`; after: the same method's shared-recipe hyphen leaf PASS and getter/destination witness. |
| C2 opposite worker/underscore controls | PASS in both phases | Actual worker-hyphen and shared-recipe underscore leaf PASS; the latter's getter runs once. |
| C3 opaque literal parameter | PASS in both phases | Actual recipe getter once, unchanged roster/targets and exact opaque value with separate destination substitution; witness `custom_value_not_rescanned=true`. |
| C4 coherent sources and scoped adoption | PASS, bounded | Same control/treatment bytes across GREEN; all seven owned non-roadmap files preserved, whole accepted main adopted and protected recipe pin corrected honestly. |
| C5 terminal and causal evidence | PASS for this bounded chain | Authentic failed baseline retained, matching GREEN receipt/logs retained, direct Go leader joined; descendant completeness unknown. |
| Final integration | PENDING | Complete affected package/race, full CLI/E2E, final normal commit, coordinator acknowledgement and normal land are not run in this released chain. |

`TestTemplateSaveIsAtomic` retains only hidden-staging/history/permissions
coverage: it does not interrupt Save or discriminate the changed publication
order, and it does not prove crash durability. Future template CLI must handle
History's version-problem result and zero usable latest versions explicitly.
The broad S8 template CLI and full Swarms workspace remain open.

No baseline replay, provider/native call, owner settings scan, source-origin
push or land occurred. The original candidate and negative receipts remain
preserved. These results advance only the bounded task; no task completion is
claimed before the remaining full acceptance and actual normal land.

## Actual Save ordinary-write-failure criterion — preregistered before compilation

The existing hidden-staging test does not discriminate publication order. Root
selected a new Darwin-only real-Save control after source-only feasibility review.
This qualifies the already-authored candidate; it does not claim this control's
future RED caused the candidate fix. All prior RED/GREEN and source remain intact.
The selected task `t-e07d9c28` stays pending. No new production seam or fix is added.

| ID | Required observations in the same frozen fixture |
| --- | --- |
| W1 healthy delivery | Both candidate and legacy Save-body overlay parse the valid fixture, bind the exact private store, publish version 1 with exact nonempty bytes and mode 0600, and leave only v1.toml. |
| W2 failure delivered | In one bounded own child, a one-byte write to the same prepared template directory succeeds before limits. The child alone registers SIGXFSZ handling and lowers only RLIMIT_FSIZE.Cur to zero; Getrlimit must show Cur zero and unchanged Max before and after the actual Save call. Save must satisfy errors.Is(EFBIG). Other errors or signal death are INCONCLUSIVE. Original soft/hard limits are restored and Getrlimit verified before the final structured witness; parent limits remain unchanged. |
| W3 behavioral opposite | With only Save replaced by the accepted legacy body, actual final v1.toml exists at length zero after EFBIG and the absence assertion fails. The witness is printed before assertions, without Load/List/History which might quarantine the evidence. Missing exact empty-v1 witness is not the intended RED. |
| W4 candidate restoration | With identical fixture and all non-Save APIs unchanged, EFBIG occurs, final v1 is absent and no staging files remain. The same method passes; healthy must also pass in both arms. |
| W5 bounded identity and receipts | Child is the current test executable, fresh credential-free HOME/support/TMP, at most 15 seconds per healthy/limited arm, with output through pipes. Exactly one parsed named healthy/limited witness from the exact child PID must prove parsing, private store binding and all applicable delivery/final-state facts; exit zero without it is INCONCLUSIVE. Child reports measured facts only, and parent owns publication assertions. Waited natural child exits and raw output retained. Deadline/signal termination is INCONCLUSIVE. No parent/foreign signals or limits, provider, UI or shared HOME. |

Current state: SOURCE-ONLY/UNCOMPILED/UNEXECUTED. Proposed fixture is
`internal/swarmtemplate/save_publication_darwin_test.go`. The private baseline
overlay changes only Save's body from accepted source `e19096d2`; all candidate
surrounding source and identical new fixture are pinned. No baseline replay or
new production treatment is authorized by preparation. Future actual control
execution waits for the root's explicit serialized slot.

This instrument covers ordinary write failure before final publication on the
current Darwin host. It establishes no crash/power-loss durability, directory
fsync failure behavior, concurrent reader schedule, other filesystem/platform
acceptance or public template workflow. SIGXFSZ observation is diagnostic only;
measured limits plus EFBIG are the treatment-delivery oracle.

### Actual publication discriminator and complete affected package

The selected ordinary-write-failure control compiled and qualified without a
new production change. Receipt `a5p-1ab4c5da` retains all raw phases. The Save-body-only
legacy overlay used the identical frozen fixture and candidate surrounding APIs:
healthy passed; limited child naturally exited zero with actual EFBIG, Cur zero,
unchanged Max, verified original restoration and final v1.toml present at zero
bytes. Parent publication assertions, after parsing that delivered witness, failed
exactly the limited leaf and its parent. This was the intended behavioral RED,
not a generic child failure. The legacy phase naturally ended exit 1 at
2026-10-14T16:11:04.498627Z, healthy 1 PASS / exact 2 FAIL / zero SKIP.

Identical candidate phase naturally ended exit zero at16:11:07.846425Z: healthy,
limited and parent all PASS with zero skips. Actual EFBIG plus the same verified
limits/restoration yielded final v1 absent and no staging entries. This qualifies
the pre-existing candidate; our new RED did not cause that candidate's earlier fix.
No crash/power-loss or directory-fsync failure durability follows.

Complete `internal/swarmtemplate` ordinary and race phases then naturally ended
exit zero at16:11:12.560272Z and16:11:25.532556Z. Each contained 19 parent methods
and35 PASS nodes, zero FAIL/SKIP. Every tracked/new source, fixture, status, index
and HEAD stayed unchanged before/after each phase. Four Go leaders were joined;
all eight witness self-child PIDs and leaders were absent on the named closure
check. Parent Go/driver file limits remained unchanged; escaped-descendant
completeness is not established. Private fresh HOME/temp, offline toolchain,
explicit child022, jobs2/nice15 and bounded own-child15s were retained.

The first preflight STOP at16:08:08Z observed an external MCBotem Go holder and
ran zero A5 controls. Root then explicitly authorized only this targeted chain
to overlap the exact external identity/verified descendants; the guard still
refused any other holder. That preflight negative and scoped overlap are retained,
not rewritten as machine quietness or foreign owner closure. Final scoped census
was empty at16:11:28.891803Z; this is a named observation, not whole-machine proof.

W1-W5 PASS for bounded current-host ordinary failure and measured closure. Full
CLI/E2E, final normal commit/coordinator acknowledgement/normal land remain
PENDING; task `t-e07d9c28` stays pending. Public template CLI and full Swarms
workspace remain open. A6 source/runtime are separate evidence.


## Final accepted-base validation and Python-only continuation

Whole accepted integrate3 main2f0b7314 was normally adopted into clean own
8ed72122. All seven Go files and four protected recipe/template sources remained
byte-exact to the qualified candidate; only the selected manifest union changed
with accepted foreign records preserved. Task t-e07d9c28 remains pending until
coordinator grading and actual normal land.

The single complete chain sa5-ec5f1ad2 naturally finished at
2026-10-14T18:39:25.437731Z. Inventory166 packages was complete; no filter or
exclusion replaced it. Its raw full result is FAILED:13265 PASS/6 FAIL/22 SKIP
nodes (5725 PASS/5 FAIL/22 SKIP parent tests). Complete CLI passed4054 nodes/
1549 parents, zero FAIL/SKIP. Complete own package and affected race each passed
35 nodes/19 parents, zero FAIL/SKIP; vet/build each exited0. All frozen source,
index, status, HEAD and Go-tool pins stayed exact; every leader naturally joined.

Four E2E parent failures were TestRoadmapGuardRejectsIDDrop,
TestRoadmapGuardRejectsCampaignIDDrop, TestRoadmapGuardAllowsOrdinaryEdit and
TestRoadmapGuardIDDropEscapeHatch. The private runner placed system Python
before supported Homebrew Python; actual child imports failed with missing
tomllib. This was our validation recipe error, not a source change or A5 product
failure. The other failed parent, TestArchiveSetupUnsafeObjectsRemainUnchanged
(parent_setgid child), remains the previously documented inherited limitation.
Neither area is silently relabeled green. Original E2E was1181 PASS/4 FAIL/6 SKIP.

Root authorized only a Python-selection correction and bounded continuation;
no all./..., CLI, race, vet or build replay. A sole private python3 shim selected
pinned Homebrew Python before the otherwise-identical PATH. Actual old probe
reported Python3.9.6, canonical hashdff59503, no tomllib and exit78. New probe
reported Python3.14.4, canonical hash5c3ea934, successful import and exit0. All
other executable selections/content hashes stayed identical. Fresh private
HOME/TMP/GOPATH paths explicitly differed; this is not a same-environment claim.

The four exact real goal controls all passed before the one complete unfiltered
E2E continuation. Receipt a5e-d3fec5f8 naturally finished at
2026-10-14T18:52:33.820857Z:1185 PASS/0 FAIL/6 SKIP nodes,338 PASS/0 FAIL/6 SKIP
parents. The six skip identities match the original run: deterministic routing
provider availability and five opted-out browser/site checks. They remain
unexecuted coverage. Source9/protected4, index/status/HEAD and Go/Git/other-tool
guards stayed exact; the measured difference was the pinned Python shim plus
fresh private roots. All leaders joined without timeouts and named PIDs were
absent; escaped-descendant closure is not established.

| Final gate | Verdict | Scope and limits |
|---|---|---|
| Ordinary Save publication discrimination | PASS | Real EFBIG/limit/restoration/opposite empty-v1 witnesses; existing candidate qualification, not crash durability |
| Complete affected and race packages | PASS | 35 nodes/19 parents each, zero FAIL/SKIP |
| Complete CLI, vet, build | PASS | CLI4054 nodes; vet/build0 on the frozen source |
| Original complete Go run | FAILED | Inherited setgid plus four Python-recipe failures retained |
| Four corrected roadmap goals | PASS | Real negative/positive assertions, zero skips; no source repair |
| Corrected complete E2E | PASS with six explicit skips | 1185 nodes/338 parents; unchanged skip IDs, original failure receipt preserved |
| Final integration | PENDING coordinator grade/normal land | Required final-commit hook outcomes are recorded separately; selected task pending |

The private full and continuation result/closure summaries are retained under
cm-swarm-a5-full-ready; original bounded RED/GREEN packets remain intact. This
proves bounded template storage/rendering and ordinary write-failure publication
on the current host. Live providers, public authoring/launch CLI, crash/power-loss
or directory-fsync failure durability, other filesystems/platforms, full Swarms
workspace and A6 runtime acceptance remain separate/open.
