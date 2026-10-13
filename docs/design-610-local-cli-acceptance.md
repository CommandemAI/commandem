---
mission_id: m-2fc6d03d
---

# Repeatable local adapter CLI acceptance

## Trigger, evidence and scope

The coordinated backlog batch requests bounded Go workflow work without native
changes, live services, provider calls or installation. Ordinary Git, managed
WebDAV and durable Obsidian file delivery already shipped. Their existing design
ledgers record successful one-off private source-binary acceptance. This unit
does not claim to introduce those workflows or prove them for the first time.

The durable regression gap is that the Git/WebDAV CLI tests run `execVerb` in
process, and the committed Obsidian e2e case exercises legacy immediate delivery
rather than configuration-only saved vault selection. Those tests cannot observe
the compiled binary's `main` startup path. In particular, `main.go` performs
`incognito.RecoverAbandoned()` before these collaboration operations, unlike the
existing early recovery/import routes. Whether a declared no-write preview
deletes an unrelated abandoned-session fixture must be demonstrated, not inferred
from its returned JSON. Production remains unchanged until that control convicts
the behavior and the root coordinates the exact fix.

## Criteria frozen before implementation or execution

1. **Ordinary Git workflow:** the real harness binary previews one explicit local
   bare-remote/branch/namespace selection without persistent writes, applies one
   exact approved Comment, returns an actually delivered commit, preserves the
   ordinary checkout's HEAD/index/config/tracked/untracked/ignored bytes, replays
   without another operation/commit, and saved Pull returns counts 1 then 0 with
   pending observations rather than native imports. Independent Git reads prove
   the remote received the reviewed mixed-ending Unicode Markdown body.
2. **Git negative delivery:** wrong approval refuses with empty stdout and exact
   saved-state/remote/ordinary-checkout witnesses. A stale approved update refuses
   without changing the remote or ordinary checkout; any retained attempted
   delivery must not falsely report completion.
   A second ordinary Git writer supplies the winning revision; the winner's body
   must survive. Invalid/mixed CLI inputs refuse before a callable Git tripwire.
3. **Managed WebDAV workflow:** only a loopback private HTTPS fixture is allowed.
   Its CA is selected only in the child environment, without system/keychain
   trust, an insecure transport, or production changes. A real request counter
   proves one conditional create, exact body/reference preservation, and completed
   replay/retry without HTTP or a usable credential. Saved Pull reports 1 then 0.
   Retained configuration/transport state omits resolved credential values;
   normal delivery receipts omit credentials and source content. Authorized
   private review and the durable approved outbox intentionally retain the
   exact source payload. This unit preserves that existing privacy contract.
4. **WebDAV negatives:** wrong approval, changed reviewed bytes, invalid credential
   input and incompatible flags refuse without network/state mutations. The
   counter must have observed a real healthy request, so zero is discriminating.
   This does not certify arbitrary stale reviews: the shipped WebDAV plan does
   not bind an observed remote ETag. Existing adapter ETag conformance is retained.
5. **Durable Obsidian setup:** real preview/apply persists only an explicit
   `obsidian_vault_files` configuration. Removing `.obsidian` after preview
   refuses without state/content changes; restoring it allows the same approval.
   Replay preserves saved bytes. The actual read contract shows the vault
   provider and no content operations/receipts. The unrelated vault document and
   all vault bytes remain unchanged; no namespace is created by configuration.
6. **Startup privacy witness:** seed an unrelated synthetic abandoned incognito
   root under the fixture's exact support directory, including a valid dead-PID
   tombstone and hashed attachment canary. Git/WebDAV/Obsidian previews and early
   invalid-input refusals must preserve those bytes. The opposite real-binary
   `version` invocation must remove a separately seeded identical root, proving
   the witness is actually on normal startup's cleanup path. An observed preview
   purge is RED and requires root review before a production change.
