# The AX-mode wedge: what it is, and what it is not

Status: investigation complete, cause ISOLATED, fix NOT chosen (owner call).
Method: every claim below is an interleaved A/B against the AX gate
(`axgate.sh`), same bundle, arms alternated so machine drift and load cannot
be mistaken for an effect. Loads recorded per arm.

## The finding

The app wedges main for seconds at a time **only while an accessibility client
is attached** and reading the window. Attach VoiceOver (or any AX client) and
the wedge reproduces; detach it and the identical build, identical soak, and
identical content go clean.

| Condition | Wedged arms |
|---|---|
| AX client attached | 11 / 12 |
| No AX client | 0 / 3 |

That is the only variable that has ever moved the outcome.

## Why: the mechanism

SwiftUI normally lays out lazily and approximately -- offscreen rows are
estimated, not measured. An attached AX client must expose a real element
tree with real frames, which forces the framework OUT of that mode and into
EXACT geometry resolution for the hosted content. Layout that was deferred or
estimated becomes work that must actually happen, synchronously, on main.

The auto-captured samples agree: main sits in `StackLayout.placeChildren` /
`sizeThatFits` recursion under the pane's nested flex-frame chain, which is
the same signature as the historical GeometryReader/Files-preview hang.

## What was REFUTED (do not re-litigate without new evidence)

Each of these was a plausible mechanism, built, and measured. None moved the
wedge rate.

| Hypothesis | Test | Result |
|---|---|---|
| Element **merging** -- rows expose too many AX children | `.accessibilityElement(children: .combine)` on transcript rows | 3/3 vs 3/3, no effect |
| Element **count** -- too many AX elements in the window | Aimed first: the 668-element count is the **menu bar**, not the window. The window is 208. | Refuted by measurement before building |
| Layout **shape** -- nested flex frames are the cost | simple vs full pane structure | simple wedged 3/3, at the *lowest* loads of the run |
| **Churn** -- how often we force re-resolution | streaming rate 50 -> 4 deltas/s (12x cut) | 3/3 vs 3/3, no effect |

Note the third row twice over: "simple mode" is not merely unproven as a fix,
it is measured as NOT relief. It should not be offered as an accessibility
accommodation on the strength of intuition.

We post **zero** AX notifications ourselves (`NSAccessibility.post`: 0 call
sites), so self-inflicted notification churn was never a candidate.

## Content scale

### A failed instrument, recorded because the failure is the lesson

The first scale sweep varied `COMMANDEM_SOAK_SEED_ROWS` across 60/30/15/5/1
and came back PERFECTLY FLAT -- every level wedged, 2/2, identical
`hangs=1 stalls=1`. That looked like a finding ("content scale is irrelevant").
It was not. The knob does not bound what it appears to bound, for two
independent reasons:

1. **Seed != sustained.** `seedRows` only PRELOADS the transcript before the
   soak loop; the harness then appends streamed messages for the whole run, so
   every level refills toward the same length.
2. **A budget was already clamping it.** `ChatTranscriptView.layoutBudget`
   (12k units, a heavy row ~1.3k) admits only ~9 heavy rows regardless of how
   many exist. So the 60 / 30 / 15 levels were not three conditions -- they
   were the SAME condition measured six times.

The generalized rule: **before reading a flat curve as "this variable does not
matter", prove the knob actually moved the variable.** A knob that silently
saturates produces a flat curve indistinguishable from a real null result.

### Two harness defects that contaminated arms (fix before re-running)

1. **Arms leak app processes.** A harness app from the churn A/B was found
   still running 68 MINUTES later, competing for CPU with every arm in
   between. Elevated loads (12.66, 11.35) and one outright launch failure
   (`NO-PID`) track with it. `arm2.sh` needs an end-of-arm reap of ITS OWN
   pid; until then, check `pgrep -f /private/tmp/arm` between sweeps.
2. **Cleaning up mid-sweep corrupts the in-flight arm.** Reaping leaked pids
   while a sweep was running killed the LIVE arm 6s into its 75s window,
   which then reported `hangs=0` -- a FALSE clean, because an app that dies
   early cannot wedge. Any arm whose app was killed early must be discarded,
   not banked. Reap only between sweeps, never during.

Both defects push in opposite directions (leak = more wedges, early-kill =
fewer), so neither is a safe error to ignore.

### The measurement that actually varies painted rows

