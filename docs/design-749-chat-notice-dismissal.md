---
mission_id: m-6f436438
---

# Dismiss the current informational chat notice

## Trigger and observed boundary

The owner reports that the resumed Codex transcript notice remains on every
chat and cannot be dismissed. The proxy emits that notice when its display
history is truncated; the desktop renders `chat.notice` as plain text with no
action. This unit changes the desktop presentation, not the history limits or
the provider's conversation context.

## Criteria written before implementation or controls

| ID | Required result | Discriminating evidence |
| --- | --- | --- |
| D1 | The informational notice has one accessible Dismiss button, and activating the mounted production control clears that notice. | Extract the existing plain-Text branch unchanged into a production child to mount it without chat startup tasks. Before grading the missing action, a separate fixture button must activate and local Vision must read the exact notice text from the owned-view bitmap. A blank-notice control must not yield that text. Missing notice rendering or failed OCR is an invalid instrument, not the intended missing-action result. |
| D2 | Dismissal changes only the current notice. Transcript messages, busy/loading/connected flags, session identity, pending sends, errors and quota state remain unchanged. | A model fixture preserves populated state across dismissal; no process or provider is started. |
| D3 | An old notice action cannot dismiss a newer notice, including a new occurrence with identical text, or a notice belonging to another chat. | Capture an old presentation, replace the notice, then invoke the old action. Both replacement and cross-chat controls must preserve the active notice. |
| D4 | A future notice is visible again after dismissal. Dismissal does not persist a hide preference or alter saved history. | Dismiss then deliver a new notice event and verify a new visible presentation; no defaults or history writes are added. |
| D5 | Quota-hold and error precedence remain unchanged, and the notice still does not end a turn. | Keep the existing notice-event regression; inspect the unchanged priority branches and check state preservation. |
| D6 | The banner is an equatable value-input child; equality distinguishes notice occurrences but excludes closures. | Value-boundary tests discriminate changed text, changed identity and unchanged data with different callbacks. |
| D7 | The final source passes affected checks and the full normal unfiltered Swift commit hook, with a scripted off-screen UI check. | Retain actual terminals and before/after owned-window images. A skipped UI control or an incomplete full gate is not acceptance. |

## Scope and mechanism proposal

Own `CommandemChat.swift`, the notice branch in `CommandemChatPane.swift`, a
new `ChatNoticeBanner.swift`, focused notice model/banner tests, this design
and the new Mission's roadmap block. Existing plain-string notice producers
remain compatible. Each assignment receives an ephemeral occurrence identity;
the rendered action may dismiss only the exact identity it displayed. No
permanent hide preference, text matching, provider action, transcript mutation,
quota release, reconnect or queue dispatch is introduced.

Tests use synthetic text, an isolated in-process host parked at
(-10000, -10000), and temporary artifacts only. They do not operate the
installed app, request permissions, contact providers or capture the desktop.
Compiler/native/full-hook phases remain serialized with the other agents.

## Results and confidence

The source-equivalent extracted baseline now has a qualifying mounted RED.
`before-short-text` compiled and exited 1 in 20.039 seconds: the separate native
button calibrated, the blank-notice OCR negative passed, and exact synthetic
notice OCR passed. The missing unique Dismiss button produced two intended
failures with zero unexpected failures. The owned bitmap was also inspected.
This is a scaled 3x child fixture, not an unmodified whole-pane or installed-app
run. The original extraction preserves text, styling and accessibility label;
its declared callback was unreachable before treatment.

The treatment uses one tracked optional occurrence (fresh UUID plus text) behind
the existing String notice API. The child compares that value, excludes its
callback from equality and captures it for guarded dismissal. Even identical
replacement text receives a fresh identity. Dismissal only sets that occurrence
to nil; existing notice producers and error/quota priority remain intact.
The affected treatment and mandatory full unfiltered Swift commit hook are
verified. Actual acceptance is recorded below.

Instrument correction before a qualifying behavioral control: attempts 4, 5
and 6b calibrated the separate button, but both modern and legacy getters on
the in-process SwiftUI static-text node returned no notice text. These are
INVALID_INSTRUMENT, not evidence for missing Dismiss. The positive render
witness is therefore revised to local OCR of the owned-view bitmap, with an
absent-notice negative control, before any dismissal treatment or qualifying
baseline. No external OCR service or desktop capture is used; notice text
accessibility outside this fixture is not established by this unit.

The first local-OCR attempt also failed qualification. Diagnostic OCR and the
owned bitmap then distinguished the cause: the caption was rendered, but Vision
read the word `tail` as `tall`. The instrument now uses shorter synthetic notice
text before the qualifying control. Exact equality, the same-host blank negative
and strict button role/action checks remain unchanged. This changes fixture text
only; the actual bounded-history notice and product behavior are untouched.

## Retained nonqualifying attempts

The copied-cache-path and actor-annotation failures ended before tests. A retry
started after a nonzero linker preflight was an acquisition error; only its own
verified process was interrupted, and no verdict was accepted. Another nonzero
preflight correctly held without launching. The three calibrated AX-text
attempts and both failed OCR qualifications are instrument negatives, not
missing-action evidence. All actual private logs and receipts are retained.
No vendor warning paths, account data or captured desktop content is published.