7. **Discrimination and integration:** retain baseline failures, including setup
   mistakes. After source-ready handoff and the root's compiler-slot grant, run
   the focused actual-binary controls. At least one meaningful compiling omission
   (skip Git apply or remove the accepted early-startup boundary) must make the
   same gate fail at its named criterion. Restore exact source and rerun before
   serial full Go/e2e/vet/build and normal commit/land gates owned by the root.

A missing result, a fixture trust failure, a marker not on the real cleanup path,
or a control that never exercises its intended condition is INVALID rather than
product evidence. Any failed criterion stops acceptance of that scope. No full
research run, live provider, user-state scan or native process is involved.

## Claim boundaries

This is repeatable source CLI regression qualification using temporary HOME,
support state, ordinary Git repositories and a loopback HTTPS fixture. It does
not close Mission 610's original adapter tasks: private-remote authentication,
live Obsidian/Nextcloud certification, watchers, collection discovery, attachment
file transfer, native Note ancestry/import, ACLs, multiwriter UI and the full
provider catalog remain separately open. No installed binary update is claimed.

## Verdict

Pending. Criteria were written before source authoring and before any test or
compiler invocation in this workbench. Root owns roadmap and integration gates.

### Retained startup baseline

The root-authorized single startup test ran against frozen `58112689` with Go
1.27.2, two compiler jobs, GOMAXPROCS 2 and nice 15. It ended naturally with exit
1 in 21.927 seconds; the owned process group was empty after wait and all frozen
source hashes were unchanged. This was a focused control, not full e2e acceptance.

The opposite real-main `version` invocation actually removed the seeded root.
Its 41-byte synthetic attachment hash was
`f43318e4b2c2dfd06d057007905cd8f233587750bb805aa1021884d076173b09`.
Five delivered preview/refusal cases then failed on deletion of that unrelated
root: valid WebDAV preview, valid Obsidian setup preview and all three mixed-flag
refusals. These are qualified RED privacy witnesses. The valid Git preview is
INVALID for healthy-treatment qualification: it exited 1 at the generic Git
preview validation diagnostic before the allowed-review oracle. Its startup
purge log does not turn an invalid healthy fixture into valid six-case proof.

Private evidence remains under the integration owner's coordinated-batch root:
`610-cli-acceptance/baseline-startup-20261013T073204Z.jsonl` (SHA256
`5543eaa3effd6dc1d3844d9e2bc58f1c30adb31c2d12b3c4416551ecf5323868`)
and its terminal `.receipt.json` (SHA256
`aefc4a1c4c67706d9230f7612aaf7e8044ac3db4a714fb3efe0c7b8387ffc43e`).
No production or fixture change followed that run.

### Git fixture diagnosis criteria before execution

Source inspection identifies one environment difference requiring an actual
control: the minimal CLI child omits TMPDIR, whereas the accepted in-process
fixture inherits it. On this macOS host the default `/tmp` is a symlink;
`expectedRevision` creates a temporary root there, and `makeGitOwnedDirectory`
requires that root's parent to be a real directory. This is a hypothesis until
the following single temporary diagnostic case runs:

- Independent Git reads must establish the exact canonical ordinary checkout,
  exact local bare remote and existing `main` branch.
- Under the CLI-equivalent environment with TMPDIR empty, Lstat must confirm
  the actual default temporary-root alias and exported `PrepareGitDelivery`
  must return exactly `owned Git workspace parent is not a real directory`.
  Any other result is INVALID for this proposed mechanism.
- Changing only TMPDIR to a separate explicitly owned canonical real directory
  must make the same request return an allowed plan with expected revision
  `missing`, then make the real binary return the identical plan digest. No
  validator, adapter, source fields, remote, ordinary checkout or production
  behavior may change to obtain that result.

The private temporary instrument was
`test/e2e/collaboration_git_diagnostic_test.go`. Original regression tests remain
unchanged during diagnosis. The root must coordinate the current native holder
before any diagnostic compiler invocation; no runtime verdict is yet recorded.

