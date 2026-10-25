---
mission_id: m-607916b1
---

# Document-bound readiness for the site QA scripts

The owner asked to finish the quota-exhausted browser harness work. The inherited
component baseline ran the actual two readiness functions without a browser:
two healthy cases passed, while both functions incorrectly resolved after 100
false samples and after observing a different, already-ready document. Those
four semantic failures and their original source pins remain in orchestration
`codex-app-test-driver-s1-20261024/browser-navigation-baseline-r1/`.

An exact destination alone is insufficient. The source-declared gallery alias
ends at storefront, and the interaction caller visits storefront immediately
before gallery. Yesterday's storefront can therefore look perfectly ready
before today's navigation commits. The inherited B1 patch was not applied.

## Mechanism and change

The two clients retain their own Chrome transport, pending-response map, error
collection and teardown. Their existing decoded-message loop taps one shared
observer before resolving command responses. The navigation gate subscribes
before Page/Runtime enable, so a commit delivered before the navigation reply
is retained. It admits one request, dispatches Page.navigate once and has a
64-event targeted buffer plus one absolute deadline. Existing maximum 100
turns, 80/100 ms intervals and 400/500 ms settling remain unchanged; the budget
also includes preflight and command waits rather than beginning after them.

A fresh loader must differ from preflight and match the owned top frame and
session. Only the exact declared terminal can qualify. Gallery allows either
that fresh loader committing storefront directly, or its declared gallery
commit followed by a second fresh storefront loader. An unanchored terminal
loader cannot be inferred as a redirect chain. Live clean URL representations
are explicit source policy, not redirects discovered from arbitrary output.

The gate brackets creation of a frame-specific isolated world with frame/loader
snapshots. It joins the returned numeric context to a matching world/frame event
with a system-unique context ID. All readiness reads target that unique ID,
never the default evaluation context or a reused numeric ID. The fixed read
returns only full href, complete state and site-navigation presence. A separate
read after settling must still pass. Frame changes, context retirement, downloads,
protocol failures, missing witnesses and exhaustion fail with categorical
reason/phase metadata, without arbitrary protocol/page text.

Docs explicitly allows an owned fragment return, such as `docs.html#main` back
to `docs.html`. That path requires a previously qualified live world, unchanged
origin/path/query and loader, an omitted-loader response and an exact post-fence
fragment event. It is reported as same-document, never fresh-document evidence.
Equal URLs without a transition, history-API events and unowned pages refuse.

An unresolved CDP command at deadline/cancellation retires the controller; late
results cannot authorize reuse. Dispose unsubscribes the gate. This does not
retract commands already sent, cancel the existing transport's pending map or
certify Chrome process cleanup; the original clients still own those resources.

## Fake-first qualification

`node scripts/test_cdp_navigation.cjs` runs the actual shared gate and event tap
against synthetic CDP replies/events, a deterministic clock and a VM-executed
readiness expression. It does not import either executable browser client.
The 26 preregistered controls include fresh event-before/after-reply success,
direct/meta-refresh aliases, old-storefront refusal, numeric-context reuse,
missing world identity, context/loader retirement, fragments, false readiness,
absolute deadlines, late replies, cancellation, busy admission and overflow.
Additional controls require the second readiness read, execute the exact caller
wrappers and existing decoder against fake inputs, and preserve the original
six healthy/exhausted/wrong-document shapes plus old/fresh alias opposites.

Private in-memory omission controls separately remove the alias anchor, context
retirement and post-settle revalidation. Each must make its known-bad control
fail specifically because navigation unexpectedly resolves; module/import or
fixture errors do not count. Workbench bytes remain unchanged. The first draft
sample's clean `index.html` to `/` policy refusal is retained separately from
matching results, rather than relabelled as an original-source baseline.

## Actual bounded results and remaining work

The inherited fake cohort passed all 29 controls; its restored cohort also
passed 29. Each of the three private omissions failed at its intended semantic
assertion. Independent follow-through then qualified two further semantic REDs:
an anchored alias reused its first loader, and a buffered history transition
superseded a fragment before acknowledgement. Two narrow guards now refuse
those traces; the current fake cohort passes all 31 controls, preserving the
original 29. All owned test groups closed and source hashes stayed exact.