## Focused treatment verdicts

`after-focused` exited 0 in 209.839 seconds (including consumer recompilation):
seven selected tests, zero failures or skips. The mounted case ran for about
two seconds, activated the exact production AXButton twice, and observed both
current dismissal and a new visible notice. Before/dismissed/future owned-view
images were inspected. These are local in-process fixture results, not
installed-app or whole-pane interaction evidence.

| Criterion | Verdict | Evidence and limits |
| --- | --- | --- |
| D1 | PASS | Qualifying missing-action RED, then exact mounted Dismiss activation and notice cleared; calibrated button, blank negative and exact OCR all passed. |
| D2 | PASS within tested state | Populated messages/held sends, session, flags, pending work, error and quota state remain equal. Streaming/thinking values were empty; preservation of populated streaming content is source-supported, not a populated canary. |
| D3 | PASS | Same-text and different-text replacements, cross-chat notice and repeated action refused stale dismissal. |
| D4 | PASS | Subsequent event gets a fresh occurrence; mounted later notice and its button reappear. No preference/history write is added. |
| D5 | PASS | Existing event-keeps-turn regression passed; source review confirms unchanged quota/error priority. |
| D6 | PASS with stated scope | Occurrence identity and callback-exclusion controls passed; synthesized text equality is source-reviewed, not independently tested with a same-ID/text mutation. |
| D7 | PASS | Affected seven checks, inspected own-view images, and the normal full unfiltered Swift commit hook all passed. |

Independent runtime and test source review found no blocking defect. Final
source SHA256 pins (the new child and model are ledger evidence, not automatic
handbook-guard membership):

- `menubar/Sources/CommandemMenuBar/CommandemChat.swift`: `873a7ddb5406d199a648c0b6667e10d8269c1ce42ca1658fbf3ed63bcfe4cf10`
- `menubar/Sources/CommandemMenuBar/CommandemChatPane.swift`: `d8e9a3bd80b1b6b471b2c76a1a08dfb513d438595074ff405c7e32996082e61f`
- `menubar/Sources/CommandemMenuBar/ChatNoticeBanner.swift`: `5186ccbc118b5fa5d893e3dad0f6f4664260af79504ac98410f014348bd0d962`
- `menubar/Tests/CommandemMenuBarTests/ChatNoticeEventTests.swift`: `6b9300126d4c4d657bc4fe670bafcb36f4fce577029209648f53c8bfc82eb512`
- `menubar/Tests/CommandemMenuBarTests/ChatNoticeBannerTests.swift`: `4e0daa256cb1f77aa4908aca63bae185a789d5f147d1c63b3e15c4949e82eeca`

The Pane belongs to the existing website source-pin set. This runtime commit
therefore requires an immediate separate Mission697 binding refresh after it
is accepted, against that exact immutable accepted source. The new child and
model remain outside the automatic guard and are explicitly reviewed here.
No source-pin sweep, badge change, provider certification or history-limit
change is part of this runtime unit.

## First full-hook terminal and environment correction

The first normal commit hook refused (outer 1, 451.978 seconds): 2,972 tests,
37 skips and one assertion failure in the existing
`testKillSentinelPathContract`. All seven notice checks passed. The private
runner had injected a Swift support directory whose basename was `support`;
the existing contract requires the path to end in
`commandem/agents.runner.stop`. This is a runner-environment incompatibility,
not a notice production defect or a reason to weaken the test.

With only that injected override removed, the unchanged contract control passed
(one test, exit 0, 31.621 seconds including build planning). Production and test
bytes remain unchanged. The next mandatory full hook uses the original project
environment, retains only the private own-bitmap snapshot destination and
DRYRUN installation setting, and must finish green before acceptance. The
first full failure is retained and is not certified as a successful gate.

## Actual source acceptance

The corrected normal commit hook exited 0 in 473.077 seconds. The unfiltered
`swift test (menubar)` hook, secret scan, roadmap guard and workbench gate
passed. Go and gesture hooks skipped for no changed input files. Installation
was explicitly DRYRUN (`go_changed=0`, `swift_changed=1`); no app was installed
or restarted. Successful pre-commit output suppresses full-suite counts, so the
first failed run's 2,972/37 counts are not represented as the retry's counts.

Source `55690f42151dea6afb259fa609de0136977a8d47` then normally landed on
`4dafcbe6b272b73a07486ed0c71286cf719ec7f5`. Both checkouts were clean and
equal; all five runtime/test hashes above matched, and exact raw plus semantic
comparison preserved the entire manifest outside the new749 block. D1-D7 are
accepted within their stated fixture/source limits. The first full-hook failure
and all nonqualifying instrument/acquisition attempts remain recorded.

The functional Mission749 task is complete. The immediate separate697
source-binding repair remains required before calling the website current.
This acceptance record changes only this ledger and selected749 roadmap data;
it does not amend or replay the accepted runtime unit.
