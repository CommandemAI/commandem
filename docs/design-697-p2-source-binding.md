---
mission_id: m-914cd4b5
---

# Bind the handbook to the accepted P2 source delta

## Trigger, evidence and mechanism

The owner requested capability-gap and acceptance work in coordinated batches.
The accepted shared Find/Gemini handbook unit is `154e88d2`; the later P2
Swift source and readiness units are `a4460479` and `4fb75f52`. The handbook
still names `bbf2fd63`. Exactly four of its 136 production contracts changed:
CommandemApp, GuidedNewDialog, NotificationCenterView and
NotificationPreferences. The old review hashes therefore fail the existing
source-freshness gate even though ordinary public copy still matches source.

The mechanism is explicit source binding: the gate compares current bytes to
reviewed hashes and independently compares production hashes to the named
ancestor. A metadata refresh requires source/prose review; a passing hash
check alone cannot establish semantic correctness.

## Criteria written before the local control and treatment

| Criterion | Required result and refusal control |
| --- | --- |
| B1 | The actual unchanged freshness checker refuses the old manifest for exactly the four changed production paths. A setup failure or unrelated error is not the intended negative. |
| B2 | Bind to the whole accepted `4fb75f52` ancestor. Explicitly review the four changed contracts and record the six related dependencies below. Preserve all 136 contracts, the existing 185 review paths and every other production hash. Source unavailability, nonancestor or mismatching bytes refuses acceptance. |
| B3 | Change only the source meta tag and primary source-review notice in each of the 32 source-bound HTML pages, the coverage source field and the corresponding reviewed hashes. Preserve dates, release posture, prose, historical citations, coverage declarations/counts, provider grades and the CLI JSON byte for byte. Any other generated or authored delta refuses acceptance. |
| B4 | Existing complete freshness, reference-count and local site/package checks pass on the restored final bytes. Their mutation, removal and source-disagreement controls remain active; no new test mirrors this metadata-only change. |
| B5 | Complete unfiltered CLI and e2e gates, normal applicable hooks and immediate DRYRUN land pass, with final byte preservation. Heavy gates wait for actual peer resource closure. No publication, provider, native sample, install, restart or push is part of this unit. |
| B6 | Record a bounded task in Mission 697 without closing its original screenshot task. Mission742 and its Gemini handbook task remain completed; broader provider, native demo and physical acceptance limits remain open. |

## Source review scope and limits

Accepted-source review finds ordinary desktop startup, directory selection,
notification policy, fallback behavior and selected declaration labels
unchanged. Explicit private-mode injection does not replace ordinary defaults
or establish live public workflow acceptance. The four changed paths are
automatically guarded by the existing contract inventory.

The following six dependencies require explicit correspondence review and
exact hashes in the final verdict: AppTheme.swift, CommandemExec.swift,
CommandemModel.swift, PrivateDemoLaunch.swift, PrivateDemoView.swift and
AgentCopyGuardTests.swift. They remain outside the 136 automatic production
contract guard. Recording their accepted hashes here does not make the
unchanged checker sensitive to later edits in them, expand its coverage, or
certify their runtime behavior.

The earlier work-in-progress dependency-drift review remains invalid. The
later review used immutable accepted Git objects; it is source review only,
not a replay of P2 controls or qualification of native input, process closure,
recording, malicious same-user isolation, installed apps or live providers.

## Verdict

Pending the actual before-control, bounded metadata treatment and final gates.
No passing result is implied by these preregistered criteria.

## Delivered source and metadata treatment

The unchanged real freshness checker exited 1 with exactly the four intended
`reviewed file changed` errors. After the bounded treatment, the same checker
exited 0 and verified the named accepted source
`4fb75f520d2b2f2327fcff9b3970ffdd60d3c42b`. The existing complete freshness
suite passed 16 tests and the existing reference-count suite passed 3 tests.

Exactly 37 reviewed hashes changed: the four source contracts, 32 HTML files
and the reference-coverage document. The manifest retains its exact 185 keys;
the automatic production union remains 136. Each HTML change is reversibly
limited to its one source meta tag and one primary source-review notice.
The coverage document changes only its source field. CLI JSON, dates, release
posture, declarations, provider grades, historical citations and remaining
source hashes are preserved. No runtime or checker/test source was changed.

Both immutable accepted-source correspondence reviews found no public-copy
blocker. The accepted hashes below are byte-identical in this workbench and
the whole 4fb source tree. They record review scope, not new runtime evidence.

| Automatically guarded source | SHA256 |
| --- | --- |
| CommandemApp.swift | `d6db0716ff756384077b5dee4500d46c5c3d292bf8f11395d6b811fb1da5921c` |
| GuidedNewDialog.swift | `0bd43f67ad43e0bc95c5245bcfe1dd632dd11647dd9c2ed331273c8fb27985a0` |
| NotificationCenterView.swift | `5edd9a59d1c8d40a82d74a039e7ac6643732660f63887104817a5b3273ac67de` |
| NotificationPreferences.swift | `2ea33c33989c332d70d5ef063ecf5fea72cb8facc124312f8d28fe5e9af5e718` |