A separately authorized canonical `make gallery` built the current local site
successfully with offline dependency fetching, private state and two Go jobs.
The sole local docs browser sample passed naturally: 11 findability cases,
keyboard/deep-link checks and nine semantics pages, including its planted-defect
self-test. Its real fragment/revisit paths used the new gate. Source, HEAD and
all 102 generated site file hashes stayed exact; the owned group and fresh
profile processes were absent afterward.

The original local interactions sample failed after index, docs, journal and
storefront at dark/1280. Gallery reached its downstream checks before the
existing assertion reported `Log.entryAdded`. The first predecessor-only
diagnostic instead hit the dispatch deadline before receiving log entries;
that diagnostic remains invalid for explaining the original failure.

A later original-matrix diagnostic reproduced the gallery assertion with one
content-free fact: network/error, HTTP 404, asset kind icon, during navigation.
It completed four predecessor cases naturally in 15.404 seconds, with exact
source/generated inputs and observed owned-process cleanup. The icon category
does not identify the resource or prove why it was requested.

The next preregistered two-arm generated-fixture experiment stopped at its
baseline: natural exit 1 in 12.722 seconds, initial navigation dispatch deadline,
zero completed cases and zero gallery responses. The candidate was never run;
all 111 source/generated pins and the original fixture were preserved. This
provides no causal support for the proposed icon declaration. The conditional
patch remains unapplied; no browser error is ignored or waived.

## Noninteractive macOS key storage