The single diagnostic subsequently ran against root-adopted `3ccb` with the
reviewed startup treatment present. It passed naturally (exit 0, 14.723 seconds,
one test), with unchanged source pins and an empty owned process group after
wait. Independent Git observations established canonical checkout, exact local
bare origin and the existing main branch. Empty TMPDIR produced the registered
exported-Prepare refusal with the actual default-directory symlink witness;
changing only TMPDIR produced an allowed plan, then the actual binary returned
the identical plan digest. This convicts fixture environment, not source fields,
Git authorization or an adapter validator.

Retained private diagnostic JSON is
`610-cli-acceptance/diagnostic-temp-root-20261013T082509Z.jsonl`, SHA256
`938facdc9f8114e8546272cb651f2cbbf400f7abfb6a074e171bd009100a4fac`;
terminal receipt SHA256
`73a15c427c9292a805a877529d17fa846c3f9c94129cb99f5b3ffdcfbcdf0f65`.
The short two-job, nice-15 Go control was explicitly authorized beside an
observed activityorder native gate; it is not a quiet-machine measurement or
evidence that the native gate closed.

After conviction, the Git fixture selects a separate canonical private TMPDIR
only in its child environment. That directory is outside fixture HOME, so the
existing persistent byte/mode/mtime assertions remain unchanged. Adapter and
validators remain untouched. The original invalid healthy Git baseline is kept;
one corrected healthy startup Git leaf is the next authorized control.

That corrected leaf then passed naturally (exit 0, 7.954 seconds) against the
reviewed root startup guard. Its parent normal `version` control purged the
separately seeded root; the actual valid Git preview preserved the exact
41-byte artifact hash, bytes, modes and mtimes. Only the root test and the Git
leaf ran; the five previously qualified privacy cases were not rerun in this
bounded slot. Owned process group was empty after wait, stderr was empty and
all run source pins were unchanged. Private JSON
`610-cli-acceptance/healthy-startup-git-20261013T082745Z.jsonl` has SHA256
`d330f29e4931ab9c070b9a498faaf556ab0db4fad67924b31b394272bbdd520a`;
terminal receipt SHA256 is
`823f7c742a188405e4d2d936e6dbeb5152669a1fdee82018bbac910a850fbc71`.
This qualifies the corrected healthy Git fixture and this one preservation
criterion. It is not acceptance of all six restored startup cases, all adapter
workflows, the cleanup-guard omission, or full Go/native integration.

The exact 3,934-byte diagnostic source was subsequently archived outside the
test package as private
`610-cli-acceptance/diagnostic-instrument/collaboration_git_diagnostic_test.go`,
with SHA256
`cd03a4b35354c4f2f9f699b077f50ab1eddbfe577f1fa8623bbcb4e00163d70f`.
Its manifest binds the actual diagnostic and healthy-Git receipts. Only that
owned untracked instrument was removed from the workbench. Full integration
will therefore not adopt a host-specific `/tmp` observation as an enduring
adapter behavior contract. All normal assertion bytes remain; the child-only
canonical TMPDIR correction remains outside fixture HOME.

### Current criterion ledger

