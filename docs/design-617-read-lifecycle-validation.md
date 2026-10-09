---
mission_ids:
  - m-8feb9153
---

# Mission 617 read-only Issue lifecycle validation

Trigger: the coordinator assigned task 5 lifecycle validation after the
accepted-baseline and poll CLI slice shipped. Inventory at 086a846f found
injected-reader cancellation/identity tests and one successful fake-gh CLI
path, but no transport-stage lifecycle failure matrix. The Issue jq projection
contains number/node/title/state/revision, but omits the response resource URL.
An Issue returned from another repository could therefore preserve number/node
and be attributed to the saved repository. This is a hypothesis until the new
transport test reproduces admission; no other production change is authorized.

## Criteria registered before tests or implementation

| Criterion | Required result | Broken-design result |
| --- | --- | --- |
| C1 exact response identity | Same number/node with a foreign repository, host or Issue URL refuses; an exact URL succeeds. Case differences in repository spelling remain compatible. | A retargeted resource produces field verdicts. |
| C2 closed and archived read semantics | A readable exact Issue in a synthetic archived repository remains eligible for a read-only comparison; open-to-closed is a remote status change, never local completion or permission to write. Archive is outside this diagnostic's projected fields; archive health is not inferred. | The fixture causes a local close/write, or claims archive health from omitted evidence. |
| C3 absent and failed reads | Injected 404 (not found/inaccessible), 410 (synthetic gone/deleted), process failure, malformed JSON and incomplete identity refuse with no preview; provider detail is discarded. No error is proof of deletion. | A failed read becomes a tombstone, empty object, successful partial preview or contentful error. |
| C4 cancellation | Pre-cancelled passes perform zero GETs. Cancellation after user/repository/Issue GET stops the pass without subsequent GETs or a partial preview, including a later target failing after an earlier successful read. | Continued reads or successful/partial result after cancellation. |
| C5 preservation | Stored contract/stamp, manifest, registry and complete isolated home inventory (bytes/modes/mtimes) stay exact on successful and refused CLI previews; no lock, quarantine, cleanup or baseline refresh. | Any preview-side local mutation or changed field stamp. |
| C6 treatment and negative controls | Fake transport logs prove each lifecycle condition and exact fixed GET argv/no stdin. A forbidden PATCH must hit exit 99 and a witness. The retarget test must fail before the fix; a compiling omission of the eventual guard must reach the intended red assertions, followed by exact restoration and green. | Fixture never delivered its condition, control fails to compile, or gate stays green with identity validation removed. |
| C7 integration | Full unfiltered cmd/commandem and test/e2e suites, affected Planning suites and normal mandatory commit gates pass before land. Post-commit installation is explicitly DRYRUN. | Filtered-only validation, skipped mandatory gate, live provider call or installation. |

The sample is entirely local and uses injected executors or a PATH-first fake
gh executable. No live API, source stamp writer, shared collaboration runtime,
Swift source, provider write or polling scheduler is changed. The synthetic
archive fixture's log records archived state; the current repository projection
does not expose it. The criterion deliberately tests continued read eligibility,
not an archive classifier. 404/410 are distinct delivered fixtures with the same
safe opaque refusal: neither distinguishes deletion from inaccessible content.

## Inventory and verdict ledger

- Existing reconciliation tests already cover field conflicts/convergence,
  deadlines, pre/during-read cancellation, stamped node and injected request
  retargeting, and byte-preserving repeated previews.
- Existing reader tests cover account/repository/number/PR/state mismatches and
  generic transport failure. They do not inspect a returned Issue resource URL.
- Existing CLI/e2e tests cover strict invocation, successful real GET transport,
  accepted stamp ownership and startup no-write boundaries. This unit adds
  lifecycle coverage without changing the accepted stamp owner.

## Reproduction, change and measured effect

Before the production change, `TestCLIIssueReaderLifecycleAdmission` compiled
and failed nine URL admission cases. The synthetic retargeted resources kept
the exact number/node and accepted fields; the old query omitted their URL and
produced successful `unchanged` verdicts for the saved target. Positive open,
closed and archived fixtures, absence/process/malformed failures, and the
existing node-retarget guard discriminated correctly in that same run. Log:
`/tmp/commandem-617-lifecycle-before-fix.log`. This proves the synthetic
admission defect, not a live GitHub transfer/redirect incident.