The owner then reported Chrome keychain prompts. Source review found that the
site checker lacked the Darwin `--use-mock-keychain` convention already present
in the docs checker. Fresh user-data directories and a private HOME do not
substitute for that switch. Chromium's own test launcher uses the Mac switch to
prevent blocking dialogs; its `--password-store=basic` setting is Linux-only.
See [Chromium's test-launcher source](https://chromium.googlesource.com/chromium/src/+/refs/heads/main/chrome/test/base/test_launcher_utils.cc).

A source-extracted, non-browser baseline failed specifically for the site's
missing Darwin flag, with four healthy controls. The one-line correction passed
six matching controls; independent byte comparison confirms no other flag,
profile creation, stdio, transport, timeout, observer or assertion changed.
No owner keychain or preferences were inspected or modified. The popup's exact
requester and the dispatch deadline's physical cause remain unconfirmed.
Further Chrome launches are paused pending the incident follow-through; there
is no popup-free runtime acceptance claim.

Raw receipts, failed samples, source pins and omission grades remain in
orchestration `codex-browser-b2-takeover-20261024/` and
`codex-browser-b2-finish-20261025/`. The existing 390-wide interaction cohort is
narrow desktop emulation (390 x 1000, DPR 1, mobile false), not mobile acceptance.
Live redirects, mobile rendering/LCP, capability diagnostics and production
browser-request ownership remain open. No reusable browser permission, provider,
deployment, app install or native UI was exercised. Local servers are loopback
bound; background-network flags are not an OS network sandbox. Mission 607 and
its browser child remain open.

## Mocked continuation and remaining guide mismatch

The sole fresh continuation used the corrected Darwin flag in both planned
arms. Its baseline ended naturally with exit 1 in 15.212 seconds, after six
dark/1280 cases including gallery. The served gallery body was exactly the
original; no runtime error facts were recorded. Guide inspection then failed
with `target moved, missing prose cue`. This baseline did not reproduce the
404, so the candidate remained unrun and all 112 recorded inputs were restored.
No icon repair or full interaction acceptance follows from that result.

Source history names one separate mismatch: owner-directed commit `5351727a`
replaced prose underline-on-hover with color and a chip tint, while the checker
still demands the underline after hover. The older interaction design predates
that owner decision. The movement cause is not yet established: the checker
measures the element box, and hover padding may expand that box without moving
text or surrounding layout. Its before/after observations are currently lost
when the assertion throws. No CSS or assertion relaxation has been applied;
a future geometry diagnostic must distinguish box expansion from actual text
or paragraph movement. Further Chrome launches remain paused after this run.


## Three-role numeric follow-through (2026-10-25)

A single preregistered, mock-keychain, real-pointer diagnostic retained the
original inspection assertions and 220/240 ms sampling sequence. Each of the
three frozen bodies finished exactly once, without mixed-body delivery. Two
controls discriminated box geometry from text-layout geometry before the
original historical guide was inspected:

| Role | Element before -> after | Text Range | Paragraph / scroll | Original assertion |
| --- | --- | --- | --- | --- |
| Stationary padding | x 89.328125 -> 81.328125; width 158.046875 -> 174.046875 | One fragment unchanged: x 89.328125, y 131, width 158.046875, height 21 | Unchanged | target moved; missing prose cue |
| Translated descendant text | x 89.328125, y 131, width 147.421875, height 21 unchanged | Both fragments moved exactly +8 px in x | Unchanged | missing prose cue only |
| Original historical guide | x 353.734375 -> 351.34375; y 491.484375 -> 490.6875; width 262.75 -> 267.53125; height 18 -> 19.59375 | One fragment unchanged: x 353.734375, y 491.484375, width 262.75, height 18 | Unchanged; scroll y 84 | target moved; missing prose cue |

The guide's hover padding became 0.8/2.4/0.8/2.4 px, with corresponding negative
margins. The numeric observations therefore support two specific checker bugs:
its element-box comparison rejects this decorative enlargement despite stable
text-layout fragments and surrounding layout, while that same comparison misses
the translated descendant control's real 8 px text-layout movement. Range
rectangles measure layout fragments, not painted glyph pixels. The fixture is
the frozen historical 7660af9f reproduction, not current-main site acceptance:
the targeted first link and CSS match current main, while later guide prose and
its review-source metadata differ.

The process naturally returned 0 in 6.323 seconds and joined Node, but the
original lifecycle grade remains **INVALID**. Its sticky
`owned_identity_unavailable` uncertainty made `cleanup_pass` and
`process_delivery_pass` false even though the supervisor recorded no cleanup
signals and no remaining owned identity at terminal. The existing client still
uses Browser.close followed by conditional TERM/KILL; client-issued signals were
not separately observed, so this is not a universal no-signals claim. A later, separate read-only reconciliation
observed all 14 originally recorded identities absent with ESRCH, no
profile-associated processes, and no signals. That later observation describes
absence at its own time; it does not erase the earlier uncertainty, repair the
original lifecycle grade or make this a whole-checker PASS. No cohort rerun was
performed or is implied.

The existing hover-underline requirement is independently stale: owner-directed
commit 5351727a explicitly chose a quiet underline at rest and color plus tint
without an underline on hover. Its original failed assertion remains recorded;
no CSS or favicon correction follows from the numeric run. The proposed next
change is checker-only: retain the structural element-box guard, transform,
opacity, pointer, focus, overflow, protected-state and reduced-motion checks;
for prose require positive finite, untruncated equal-count Range fragments plus
stable paragraph and scroll geometry at the existing 0.1 px tolerance, refusing
unknown geometry, and detect actual text-layout movement. Replace only the
superseded prose cue condition with rest underline and actual hover color/tint
changes without underline. Unknown, zero-size, truncated or count-changing
geometry must never silently become stationary.

This is a scoped proposal, not an applied repair or browser acceptance claim.
Actual-source fake controls must first reproduce the existing false positive,
missed text movement and stale cue, then qualify their narrow correction with
negative opposites. Independent source review and any later matching browser
sample remain separate gates. The original runtime failures, unrun icon
candidate, lifecycle refusal and later read-only observation are all retained
under orchestration `codex-browser-b2-finish-20261025/guide-three-role-run-r1/`
and `guide-checker-repair-proposal-r1/`. Mission m-607916b1 and child t-80c9b7d2
remain open; no reusable browser authority, CSS repair, icon repair, mobile
acceptance or whole interaction acceptance is claimed.


## Checker-only candidate

The reviewed collector and prose predicate are now applied in this workbench.
The unchanged actual inspection seam reproduced three semantic failures with
five healthy controls; the candidate passes 41 fake controls, including the
current CSS Color4 sRGB tint and invalid-geometry opposites. Structural, focus,
overflow, motion and runtime guards are preserved. No stylesheet or icon changed.
Matching browser acceptance remains pending; the earlier lifecycle-invalid
diagnostic is not regraded by these fake results.


## Current-fixture instrument qualification (2026-10-25)

The first current-fixture matching run remains **FAIL**, not a partial acceptance
converted into success. It naturally returned 1 in 58.358 seconds: all 28 ordinary
page/palette/width cases and the planted movement control passed, but the planted
kind-rail control reported that its mutation did not fail. The original strict
lifecycle also retained `owned_identity_unavailable`. Source and generated inputs
were unchanged. Neither this result nor the earlier lifecycle-INVALID historical
guide diagnostic has been regraded.

The rail failure names an instrument defect. The first rendered storefront
section contains recipe cards, whose `--k-recipe` equals global `--accent` in
both palettes. The old planted rule assigned that same accent to the rail, so
it delivered no color difference. Completed storefront observations show the
unchanged recipe rail in both palettes. The unchanged actual source arm and
inspection seam reproduced this failure in two fake controls. A narrow amendment
now measures the initial rail, admits only a distinct closed RGB literal, and
checks the inspection's before witness and delivered after color before logging
the original negative-control result. Six fake controls pass, including refusal
of an already-identical literal, wrong or missing delivery and a mismatched
before witness. The ordinary rail assertion, the other planted control, matrix,
220/240 ms waits and all product CSS remain unchanged. No favicon change was
convicted or applied.

A separate, prospectively reviewed private supervisor amendment qualifies
terminal absence for **future runs only**. It grants no additional cleanup or
signal authority. When the original refusal is exactly
`owned_identity_unavailable`, Node has joined and no owned survivor is recorded,
it may retain at most 64 initially uncertain PID records and make one final
signal-zero probe for each. Every final probe must explicitly return ESRCH for
the exact same nonempty PID set; overflow, incomplete records, other errors,
live/unknown results and budget exhaustion still refuse. The original refusal
and initial observations remain in the receipt alongside the final verdict.
The 20 ms budget is checked before and after probes; it is **not a hard bound
on an operating-system syscall**. The amendment passed 24 fake controls and two
actual terminal controls (a live owned child refused, the same joined child
explicitly absent admitted). A separate grader passed 25 fake controls, including
receipt/PID-set/error opposites and rejection of the old cohort identity.
No physical cause of the earlier libproc/signal-zero uncertainty is established.

The newly frozen current-fixture qualification then naturally returned 0 in
58.397 seconds within its 240-second process bound. Independent grading records
all 28 ordinary cases with empty runtime/navigation/target problem arrays and
both original named planted controls detecting their expected problems. All
121 pinned inputs, including the 102-file current generated site, remained exact.
The future-policy receipt retains one initial identity uncertainty and one final
explicit ESRCH probe, with no overflow or record failure. Node joined, terminal
errors and observed survivors were empty, and no supervisor cleanup signal was
recorded. The existing client still uses Browser.close followed by conditional
TERM/KILL; client-issued signals were not separately observed, so this is not
a universal no-signals claim. Final ESRCH establishes absence at that terminal
probe, not a retrospective explanation of the earlier uncertain observation.

The independent verdict and raw receipt hashes are retained in
`codex-browser-b2-finish-20261025/full-matrix-instrument-qualification-run-r2/INDEPENDENT_GRADE.json`
and its accompanying Markdown report. Its 32 PNG checks establish exact artifact
names and IHDR integrity/dimensions, not pixel correctness. The root separately
viewed only the original dark/1280 and light/390 guide viewport images; that
limited review found readable prose and the visible hover tint without apparent
horizontal overflow in those two images. It does not certify all 32 images or
painted-glyph geometry. `ROOT_PIXEL_REVIEW.json` records that limited scope.

This is local acceptance of this amended instrument and its current interaction
cohort. It does not deploy a website, qualify mobile rendering or mobile LCP,
prove that Chrome can never produce a keychain dialog, or confer reusable browser
authority. The 390-wide cases remain desktop emulation with `mobile=false`.
Other direct Chrome helpers remain outside this qualification. Earlier runtime
failures, the unrun icon candidate, the superseded underline assertion and all
original FAIL/INVALID grades remain available with their original limitations.