| Criterion | Current verdict | Actual evidence and remaining gate |
| --- | --- | --- |
| 1 Ordinary Git workflow | PASS, bounded local fixture with calibrated receipt observer | Final normal selector proved independent delivered commit/body, ordinary checkout preservation, exact replay and saved Pull 1 then 0 through the real binary. Independent review found the original multiline receipt observer blind to JSON-escaped body-only content; its compiling omission failed the intended assertion, the corrected pure observer passed, and the actual roundtrip passed with that observer. No private-network authentication or installed claim. |
| 2 Git negative delivery | PASS, corrected oracle | Wrong approval, altered plan, callable Git early refusal and stale independent writer controls passed. The original wrong inner-digest oracle failure remains retained; corrected outer approval calibration proves failed/nil-Result delivery while the remote winner and checkout survive. |
| 3 Managed WebDAV workflow | PASS, loopback HTTPS | Actual private-CA conditional create, exact payload/reference, completed replay/retry without credentials/HTTP, credential retention/output boundaries and saved Pull 1 then 0 passed. No live service or ACL claim. |
| 4 WebDAV negatives | PASS, bounded inputs with calibrated pre-call snapshot | Wrong approval, altered plan, invalid reference and incompatible flags preserved state and sent no HTTP; the same counter subsequently observed healthy delivery. A logged test-owned mutation passed the original post-call observer but failed the strengthened pre-call comparison at its intended assertion; exact restoration returned the normal negative/healthy controls to green. No arbitrary stale-review certification. |
| 5 Durable Obsidian setup | PASS, synthetic vault | Lost vault scope refused, restoration admitted the same approval, configuration-only apply retained vault provider, exact replay preserved bytes, no content/outbox export occurred and unrelated files remained unchanged. |
| 6 Startup privacy witness | PASS, bounded real-main controls | Normal version cleanup and all six preservation cases passed together. Exact compiling guard omission caused only six intended artifact-purge failures; exact main restoration returned all seven test nodes to green. Original RED/INVALID evidence remains retained. |
| 7 Discrimination and integration | PARTIAL | Selector units passed five nodes; corrected whole normal adapter selector passed 14 nodes; exact cleanup omission/restoration qualified with unchanged helper/fixture hashes and natural owned-process closure. Full root-owned integration, normal commit and land gates remain pending. |

No broad Mission or original adapter task is complete from these bounded runs.

### Retained final-byte unit setup failure

After the root adopted whole `eddabacf` with the owned source bytes preserved,
the first authorized final-byte scoped gate selected only
`TestAdapterPreviewStartup*`. The private curated-HOME runner used absolute and
nested-PATH Go 1.27.2, two jobs, GOMAXPROCS 2, nice 15 and child umask 022.
It stopped naturally with exit 1 in 0.902 seconds before any test node ran.
The setup diagnostics report multiple standard-library packages as unavailable
in the pinned toolchain and one absent shared build-cache artifact. This is
INVALID for source/test acceptance; no cause of the tool/cache condition is
attributed and no product assertion failed.

The owned process was reaped and its group was empty after wait. Private stdout
`610-cli-acceptance/startup-units-final-eddabacf.stdout` has SHA256
`58219d9aa8c43217430f95b004bfcf195f1e3e60e6139d2e700dd9201179313c`;
terminal receipt SHA256 is
`88d23ed2990954f8ae6704a54632852b39cd3869f73de122513cca4b928e811d`.
The adapter, cleanup-guard omission and restored controls were not launched.
No source or fixture correction follows this instrument failure without root
coordination. Every criterion's pending status above remains in force.

The root separately observed the six reported standard-library source
directories present, an unchanged pinned Go executable hash, and a single
fresh-private-cache GoList of those packages passing. The shared-cache cause
and any foreign actor remain unknown; no shared cache was wiped. The root then
qualified a runner with explicit pinned GOROOT and a private batch GOCACHE,
offline proxy/sum, curated environment and private HOME/support state.

The one authorized startup-unit reattempt on that runner passed naturally:
exit 0 in 34.539 seconds, five test-node passes, zero failures/skips and one
passed package. Both selection and exact operand-inventory assertions ran;
stderr was empty, the direct child was reaped and its process group was empty
after wait. This validates the named units on that instrument configuration;
it does not establish the cause of the earlier setup failure. Private stdout
`610-cli-acceptance/startup-units-privatecache-eddabacf.stdout` has SHA256
`301da9d6dd7d2f7ffa3046c13c72a0445bae3aff88ce75ca6988480d4d27b16e`;
terminal receipt SHA256 is
`8f868b2bc2c0acc494ad02bb8e304a2c3eb346a82546b27a4fba8be9dc17b995`.
No adapter, omission or full acceptance run was launched in this reattempt.