| Reviewed dependency outside the automatic contract guard | SHA256 |
| --- | --- |
| AppTheme.swift | `6ea6187ee99aeabad6edd81b7e83a7707ff3af98b4bd6877231c5337920d6450` |
| CommandemExec.swift | `4f701d78ea230d36820b68bf400afcf4889b071d91762a28dfb1a0ef8f6db608` |
| CommandemModel.swift | `84aff3bd64e141b58fe6947149541754cdd83bcf3b3c463b3fb2306cc23b0055` |
| PrivateDemoLaunch.swift | `590d27ee2916f6339bb9f4e961c7392405813a4d221a999d9835b4458869ed66` |
| PrivateDemoView.swift | `2f0b3298cf94883e1f342953ff4d076b97c720556fc592ed6b4da518bca616e9` |
| AgentCopyGuardTests.swift | `cfcdba2c3f9d8b304ffb82a359d669867f124de32a965bf6ebc185ea4adc02a8` |

The private accepted-source review digest is
`945625faa6633fdec49785db1b9d067e644783fe4f13d1bad83b02f2886d6d4f`;
its source metadata digest is
`5be837ed3a1196acc2df488210c17d975f364111b0173b547fb82fd9e108c8dc`.
The later independent source reader corroborated all ten accepted hashes and
the preserve-copy/declaration conclusion without running tests or native work.

The selected new task is `t-1fcb7fa6`, Mission 697 ordinal 3. A preparation
assertion incorrectly compared Unicode character offsets with byte indices;
that refusal is retained as an invalid preservation check, not the intended
freshness control. The corrected raw-byte and parsed-semantic comparison
passed: everything outside the selected 697 block is exact. The original
screenshot task remains open. Full site/CLI/e2e and normal integration gates
are still pending at this stage; no broader acceptance follows from the
completed metadata fixtures.

## Final local verdict

| Criterion | Verdict and evidence |
| --- | --- |
| B1 | PASS: the unchanged real checker refused precisely the four stale production hashes; restored bytes passed the same checker. |
| B2 | PASS for source correspondence: the whole accepted 4fb ancestor and all ten listed hashes match. The six explicit dependencies remain outside the automatic guard; no runtime qualification follows. |
| B3 | PASS: independent reversible-byte review confirms only two source tokens per HTML, one coverage source field and their reviewed hashes changed. All 185 keys, 136 contracts, 320 coverage records and CLI JSON are preserved. |
| B4 | PASS: complete local site/package verification exited 0, including 57 site tests, 16 freshness tests, eight package tests and 39 pages. The earlier complete reference-count suite passed three tests. |
| B5 | Local verification PASS; normal commit and landing are integration-pending at this verdict. Complete unfiltered CLI and e2e each exited 0. All 34 frozen gallery artifacts remained exact before and after every gate. A later foreign P2 full Swift gate overlapped the existing Go lease; no failure or causal claim follows. |
| B6 | PASS in this isolated unit: only the selected new Mission697 task is completed. The original screenshot task and broader native/provider acceptance remain open; prior742/Gemini completion is preserved. |

| Actual command | Exit | Elapsed seconds | Private log SHA256 |
| --- | --- | --- | --- |
| `make site-verify` | 0 | 48.616 | `caa2b58ae33a2b705ce9e2d500b001d45681184bc3044dfc40db4c688ee0dbc4` |
| `go test ./cmd/commandem -count=1` | 0 | 44.554 | `495949af7dfc4eb8a5e8e15a3e696be429f593f48b12327bce59957ad830bf7c` |
| `go test ./test/e2e -count=1` | 0 | 70.822 | `2ed1259f46b9aa7bb87e4944292abc053db134aede2b208ab3e80eba0f622add` |

This unit performs source-bound documentation acceptance only. It neither
publishes the site nor certifies the newer unaccepted Guided-input candidate,
installed-app behavior, native screenshots, demo capture or live providers.
The primary checkout currently contains another lane's P2 roadmap comment;
that record is preserved and may refuse normal land until its owner reconciles
it. Actual normal hook and integration outcomes belong in the scoped closeout
receipt; this prereceipt verdict does not imply main acceptance.

## Accepted integration delta: criteria before rebinding

The first normal commit completed as `fb91704e`; applicable secret, roadmap
and workbench hooks passed, source-only Go/Swift hooks skipped, and the
post-commit hook recorded DRYRUN with no source install. Immediate normal land
refused the other lane's uncommitted primary roadmap record. That record was
preserved. The verified original commit and its exact artifacts remain backed
up; no failed acceptance run was erased.

While integration remained blocked, the accepted source advanced to
`afb5e4d3a5191e447e9bf3cfc786e5c40d1e79b6`. Its only production delta removes
`.accessibilityElement(children: .ignore)` from the existing Guided starter
Button. The action, label, selection value, hint, selected trait and visual
modifiers remain exact. The new causal record explicitly keeps the changed
byte's native effect unknown pending its source-qualified comparison. This
handbook unit does not run or certify that native sample.

