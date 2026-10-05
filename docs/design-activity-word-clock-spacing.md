---
mission_id: m-142fc1ff
---

# Activity word and clock spacing

## Trigger and evidence

The owner reports inconsistent spacing between the rotating activity word and
its adjacent elapsed clock. The source specifies a six-point HStack spacing;
custom words are trimmed before display. Neither fact proves the rendered gap
stays consistent when a mounted row changes from idle to busy or from a long
word to a short one.

Reproduce those transitions in the actual ReplyingIndicatorBar inside the
production constraint-quiet CountingHostingView. Compare a plain hosting
control without changing the guard. Retain fresh own-window captures and
separate visible glyph boundaries from allocated view frames. Do not mistake
ordinary numeral side bearings for a layout defect.

## Scope and fit policy

Keep the clock adjacent to the displayed word with a small explicit gap, rather
than reserving a column as wide as the longest configured word. Preserve one
line, caption typography, monospaced digits, the cancellable one-Hz clock leaf,
idle/approval visibility and leaf-contained rotation. Long custom words should
yield space before the clock: truncate the word rather than wrap the row or
clip the elapsed value. Do not globally remove constraint protection or change
chat lifecycle, account selection, reasoning content or research executables.

Choose the narrow correction after the mounted reproduction identifies the
mechanism. A plausible retained width or animated layout is only a hypothesis
until the before/after controls demonstrate it.

## Acceptance

1. Preserve a failing or differential mounted rendering control before changing
   production layout. Cover idle-to-busy, long-to-short, real word rotation,
   custom whitespace and minute/hour clock widths. Inspect raw captures.
2. Verify the selected correction at normal and narrow widths, including an
   overlong custom word, without a blank long-word column. Keep existing clock
   advancement and constraint-guard controls passing. Run focused and mandatory
   full native gates and independent review.
3. Land the coherent source slice through the durable workbench. Install one
   verified app-only release without restarting live sessions or replacing the
   held research CLI. Report installed artifact acceptance separately from
   source and running-process acceptance.

## Confidence

The symptom is owner-reported. The initial source review ruled out untrimmed
custom-word whitespace but did not establish a rendered mechanism. The mounted
observations below establish the transition failure; candidate and installed
acceptance are separate subsequent steps. Own-window diagnostics require no
provider calls or capture of the owner's application.

## Mounted reproduction, October 4

The matched actual-source controls use the production quiet host and a plain
fill-only host in the same diagnostic window. Idle-to-busy, singleton long-to-
short preference changes and minute/hour clocks retain a 7.33-point painted
gap in both hosts. This refutes the initial hypothesis that a hidden idle
label or every width change retains a blank column.

Actual two-word rotation produces a different result. After the animated
long-to-short change, the quiet-host row still paints `reticulating…` while the
clock moves to the position after `vibing…`, overlapping the retained letters.
The plain-host row paints the new short word with its normal gap. Fresh passive
captures at rotating-4 through rotating-9 retain that contrast. A long custom
phrase also wraps to two lines in both hosts. These are distinct failures.

Remove only the activity word's implicit layout/content-transition animation,
keeping the independent spinner animation and clock intact. Make the word
single-line and tail-truncating and preserve the clock's intrinsic horizontal
width. This targets the reproduced transition/quiet-host interaction without
claiming its internal SwiftUI scheduling cause is known or weakening the
measured constraint protection.

Evidence is retained under the fresh `commandem-activity-spacing-DDEAAFEA` own-
window directory and `/tmp/commandem-activity-spacing-diagnostic-20261004-2.log`.
The first diagnostic compile failed on a test-only CGFloat conversion; its log
is retained separately. The passing diagnostic had no assertions about the
spacing contract, so it is reproduction evidence, not regression acceptance.

## Candidate verification

The assertive fixture subsequently mounted three rows: actual quiet-host and
plain-host controls at 420 points and an actual quiet-host row at 190 points.
Passive captures cover trimmed custom whitespace, minute/hour values, a
ten-hour clock, an overlong phrase and twelve samples across natural rotation.
Every visible sample must have distinct word and clock ink groups with a
bounded 6–11-point painted gap. This range allows glyph bearings; it is not a
claim that six-point frame spacing means exactly six points between ink.
The narrow clock must stay inside the trailing inset and custom words must
remain one line. The real quiet guard must still record suppression.

The corrected source passed 22 focused tests with no failures or skips,
including the existing actual-host clock advancement and render-storm guards.
Inspected raw rotation captures paint the new short word without retained
letters. The long phrase truncates in both widths, and the narrow row displays
the complete `10:00:05` clock. Full native gates, source landing and installed
artifact acceptance remain subsequent steps. Independent production review
found no blocking layout or clock-lifecycle issue.

The regression fixture also rejected an adversarial control that re-enabled
only the original two word-animation modifiers while retaining the fit fix:
ten assertions failed, including a 32.33-point transient painted gap. This
isolates the animated-transition problem from long-word wrapping. The original
quiet-host overlap and this widened-gap negative result are both retained;
the correction removes the modifiers rather than changing the constraint guard.
Review additionally required proving actual short/long rotation delivery and
comparing narrow clock ink width with the plain host, since containment alone
could accept a truncated clock. Those assertions were added before final gates.

Final focused acceptance passed all 22 tests with no failures or skips. The
advancing-clock crop still records 213 significantly changed numeral pixels;
the original clock regression oracle was not weakened. Fresh spacing captures
were inspected again after the assertion changes. The mandatory full Swift
test/snapshot commit gate and secret, roadmap and workbench guards passed.
Source `ba2e0539` landed through the durable workbench. Installation remains a
separate step; no running-app, provider or research acceptance is implied.

## Installed acceptance

App-only release 1.1.0 build 3089 was installed from clean `6009856c`.
Packaged and installed executable and plist match. Deep/strict signing passed
with the unchanged designated requirement; six audited Mach-O components
support arm64. Existing app process 45352 remained alive and no restart was
invoked. The owner must relaunch to load the corrected layout.

The research CLI retained SHA256
`8aa19b54fee751512dc3dc4ed451abc1b56f8aa5da1ab8310a63bea6be3bc94c`.
This is app-only acceptance, not combined CLI/source version parity. Source
integration of the next read-only collaboration inspector is separate from
this verified spacing installation.

The final integrated app-only release 1.1.0 build 3091 from clean `468f1d08`
also includes the read-only Sync Activity inspector. Executable/plist parity,
deep/strict signing, unchanged designated requirement and six-component arm64
acceptance passed again. Process 45352 remained alive and the held research
CLI hash above was unchanged. This supersedes build 3089 as the installed
artifact; relaunch is still the owner's choice.