### Retained normal-adapter oracle failure and correction criteria

The first whole new-adapter selector on final `eddabacf` bytes stopped naturally
with exit 1 in 74.289 seconds (package time 53.905 seconds). It passed 13 test
nodes with no skips; the only failing leaf was
`TestLocalGitDeliveryCLIStaleApprovedUpdatePreservesRemoteWinner`, reporting
`stale attempt lost its exact original review identity`. Its prior assertions
already passed: initial delivery and captured precondition, independent second
writer, CLI refusal/empty stdout, unchanged winning remote tip/body and ordinary
checkout, and exactly two retained outbox entries. The final no-Done/no-Result
assertion was not reached because the test selected the wrong digest layer.

Source reconstruction, independently confirmed by the integration owner,
convicts the oracle: `ApplyGitDelivery` stores the approved outer `plan.Digest`
as `CapabilityReview.ApprovalDigest`; `ConsumeCapabilityReview` copies that
value to `CapabilityOperation.ReviewDigest`. The existing accepted CLI test
also expects `first.ReviewDigest == plan.Digest`. The new stale test instead
looked for the inner `stale.Review.Digest`, a distinct OutboundReview identity.
There is no production defect demonstrated by this negative result.

Before editing the test, the correction criteria are: require nonempty distinct
inner and outer fixture digests; select the retained operation by the actually
approved outer `stale.Digest`; log only content-free digest/state correlation;
preserve the existing two-outbox, remote-winner, ordinary-checkout, no-Done and
nil-Result assertions. One corrected stale leaf must pass before the whole
normal-adapter selector is requalified or any cleanup-guard omission runs.

The original private stdout is
`610-cli-acceptance/adapters-final-normal-eddabacf.stdout`, SHA256
`d534d50daea50b9461621593a80b1cedb1139698f5425600fb45401fb3ca54cb`;
terminal receipt SHA256 is
`e9e180b2f96702572b28b8f229737bb9abdec81b3174eca069d09184458544a0`.
The direct child was reaped and its process group was empty after wait. No
production mutation or omission control followed this failed selector.

The corrected stale leaf passed naturally with exit 0 in 17.401 seconds, one
test-node pass and no failure/skip. Actual content-free logs show distinct inner
and outer digests, an approved-outer matching retained operation with
`state=failed` and `result_present=false`; the unchanged remote-winner,
ordinary-checkout and two-outbox assertions all passed. Private stdout
`610-cli-acceptance/stale-outer-digest-corrected-eddabacf.stdout` has SHA256
`4f9248993c9093404bb11f27eae69ca9c527b77067fb75756c89572c5ca90754`;
terminal receipt SHA256 is
`f1dda6f71bb67eddff40336abbbcfb680cee0b2c8f9378b7e7c49165913dd690`.

The whole normal-adapter selector was then requalified on the corrected final
bytes: natural exit 0 in 19.480 seconds, 14 test-node passes, no failures/skips
and one passed package. It executed every bounded workflow and negative in the
ledger above, including normal version cleanup and all six exact abandoned-root
preservation witnesses. Both corrected runs reaped their direct child and had
empty owned process groups after wait, with empty stderr. Private stdout
`610-cli-acceptance/adapters-final-normal-restored-eddabacf.stdout` has SHA256
`28978eade869d46052f9168dc7b4584db89170c30f68fe69ae728b2737c8b99e`;
terminal receipt SHA256 is
`f13c5bf4da6d7b817a55e0f0dfe673ca23919bab673ecebae615cc87944adb7e`.
Corrected Git test source hash is
`67a110a84ba6511aea6da1c5d58f82cb2659d193a7640b86139046d57d415de6`.
No production adapter change or full acceptance gate was run in this normal
fixture qualification.

## Root startup treatment criteria (before implementation)