`layoutBudget` is the only knob that bounds SUSTAINED painted rows against
churn, so the real sweep drives `COMMANDEM_LAYOUT_BUDGET` (a dev-only override
added for this; the 12k default and its guard test are untouched):
12000 (~9 heavy rows) / 4000 (~3) / 1300 (~1). Results below.

**Result (valid arms only; `NO-PID` launch failures and the one arm killed
mid-flight are DISCARDED, not counted either way):**

| `COMMANDEM_LAYOUT_BUDGET` | ~heavy rows painted | wedged |
|---|---|---|
| 12000 (shipped default) | ~9 | 3 / 3 |
| 4000 | ~3 | 1 / 1 |
| 1300 | ~1 | **0 / 3** |

The 1300 and 12000 arms were run INTERLEAVED, minutes apart on the same
machine, so this is not machine drift.

**CORRECTION -- these ABSOLUTE rates are inflated, and the correction is
load-bearing.** Every arm above ran while leaked harness apps were competing
for CPU (loads 5.9-12.7). Once the leak was reaped and arms ran in a verified
clean environment (loads 4.5-7.0), the SAME shipped configuration stopped
wedging reliably: `tail=6` at budget 12000 wedged only 1 of 2. So the wedge is
LOAD-SENSITIVE, and "5/5" describes a contended machine, not a quiet one.

What survives the correction is the RELATIVE ordering (the levels alternated,
so contention hit both arms of each pair) and the direction of the effect. What
does NOT survive is any claim about how often a user hits this on an idle
machine. A future run must reap between arms and re-baseline before quoting
absolute rates.

Note what the budget's own history already tells us before any sweep runs: the
app ships clamped to ~9 painted heavy rows -- cut twice in one day during the
2026-08-12 triage -- and STILL wedges under AX mode. If the sweep shows the
wedge surviving at ~1 painted row, the row COUNT lever is exhausted and the
remaining levers are per-row DEPTH (the phase-146 flattening) or hosting the
live tail in TextKit/NSTextView, the precedent that already fixed the settled
transcript and the diff.

## Converting the live tail: what is actually at stake

The tail is `ChatTranscriptView.liveTailCount = 6` SwiftUI rows; everything
older in the painted window is ALREADY TextKit (`TranscriptDoc`). So the
conversion question is only "how many of those 6 must go", and the affordance
cost is strictly per-row.

**The owner's non-negotiable is already safe.** Approval cards do NOT live in
tail rows -- they render from `model.pendingApprovals` via `ApprovalsInbox` /
`NotificationCenterView`. A pending tool approval is unaffected by any tail
setting, including 0. Verified by grep, not assumed.

Affordances that DO live in a tail row (`ChatMessageRow`):

| Affordance | Applies to | Lost at tail=1? | Lost at tail=0? |
|---|---|---|---|
| Action bar: Copy answer / Reply | assistant | no (newest kept) | yes |
| Context menu: Copy / Reply | any | no | yes |
| Show full / Show less (fold + tool expand) | long + tool rows | no | yes |
| Retry | assistant | no | yes |
| Regenerate | LAST assistant turn | no | yes |
| Resend / Copy to composer | user | **yes** (see below) | yes |
| **Edit & rewind to here** | user | **yes** (see below) | yes |

**The nuance that decides the setting:** "Edit & rewind" and "Resend" apply to
USER messages, and right after the agent answers, the newest message is the
ASSISTANT's -- so the most recent USER message sits at position 2. A tail of 1
therefore drops edit/rewind on the message you are most likely to want it on.
**tail=2 (last user + last assistant) is the smallest setting that preserves
every affordance a user reaches for in practice**, and it should be measured
alongside 1 and 0 rather than assumed.

Note also that messages older than the tail ALREADY have none of these today,
so the marginal loss of 6 -> 2 is limited to positions 3-6 from the end.

## The evidence that challenges "convert the live tail" (READ BEFORE BUILDING)

The conversion plan rests on: *the live tail is the last SwiftUI-row surface in
the wedging pane, and TextKit hosting has a perfect record here.* Three
measurements taken while starting that work contradict both halves.

**1. The wedging pane is Diff, and Diff is ALREADY TextKit.** Pane labels across
every wedge captured this session:

```
34 x pane=detail:Diff
 3 x pane=detail:Chat
```