Mechanism: `CLIIssueReader` populated observation identity from its request,
after checking number/node but without response repository resource evidence.
The fix adds `.url` to the existing Issue GET projection and requires equality
with the exact github.com API repository/Issue URL, allowing case differences
in repository spelling. It refuses missing URL, foreign repository/host/number,
HTTP, userinfo, query/fragment suffixes and escaped aliases. The URL is evidence
at admission only; it does not enter diagnostic output or persistent state.
No command, API mutation, stamp writer, background loop or retry was added.

Focused adapter, saved-CLI and actual-binary e2e runs passed after the fix.
Their logs record exact fixed GET delivery and each synthetic lifecycle mode.
The e2e fixture checks full argv/query ordering, exit/stdout/stderr, status
disposition, retained stamps and complete isolated home bytes/inventory/modes/
mtimes. A failure on the second Issue after the first success returns no
partial diagnostic. The same abandoned incognito sentinel survives all previews
and is then consumed by ordinary startup, demonstrating preservation's control.

The guard-omission mutant (`false && !strings.EqualFold(...)`) compiled.
It reached nine intended adapter URL refusal failures and two real-binary e2e
failures (`retarget`, `missing-url`), which incorrectly returned exit 0 and
successful field verdicts. Other lifecycle controls stayed green. Logs:
`/tmp/commandem-617-lifecycle-guard-mutant-adapter.log` and
`/tmp/commandem-617-lifecycle-guard-mutant-e2e.log`. Exact source restoration was
verified by SHA256
`1dc3ab5f0dd5b7f4bfb5c148707311f3cfe268b77e139c5af3200288f74bbffc`,
and the three adapter lifecycle tests returned green. The forbidden PATCH
control reaches exit 99 and a `rejected` witness before successful preview
assertions. No provider quota was used.

## Criterion verdicts

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| C1 | PASS in local fixtures | 20 adapter admission cases; saved CLI retarget and missing-URL refusals; matching real-binary cases; before-fix and compiling guard-omission red controls. |
| C2 | PASS in local fixtures | Open/closed/archived positive controls across all three layers; closed yields only remote status change; synthetic archive state logged and never interpreted as writable health. |
| C3 | PASS in local fixtures | Distinct delivered 404/410, malformed/incomplete and process failure; fixed content-free refusal; later-target failure discards earlier success. |
| C4 | PASS in local fixtures | 0/1/2/3 GET cancellation stage counts in adapter and saved CLI; later-target cancellation discards earlier success. |
| C5 | PASS in local fixtures | All saved-CLI modes preserve accepted contract/manifest/store mode/mtime/support entries; all 12 real-binary modes preserve the complete home snapshot, including the discriminating startup sentinel. |
| C6 | PASS | Logged fake transport delivery, exact real-binary argv/query order, PATCH exit-99 witness, nine adapter/two e2e compiling mutant failures and exact restored green source. |
| C7 | Complete test/build PASS; commit gates enforce land | Unfiltered uncached cmd/commandem 37.565s, test/e2e 59.651s, all four Planning suites (0.899/3.283/0.289/0.017s), and go build ./... passed. Normal mandatory formatting/vet/tidy/secret/roadmap/workbench hooks must pass at commit; no hook is bypassed. |

Full gate logs are `/tmp/commandem-617-lifecycle-cli-full.log`,
`/tmp/commandem-617-lifecycle-e2e-full.log`,
`/tmp/commandem-617-lifecycle-planning-full.log` and
`/tmp/commandem-617-lifecycle-build.log`. The focused restored reader run is
`/tmp/commandem-617-lifecycle-restored.log`. Normal commit and land outcomes are
reported on the scoped Commandem board with their exact resulting commit SHA;
the full source/test unit is the evidence, not a guessed pre-land SHA.

Confidence: deterministic local admission and preservation are proven for these
fixtures. Live lifecycle behavior, repository archive health, deletion proofs,
provider permission certification and atomic account switching remain unknown.
Broader task 5 (remaining lifecycle policy, scheduling and reconciliation/apply)
and Mission 617 stay open. This unit changes no source-stamp owner code; its
existing acceptance controls use the stricter shared reader and must remain
green in the full CLI gate. All installations are explicitly DRYRUN; the
running application is not claimed to contain this source-only change.