The actual compiled binary removed the unrelated abandoned root in five
qualified preview/refusal cases. The healthy Git case remains INVALID until
its temporary-directory fixture is qualified; it does not add a sixth proof.
The root treatment is limited to skipping `RecoverAbandoned` for an explicit
Git, WebDAV or Local Markdown setup preview in a `sync` invocation. Ordinary
execution, dotenv/preferences, policy gates and adapter validation remain the
existing owners. This is an abandoned-session preservation claim, not a general
side-effect-free CLI claim.

The startup selector must consume every declared valued sync operand before
classifying mode flags, stop at a real `--`, and leave unrelated verbs and mode
spellings used as values on the normal cleanup path. A test compares the valued
operand inventory with the actual Cobra sync declaration. All three healthy
previews, the registered invalid-input cases and the normal `version` cleanup
control must pass against the same real binary after the change. Removing only
the cleanup guard must restore the qualified artifact-deletion failure. No
adapter validator, credential, preferences or policy exemption is authorized.

### Compiling cleanup-guard omission and exact restoration

After normal fixture qualification, the root released only the same six-case
startup control. The private hash-checked omission replaced the single main
guard with `if true`, preserving the cleanup body, selectors, ordinary execute
path and every helper/test/fixture byte. Accepted main SHA256 was
`55651b1581ea86fa69e1a3607e08a81f0bb5014495666576a718abd731c3f4e6`;
actual compiled mutant SHA256 was
`75a7968efb36e12fe6d6e5f342b9ae8881a0f198bad01d71a059430caec290b2`.
Both exact source versions remain in private `cleanup-guard-control` evidence.

The omission ended naturally with exit 1 in 53.184 seconds. It delivered the
normal version cleanup opposite and failed exactly the six intended child
assertions on abandoned-root deletion, with no setup or extra oracle failure.
This is a qualified RED control, not a new product regression. Private stdout
`610-cli-acceptance/cleanup-omission-eddabacf.stdout` has SHA256
`82dbcba95a2bb58fd584d8b1ccff27308a329ffc58bff2be2001811d5f689ae1`;
terminal receipt SHA256 is
`2cd49f5de56a6d58f0c766a4c9acf8832eb3ed6d6a59937c61218d7133c0fe4f`.

The wrapper restored accepted main bytes in its finally block before any next
run. The identical startup selector then passed naturally: exit 0 in 15.544
seconds, seven test-node passes, no failures/skips and one passed package.
Private stdout `610-cli-acceptance/cleanup-restored-eddabacf.stdout` has SHA256
`b9e932f62333a072d0253cca08d4ea7417c10a24827d0ebf8018508b70fe1de4`;
terminal receipt SHA256 is
`f63a752a8ec2629037a6d6e96c5286e64d62aad7905fa6060b3cd7b45988e869`.
Both direct children were reaped and both owned process groups were empty after
wait. Helpers and fixtures remained hash-identical throughout; final main is
the exact accepted version. No full Go, native hook, commit or land followed
these scoped controls. Root-owned integration remains open.

## Independent test-evidence review: criteria before correction

The independent transport review found two witness gaps after the scoped
qualification. Neither finding demonstrates a production defect. First, the
Git receipt observer searches for the full multiline source body in output;
JSON escaping changes that representation, so a body-only JSON leak without
the attachment filename would escape that observer. Second, the WebDAV invalid
credential-reference preview takes its tree snapshot only after the call, so
an unexpected write by that call would become the comparison baseline.

Before edits or execution, the original Git test source hash is
`67a110a84ba6511aea6da1c5d58f82cb2659d193a7640b86139046d57d415de6`;
the WebDAV source hash is
`f0024fe1467b13bea4efe0a05b4278398abe5641511a27a5bd602b01e7316027`.
Exact private copies and a manifest are retained under
`610-cli-acceptance/privacy-witness-controls`.

Correction and calibration criteria frozen before implementation:

- Git's real roundtrip must use a shared observer that detects the existing
  fixed ASCII source canary even when only the body is JSON-escaped. The actual
  reviewed source body bytes must remain identical. Existing attachment-name
  rejection remains. A pure synthetic valid-JSON receipt containing only that
  escaped body must be rejected, while a healthy content-free receipt passes.
  Replacing only the observer with the original full-body comparison must
  compile and fail the named escaped-body assertion; all fixtures stay fixed.
  This RED describes a blind test observer, not a production leak.
- WebDAV's exact invalid-reference preview must snapshot HOME before the call
  and compare immediately after it, alongside its real HTTP counter. Existing
  code/diagnostic, mixed-flag, healthy request and all payload/replay assertions
  remain. To calibrate the actual caller snapshot, a private test-only mutant
  will deliberately add one synthetic owned file immediately after that CLI
  refusal: the new pre-call witness must fail at the named state assertion.
  The original post-call/no-invalid-reference comparison observer would absorb
  that same synthetic file into its later snapshot and miss it. This mutation
  is explicitly an instrument calibration, not alleged production behavior.
  Restore exact test bytes before normal requalification.

Source review and a new explicit scoped release precede every calibration or
normal test. No compiler or new control is run by this source-preparation step;
production main, selectors, adapters, stores and other tests remain unchanged.
Bounded criterion 1/4 witness requalification and full integration stay open
until the strengthened observers actually execute.

### Actual observer qualification and exact restoration

Root released only the documented short observer chain after the separate 751
race gate closed. A fresh census observed unrelated-project Go coverage and
the tab0 native suite; root explicitly permitted these nice15/jobs2 scoped
fixtures beside those holders. Their overlap is retained without a causal or
whole-machine-quiet claim. Every gate used pinned Go1.27.2/GOROOT/nested PATH,
private HOME/support/cache and offline module resolution.

| Control | Actual exit / elapsed | Verdict and treatment witness | Private receipt SHA256 |
| --- | --- | --- | --- |
| Original Git full-body observer | 1 / 11.271s | QUALIFIED RED: sole named escaped-body assertion; the log proved escaped representation, ASCII canary present and no attachment filename. | `621d78af1d67d5076c6054c77130dcadf22d4d01b2c4e3b9c966f16f3cb10aaf` |
| Exactly restored Git observer | 0 / 5.653s | GREEN: one test, content-free/attachment/body-only controls, same delivery log. | `74e0c769ecc9316333ba91fed7f6482abc14381617297a49c17ed83854daa55d` |
| Original WebDAV post-call observer plus owned mutation | 0 / 7.911s | GREEN blind observer: logged test-owned write after actual CLI refusal was absorbed into its baseline; the actual healthy HTTP opposite also passed. | `a70619dd4ccfcdadf760f1b5f84d0d93b77506b00065f472b97727631f644a6d` |
| Strengthened WebDAV pre-call observer plus same owned mutation | 1 / 16.061s | QUALIFIED RED: sole named invalid-reference state assertion after the logged test-owned write and actual refusal. | `1d407875b4ed162587375ce7e8ff04a7a50ea5b5784ae6c2e6378ffc11b8630b` |
| Exactly restored normal three-selector witness | 0 / 7.536s | GREEN: three tests, no skips/failures; pure observer, real Git roundtrip and WebDAV negative/healthy HTTP loop. | `dff83c05af7b8c888617c9f8dc71a5a11cd5d05f39e7f434929f888ad6549940` |

The private stems under `610-cli-acceptance` are respectively
`observer-git-original-red-20261013T095226Z`,
`observer-git-restored-green-20261013T095248Z`,
`observer-webdav-original-injected-green-20261013T095302Z`,
`observer-webdav-strengthened-injected-red-20261013T095316Z` and
`observer-restored-normal-three-20261013T095352Z`. Each retains stdout, stderr,
terminal receipt, qualification and process-closure evidence. All five direct
children ended naturally and were reaped; groups 10874, 13539, 14892, 16433 and
19962 were empty after wait. There were no setup or extra assertion failures.