`DiffDoc` / split columns were converted in the phase-146 wave and are cited as
never having wedged since. Under AX mode they wedge constantly. So TextKit
hosting does NOT immunize a pane under exact-resolution mode -- which is the
load-bearing assumption of the acceptance criterion.

**2. Reducing SwiftUI tail rows did NOT stop the wedge.** At the shipped 12000
budget: `tail=6` wedged, and `tail=1` ALSO wedged (its own capture:
`msgs=131 painted=25 windowCost=10785 ... HANG 5.5s`). Cutting rows 6 -> 1
moved nothing.

**3. The sample names the CHAIN, not the rows.** Newest auto-capture:

```
2355 StackLayout   238 LazyLayout   200 _FlexFrameLayout
111 LazyLayoutViewCache    5 TranscriptDocView    3 CoreText
```

Almost no `TranscriptDocView` frames and no `DiffDoc`/`DiffText` at all. The
recursion is the nested lazy-stack/flex-frame CHAIN that wraps the panes.
Converting rows into a doc moves content INSIDE that chain; it does not remove
the chain.

**The coherent reading of all the data:** the driver is TOTAL PAINTED CONTENT in
the window under exact resolution, not which widget renders it. That is exactly
why `layoutBudget` (which reduces painted CONTENT) collapsed the wedge 5/5 ->
0/4, while `liveTailCount` (which only changes WHO renders it) did not. It also
explains an already-TextKit pane wedging.

**Implication for the acceptance criterion, stated plainly:** "converted build
clean at the full 12000 budget" is unlikely to be met by converting the tail,
because the tail is not what makes 12000 expensive. Restoring the budget toward
34000 is even less likely. This is the owner's call, but they should make it
knowing the conversion is aimed at rows while the evidence points at total
painted content and the wrapping layout chain.

## The chosen fix: flatten the wrapper chain (owner decision, 2026-08-15)

The conversion was called OFF on the evidence above. The target instead is the
layout machinery WRAPPING the document views, audited per pane, smallest change
first, each measured against the gate.

**Finding 1 (Diff, the pane owning 34/37 wedges): a LazyVStack around ONE
child.** `HunkStagingView` renders

```
ScrollView { LazyVStack { [banner?] DiffDocView [untracked?] } }
```

That container held N hunk CARDS until 2026-08-13, when the cards collapsed
into one `DiffDocView`. The LazyVStack was never revisited, so it now wraps
1-3 children -- usually exactly one -- and still pays the lazy bookkeeping
(`LazyLayoutViewCache` / `measureEstimates` / `applyNodes`) on every size
proposal. That is precisely what the wedge sample is full of (238 LazyLayout +
111 LazyLayoutViewCache frames) around a document view contributing none of
its own. Changed to a plain `VStack`.

Laziness buys nothing here by construction: with one child there is nothing to
virtualize, and the doc already computes its own height per width.

**MEASURED: it changes NOTHING, and it was NOT shipped.** Interleaved at the
shipped 12000 budget, leak-safe harness, loads recorded:

| pair | flattened (VStack) | baseline (LazyVStack) |
|---|---|---|
| 1 | hangs=1 | hangs=1 |
| 2 | hangs=1 | hangs=1 |
| 3 | hangs=1 | hangs=1 |

3/3 vs 3/3, identical. The change was REVERTED per the owner's rule (ship only
what moves the gate). Do not re-attempt this specific removal expecting a win.

The result is informative beyond the one edit: the sample is FULL of
LazyLayout/LazyLayoutViewCache frames, and deleting the lazy container that
produced them did not help. So those frames are a SYMPTOM of the exact-
resolution pass walking the tree, not the cost centre themselves. Reading a
sample's frame histogram as a to-do list is the trap here -- the frames name
where time is SPENT, not what would be SAVED by deleting that thing.

**Finding 2 (Chat, weaker -- NOT changed on this evidence).** The transcript's
`LazyVStack` holds ~9 children (settled doc + up to 6 live rows + streaming
tail), and the code carries an explicit rationale for laziness there. That is
not the same pure-leftover case as Diff, so it is left alone pending its own
measurement rather than changed by analogy.

## What NOT to conclude

- Not "accessibility is unsupported". The app is usable; it wedges.
- Not "SwiftUI is broken". This is a specific composition at a specific
  content scale under a mode that is rarely exercised in testing.
- Not a rewrite mandate. The threshold curve is decision input, not a
  decision.