The workbench adopts the whole accepted afb ancestor before its final metadata
binding. Existing B1-B6 apply to the expanded accepted source, with these
additional criteria saved before treatment or a new local gate:

| Criterion | Required result and refusal |
| --- | --- |
| I1 | The unchanged freshness checker must refuse exactly the changed Guided hash against the preserved 4fb-bound manifest. Any other error is invalid control evidence. |
| I2 | Independent immutable-source/prose review must find no public-copy blocker. Rebind only the same source tokens/coverage field/reviewed hashes to whole accepted afb; preserve the original ten-source correspondence with the one new Guided hash identified separately. No native effectiveness or capability promotion follows. |
| I3 | All existing gallery preservation limits and selected697/raw roadmap limits remain exact against the accepted integration parent. Complete local site, unfiltered CLI/e2e and normal applicable hooks must pass on these final bytes before normal land. Their pending result is not inherited from the earlier 4fb run. |
| I4 | Keep the foreign primary roadmap record untouched. Additional heavy verification waits for the peer's queued745 full Swift actual closure; process absence alone does not release that lease. Preserve the original fb91704e receipt and original source-bound verdict separately. |

At this criteria boundary the workbench contains the whole accepted afb
production tree and the original 4fb-bound gallery metadata. The integration
control, new metadata treatment and final-byte gates are pending. The earlier
passing 4fb gates remain valid for their frozen bytes only.

## Delivered accepted-afb binding

I1 PASS: the unchanged checker refused exactly the Guided hash against the
preserved 4fb-bound manifest, then the same checker passed after the explicit
reviewed treatment. I2 source/prose review CLEAR: the accepted one-line delta
preserves public copy and declaration grades. The new Guided hash is
`0a703788c145b0d3027d2afc2efedc93b6702e648c4c5fd9fe7a6fee893a51d0`.
All nine other listed source/dependency hashes remain exact. The immutable
accepted-afb causal-design hash is
`6f0f8c4ef8442bae53548e2d42196b1c4ca3d52917b56ba22cebaff5dbbabd5f`.

The same 32 HTML pages now each name the whole accepted
`afb5e4d3a5191e447e9bf3cfc786e5c40d1e79b6` in exactly the two reviewed source
tokens. The coverage source field changes and all coverage records remain
exact. The follow-up changes 34 reviewed hashes relative to the verified
fb91704e bytes: 32 HTML, coverage and Guided. The cumulative unit still changes
37 hashes relative to its original parent, including the original four
production pins. All 185 review keys, 136 automatic production contracts and
CLI JSON are preserved. The final 34 gallery files are frozen independently
from the retained original run.

I3 final-byte site/CLI/e2e and normal integration checks remain pending.
I4 retains the original commit, logs, refusal and foreign roadmap record;
heavy verification is queued behind the next745 full Swift actual closure.
This binding includes accepted source only. It supplies no evidence that
native selection improved, no publication and no new capability certification.

## Final accepted-afb local verdict

I1 PASS: the retained unchanged-checker control refused exactly the Guided
hash; the restored check names the whole accepted afb ancestor. I2 PASS for
source/prose correspondence and metadata preservation: independent review
confirms 34 follow-up and 37 cumulative reviewed hashes, 185 unchanged keys,
136 contracts, 320 coverage records, exact CLI JSON and all ten source pins.
This source-only unit does not grade native effectiveness. A subsequent peer
board receipt reports a bounded starter-selection PASS; that separate native
result supplies no creation, queue, capture or public certification here.

I3 local acceptance PASS: complete site verification and unfiltered CLI/e2e
passed on the independently frozen final 34 gallery artifacts. Normal commit
and immediate land outcomes are integration-pending here and will be reported
in the scoped terminal receipt. The accepted source delta supplied the reason
for these new final-byte checks; no earlier negative control was replayed.
I4 PASS for preservation and ordering: the original fb91704e backup, logs,
land refusal and foreign primary roadmap record remain preserved. The new
heavy verification used the peer's actual current closure and scoped preflight,
with that handoff recorded in the local receipt and scoped board.

| Final accepted-afb command | Exit | Elapsed seconds | Private log SHA256 |
| --- | --- | --- | --- |
| `make site-verify` | 0 | 33.866 | `4bd3944cc93d79867ec0b33b18872c9ac454992bb69252da03558b158adc65bc` |
| `go test ./cmd/commandem -count=1` | 0 | 56.171 | `37c1f674f3e4a899f9daa6285eedb2de7c2b7f7848512af6b17d341b8dee19cb` |
| `go test ./test/e2e -count=1` | 0 | 103.621 | `0e5265b58be536682cc28e61f539e49f12d41bf9dadf0790c65871bc6b411ae5` |

Only the selected Mission697 bounded task and its causal comments are owned.
The original screenshot task remains open. No provider/native/installed-app
qualification, publication, installation, restart or push follows from this
source-bound documentation acceptance.