These negatives qualify observers, not production leaks or writes. Git's actual
reviewed body bytes remain unchanged. The final Git test SHA256 is
`b31c67c1668fc161b58d27f663f0e9e3b2173e03945aed3832fad0173953c024`;
final WebDAV test SHA256 is
`1161c586f77c5ad12672562529bae9ea5c2dbd0d40bf69469aa8046cbb6d3b59`.
Exact final test bytes were restored in each control's `finally`, and production
main/startup selector/unit tests and the Obsidian fixture stayed hash-identical.
The two review gaps are now qualified on their bounded criteria. Whole final-byte
adapter requalification, root-owned full integration, hooks, commit and land
remain pending; no broad Mission or original adapter task closes from this chain.

## Final current-base regression acceptance

Root adopted whole accepted b111f118, including Mission 753, with an exact
owned stash backup. All seven reviewed source/design pins remained unchanged;
other roadmap missions and the primary checkout were preserved. The private
gate runner now resolves absolute output/HOME paths; its sole change from the
qualified native-HOME driver is Path.resolve, with no support override or
credential inheritance. No mutation variant remained during these gates.

Complete unfiltered CLI/e2e returned 0 in 153.155s: 4,650 passing test/subtest
nodes, six existing browser/live skips, zero failures and both packages passed.
Every registered new startup and real-adapter node passed: five startup nodes
and fifteen adapter nodes. Counts are terminal nodes, not uniformly unique
leaf tests. This includes actual local Git roundtrip/replay/stale review and
wrong approval, managed WebDAV TLS roundtrip/retry/pull/negative inputs, durable
saved Obsidian configuration/refusal/replay, and six valid/invalid preview
startup preservation leaves. Existing regression coverage also passed.

The scoped race run returned 0 in 29.845s: seven passing nodes, zero failures/
skips and two packages. It instruments the startup helper and Go e2e/TLS
server harness; TestMain's compiled CLI child is not race-instrumented. It does
not claim child-binary race detection. Repository vet returned 0 in 7.983s and
command build returned 0 in 1.693s. Every command used pinned Go 1.27.2,
GOMAXPROCS/jobs 2, nice 15, ordinary child umask, uncached tests and an absolute
private native HOME. All direct children naturally terminated and were reaped;
all four corresponding process groups were empty afterward.

| Final receipt | SHA256 |
| --- | --- |
| final-current-cli-e2e | `6c9c7d4bf915303f3c6687d88204bbfb7087ca119e126ec1fdc2c0c746291eb9` |
| final-startup-webdav-race | `786b8cc693db7f28586e2bd3140a397feaa5d24a7482c26a13afde80b927172b` |
| final-vet | `e748a3779376d9dcab8cb62de5880107595201b1d615687f080b9f5a07db196b` |
| final-build | `b7b88f89884f352d76076ec06545142688134dd8aa9758fca288cf1341fc0d10` |

Criteria 1-6 are PASS within the documented fixture scope; criterion 7 is PASS
for the coordinated bounded unit: complete CLI/e2e, scoped race, vet and build.
The earlier mechanism/observer REDs and original blind WebDAV observer result
remain retained. No actual Git content leak or invalid WebDAV write was proven
by those observer mutations. The measured production defect is startup cleanup
of unrelated abandoned incognito artifacts, now prevented for the three exact
preview selections. This is not a general side-effect-free startup claim.

The coordinator's explicit bounded-land policy preserves the two inherited
whole-repository Swarm/broker failures pending their separate fixes. The Cursor
boundary passed this final suite but its earlier timeout remains unexplained.
No failed earlier run becomes green; no whole-repository green, push or release
is claimed. Normal hooks, coherent commit and immediate DRYRUN workbench land
follow; their actual outcomes and main identity belong to the scoped board.
Only task t-b4abebe5 closes. Broad Mission 610 remains open: real/private service
ACL, concurrent writers, synchronization tokens, live Obsidian application and
cloud replication were not certified. No provider/native/install/restart/push
work was performed by these local fixtures.
