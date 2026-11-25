# The chat-pane layout wedge: what it is, and what it is not

## THE HEADLINE (2026-08-17): the harness never scrolled

**For five weeks this campaign could not reproduce the owner's freeze. The
reason was not subtle and it was not in the app: the harness never performed
the one action the owner named as his most reliable trigger.**

> *"it happens instantly when i do simple things in the app like simply
> scrolling a chat window"*

`LiveSoak.swift` typed, streamed tokens, edited a git repo, switched projects
and mounted panes. **Every one of those leaves the visible row set alone.**
Scrolling is the only common interaction that forces the transcript's
`LazyVStack` to REALIZE AND MEASURE rows it had not already realized -- and
`LazyStack.measureEstimates` -> `ForEachList.applyNodes` under
`ScrollViewLayoutComputer.Engine.sizeThatFits` is exactly what every wedge
sample is full of. The harness could pass, repeatedly and honestly, while the
owner froze.

Add scroll driving and the field wedge reproduces on demand, **with no
accessibility client attached** (details below: `detail:Chat`, 5.5s,
`views=none`, 4 AX requests, matching frame profile).

**This retroactively explains the whole shape of the campaign.** It is why
~90 measured arms produced ten refutations and no fix; why the AX walker
looked like a prerequisite (it was a way to make the app expensive enough to
wedge on a load the harness *did* exercise); and why every content lever came
back flat. **It is the sixth and by far the most expensive instance of one
lesson: the load a harness OMITS is the class it cannot gate.** The previous
five were the Diff-pane edit churn, the send path, the fat titles, the AX
client, and bundled-launch AX registration.

### THE ANSWER (2026-08-17): scrolled regions must be DOCUMENTS

With a reproducer in hand the question became measurable. Matched scroll
distance, timing layout only:

| scrolled region | layout per pass | ratio |
|---|---|---|
| SwiftUI `ScrollView` + `LazyVStack` of composed rows | **15328us** | -- |
| one `NSScrollView` + one `NSTextView` | **67us** | **229x** |
| roadmap: 50 interactive SwiftUI rows | **66401us** | -- |
| roadmap: the same phases as ONE document | **1518us** | **43.7x** |

No distributional overlap in either pair (the SwiftUI minimum is 161x the
AppKit maximum). **Confirmed in the field by a pane-to-pane comparison on the
SAME build** (owner, unprompted): the roadmap pane -- 50 composed rows -- froze
while scrolling; the chat pane -- already a TextKit document -- did not.

**The rule** now binds the repo (CLAUDE.md render-performance doctrine): a
scrolled region renders as a DOCUMENT, never as a stack of composed rows;
short shallow lists exempt. The outward-facing story is in the README.

### THE AX THREAD IS A DEAD END -- do not restart it

Most of this document is the accessibility investigation. **It was an
AMPLIFIER, never the cause**, and the correction matters because the doc's
chronology reads as if AX were the finding:

- The field bug reproduces at **4 accessibility requests** (the AX gate ran
  ~812), on an idle machine, with no client blocked in an AX call.
- The AX gate reproduced `detail:Diff`; the field bug is `detail:Chat` /
  `detail:Roadmap`. **They are different phenomena.**
- Consequently **every refutation measured against the AX gate is unsafe**, and
  the ones re-derived against the scroll reproducer are marked as such below.
- "Reduce what we expose to AX" was found UNREACHABLE (0.8% tree change), and
  the code was deleted rather than shipped.

If you are picking this up cold: read this header, then the campaign close,
then the scroll-reproducer sections. The AX chronology is history, not a lead.

The operational consequence is stated plainly, because it governs how the
rest of this document should be read: **every refutation recorded below was
measured against a gate that reproduced a DIFFERENT phenomenon** (`detail:Diff`
under ~812 AX requests) **than the field bug** (`detail:Chat` under ~4). They
are not safe, and they are being re-derived against the scroll reproducer.

---

Status (superseded framing, kept as the record): CLOSED at the view level
(2026-08-15). An attached accessibility client
is the measured dominant AMPLIFIER (5/6 vs 1/6, p=0.04) but not a prerequisite;
ten view-level levers are refuted or unreachable; the remaining options are
framework-level (file with Apple -- `make soak-ax` is a one-command reproducer)
or product-level (mitigations already shipped). **Start with "CAMPAIGN STATE
(2026-08-15)" below** -- the sections above it are the chronological record and
several carry amendments or retractions.

Method: every claim is an interleaved A/B against the AX gate, same bundle,
arms alternated so machine drift and load cannot be mistaken for an effect.
Loads recorded per arm and treated as an OUTCOME, never a covariate.

## The finding (AMENDED 2026-08-15 -- read the amendment before quoting it)

The app wedges main for seconds at a time **only while an accessibility client
is attached** and reading the window. Attach VoiceOver (or any AX client) and
the wedge reproduces; detach it and the identical build, identical soak, and
identical content go clean.

| Condition | Wedged arms |
|---|---|
| AX client attached | 11 / 12 |
| No AX client | 0 / 3 |

That is the only variable that has ever moved the outcome.

> **AMENDMENT (2026-08-15), in two parts.** First: the walker lost its TCC grant
> mid-session and 24 arms ran with NO client attached -- **7 of those 24 wedged**,
> against the 0/3 above (see "The AX gate silently stopped gating"). Second, after
> the gate was restored, a **clean 18-arm re-test** settled it:
>
> | condition | wedged |
> |---|---|
> | walker ATTACHED | **5 / 6** |
> | no walker | **1 / 6** |
>
> Fisher one-sided **p = 0.04**. **The founding claim SURVIVES** -- an attached AX
> client is the strongest effect this campaign has measured, roughly a 5x swing.
> But the correct wording is **AMPLIFIER, not prerequisite**: "0/3 without" does
> not reproduce (1/6 here, 7/24 before), and "no walker" never meant "AX-mode
> off" -- TCC enumeration proves other granted clients (Pathem, Terminal, Google
> Drive, Discord) were running throughout, so no arm in this campaign has ever
> been genuinely AX-free.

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
| **Wrapper depth** -- a LazyVStack around one child | `HunkStagingView` LazyVStack -> VStack | 3/3 vs 3/3, reverted |
| **Painted content** -- total layout cost in the window | `layoutBudget` 34000/12000/4000/1300, n=8 each, dose verified 29x | 6/8 / 4/8 / 4/8 / 3/8, p=0.16 -- FLAT (2026-08-15) |
| **The SECOND PANE** -- its mount + async payload landing is the trigger | `COMMANDEM_SIMPLE_LAYOUT=1` removes the second pane entirely, 4 interleaved pairs | simple (NO second pane) wedged **2/4** following a `primary` reassign -- not necessary (2026-08-15) |
| **The REMOUNT->RENDER transaction** -- the wedge is the first render after a pane remount | remount-anchored main-busy probe vs the 1s heartbeat control, 10 arms (5 wedged / 5 clean) | remount costs a real 166ms vs 1ms baseline, but **0 of 139 reached 1s** and wedged arms match clean ones (p50 178 vs 165ms) -- not the wedge (2026-08-15) |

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

**Result (leak-era; SUPERSEDED 2026-08-15 by the clean re-baseline below --
read that section, not this table):**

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

At the time this correction was written, the RELATIVE ordering was expected to
survive it. **It did not.** The clean re-baseline below reran the sweep with a
leak-proof harness at n=8 per level and found the ordering is noise; the whole
`layoutBudget` result -- table, "5/5 -> 0/4", and the "total painted content is
the driver" reading built on it -- is retracted.

Note what the budget's own history already tells us before any sweep runs: the
app ships clamped to ~9 painted heavy rows -- cut twice in one day during the
2026-08-12 triage -- and STILL wedges under AX mode. If the sweep shows the
wedge surviving at ~1 painted row, the row COUNT lever is exhausted and the
remaining levers are per-row DEPTH (the phase-146 flattening) or hosting the
live tail in TextKit/NSTextView, the precedent that already fixed the settled
transcript and the diff.

### CLEAN RE-BASELINE (2026-08-15): the dose WAS delivered, and the response is FLAT

**This section SUPERSEDES every `layoutBudget` rate above.** Those arms ran
while orphaned harness apps competed for CPU; these ran in a verified clean
environment, 32 arms, leak-checked before and reaped after every single one.

Harness: `arm5.sh` (pre-arm `LEAK-ABORT`, path-verified per-pid reap that
requires the harness set to stay empty 8 consecutive seconds, the owner's
`/Applications` app excluded by pid AND path). Design: a LATIN SQUARE over the
four levels -- each rep runs all four, the starting offset rotates, so every
level occupies every position exactly once per four reps and ambient load hits
all levels equally. n=8 arms per level, 75s each.

**THE KNOB WAS VERIFIED TO MOVE THE VARIABLE**, which is what the failed seed
sweep taught us to check first. Max `windowCost` observed per level, from the
arms' own `WEDGE shape` lines:

| `COMMANDEM_LAYOUT_BUDGET` | max `windowCost` seen | arms wedged (hangs>=1) |
|---|---|---|
| 34000 (pre-triage anchor) | **33454** | 6 / 8 |
| 12000 (shipped default) | **11934** | 4 / 8 |
| 4000 | **3215** | 4 / 8 |
| 1300 | **1154** | 3 / 8 |

Every level's painted window sits just under its own budget, cleanly separated
across a **29x range** (1154 -> 33454). The dose is real and measured, not
assumed. No arm had to be discarded for failing to track its budget.

**The response does not follow the dose.** 34000 vs 1300 is 6/8 vs 3/8, Fisher
one-sided **p = 0.16**; the high pair vs the low pair is 10/16 vs 7/16,
**p = 0.24**. Neither is significant, and the residual trend is smaller than
the run-to-run swing described next.

**What DOES move the outcome, by a wide margin, is time -- not content.** The
levels are balanced across blocks by the Latin square, so this is not a design
artifact:

| block | arms wedged | note |
|---|---|---|
| reps 1-4 | 3 / 16 | the quiet regime |
| reps 5-8 | 14 / 16 | the hot regime |
| reps 6-8 | **12 / 12** | EVERY level, EVERY arm |

Block effect **p = 0.00012** -- three orders of magnitude stronger than the
budget effect. In reps 6-8 all four levels wedged in all twelve arms at the
same 5.5s magnitude, which is the matched-pairs comparison the whole sweep
exists to make, and it is perfectly flat.

**The single most decisive arm.** `e1300_r8`: the painted chat window was
`painted=6 windowCost=0 top3=0/0/0` -- six empty rows, ZERO painted content --
and the app still wedged `HANG main unresponsive 5.5s pane=detail:Diff`. Content
cannot be the driver of a wedge that reproduces at its full magnitude with the
content removed.

**The mechanism that explains why this knob was never going to work, and which
should have been checked before the leak-era sweep: `layoutBudget` bounds the
CHAT transcript, and the wedge is not in the chat pane.** Pane attribution
across all 32 arms:

```
17 x pane=detail:Diff
 1 x pane=detail:Chat
```

`ChatTranscriptView.layoutBudget` has no reach into `detail:Diff`. The leak-era
sweep read a contaminated correlation as causation on a knob that does not
bound the wedging surface -- the same error the seed-sweep post-mortem warned
about, in a new costume: there, a knob that silently saturated; here, a knob
aimed at the wrong pane.

**Recalibration of every historical rate in this campaign.** The clean 12000
base rate is **4/8 (50%)**, against the leak-era **3/3** for the same level and
the "5/5" quoted in the reading below. Absolute wedge rates measured before the
leak fix are inflated by roughly 2x and must not be quoted. Rates measured
across a single block are worth little either: the same configuration ran 3/16
and 14/16 hours apart on the same machine.

**VERDICT: FLAT / NOISY.** Painted content is not the driver. With this
result the `layoutBudget` finding joins row-merging, menu deferral, layout
shape, churn, tail-row count and wrapper flattening on the refuted list --
**every view-level lever tried or proposed in this campaign is now refuted.**
The only surviving finding is the original one: an attached AX client is
NECESSARY (11/12 with, 0/3 without). Nothing at the view level has ever moved
the gate, so the honest remaining options are framework-level (an AttributeGraph
/ layout-level trace, or a composition SwiftUI can resolve exactly without the
recursion) or product-level (accept and mitigate: the auto-restart, the
telemetry, the simple-layout escape) -- not another view edit.

### The SECOND-PANE / roadmap-companion lead: correlation REPLICATED, causation REFUTED

A follow-up lead proposed that the wedge is triggered by the SECOND PANE's
mount/reassign followed by its async payload landing (roadmap companion in the
field, pinned Diff in the harness), citing 21/21 field stalls carrying
`lastReassign=second[...]` and zero `primary[...]`.

**The correlation is real and it replicates independently here.** Across the 32
clean arms above: 41/41 wedge lines carry `lastReassign=second[...]`, against a
base rate of 63% (287 `second` vs 169 `primary` reassigns). Conservatively
counting one label per wedge EPISODE (a STALL and its HANG share a label,
n~18), that is **p ~ 2e-4**. The instrument does not bias this -- `HostReassignLog`
records the last reassign of ANY kind, not a second-pane-only field.

**But it is not causal, and the falsification test is cheap:
`COMMANDEM_SIMPLE_LAYOUT=1` removes the split and companion ENTIRELY, so no
second pane exists to reassign.** Four interleaved pairs, alternating which
condition leads, everything else identical:

| condition | second pane | arms wedged | reassign at wedge |
|---|---|---|---|
| simple | **none** | **2 / 4** | `primary[selection,fields]` |
| full | pinned Diff | 0 / 4 | -- |

Reassign composition confirms the setup did what it claims: the simple arms
logged 28 reassigns, **all `primary`** (no second pane exists); the full arms
logged 26 `primary` + 50 `second`.

**Reading, stated precisely.** The wedge reproduces with NO second pane at all
(2/4, `pane=detail:Chat`, 5.5s), and when it does the preceding reassign is
PRIMARY. So a second-pane reassign is **not necessary**. What `lastReassign`
actually reports is *whichever pane remounted most recently*, and the second
pane wins that race whenever it exists (50 vs 26 in the same block, ~2:1) --
because the pinned Diff pane remounts on every FSEvents reload. The field's
`second[companion]` signature is therefore a consequence of the owner running a
companion, not a cause of the wedge.

**The base rate also deflates the timing half of the claim.** Reassigns occur
once every ~5.3s (456 across 2400 arm-seconds), so "a reassign preceded the
wedge by 6-11s" is close to guaranteed at any instant. The only non-vacuous
part of the correlation was the TYPE ratio -- and removing the second pane
flips the type while the wedge persists.

**The FIELD numbers, re-counted by EPISODE (2026-08-15, the owner's own log).**
This cuts both ways and both halves matter. In the field the base rate is the
REVERSE of the harness -- 9 `primary` vs 5 `second` reassigns today, so
`second` is the MINORITY (36%) -- which makes the citations more surprising,
not less. But the wedge lines are not independent: today's nine
`second[companion]` citations are **FOUR episodes**, each contributing exactly
two lines (a STALL and its HANG ~4s later, the second simply reporting the
same reassign 4s older):

```
11:24:15 (8.4s) + 11:24:19 (12.8s)   <- one episode, reassign 11:24:06
11:53:28 (11.0s) + 11:53:32 (15.3s)  <- one episode
12:01:59 (7.8s) + 12:02:03 (12.2s)   <- one episode, reassign 12:01:51
14:21:01 (5.9s) + 14:21:05 (10.3s)   <- one episode
```

So the honest field n is **4 episodes, not 9 observations** (and a 21-stall
tally likely collapses to ~10). At 4/4 against a 36% base that is p ~ 0.017 --
suggestive, not the 1e-4 the raw line count implies. **The "tight 5.9-11.0s
delay band" is also substantially an artifact of this double-counting**: each
episode contributes one real delay plus that same delay +4s.

Two further caveats on the field denominator, stated rather than smoothed over:
only 2 of the 4 cited companion reassigns appear in today's `HOST reassign`
slice at all, so the denominator is incomplete; and **all 11 of today's field
wedges are `pane=detail:Chat`, not `detail:Roadmap`** -- the companion is what
REASSIGNS, but the pane that WEDGES is Chat. That is a further reason not to
aim a fix at the roadmap pane.

**What survives, and it is a genuine refinement:** a wedge follows a PANE
REMOUNT and the render it triggers -- of whichever pane is remounting. That is
content-agnostic and pane-agnostic, which is consistent with every content knob
being inert (including the 29x `layoutBudget` sweep) and with the wedge moving
between `detail:Diff`, `detail:Chat` and `detail:Roadmap` depending only on
which pane the composition makes busiest. It does NOT single out the roadmap
companion, and no fix aimed at the companion, the second pane, or payload
staging is convicted by this evidence. Per this campaign's own rule -- a
candidate a measurement declined to convict must not ship -- nothing was built.

Answering the lead's harness question directly: **the soak does pay REAL async
CLI latency**, it does not inject data. Roadmap mode mounts the companion and
`RoadmapView.reload()` shells `commandem roadmap <proj> --json` plus
`commandem health <proj> --json`; Diff mode shells real `git diff` on FSEvents.
The payload-landing transaction has been exercised all along.

**One real omitted-load gap found while checking, worth closing on its own
merits (not as a wedge fix):** the soak seeds a 140-phase manifest whose
statuses are 3 `now` + 5 `next` + 132 `done`, i.e. **8 interactive rows**. The
owner's actual roadmap is 180 phases / 130 done / **50 interactive** (18 now +
26 next + 6 later), 17,597 chars of interactive title text, avg 352 and max
2,564 chars per title. Only `done` phases render through the cheap
`doneDocText` document, so the harness exercises 8 live rows where the field
has 50. If the roadmap pane is ever investigated again, seed that shape first.

**A user-facing roadmap bug found in the same read, unrelated to the wedge:**
`phaseRowCap = 30` bounds the interactive rows in BOTH paths, but the
"show all" affordance is rendered only inside the `editDone` branch. In the
DEFAULT view a roadmap with more than 30 interactive phases silently paints 30
and offers no way to reach the rest -- so 20 of the owner's 50 now/next/later
phases are currently invisible in the app. Fixing that is a small, safe change,
but it is a correctness fix, not a perf one, and it is left for an owner call
rather than folded into a measurement commit.

### The REMOUNT->RENDER thread: measured directly, and it does NOT convict

The one surviving lead after the two refutations above was: *the wedge follows
a pane REMOUNT and the render it triggers* -- pane- and content-agnostic, which
fit every content knob being inert. It is now instrumented directly rather than
inferred, and it fails.

**The instrument (`RenderWatch.probeRemountRender`).** `HostReassignLog.note`
runs on main inside the render path, so a block enqueued there cannot be
serviced until main finishes the CURRENT transaction -- the one the remount is
part of. That enqueue->service gap is "how long main stayed busy after this
remount", measured from ENQUEUE exactly as the HANG tier measures a wedge. The
CONTROL needed no new anchor: the shipped 1s heartbeat samples the identical
quantity at an ARBITRARY instant, so the lead is falsifiable rather than merely
illustratable (`HEARTBEAT-CONTROL`, recorded under the same env).

**Result (10 arms, leak-checked, 5 wedged / 5 clean):**

| anchor | n | p50 | p90 | max | >= 1s |
|---|---|---|---|---|---|
| REMOUNT | 139 | 166ms | 257ms | 442ms | **0** |
| HEARTBEAT (control) | 589 | 1ms | 25ms | 309ms | 0 |

So a pane remount genuinely costs **~166ms of main-thread work against a 1ms
baseline** -- a ~150x difference, and the first hard number this campaign has
for the remount path. It is a real hitch and worth knowing.

**But it is not the wedge**, and the split by arm outcome says so plainly:

| anchor / outcome | n | p50 | max |
|---|---|---|---|
| REMOUNT, wedged arms | 50 | 178ms | 441ms |
| REMOUNT, clean arms | 89 | 165ms | 442ms |

Identical. In arms that wedged for 5.5s, **no remount was ever followed by a gap
past 441ms**. Were the wedge the first post-remount render, wedged arms would
show multi-second remount gaps; they show the clean distribution instead.

**Two caveats this instrument cannot resolve, stated rather than buried.**
(1) A probe enqueued at the START of a transaction that then wedges forever
would never return, and would therefore be invisible. Tested directly via
unmatched probes per arm -- wedged `0,0,2,2,3` vs clean `-2,2,2,2,2`: no signal,
and the NEGATIVE count on a clean arm proves that measure is dominated by
end-of-log truncation rather than wedges. It cannot be excluded; there is no
positive evidence for it either. (2) The probe measures the remainder of the
transaction the remount is noted in; if SwiftUI defers the triggered layout to a
later runloop turn, the probe misses it. The 166ms-vs-1ms gap shows it captures
substantial real work -- not provably all of it.

**A third finding, about the EXISTING instruments rather than this one.**
`HEARTBEAT-CONTROL` and the STALL/HANG duration lines only record COMPLETED
wedges: the duration is computed in a main-queue block that runs when main
frees. All five wedges here were still in flight when the arm ended (no
"recovered" line), which is why the control maxes at 309ms while five 5.5s
HANGs sit in the same logs. With auto-restart disabled for leak-safety,
terminal wedges are structurally UNDER-measured -- read a max as a floor, never
a bound.

**Verdict: no conviction, so no fix shipped.** The staging/chunking fix class
the lead pointed to (apply the post-remount render across runloop turns, paint a
placeholder first, defer non-visible regions) is aimed at a cost that measures
166ms, not 5500ms. Shipping it would repeat the pattern this campaign has been
burned by twice. The instrumentation itself ships (threshold 1s, so the field
log stays silent until a remount genuinely costs over a second).

### The AX gate silently stopped gating (2026-08-15) -- and what that costs

While wiring an accessibility experiment, the walker was rebuilt and came back
`AX-NOT-TRUSTED`: macOS grants Accessibility **per binary**, so a rebuilt walker
is a new, ungranted binary. Checking the original binary showed it had lost the
grant too. Then the real damage: `axwalk.log` is written per arm and **nothing
was reading it**, so the refusal was invisible and arms kept producing
confident-looking ARM lines with no accessibility client attached at all.

Classifying all 56 arms of the day by that log turns the defect into an
unplanned **natural experiment**:

| condition | arms wedged |
|---|---|
| walker ATTACHED | **17 / 32** (53%) |
| walker ABSENT | **7 / 24** (29%) |

**The 0/3 baseline that founded this campaign does not reproduce.** At n=24 the
no-walker condition wedges 7 times, including five 5.5s HANGs.

**Two readings, and this data cannot separate them:**

1. An attached AX client is NOT necessary, and the foundational claim is wrong.
2. "Our walker absent" was never "AX-mode off". The machine always has other
   granted accessibility clients running, so every "no-AX" arm ever run was
   still in accessibility-enabled mode; the walker only adds traversal LOAD.

**Reading 2 is now evidenced rather than speculated.** A read-only enumeration
of `/Library/Application Support/com.apple.TCC/TCC.db` (mode 0644, no root
needed) shows these accessibility grants **granted AND running** during those
arms: several third-party apps. It also corrects a premise this
document has repeated: the campaign asserted "the owner runs VS Code / Claude
Code, which hold AX connections permanently" -- in fact a second app was NOT
running, a third-party peripheral app is DENIED, and VS Code carries three rows (one granted,
two denied). The 53%-vs-29% split fits reading 2 well: the walker roughly
doubles the rate rather than creating the class.

**What this costs, stated per result rather than hand-waved:**

- **The `layoutBudget` dose sweep (32 arms) STANDS.** Every one of those arms
  had the walker attached (verified per-arm). The flat dose-response is
  unaffected.
- **The second-pane refutation and the remount->render numbers are CAVEATED.**
  Those 24 arms ran without the walker. Their internal A/B logic holds (both
  conditions were equally un-walked, and simple-mode still wedged with no second
  pane), but they characterize the app under AMBIENT accessibility clients, not
  under the gate. The 166ms-vs-1ms remount figures are not AX-mode numbers.
- **Experiment A is BLOCKED, not refuted.** `AXReduce.swift` +
  `COMMANDEM_AX_REDUCE=1` is built and wired into the three hot panes
  (transcript, diff, roadmap), each collapsing to ONE labelled element. It is
  UNMEASURED and must not be described as a fix. Arming the gate requires the
  owner to re-grant Accessibility to the walker binary in System Settings.

**Harness fix, applied:** `arm5.sh` now greps `axwalk.log` for `AX-NOT-TRUSTED`
and FAILS the arm (exit 4) exactly as it aborts on a leaked process. The
generalized lesson, which is the same one the leak taught: **a gate that can
silently stop gating must fail loudly, and every precondition an arm depends on
has to be asserted by the arm, not merely logged somewhere.** The walker was
already refusing loudly -- into a file nobody read.

### Experiment A (opt the hot panes out of the AX tree): UNTESTED, not refuted

Built as `COMMANDEM_AX_REDUCE=1` -- `.accessibilityElement(children: .ignore)`
plus a required label on the transcript, diff and roadmap contents -- and run in
the same interleaved sweep as the baseline above:

| condition | wedged |
|---|---|
| walker, reduce OFF | 5 / 6 |
| walker, reduce ON | 6 / 6 |

p = 0.50, no effect. **But that number means nothing, because the knob did not
move the variable.** Dumping the role histogram from the same build with the
flag off vs on:

| role | off | on |
|---|---|---|
| total | 1011 | 1003 |
| AXCell | 45 | **45** |
| AXRow | 45 | **45** |
| AXStaticText | 59 | 58 |
| AXButton | 54 | 48 |

Eight elements out of 1011 (**0.8%**), and the content roles are **completely
unchanged**. This is the seed-sweep lesson repeating in a new costume, caught
this time by validating the knob before reading the outcome: *a flat result
proves nothing until you have shown the knob moved the thing it names.*

**Why there was nothing to remove, which is itself the finding.** The hot panes
barely appear in the accessibility tree at all. 668 of ~1011 elements are the
MENU BAR (not ours to bound, and already refuted as a lever); the remaining
window is dominated by sidebar rows (`AXCell`/`AXRow` = 45 each, untouched by
this change) and chrome. The transcript, diff and roadmap CONTENTS are already
effectively unexposed, so "opt the content out of the tree" has almost nothing
to opt out.

**Consequence for the proposed mechanism.** The lever "reduce WHAT MUST BE
RESOLVED by reducing what we expose" is **not reachable at the view level**,
because our hot content is not what is exposed. Whatever an attached client
costs us -- and the baseline above proves it costs a great deal -- it is not
being paid per exposed pane element.

**The code was REMOVED rather than shipped.** A disclosed preference would have
traded a real accessibility loss (per-row navigation inside the transcript, diff
and roadmap) for a 0.8% tree reduction and zero measured benefit. Its own doc
comment set that condition in advance: *if wedges do not stop, delete rather
than ship.*

### What an attached client actually costs (experiment B's first numbers)

The restored walker reports per-pass traversal time, so the tax is now measured
rather than argued. **On the owner's real app: 1109 elements, ~280-450ms per
full traversal**, serviced on the app's main thread, repeated by any continuous
poller.

In the harness the healthy figure matches (p50 359-371ms), and the pathological
case is the more interesting one:

```
axwalk: traversal n=16 mean=4511ms p50=359ms p90=9021ms max=57558ms
axwalk: traversal n=24 mean=4574ms p50=371ms p90=692ms  max=100260ms
```

A traversal that normally costs ~370ms blocks for **25-100 SECONDS** during a
wedge -- because AX reads are serviced on the very main thread that is stuck.
This is the wedge observed from the client's side, and it explains a detail the
campaign noted but never accounted for: a walker reporting `elements=1` during a
wedge is not a walker that failed, it is a walker still waiting.

**Harness bugs found and fixed during this run, disclosed because two of them
silently corrupted earlier arms:**

1. **The app's own 31s HANG auto-restart was the leak.** `recoverFromFreeze`
   spawns a DETACHED relauncher (sleep 1, then `open`) and hard-exits. arm3/arm4
   TERM the app, see the pid set go empty inside their 6s wait, and return --
   then the relauncher fires and a NEW harness app appears AFTER the reap
   finished. That is the orphan mechanism behind the 68-minute leak. It aborted
   an entire 16-arm sweep here (1 arm ran, 15 correctly `LEAK-ABORT`ed -- the
   leak check working exactly as designed). Fixed by running arms with
   `COMMANDEM_HANG_RECOVER_SECONDS=0` (no relauncher can be spawned) plus a reap
   that requires 8 consecutive empty seconds.
2. **`restarts=` has ALWAYS read 0, including on arms that restarted.** arm3/arm4
   grep `"soak: restart"`, a string the app never writes; the real line is
   `HANG auto-restart after Ns`. Any earlier arm that silently restarted ran two
   soaks inside one arm window and reported neither.
3. **Clean arms' ARM records were split across two lines.** `grep -c` prints
   `0` AND exits 1, so the idiom `$(grep -c ... || echo 0)` emitted `"0\n0"`.
   Cosmetic here (the tables above are rebuilt from the arm directories), but it
   is why a clean arm's line appeared to stop after `hangs=0`.

Also disclosed: with auto-restart disabled, two arms (`e12000_r3`,
`e34000_r5`) recorded 922s hangs -- the app wedged and, having no recovery path,
stayed wedged until the arm's deadline. They are counted as wedged arms, once
each, not weighted by duration.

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

**The coherent reading of all the data (RETRACTED 2026-08-15 -- kept as the
record of a wrong turn):** the driver is TOTAL PAINTED CONTENT in
the window under exact resolution, not which widget renders it. That is exactly
why `layoutBudget` (which reduces painted CONTENT) collapsed the wedge 5/5 ->
0/4, while `liveTailCount` (which only changes WHO renders it) did not. It also
explains an already-TextKit pane wedging.

Why it was wrong: the "5/5 -> 0/4" it rests on is a leak-era number, and the
clean re-baseline (32 arms, n=8 per level, dose verified across a 29x range)
found no dose-response -- 6/8 / 4/8 / 4/8 / 3/8, p=0.16, with a zero-content
arm still wedging 5.5s. Note the reading was ALREADY in tension with its own
evidence: it invoked `layoutBudget`, which bounds the CHAT transcript, to
explain wedges that its own pane tally put in `detail:Diff` 34 times out of 37.
The tension should have been the finding.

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
resolution pass walking the tree, not the cost center themselves. Reading a
sample's frame histogram as a to-do list is the trap here -- the frames name
where time is SPENT, not what would be SAVED by deleting that thing.

**Finding 2 (Chat, weaker -- NOT changed on this evidence).** The transcript's
`LazyVStack` holds ~9 children (settled doc + up to 6 live rows + streaming
tail), and the code carries an explicit rationale for laziness there. That is
not the same pure-leftover case as Diff, so it is left alone pending its own
measurement rather than changed by analogy.

## THE PROCESS FLAW, AND THE FIELD GATE THAT CORRECTS IT (2026-08-16)

**Read this before quoting any refutation above.** Every lever in the refuted
table was measured against `make soak-ax`, a gate whose reproducer is an
aggressive accessibility walker. The owner's FIELD wedges are a different
signature, and plausibly a different phenomenon.

### The three configurations are not the same experiment

Measured, not assumed -- AX request totals for one run:

| configuration | AX requests | AX tree |
|---|---|---|
| `make soak` (raw `.build` executable) | **1-2 per 45s** | none -- the AX subsystem never registers an unbundled binary |
| the OWNER'S FIELD app (bundled, `/Applications`) | **17-102 per wedge window** | ~1100 elements |
| `make soak-ax` (bundled + walker) | **~812 per 75s** | ~1100 elements, walked on a loop |

So the campaign has been measuring at two EXTREMES and calling the pair a
control. `make soak` is not "the field without a walker" -- it is an app with no
accessibility tree at all. `soak-ax` is ~8-50x the field's AX traffic. The
field sits between them, much nearer the bottom.

The field wedges of 2026-08-16 also carry, per `render_storms.log`:
`ax=+0/s(peak15s 0-9, total 17-102)`, `WEDGE-AXCALLERS ... (no AX frames)` for
all six enumerated clients, `views=none`, and load **3.1-3.4/16c = 0.20/core**
-- an idle machine, no client blocked in an AX call. The AX gate's mechanism
(a client forcing exact geometry resolution) is not visibly present.

### THE OMITTED LOAD: the harness has never scrolled. Not once.

The owner's most reliable trigger, in their words: *"it happens instantly when
i do simple things in the app like simply scrolling a chat window."* Roadmap
phases 168 and 169 already record scroll-triggered field wedges ("Owner froze
scrolling a chat").

`LiveSoak.swift` contained **zero scroll driving** -- the only two occurrences
of "scroll" were comments, one of them describing the automatic
scroll-to-bottom. The harness typed, streamed, edited a repo, switched
projects and mounted panes. Every one of those leaves the visible row set
alone. **Scrolling is the only common interaction that forces the transcript's
`LazyVStack` to realize and measure rows it had not already realized** -- and
`LazyStack.measureEstimates` -> `ForEachList.applyNodes` under
`ScrollViewLayoutComputer.Engine.sizeThatFits` is precisely what the wedge
samples are full of.

This is the **sixth** instance of this campaign's recurring lesson -- the load a
harness OMITS is the class it cannot gate -- after the Diff-pane edit churn,
the send path, the fat titles, the AX client, and the bundled-launch AX
registration.

### The gate: `scripts/fieldarm.sh` + `scripts/fieldsweep.sh`

No walker. Every hard-won assertion carried forward, plus the inverse one:

- **Pre-arm LEAK-ABORT** (exit 4) -- path-scoped to our own debug binary.
- **NO-WALKER assertion** (exit 5) -- the inverse of the AX gate's assertion. An
  arm that finds a walker attached fails rather than mislabel itself.
- **Per-PID, path-scoped reap ONLY.** The app is launched as a DIRECT CHILD, so
  its pid is known exactly. **There is no bare `pkill` anywhere** -- the owner's
  `/Applications` app has been killed twice by ad-hoc cleanup.
- **Window-based reap verification** -- the harness pid set must stay empty 5
  consecutive seconds.
- **Auto-restart disabled** (`COMMANDEM_HANG_RECOVER_SECONDS=0`) -- the
  relauncher was the orphan mechanism behind the 68-minute leak.
- **No early kill.** A timeout is marked INVALID, never a clean; an app that
  dies early cannot wedge.
- Arms **interleave** with a rotating leading condition; load is recorded per
  arm and treated as an OUTCOME.

### KNOB VALIDATION, done before any outcome was read

The campaign has banked two invalid sweeps by skipping this (a seed knob the
display clamp overrode; an AX flag that moved the tree 0.8%). Two checks:

1. **Does it move the clip view?** First run: **1274 events, 0px**. The
   synthesized `CGEvent` carried only the legacy line-based `wheel1`, which an
   `NSScrollView` accepts and ignores. Fixed by setting
   `scrollWheelEventPointDeltaAxis1` + `IsContinuous`.
2. **Does it move the variable that MATTERS** -- newly exposed rows actually
   being laid out, not merely bounds changing? The soak's own eval census
   answers it, scroll ON vs OFF, same 45s composition:

| view | scroll ON | scroll OFF |
|---|---|---|
| `ChatMessageRow` | **73** | 38 |
| `TranscriptDoc` | **39** | 21 |
| `ChatTranscript[soak-work]` | **75** | 51 |
| `MarkdownText` | **19** | 12 |
| `RoadmapView` | **37** | 27 |

Row-body evaluation roughly **doubles**. The knob moves the intended variable.
(n=1 per condition, loads differed; the direction is consistent across five
independent row-level views, which is the claim being made.)

**HONESTY ABOUT THE DRIVE, and it is a real limitation.** Even with the
point-delta fields set, SwiftUI's `ScrollView` did not accept the synthesized
wheel event, so the arms run on the **fallback: an incremental programmatic
clip-view scroll**, one small step per gesture frame (~80/s) rather than a
single per-flick jump. That reproduces progressive exposure, and the eval
census above shows it drives real row layout -- but it is **not** the
window-server event path, and it models no momentum physics. Any rate quoted
from these arms must carry this label. Closing it properly needs either a real
CGEvent post (Accessibility permission) or a SwiftUI-level scroll position
binding.

### A second omitted load, fixed in the same pass: the roadmap row census

The seeded manifest was 140 phases / 3 `now` + 5 `next` + 132 `done` = **8
interactive rows**. The owner's real roadmap is 180 phases / 130 done /
**50 interactive** (18 now + 26 next + 6 later). Only `done` phases render
through the cheap `doneDocText` document; every interactive row lays out for
real with its note and task checklist. The gate was exercising ~1/6th of the
field's live-row layout in the pane the companion mounts. The campaign doc had
already flagged this and asked that it be seeded first -- now it is
(`COMMANDEM_SOAK_ROADMAP_INTERACTIVE=0` restores the old shape for an A/B).

## THE FIELD WEDGE IS REPRODUCED WITHOUT A WALKER (2026-08-17)

**`make soak` with scroll driving reproduced the owner's field wedge.** This is
the reproducer five weeks of work did not have -- and it needs no accessibility
client at all.

```
STALL detected 1.1s ... pane=detail:Chat views=none ax=+0/s(total 4) load=7.27/16c
HANG main unresponsive 5.5s ... pane=detail:Chat views=none
                               lastReassign=second[companion] load=7.17/16c
HANG auto-restart after 31s pane=detail:Chat
```

Signature match against the field, item by item:

| | FIELD (2026-08-16) | SOAK + scroll | AX gate |
|---|---|---|---|
| pane | `detail:Chat` | **`detail:Chat`** | `detail:Diff` |
| duration | 5.4-5.5s | **5.5s** | 5.5s |
| `views=` | none | **none** | none |
| AX requests | 17-102 | **4** | ~812 |
| lastReassign | `second[companion]` | **`second[companion]`** | mixed |
| graphs | all zero | **all zero** | -- |

And the auto-captured sample carries the same frame profile as the field one,
with `explicitAlignment` on top in BOTH:

| family | field sample | soak sample |
|---|---|---|
| **explicitAlignment** | **1409** | **902** |
| sizeThatFits | 1007 | 850 |
| StackLayout | 1014 | 549 |
| placeChildren | 266 | 139 |
| LazyLayout | 91 | 156 |
| AppKitPopUpAdaptor | 0 | 0 |
| NSLayoutManager | 0 | 0 |

So the AX client was never necessary -- it was an AMPLIFIER of a class the
harness could not otherwise reach because **the harness never scrolled**.

**Harness note:** the app auto-restarted at 31s, which killed the process
before the soak's own verdict block ran, so `make soak` printed the generic
"early exit 0" message. The Makefile now reads `render_storms.log` on that
path and prints the actual wedge lines, because the misleading message would
have cost the next reader a cycle.

## RE-DERIVING THE REFUTED LEVERS AGAINST THE RIGHT GATE (2026-08-17)

Every refutation in this document was measured against the AX gate. That gate
reproduces `detail:Diff` under ~812 AX requests; the field bug is `detail:Chat`
under ~4. So the refutations are **unsafe** and are being re-derived against
the scroll reproducer. This section accumulates the re-derivations.

### Lever 1: `layoutBudget` / painted content -- REFUTED AGAIN, and this time
### against a gate that reproduces the field phenomenon

The only lever that ever appeared to move anything, contaminated twice before
(leaked processes, then the wrong gate). Method: `scripts/leversweep.sh`, scroll
ON for every arm (it IS the reproducer), lever as the sole variable, interleaved
with rotating lead, LOAD-ABORT + mid-arm-saturation guards active.

**KNOB VALIDATION FIRST** (the seed-sweep lesson, now wired into the harness as
a 20s `shape@` sample so CLEAN arms report it too -- previously `painted=` was
emitted only on a wedge, which left exactly the arms that matter unvalidatable):

| condition | `painted=` | `windowCost=` | arms |
|---|---|---|---|
| control (12000, shipped) | **50-58** | **10576** | 6/6 consistent |
| `COMMANDEM_LAYOUT_BUDGET=1300` | **7-8** | **0** | 6/6 consistent |

A clean ~7x separation in painted rows and windowCost driven to **zero**,
reproduced identically in every single arm. The knob unambiguously moves the
variable.

**Rates, 12 arms, interleaved with rotating lead:**

| condition | wedged |
|---|---|
| control (12000) | **0 / 6** |
| budget 1300 | **1 / 6** |

Not significant, and the one wedge is in the LOW-content arm -- the opposite
direction to the retracted leak-era claim that cutting the budget cut wedges.

**And the wedge reproduced at the LOW end, with the content removed.**
`r1_budget1300` (`painted=7`, `windowCost=0`) wedged
`HANG main unresponsive 5.5s pane=detail:Chat`, and its auto-captured sample
carries the field profile:

```
1031 explicitAlignment   982 sizeThatFits   684 StackLayout
 112 LazyLayout            7 ScrollViewLayout   2 CoreText
```

`explicitAlignment` on top, exactly as in the field sample (1409) and the first
soak reproduction (902). **A wedge that reproduces at full magnitude with
essentially zero painted content cannot be driven by painted content.** This
independently reproduces the campaign's earlier `e1300_r8` observation -- but
that one was an AX-gate arm and therefore did not transfer; this one is the
field phenomenon.

**Verdict: painted content is NOT the driver, re-derived against the correct
gate.** The `layoutBudget` lever is closed for real this time.

### CONTENT IS CLOSED AS A CLASS, not one lever at a time

**Load-bearing for anyone reading later.** The wedge reproduced at
`painted=7 windowCost=0` with the field's exact frame profile. Verify the
content really was gone rather than merely re-labelled: `visibleCount` bounds
the painted window, `settledSplit = displayed.count - liveTailCount` splits
that window into [settled doc | live rows], so at `displayed=7` the settled
doc holds ONE message and the other ~206 of the arm's 213 sit in unrendered
hidden history. The content was removed, not moved.

Therefore **every content-shaped hypothesis is closed together**: painted rows,
transcript size, per-row cost, `liveTailCount`, `layoutBudget`, row merging,
message count. They are one class, and the class is dead. Do not re-open any
member of it without evidence that defeats the `windowCost=0` wedge.

This also weakens the per-row placement item (`LazyVStack` -> `ForEach`,
formerly ranked #3 at "24 levels PER ROW"): with SEVEN rows there is almost no
per-row placement left to do, and it wedged identically. It is demoted to a
cheap leftover rather than a lead.

### What survives the class closure: scroll-adjacent machinery

Any surviving hypothesis must be **content-independent** and **scroll-driven**.
That is a strong filter, and it points at the machinery that runs on a scroll
tick regardless of what is painted. Enumerated from the transcript path:

| # | mechanism | site | fires on |
|---|---|---|---|
| 1 | **`atBottom` sentinel** -- `Color.clear.frame(height: 12).id("chatBottom")` with `.onAppear`/`.onDisappear` driving `setAtBottom` -> `@State atBottom` | ChatTranscriptViews **1295-1298**, setter **1084-1109** | the sentinel entering/leaving the LAZY REALIZED WINDOW, i.e. scrolling |
| 2 | `StreamScrollDriver` `.onChange(of: chat.messages)` (whole-array compare) + `.onChange(of: chat.streaming/.thinking)`; re-created with a new `atBottom` value whenever (1) flips | StreamingTail **45-74**, attached **1358** | transcript body re-eval, which (1) triggers |
| 3 | forced `proxy.scrollTo("chatBottom")` on new content / busy / find-target | ChatTranscriptViews **1327/1334/1353/1381** | content + follow mode |
| 4 | the settled-doc / live-tail seam -- a TextKit height query meeting a stack re-placement | `settledSplit` **1041** | crossing the seam while scrolling |

**(1) is the strongest candidate on the required properties**: it is purely a
function of scroll position, it is completely independent of what the rows
contain, and it carries a documented history of exactly this kind of feedback
(the 0.25s `atBottomDebounce` exists because a sentinel/button visibility loop
once made `atBottom` oscillate, and a 1pt sentinel once silently killed follow
mode). A `@State` write from a lazy-realization callback during scroll is the
shape that produces layout work without body evals.

## THE MECHANISM, CONFIRMED IN THE FIELD BY A HUMAN (2026-08-17)

The owner, unprompted, ran the controlled comparison the harness could not:

> *"the roadmap froze while scrolling it but the chat pane didn't."*

Log: `08:35:00Z STALL -> 08:35:05Z HANG 5.5s pane=detail:Roadmap`, ax total 87
(peak15s 8), `ourTotal=0ms`. **Both panes were pure SwiftUI on that build**
(`COMMANDEM_APPKIT_CHAT` is default OFF and the process predates the spike), so
the variable is NOT AppKit-vs-SwiftUI. It is **what sits in the scrolled
region**:

| pane | scrolled region | scrolled |
|---|---|---|
| Chat | one TextKit `TranscriptDoc` + ~6 SwiftUI tail rows | **survived** |
| Roadmap | `doneDocText` for 130 done phases, but **50 interactive SwiftUI rows** (18 now + 26 next + 6 later), each with header, status control, note, task checklist | **wedged 5.5s** |

This is the probe result reproduced by hand, with no harness confound, and it
explains the historical pane distribution: Chat's 390 wedges predate the
settled transcript becoming a document; Roadmap's 231 never had its rows
converted.

### ROADMAP rows vs document: 43.7x, matched scroll

`RoadmapDocProbeTests`, same method as stage 1 -- fixed steps x fixed delta,
direction flipping at the ends, so both arms receive identical scroll work.

| arm | scrolled | layout-total median | reps |
|---|---|---|---|
| **50 interactive rows** (reproducing `phaseRow`'s architecture) | 4800px | **66401us** | 62886-75122 |
| **50 phases as ONE doc** + one live row for the edited phase | 4800px | **1518us** | 1399-1836 |

Knob validated first: scroll-distance match **1.00**. **43.7x cheaper, 98%
reduction**, no distributional overlap.

Note the cross-check against stage 1: the roadmap's 50-row region costs
**66401us** against the chat's row-light region at **15328us** -- 4.3x more
expensive, which is exactly the ordering the owner observed by hand.

**A probe bug found and fixed before reporting:** the ratio line printed
`0.1x` because `rm`/`dm` are `TimeInterval`s in SECONDS, so `max(1, dm)`
clamped the denominator to 1.0. Compared in microseconds it is 43.7x. Recorded
because an unnoticed formatting bug in a probe is how a campaign quotes a wrong
number for weeks.

### Affordance consequence, per row type

The change follows `doneDocText`'s existing precedent and `editDone`'s existing
interaction: phases render as document lines; the phase being edited stays a
live SwiftUI row.

| as a DOCUMENT LINE | as the ONE LIVE ROW |
|---|---|
| number, title, note, task states visible (`☑`/`☐`) | everything, unchanged |
| **lost:** inline title editing, status control, task-checkbox toggling, per-row action buttons |

**The honest cost:** toggling a task checkbox on a non-selected phase becomes
**two interactions instead of one** (select the phase, then toggle). That is
the most frequent roadmap interaction, so it is the real price, and it should
be the owner's call rather than assumed acceptable. Everything else is either
preserved on the live row or was already read-only.

**Nothing is built yet** -- this is the measurement that says the change is
worth designing, at 43.7x with the precedent already in-file.

## THE APPKIT CHAT-PANE SPIKE (owner decision 2026-08-17)

Staged deliberately, because this campaign has killed four large ideas that
looked sound and a half-finished pane is worse than the current one.

**Why chat, why AppKit.** Field wedge distribution by pane: **Chat 390 /
Roadmap 231 / Diff 224 / Files 8.** Files is the ONE pane whose scrollable
CONTENT is a real AppKit text editor, and it is ~50x quieter than the rest even
allowing for lower usage. Chat is both the most-wedged and the most-used
surface, and its settled transcript is ALREADY TextKit (`TranscriptDoc`), so
the content half largely exists.

### Stage 1: the decisive measurement

`AppKitTranscriptView` (`COMMANDEM_APPKIT_CHAT=1`, default OFF) replaces the
whole scrolled region -- `ScrollView` > `LazyVStack` > `ForEach` > rows -- with
ONE `NSScrollView` hosting ONE `NSTextView` carrying both the settled doc and
the live tail. Header and composer stay SwiftUI.

The property that makes it decisive: **SwiftUI proposes ONE size to the
representable and never sees the content.** No ScrollView, no LazyVStack, no
ForEach, no per-row placement, and therefore no alignment-guide resolution
inside the scrolled region. It deliberately implements **no `sizeThatFits`** --
that answer is exactly the upward size propagation the pane's greedy frame
exists to stop, so returning a content height would re-create the thing under
test.

**This re-tests an UNSAFE refutation.** "Convert the live tail to TextKit" was
measured and refuted earlier in this campaign -- but against the AX gate, which
reproduces `detail:Diff` under ~812 accessibility requests, not the field bug
(`detail:Chat` under ~4). That refutation does not transfer.

**KNOB VALIDATED before any outcome** (eval census, 45s armed run):

| view | AppKit ON |
|---|---|
| `AppKitTranscript` | **x36** -- the path mounted |
| `ChatMessageRow` | **absent** |
| `TranscriptDoc` | **absent** |

The SwiftUI rows and the SwiftUI-hosted doc are gone, not merely flagged.

**A CONFOUND, disclosed rather than buried:** the armed arm scrolled
**10,011px** against ~110,000px in the SwiftUI arms. The scroll driver targets
the largest `NSScrollView` and the AppKit document is shorter, so the armed
condition receives LESS scrolling -- which biases toward fewer wedges. Any
"AppKit is clean" result must be read against that, and matching the scroll
distance is required before the comparison is trustworthy.

### STAGE 1 RESULT: 229x cheaper, and it is the campaign's first positive result

Measured as a PROBE rather than at the gate, per the method proved on the
header and the seam: at ~8% reproduction an 8-arm A/B is noise, while a
microsecond delta from seconds of compute answers the same question with far
more power and needs no gate at all.

**Matched by construction:** both arms host the SAME 60 messages and receive
the SAME scroll distance in the SAME step pattern. The only difference is the
container architecture.

| arm | scrolled | layout-total median | reps |
|---|---|---|---|
| SwiftUI (`ScrollView` + `LazyVStack` + `TranscriptDocView` + 6 tail rows) | 4560px | **15328us** | 14509-15580 |
| AppKit (`NSScrollView` + one `NSTextView`) | 4800px | **67us** | 63-90 |

**Scroll-distance match ratio 1.05** (the confounded gate A/B was 0.09 -- this
is the harness fix working). Knob validated on both arms before any timing was
read: each scrolled its intended distance and hosts the expected view kind.

**229x cheaper, with NO distributional overlap**: the SwiftUI arm's MINIMUM
(14509us) is 161x the AppKit arm's MAXIMUM (90us). Every prior lever in this
campaign moved single-digit percentages or nothing; this is three orders of
magnitude, and it is the first time anything has moved in the right direction.

**What this does and does not establish, stated precisely:**

- It DOES establish that the scrolled region's SwiftUI layout is essentially
  the entire per-scroll layout cost, and that removing it removes essentially
  all of that cost. That is exactly the stage-1 question.
- It does NOT prove the WEDGE disappears. This measures mean layout time per
  scroll pass; a wedge is a tail event. A 229x mean reduction is strong
  evidence the tail moves with it, but the gate has not yet been run at a
  reproduction rate high enough to confirm it.
- The SwiftUI arm is a faithful reduction of the shipped composition (settled
  TextKit doc + 6 live tail rows in a lazy stack), not the full `ChatPaneView`.
  The architecture is the variable under test and it is reproduced; the
  surrounding pane is not.

**Per the standing method, this is now the FIRST candidate ever to earn rate
arms** -- the probe moved, and by a margin nothing else has approached. Those
arms still need the gate calibrated to a usable reproduction rate first (see
below); at ~8% they cannot confirm what the probe already shows.

### Gate calibration (item 2): NOT DONE -- and it is the remaining blocker

Raising the reproducer from ~8% toward 40-60% is prerequisite to any rate
confirmation, and it is not started. The knobs to sweep are longer arms, higher
scroll velocity/amplitude, more concurrent streams, heavier composition, more
panes mounted, faster rotation. The precedent for deliberately running ABOVE
field scale is recorded in this project (the diff-shape stress sizing, run at
~3.7x field and said so): a gate calibrated to exactly field conditions sits on
its own threshold and is flaky by construction.

If no setting raises the rate materially, that is itself a finding, because it
bounds what any rate-based A/B in this campaign can ever conclude -- and it
would leave the 229x probe as the strongest available evidence for stage 1.

### Affordance ledger -- what each becomes (enumerated BEFORE writing the pane)

Affordances are the real cost of this rewrite, so they are listed with their
disposition rather than discovered later. Link runs are a proven pattern here
(`DiffDoc`'s Stage/Discard), so per-message actions are reachable in stage 2.

| affordance | today | stage 1 | stage 2 path |
|---|---|---|---|
| **Approval cards** | `model.pendingApprovals` -> `ApprovalsInbox` | **UNAFFECTED** | none needed |
| Selection + copy | SwiftUI text selection | **GAIN** -- native NSTextView, spans messages | -- |
| Copy answer / Reply | row action bar | lost | link runs |
| Context menu Copy/Reply | `.contextMenu` per row | lost | NSTextView menu |
| **Edit & rewind to here** | user row menu | lost | link run (**highest value**) |
| Resend / Copy to composer | user row menu | lost | link run |
| Retry / Regenerate | assistant row menu | lost | link run |
| Show full / Show less | `toolExpanded` per row | lost | fold must move into `TranscriptDoc` |
| Find-in-chat | `findScrollTarget` + `ScrollViewReader` | lost | NSTextView native find |
| Show-earlier banner | LazyVStack banner | lost | doc header run or SwiftUI strip |
| fold-by-cost (`layoutBudget`) | `visibleCount` | **PRESERVED** -- applied to `displayed` before build | -- |
| `historicalTextCap` | `TranscriptDoc` | **PRESERVED** -- same build path | -- |
| New marker | `TranscriptDoc.build` | **PRESERVED** | -- |
| `contentFoldThreshold` (6KB) | `ChatMessageRow` | **lost** -- `TranscriptDoc.fragment` does not fold | must port; a giant tool dump would typeset in full |

**The approval-card claim was VERIFIED, not assumed**: `ChatTranscriptViews.swift`
contains zero references to `pendingApprovals` or `ApprovalsInbox`, so approvals
render outside the rewritten region and cannot regress.

**The one that would bite if unported is `contentFoldThreshold`.** It exists for
layout, not memory (the 2026-07-25 lesson: a read cap is not a render cap), and
the doc builder has no equivalent. Stage 2 must port it before this ships.

## CAMPAIGN CLOSE (2026-08-17): the view-level surface is exhausted

This is the section to read if you are picking this up cold, or in six months.

### What is KNOWN (measured, reproducible)

- **The trigger is SCROLLING.** Not typing, not streaming, not project
  switching, not pane mounting -- all of which the harness exercised for five
  weeks while the owner kept freezing.
- **A one-command reproducer exists and needs no accessibility client:**
  `make soak SOAKSECOND=roadmap`. Rate ~8% of 75s runs (1 in 12 arms).
- **The profile is stable across field and harness:** `pane=detail:Chat`,
  5.4-5.5s, `views=none`, all per-graph layout counters zero, 4-102 AX
  requests, machine idle (0.20/core in the field).
- **The recursion is 164 levels**, dominated by `explicitAlignment` (1409
  occurrences vs `StackLayout` 1014), ending in ~38 consecutive levels of
  alignment-guide resolution. Resolving one guide on a stack child runs that
  stack's whole `placeChildren`, which re-queries its children's guides.
- **No app code runs during the wedge** -- zero body evals, our frames absent
  apart from `main()`. SwiftUI lays out the tree as DECLARED.
- **Text/glyph layout is not involved**: `NSLayoutManager` 0, `CoreText` 1-3.

### What is REFUTED, and on what basis

| hypothesis | verdict | basis |
|---|---|---|
| Content volume (budget / rows / tail / size / row cost) | **dead as a CLASS** | wedges at `painted=7 windowCost=0`, full magnitude, same profile |
| Accessibility client required | **refuted** | reproduces at 4 AX requests, no client blocked |
| Row element merging (`.combine`) | refuted | 3/3 vs 3/3 |
| Element count | refuted by aiming | window is 208 elements; 668 are the menu bar |
| Layout shape (simple vs full) | refuted | simple wedged 3/3 |
| Churn rate (50 -> 4/s) | refuted | 3/3 vs 3/3 |
| Wrapper depth (LazyVStack -> VStack) | refuted | 3/3 vs 3/3, reverted |
| Second pane | refuted | wedges 2/4 with no second pane |
| Remount -> render transaction | refuted | 166ms vs 1ms baseline, 0 of 139 reached 1s |
| AX exposure (`children: .ignore`) | unreachable | moved the tree 0.8% |
| AppKit container (`NSScrollView`) | refuted | 6/7 vs 6/8, p=0.88 |
| Stack alignment match / level collapse | **worse** | +5.9% / +5.4%, two runs |
| `Label` in `Button` (leaf depth) | **real but small** | -18% at real scale; shipped |
| (1) atBottom / follow mode | **cleared** | ~1 state write/s vs 1894 scroll events |
| (2) geometry / preference plumbing | **absent** | zero in the scroll subtree |
| (5) content-size propagation | refuted, fix already shipped | 4.6-6.7% of samples; greedy frame in place since 2026-08-09 |
| (4) doc/tail seam crossing | **refuted** | crossing 3627us vs not-crossing 9537us -- cheaper to cross |
| (3) forced `scrollTo` | not probed | fails the entry requirement (content-triggered, not scroll-triggered) |

### What SHIPPED, and what it does for a user

- **Auto-restart at 31s with saturation deferral** -- a wedged app recovers
  itself; a merely-starved app (load > 0.6/core) gets a 4x elevated bar so it
  does not lose session state to a restart that cannot help.
- **STALL / HANG / STORM / warn telemetry with auto-sampling** -- a wedge
  records its own symbolicated stack, plus pane label, per-graph layout
  counters, AX request mix, reassign history, and now atBottom churn. A freeze
  at 2am is readable in the morning.
- **`commandem pressure` accessibility-client diagnostic** -- names apps that
  CAN read the UI (capability, never activity).
- **`COMMANDEM_SIMPLE_LAYOUT` escape** -- honestly labelled: it is NOT relief,
  it wedges as readily in a different pane.
- **The scroll reproducer itself** (`make soak`), which is now the gate any
  future UI-perf change is measured against.

### What remains UNEXPLAINED

Why an alignment-guide query triggers a full recursive placement pass, and
what composition avoids it. Every view-level change we can make either does
nothing or makes it worse. That question is written up for Apple in
`apple-feedback-swiftui-layout-wedge` (internal, not in this repo), ready to file.

**No recommendation is offered here.** The evidence is above; the next move --
filing, an AppKit rewrite of the pane, a different UI shape, or something else
entirely -- is a product decision for the owner to make with these facts in
front of them.

### Suspect (4) -- the doc/tail seam: REFUTED (crossing is CHEAPER)

The last qualifying suspect. `SeamCrossingProbeTests` hosts the shipped split
(one tall TextKit-backed document followed by live SwiftUI tail rows) and runs
three arms over the SAME tree, differing only in WHERE they scroll.

| arm | knob validation | layout-total median |
|---|---|---|
| **A crosses the seam** | VALID -- visited y=[1410, 8509], seam=8211 | **3627us** |
| **B stays inside the doc** | VALID -- visited y=[0, 8131], never reaches seam | **9537us** |
| C stays inside the tail | **INVALID** -- range collapsed onto A's | 1862us, **discarded** |

**Crossing the seam is 2.6x CHEAPER than not crossing it.** If the crossing
carried a penalty, arm A would exceed both others; it is instead the cheaper of
the two valid arms. No crossing cost exists to fix.

Two honest caveats. C's knob FAILED -- the viewport (400pt) is taller than the
tail region (~298pt), so "stay inside the tail" is geometrically unreachable
and its timing is discarded rather than reported (the validation step doing its
job; two earlier sweeps in this campaign died for want of exactly this check).
And the document stand-in is a single tall `Text`, not the real `TranscriptDoc`,
so arm B's absolute cost is not a statement about the shipped doc -- only the
A-vs-B ordering is load-bearing, and it is what answers the question.

### Suspect (5) -- content-size propagation: THE FIX IS ALREADY SHIPPED

A late hypothesis, and a good one: scroll -> `LazyVStack` realizes rows -> the
scroll view's CONTENT SIZE changes -> the parent VStack re-places its children
-> the header's alignment guides re-resolve -> the deep `explicitAlignment`
recursion. It meets every entry requirement (content-independent,
scroll-triggered, no body evals, our code absent) and it would explain the one
contradiction still open: the recursion maps to the pane HEADER, yet every
header edit measured worse or flat -- the header being where cost MANIFESTS,
not what CAUSES it.

**It was already diagnosed and fixed on 2026-08-09, and the code says so.**
`CommandemChatPane.swift:464` carries `.frame(maxWidth: .infinity, maxHeight:
.infinity)` on the transcript, with a comment naming this exact mechanism:

> GREEDY frame: storm-class-2 discipline applied to the pane stack. Without
> it, every composer height invalidation (each keystroke re-measures
> ComposerField) made the pane VStack's prioritize consult the transcript
> **ScrollView's IDEAL length**, which re-measures LazyVStack rows through
> their full padding depth -- the 2026-08-09 stall-detail:Chat capture's
> **ScrollViewLayoutComputer chain (110 samples under RootGeometry)**. A
> greedy flex frame answers the stack's definite proposal directly and never
> consults the content; the transcript re-lays-out only when its bounds truly
> change.

That IS the decoupling suspect (5) proposes -- give the scroll view a definite
frame so content size cannot propagate upward -- and it shipped eight days ago.

**Is it working? Measured, inclusive sample counts (not occurrence counts,
which would understate a hot branch):**

| wedge sample | `ScrollViewUtilities.sizeThatFits` | share of 1090 |
|---|---|---|
| 2026-08-16 23:35:29Z | **50** | **4.6%** |
| 2026-08-16 23:21:33Z | **73** | **6.7%** |

Against `explicitAlignment` at 1409 occurrences and a 38-level recursion tail.
`RootGeometry` appears 1-3 times per sample.

**VERDICT: refuted as the DRIVER, and its lever is already pulled.** The
scroll-view sizing chain is genuinely present at ~5-7% of the wedge -- so the
hypothesis is directionally right that the path exists -- but it cannot produce
a 5.5s wedge at that share, the decoupling fix it recommends is already in the
code, and the dominant cost sits in the alignment recursion around it rather
than in the size propagation itself.

Stated fairly: this is the closest any remaining hypothesis has come, and 5-7%
is not zero. What it is not is the driver, and there is no untried fix here.

### Suspects (1) and (2): BOTH CLEARED (2026-08-17)

**(1) atBottom sentinel -- CLEARED BY FREQUENCY.** The layout probe below
measured the `@State` write at +8.7% but engaged the sentinel only 4 times, so
the percentage was uninterpretable. `RenderWatch.FollowChurn` (shipped) counts
the real thing. One 75s scroll soak at the owner's composition:

```
follow churn over 75s: app:44 dis:44 set:59 deb:14
```

- **88 realization events / 75s = ~1.2 per second**
- **73 setAtBottom calls / 75s = ~1 per second**, against **1894 scroll events**
  -- i.e. **0.04 writes per scroll tick**, not hundreds.
- The debounce is working, not masking: 14 debounced vs 59 accepted is a normal
  ratio, NOT the runaway oscillation the 0.25s guard was added for. Sub-mechanism
  (c) is clear too.

At ~1 write/second an +8.7% layout-pass cost cannot produce a 5.5s wedge. **The
decision rule was set in advance** ("hundreds/s = serious mechanism; ~4 = cleared")
and the number came back at the cleared end. The counter STAYS SHIPPED, so any
future field wedge reports its own atBottom churn on the wedge line -- one more
self-describing dimension at the cost of one increment.

**(2) geometry / preference plumbing -- REFUTED BY ABSENCE.** There is nothing
to probe: the transcript scroll subtree contains **zero** `GeometryReader`,
`PreferenceKey`, `.preference()`, `onPreferenceChange`, `anchorPreference`,
`.coordinateSpace`, or `scrollPosition` bindings. The only two matches in
`ChatTranscriptViews.swift` (684, 687) are COMMENTS describing a historical
GeometryReader wedge in a different pane. 15 `GeometryReader`s exist app-wide,
none in this path -- consistent with the field samples, where
`GeometryReaderLayout` appears **twice in 1090 frames**.

So the mechanism that would have produced the observed profile most neatly
(a preference propagating up the tree per scroll tick) **is not present in the
code**. Recorded as a refutation by enumeration rather than measurement: you
cannot disable what does not exist, and a probe here would have measured noise.

**Our own instruments audited, as required.** `LayoutBeaconProbe` is an
`NSViewRepresentable` platform leaf that ticks from its NSView's
`sizeThatFits` -- it is NOT a GeometryReader and propagates no preference, so
it adds a zero-size leaf rather than a measurement pass up the tree. It
participates in layout (it must, to observe it) but carries none of the
fan-out cost this suspect was about.

**Remaining, in order: (4) the settled-doc / live-tail seam, (3) forced
`scrollTo`.** Both are now the last unexamined scroll-adjacent items.

### Suspect (1) layout-cost probe: not material, and the probe could not resolve it alone

`FollowModeProbeTests` hosts a transcript-shaped scroll container
(`ScrollView` > `LazyVStack` > rows + bottom sentinel + the atBottom-driven
jump button, i.e. both halves of the documented oscillation loop) and drives a
real programmatic clip-view scroll -- the same drive the reproducer uses, since
SwiftUI's `ScrollView` refuses synthesized wheel events -- timing the layout
each step. Three modes separate the sub-mechanisms whose fixes differ:

| mode | layout-total median | reps | appearCalls | stateWrites |
|---|---|---|---|---|
| **A** follow ON (sentinel + `@State` write) | **23817us** | 22142-31071 | 4 | 4 |
| **B** sentinel present, NO write | 21902us | 21225-24042 | 4 | 0 |
| **C** no sentinel at all | 21540us | 20353-22854 | 0 | 0 |

Nominal deltas: the `@State` write (a) **+8.7%**, the sentinel's mere
participation in the lazy realized window (b) **+1.7%**, total **+10.6%**.

**VERDICT: not material, and reported as a weak result rather than a finding,
for two reasons stated before the number is quoted anywhere.**

1. **The knob barely engaged.** `appearCalls = 4` across 80 scroll steps x 5
   reps. `layoutSubtreeIfNeeded` does not run the full appearance cycle, so the
   sentinel crossed the realization boundary four times rather than the
   hundreds a real scroll produces. The probe therefore measures a mechanism
   that fired ~4 times, which is not the mechanism as it runs in the field.
2. **The distributions overlap.** Mode A's median is carried by two outliers
   (27223, 31071); its two lowest reps (22142, 22236) sit inside mode B's
   range. A 10% median gap with that spread and n=5 is not separation.

So suspect (1) is **neither convicted nor cleared** -- the honest state is that
this instrument cannot resolve it, because the thing that makes the sentinel
interesting (high-frequency realization churn during real scrolling) is exactly
what a layout-pass probe fails to reproduce. Resolving it needs either a
render-loop-driven harness or an in-app counter of `setAtBottom` invocations
during a scroll soak, to establish whether the field churn rate is 4-per-pass
or 400.

**It is NOT escalated to rate arms.** At the gate's ~8% base rate, a candidate
this weak would consume tens of arms to produce a null nobody could interpret.
Per the standing method, arms are spent only on something a probe already shows
moving materially, and this does not.

Remaining unprobed, in order: (2) geometry/preference plumbing, (4) the
doc/tail seam, (3) forced `scrollTo`.

### A power caveat that governs every rate-based lever test from here

The reproducer fires **stochastically and not often**: 1 wedge in 12 arms
(~8%), even though the very first `make soak` run reproduced on its first
attempt. A gate with an ~8% base rate cannot separate two conditions at n=6 --
at that rate a 6-arm condition shows ZERO wedges more than 60% of the time even
if nothing changed, so "0/6 vs 0/6" is the expected result of a null test and
carries almost no information. Distinguishing 15% from 5% needs tens of arms
per condition.

Stated plainly so the next reader does not over-read a flat table: **for the
remaining levers, an equal-rate result at small n is NOT evidence of no
effect.** The stronger instrument for those is the direct layout-cost probe
(`HeaderAlignmentProbeTests` pattern -- microsecond re-proposal timings with
tight reps), with the wedge rate reserved for confirming a candidate that the
probe already shows moving. The one lever that did NOT need this caution is
`layoutBudget`, because its refutation rests on a wedge reproducing at
`windowCost=0` -- a mechanism-level fact, not a rate comparison.

## THE RANKED EDIT LIST, MEASURED -- and mostly REFUTED (2026-08-17)

The forensics produced a ranked list of structural edits. Measured against a
purpose-built probe (`HeaderAlignmentProbeTests`, interleaved variants, 5 reps,
15 width re-proposals each), **most of it does not survive.**

`COMMANDEM_LAYOUT_BUDGET`-style content levers were already refuted; these are the
STRUCTURAL ones, and the result is the same shape:

| variant | relayout median | vs shipped |
|---|---|---|
| **V0 shipped `.leading` > `.center`** | **14363us / 14730us** | baseline (fastest) |
| V1 matched `.leading` > `.leading` | 15206us / 15590us | **+5.9% / +5.8% WORSE** |
| V2 collapsed (one VStack) | 15137us / 15475us | **+5.4% / +5.1% WORSE** |
| V3 matched `.center` > `.center` | 14423us / 15168us | +0.4% / +3.0% |

Two independent runs, tight reps. **The cross-axis-mismatch hypothesis is
wrong**: matching the alignment or collapsing a level makes it WORSE. Ranked
items #1, #4 and #5 are refuted and were NOT shipped.

Precondition verified before measuring (per this campaign's rule): the header
`HStack` carries a `Spacer()` and `ProjectDetailView`'s children carry
Spacers, so every child fills the width and these alignments are visually
no-ops. The hypothesis was testable; it simply failed.

**What DID survive: the `Label`-in-`Button` leaf edit.**

| buttons | `Label` | explicit `HStack` | delta |
|---|---|---|---|
| **1 (the real header)** | 5822us | 4769us | **-18%** |
| 6 (probe's exaggeration) | 21253us | 14465us | -32% |

Reported at BOTH scales on purpose: the shipped header carries ONE such button,
so 6 overstates the benefit sixfold. The honest number is **18%**.

**"Visually identical by construction" was a claim, and it was FALSE.** Measured
fitting sizes at `.caption`: `Label` = 26.0x14.0, `HStack(spacing: 3)` =
21.0x14.0 -- **5pt narrower**, a real change to visible chrome. A spacing sweep
put 8 at exactly 26.0x14.0, so the shipped spacing is 8 and the equality is now
pinned by an assertion rather than asserted in prose.

Note the snapshot harness could NOT have caught this: the button is gated
`if chat.filesTouchedCount > 0` and the fixture has 0, so it never renders.
Snapshots were rendered and read (65 views); the header is correct, but this
particular control is outside their reach -- stated rather than implied.

## LAYOUT-RECURSION FORENSICS: the recursion mapped to source (2026-08-16)

Nobody had walked the wedge stack BACKWARDS onto our declared view tree. This
is that map, built from the field samples in
`~/Library/Application Support/commandem/hang_samples/` (read-only), 1090
main-thread samples in the newest.

**The premise that makes it necessary:** our own code contributes ~0 samples and
`views=none`. SwiftUI lays out the tree we DECLARE without calling us, so no
function can be optimized -- only the declared nesting can change.

### Frame-family census (occurrences, newest sample, my own parse)

```
1409 explicitAlignment      <- THE LARGEST, and never before examined
1014 StackLayout            1007 sizeThatFits        369 UnaryLayoutEngine
 266 placeChildren           91 LazyLayout            87 HStackLayout
  64 _FlexFrameLayout        55 _PaddingLayout        52 LayoutComputer
  27 LazyLayoutViewCache     22 _FrameLayout          12 TextLayout
  10 ZStackLayout             9 ScrollViewLayout       5 VStackLayout
   2 GeometryReaderLayout     1 AttributeGraph
```

### The recursion, in order, 164 levels deep

```
d35-64   ~5 NESTED StackLayout round-trips, each:
           placeChildren -> placeChildren1 -> sizeChildrenGenerally... ->
           resize/prioritize -> LayoutEngineBox.sizeThatFits ->
           ViewLayoutEngine.sizeThatFits -> (next nested StackLayout)
d65-70   UnaryLayoutEngine -> _FlexFrameLayout.sizeThatFits
d71-75   ScrollViewLayoutComputer.Engine.sizeThatFits -> ViewSizeCache.get ->
         ScrollViewUtilities.sizeThatFits      (the ScrollView asking for ideal size)
d77-82   _PaddingLayout.sizeThatFits
d83-93   LazyLayoutComputer -> LazyStack.sizeThatFits -> measureEstimates
d94-115  _LazyLayout_Subviews.apply -> ForEachList.applyNodes ->
         ForEachState.forEachItem -> DynamicViewList/BaseViewList.applyNodes
d116-124 LazyHVStack.lengthAndSpacing -> StackLayout.sizeChildrenIdeally
d125-163 ~38 LEVELS OF PURE explicitAlignment RECURSION
```

### The mechanism, read straight off the frames

```
StackLayout.resize
 -> ViewDimensions.subscript.getter            "give me your alignment guide"
 -> LayoutEngineBox/UnaryLayoutEngine/LayoutProxy.explicitAlignment  (x1 per
                                                intervening .padding/.frame)
 -> protocol witness ... in conformance _HStackLayout
 -> StackLayout.explicitAlignment
 -> StackLayout.UnmanagedImplementation.placeChildren(in:)   <- FULL PLACEMENT PASS
```

**Resolving ONE alignment guide on a stack child runs that stack's ENTIRE
`placeChildren`** -- and inside that pass `resize` queries its own children's
guides again. That is the 38-level tail. Nesting depth of `_HStackLayout`
explicitAlignment witnesses along one path: **L1=381, L2=172, L3=38, L4=9,
L5=3, L6=1 samples.**

There is **no `.alignmentGuide(...)` and no `.firstTextBaseline` anywhere in the
chat path** (all 89 files grepped). This is plain DEFAULT center-guide
resolution on `VStack(spacing: 0)`.

### Ranked map: what contributes the levels

| # | chain | file:line | levels | multiplied? |
|---|---|---|---|---|
| 1 | `VStack(spacing:0)` -> `.padding(Space.sm)` -> header `HStack` -> explicitAlignment -> placeChildren | CommandemChatPane.swift **212 -> 297 -> 218** | 18 | **x3 per pass** |
| 2 | header HStack -> 2 unary -> nested HStack (a `Label` in a `Button`) | CommandemChatPane.swift ~**262-272** | 20 | x3 per pass, xN buttons |
| 3 | `LazyVStack` -> `ForEach` -> row placement | ChatTranscriptViews.swift **1167 -> 1239** | 9 + 15 | **per row** |
| 4 | `.background(_, in:)` over `.padding` over HStack | ~6 candidate sites | ~12 | once per layer |
| 5 | Stack#2 -> Stack#3: two ADJACENT same-axis VStacks with nothing between | CommandemWindow.swift **3161** + CommandemChatPane.swift **212** | 9 | gates 1, 2 |
| 6 | greedy `.frame` -> ScrollView -> `.padding` -> LazyVStack (sizing) | CommandemChatPane.swift **442**, ChatTranscriptViews.swift **1166/1304/1167** | 23 | once per pane |

Host root to a transcript row is **~115 levels**; the transcript's own chain is
only 26 of them, while **38+ consecutive levels are pure `explicitAlignment`
recursion in the pane HEADER path**.

### The finding that reframes five weeks of content levers

**The transcript ScrollView is consulted ONCE** -- `ScrollViewUtilities.sizeThatFits`
appears exactly once in the whole 1090-sample file, and `GeometryReaderLayout`
twice (so `DraggableSplit`'s GeometryReader is NOT in this path). Meanwhile
`ChatPaneView`'s VStack descends into its header **three times per pass** (two
`prioritize` rounds + one place), and each descent runs the header HStack's full
`placeChildren`, which runs the nested HStack's full `placeChildren` again.

Alignment-guide resolution is roughly **2.7x** the entire transcript
ScrollView/LazyVStack/ForEach chain. **That is why every content lever failed:
content was never the dominant cost.** `layoutBudget`, tail-row count, row
merging, and wrapper flattening all aimed at rows; the recursion is in the pane
header's nested stacks.

### A number this session RETRACTED before it could be acted on

A sub-analysis reported `.tint(hostAccent)` (CommandemWindow.swift 950/999/1005)
at **203 samples / 18.6%** via
`NSAppearance appearanceByApplyingTintColor:` -> `CUIRendererCopyProperties`,
and proposed removing it as the single highest-value edit.

**Independent re-count across three field samples does not reproduce it:**

| sample | `adoptEnvironment` branch | `appearanceByApplyingTintColor` lines |
|---|---|---|
| 23-35-29Z | ~50 / 1090 (**4.6%**) | 7 |
| 23-33-04Z | ~70 / 1090 (**6%**) | 6 |
| 23-21-33Z | -- | **0 (absent entirely)** |

So the tint path is REAL but secondary, inconsistent across wedges, and roughly
a quarter of the claimed magnitude. It is recorded as a minor candidate, **not**
shipped and not ranked first. The alignment finding above was independently
counted and stands. Recorded because acting on the 18.6% figure would have been
exactly the confident-wrong-number failure this campaign keeps paying for.

## CAMPAIGN STATE (2026-08-15) -- read this section first

Five weeks, ~90 measured arms. This is where it actually stands.

### 1. What is established

**An attached accessibility client is the DOMINANT AMPLIFIER, not a
prerequisite.** Clean 18-arm re-test, interleaved with rotating order:

| condition | wedged |
|---|---|
| walker attached | **5 / 6** |
| no walker | **1 / 6** |

Fisher one-sided **p = 0.04**. It is the largest effect anything in this
campaign has moved. It is NOT a prerequisite: the no-walker condition still
wedges (1/6 here, 7/24 in an earlier ungated run), and no arm has ever been
genuinely AX-free -- other granted clients are always running on this machine.

**The measured cost of a client.** ~1109 elements, **280-450ms per full
traversal**, serviced on OUR main thread, repeated by any continuous poller.
Under a wedge the same traversal blocks **9-100 seconds** (observed 9021ms p90,
25769ms, 57558ms, 100260ms) -- because AX reads are serviced on the very main
thread that is stuck. Corollary worth keeping: a client reporting `elements=1`
mid-wedge has not failed, it is still waiting.

### 2. Every view-level lever, refuted or unreachable

| lever | verdict |
|---|---|
| Element **merging** (`.combine` on rows) | refuted, 3/3 vs 3/3 |
| Element **count** | refuted by aiming -- the window is 208 elements; 668 are the MENU BAR |
| Layout **shape** (simple vs full pane) | refuted -- simple wedged 3/3 at the LOWEST loads |
| **Churn** (stream rate 50 -> 4/s) | refuted, 3/3 vs 3/3 |
| **Wrapper depth** (LazyVStack -> VStack) | refuted, 3/3 vs 3/3, reverted |
| **Tail-row count** (6 -> 1 -> 0) | refuted -- tail=0 still wedged |
| **Painted content** (`layoutBudget`, 29x dose verified) | refuted -- 6/8 / 4/8 / 4/8 / 3/8, p=0.16 |
| **The second pane** (removed entirely) | refuted -- wedges 2/4 with NO second pane |
| **Remount -> render transaction** | refuted -- remount costs a real 166ms vs 1ms baseline, but 0 of 139 reached 1s and wedged arms match clean ones |
| **AX exposure** (`children: .ignore` on hot panes) | **UNREACHABLE** -- see below |

**Why AX exposure is unreachable rather than refuted.** Opting the transcript,
diff and roadmap contents out of the tree moved the exposed element count
1011 -> 1003 (**0.8%**), with `AXCell` 45 -> 45 and `AXRow` 45 -> 45 unchanged.
Our hot pane contents are **already effectively unexposed**; 668 of ~1011
elements are the menu bar and the rest is sidebar rows and chrome. There is
nothing to remove, so "reduce what must be resolved by reducing what we expose"
cannot be tested at the view level, let alone fixed there. The code was deleted
rather than shipped: it would have cost per-row VoiceOver navigation in three
panes for a 0.8% reduction and no measured benefit.

### 3. The remaining honest options

- **Framework-level: file it with Apple, with the reproducer attached.**
  `make soak-ax` is a self-contained reproduction: bundled launch through
  LaunchServices + a minimal AX client (`scripts/axwalk.swift`) walking the
  hierarchy on a loop. The auto-captured samples name the recursion
  (`StackLayout.placeChildren` / `sizeThatFits` / `explicitAlignment`, with
  ~0 accessibility CALL frames -- AX-enabled mode changes HOW SwiftUI lays out,
  it does not add tree-walking to our thread). A future maintainer or an Apple
  engineer can run one command and observe it.
- **Product-level: mitigations already shipped, and they are the reason the app
  is usable today.** The 31s auto-restart (with saturation deferral so a
  starved-not-stuck app keeps its session), STALL/HANG/STORM telemetry with
  auto-sampling, the `COMMANDEM_SIMPLE_LAYOUT` escape (honestly labelled: it is
  NOT relief -- it wedges as readily, just in a different pane), and now the
  accessibility-client diagnostic below.
- **What is NOT on the list:** another view-level edit. Ten have been measured;
  the next one needs a mechanism this campaign has not already refuted.

### 4. The diagnostic that should have existed on day one

`commandem pressure` now enumerates which apps hold
`kTCCServiceAccessibility` and cross-references them against running processes,
and repeated wedges name them in the durable log and the notification. The
whole five-week search was a search for a cause inside our code while the
measured amplifier was an ambient property of the machine. **One line naming
the running accessibility clients would have redirected the investigation on
day one.** Details in "The accessibility-client diagnostic" below.

## What NOT to conclude

- Not "accessibility is unsupported". The app is usable; it wedges.
- Not "SwiftUI is broken". This is a specific composition at a specific
  content scale under a mode that is rarely exercised in testing.
- Not a rewrite mandate. The threshold curve is decision input, not a
  decision.

## The accessibility-client diagnostic (shipped 2026-08-15)

The campaign's practical output. `internal/sysmon.ScanAXClients`.

**What it does.** Reads `kTCCServiceAccessibility` grants from
`/Library/Application Support/com.apple.TCC/TCC.db` (`auth_value = 2`),
cross-references them against running processes, and surfaces the intersection.

**Where it appears.**

- `commandem pressure` (+ `--json` under `accessibility_clients`). This verb,
  not `doctor`, because `pressure` is already the "why is it laggy?" surface
  that attributes machine cost to sources -- and an AX client is exactly that:
  compute pressure on the UI that never shows up in `%CPU`. `doctor` is
  REGISTRY hygiene (stale working dirs, manifest drift, iCloud copies), a
  different domain. No new verb was added.
- **The wedge path.** After `axReportCount` (3) HANGs inside `axReportWindow`
  (10 min), at most once per `axReportCooldown` (30 min), `RenderWatch` shells
  `commandem pressure --json` from the BACKGROUND sampler (main is wedged by
  definition), writes a `WEDGE-ENV` line to the durable log, and appends the
  names to the freeze notification. One freeze is an incident; three in ten
  minutes is an environment.

**Honesty requirements, enforced in code and by test.**

- **Capability, never activity.** macOS records who HOLDS the grant, never who
  is using it -- there is no API for "who is reading me". Every surface says
  "can read" / "may be adding". `TestAccessibilitySectionNeverAccuses` fails
  the build if accusatory wording ("is taxing", "is reading this app") appears.
- **The measured cost travels with the claim** (280-450ms per traversal) so a
  user can judge magnitude instead of trusting an adjective.
- **Disclosed skip, never a silent empty.** Unreadable DB, missing `sqlite3`,
  or no grants each produce a REASON. Pinned by test -- an empty list with no
  `skip_reason` fails. This is the campaign's own recurring failure mode
  (the AX gate that silently stopped gating) encoded as a test.
- **Read-only, no root, no prompt, no Full Disk Access.** Opened via
  `file:...?mode=ro&immutable=1` with `sqlite3 -readonly`; the file is 0644
  root:wheel. A grant is never modified -- that is authority this project does
  not take. If macOS tightens the file, the feature degrades to a disclosed
  skip; no sudo path is offered.
- **Only `kTCCServiceAccessibility`.** The rest of the TCC table (camera, mic,
  screen recording) is never queried.
- **Conservative matching.** A short/generic client name matches nothing rather
  than risk naming an innocent process; a false positive is worse than a miss
  in a feature whose entire output is a list of suspects.
- **macOS-only, clean Linux no-op.**

**A real subtlety, found while testing:** a client can appear MULTIPLE times
with different auth values (VS Code has three rows here: one allowed, two
denied) -- separate TCC scopes / code requirements. Any allowed row counts as
granted, deduped once. This also corrected a premise the campaign had repeated:
a third-party peripheral app's main bundle is DENIED (its `agent` is granted), and a
second app was not even running during the arms it was blamed for.

**What was deliberately NOT built: a live "is anyone traversing us right now"
signal.** macOS exposes no public API for it, and inventing a proxy metric
would be exactly the unmeasured mechanism this campaign spent five weeks
learning not to trust. The enumeration is static capability; the live cost is
reported separately by the wedge telemetry that already exists.

## THE APPKIT CONTAINER SPIKE: dead, and with it the SwiftUI-vs-AppKit question

The last untested structural hypothesis, run as a measurement and refused.

**The hypothesis** followed from the samples: `StackLayout` / `explicitAlignment`
/ `sizeThatFits` dominate with ~zero accessibility CALL frames, i.e. AX mode
changes HOW SWIFTUI LAYS OUT rather than adding traversal to our thread. That is
the only reading consistent with every refutation -- and every prior lever left
SwiftUI's layout machinery in place.

**The test**, on the cleanest possible surface: `detail:Diff` owns the
overwhelming majority of wedges AND its CONTENT is already an `NSTextView`, so
swapping only the CONTAINER isolates the variable. `COMMANDEM_APPKIT_PANE=1`
replaces `ScrollView { LazyVStack { ... } }` with ONE `NSScrollView` hosting the
same text view -- no SwiftUI scroll, no lazy stack, and critically no
`sizeThatFits` height negotiation (its absence IS the experiment).

**KNOB VALIDATED BEFORE THE ARMS RAN** (the discipline this campaign had to
learn twice). Same build, census widened to 40 views:

```
OFF: DiffPaneView x32, DiffDoc x21
ON : DiffPaneView x32, DiffDocAppKit x21, RawDiffAppKit x4
```

Identical counts, container swapped. The census truncation at 12 had hidden this
and would have made a guess necessary -- so BOTH diff branches were swapped
rather than betting on which one the gate mounts.

**Result (walker attached on every valid arm, interleaved, order alternating):**

| container | wedged |
|---|---|
| SwiftUI (`ScrollView`/`LazyVStack`) | 6 / 7 |
| AppKit (`NSScrollView`) | 6 / 8 |

Fisher one-sided **p = 0.88**. No effect. (One arm discarded: `sk_off_7`
`AX-BLIND` -- the exit-5 assertion fired as designed.)

**VERDICT: the hypothesis is dead and SwiftUI-vs-AppKit is off the table.**
Hosting the pane's container in AppKit changes nothing, on the pane that wedges
most, with the content already AppKit. Combined with everything above, the
honest conclusion is that **this is a framework-level cost the app cannot escape
at any layer it controls** -- not the content, not the renderer, not the
exposure, not the container. The spike code is flag-gated and default-off; it
should be deleted unless it finds another use.

## MEASURING the accessibility traffic (instead of inferring it)

The campaign's inference -- name the culprit from the TCC grant list -- was
WRONG, and the correction matters: `kTCCServiceAccessibility` gates TWO
capabilities behind one permission.

- **INPUT-EVENT monitoring** (`CGEventTap`: keystroke/mouse counting) -- what an
  input-statistics tool needs. It never reads our view tree.
- **AXUIElement TREE TRAVERSAL** -- what a window manager, screen reader or
  automation agent needs. THIS is what costs us main-thread time.

A grant cannot distinguish them. **The earlier naming of two specific third-party apps as
likely culprits was inference, not measurement, and one app's main bundle was
DENIED throughout.** Retracted.

**`AXQueryCounter`** replaces the inference with a count. `CountingHostingView`
(an `NSHostingView` subclass used by `IsolatedHost`, so it sits where a
traversal actually enters our tree) intercepts the protocol methods a walk calls
-- children, frame, value, label, title, role, hit-test, isElement -- bumps a
locked counter, and defers to `super`. Behavior is unchanged; cost is one
increment.

Three surfaces: a per-second rate sampled by the existing 1s sampler; `ax=` on
every STALL/HANG line; a lifetime total in the soak census.

**Negative control passes:** the unbundled soak (which the AX subsystem never
registers) reports `ax requests over 40s: 0 total`.

**A subtlety the first live run taught, now baked into the instrument.** During
a wedge the instantaneous rate collapses to **0 by construction** -- AX requests
are serviced on our main thread, so a blocked client completes nothing. Reading
`+0/s` at a wedge as "nothing was traversing us" is exactly backwards; it is the
signature of a client BLOCKED on us. So the line reports the recent PEAK too:

```
HANG main unresponsive 5.4s ax=+0/s(peak15s 316, total 8766)
```

**316 requests/second** in the 15s before main went down.

### Caller attribution: sample the suspects while we are wedged

macOS passes no caller identity into our callbacks, so the counter answers "how
much", never "who". The answer comes from the other side: a client waiting on a
wedged app is parked in its OWN accessibility call, so **its stack names it**,
and `sample` runs out of process -- it works precisely BECAUSE we are stuck.

On a HANG, `sampleAXCallers` reuses `ScanAXClients` (no re-enumeration), ranks
known tree-readers first, samples at most 6 for 1s each in parallel, and records:

```
WEDGE-AXCALLERS app-a(no AX frames), app-b(no AX frames), app-c(no AX
frames), app-d(BLOCKED in an AX call), app-e(no AX frames),
app-f(no AX frames)
```

**A real named suspect, caught by measurement rather than argued from a
permission list.** Honesty is wired into the wording: blocked-in-an-AX-call IS
evidence that client queried us at wedge time; ABSENCE is weak evidence only (a
client may query intermittently). It never says "is causing the freeze".

A bug worth recording: attribution was first gated behind the self-sample's
one-per-episode flag, and the STALL tier usually samples first -- so it silently
skipped on nearly every wedge. It owns its own episode flag now.

### The 60-second experiment the owner can run alone

This is the procedure that finally attributes cause in the field, and it needs
no agent:

1. Note the current rate: run the soak or read `ax=` on any recent wedge line in
   `render_storms.log` (`peak15s` is the number that matters).
2. Revoke ONE app in System Settings > Privacy & Security > Accessibility.
3. Wait ~60s, then re-read `ax=` on new lines (or run `make soak` and read
   `ax requests over Ns`).
4. Restore the grant. Repeat for the next app.

A drop that tracks one specific app names it. Note the two-capability caveat: an
input-only tool (a keystroke counter) will show NO change, because it was never
traversing.

## "Can't we give it a simple answer?" -- measured, and the answer is NOT ours to give

The best reframing the campaign received, and the first to attack the ACTUAL
defect: every refuted lever attacked *we have too much stuff*; this attacks
*we are pathologically expensive to ANSWER*. A client enumerating apps asks a
question a lean app answers in microseconds and ours answers in 280-450ms.

**Per-method instrumentation (shipped).** `AXQueryCounter` now counts AND TIMES
each intercepted method, reporting a compact mix on wedge lines and a full
`count / mean / p90` report in the census. Measured under a live traversal:

```
mix[chil:2 val:2 lbl:4 titl:2 role:2 isel:156] slowest=chil@3127us ourTotal=31ms
```

Two facts, neither guessable:

- **Volume is `isAccessibilityElement`** -- 156/s against single digits for
  everything else. The client class is a tree scan, not pointer tracking.
- **Cost is `accessibilityChildren`** -- ~2.8-3.1ms mean, roughly a thousand
  times any other responder.

**And the number that settles the fix: `ourTotal=31ms`.** That is ALL time this
app spent answering accessibility requests, across all 812 requests of a 75s
run -- against traversals measured at 280-450ms EACH, of which that run
contained more than twenty. **Our own responses are well under 1% of the
traversal cost.**

**So the caching fix was NOT built, and that is the honest call.** Caching a
response that accounts for 31ms cannot move a 280-450ms traversal. The cost is
not in the answers this app gives; it is in SwiftUI's element tree BENEATH the
hosting view -- ~1000 elements vended by SwiftUI's own accessibility
implementation, which an `NSHostingView` subclass never intercepts and a cache
at that boundary cannot reach.

**Stated precisely, including what was NOT measured.** The counter observes
requests landing ON our hosting views (the IsolatedHost boundary). It does not
observe the per-element responses beneath, because those never route through
our overrides. So the claim is bounded: *caching at the layer we control is
refuted by measurement*; the layer where the cost actually lives is not a
public surface this app can intercept, cache, or make cheaper.

That is the same wall every other lever hit, reached from a new direction --
and it is consistent with all of them: content-agnostic, structure-agnostic,
renderer-agnostic, container-agnostic, and now answer-agnostic.

**What the instrument is still worth.** It converts the remaining question from
argument into a 60-second experiment, and it is the evidence an Apple bug
report needs: a named client blocked in an AX call, a measured 280-450ms
traversal, and proof that under 1% of it is the app's own answers.

---

## The document rule applied: three panes converted, and what the soak could
## and could not gate (2026-08-18)

The campaign's binding finding -- **a scrolled region renders as a document,
never as a stack of composed rows** -- was measured on two panes (chat 229x,
roadmap 40.5x). This wave applied it to three, and measured a third:

| pane | before | after | matched-scroll delta |
|---|---|---|---|
| roadmap, open phases | 50 interactive rows | one `Text` + the selected row | **40.5x** (`RoadmapDocProbeTests`, match 1.00) |
| log | one `Text` per line, up to 2000 | one `Text` | **22.7x** at the pane's DEFAULT 200 lines (`LogDocProbeTests`, match 1.00) |
| History turns | `ForEach` over an unbounded turn list | one `AttributedString` | not probed separately -- same shape as the transcript (229x); the change also CLOSED a cap hole (per-turn fold bounded content, never count) |

**The soak A/B: knob validated, wedge null -- both stated.** `COMMANDEM_SOAK_SECOND=roadmap`
mounts the field composition (chat primary + the 140-phase roadmap companion).
Four interleaved arms, alternating order, `COMMANDEM_ROADMAP_DOC=0` (rows) vs
default (document):

- **Knob VALID, and this is the check two earlier sweeps died for want of.**
  The eval census names `PhaseRow x9` + `PhaseTitleField x8` in BOTH rows arms
  and NEITHER doc arm. The flag provably removes the live rows; it is not a
  no-op measured as one.
- **Wedge reproduction: null. All four arms PASSED.** So this gate cannot
  discriminate rows from document at its current load -- it never SCROLLS the
  roadmap companion hard, and the field wedge was a scroll wedge. Recorded as a
  harness limit, not as evidence the conversion is unnecessary: the 40.5x is a
  matched-scroll layout measurement, and the field report ("the roadmap froze
  while scrolling it but the chat pane didn't") is the reproduction the harness
  is missing.
- **Pre-registered for the next wave:** give the soak a scroll driver aimed at
  the SECOND pane's own scroll view, so a converted pane can be gated rather
  than only probed. This is the recurring omitted-load lesson for the sixth
  time -- the load a harness omits is the class it cannot gate.

**Unchanged, and not claimed as fixed:** `pane=detail:Diff` still wedges at the
soak's deliberately-oversized fixture (2 of 3 runs this session, `views=none`,
`ourTotal=0ms`, load ~6.6/16c). That pane's content and container are untouched
by this wave -- it is already a document with link-run actions, and the AppKit
container spike measured p=0.88 on it. It remains the residual framework-level
cost the Apple write-up covers, and a single soak pass has never been evidence
either way (the recorded pre-fix rate was ~2 failures in 7 at this size).

---

## 2026-08-19, 04:30Z: the instrument's blind spot, named — and the campaign's
## app-level ceiling reached

The 04:30Z wedge (build 1215, 7s after launch, `msgs=0 windowCost=0`) settles
two things:

**1. The SelectionOverlay mechanism is REFUTED as the driver.** Removing
`.textSelection` from the companion docs cut its samples 74 -> 17 — the removal
worked — and the wedge was unchanged (959 `explicitAlignment`, same duration).
It was a passenger. The 04:11Z re-attribution to the companion is retracted as
a *driver* claim; the companion remains one more exonerated region.

**2. The beacons cannot see this wedge class, and every "exonerated by silent
beacons" conclusion must be re-graded.** `LayoutBeaconProbe` fires on SIZE
PROPOSALS (`sizeThatFits`). An `explicitAlignment` storm re-queries alignment
GUIDES without proposing sizes — which is precisely why every wedge reads
`views=none`, `ourTotal=0ms`, and (tonight, with ten beacons planted across
every suspect region) every single probe silent while main sat wedged for
5.4s. Silence is not exoneration under an alignment-only pass; it is the
expected signature. Region attribution from inside the process is exhausted.

**What the VALID evidence base now supports.** The wedge is an
alignment-resolution storm inside the OS layout engine (samples bottom out in
SwiftUICore + JetUI — Apple's private layer on macOS 26 — with zero app
frames), it fires over near-empty content, it is AX-amplified (5/6 vs 1/6,
p=0.04) but not AX-caused, and it has survived every content, structure,
container, renderer and region edit measured across five weeks — while every
AppKit/TextKit surface in the app stays quiet (Files: 8 lifetime wedges vs
Chat's 390). The machine runs macOS 26.6.1 with 26.6.2 PENDING — the OS
variable has never been tested.

**The plan, in order of expected value per hour:**
1. **Install macOS 26.6.2** and watch the field rate. One variable, twenty
   minutes, the first OS-side test of the campaign.
2. **If it persists: the structural exit** — migrate the window CHROME off
   SwiftUI (AppKit window frame + NSSplitView, NSTableView sidebar; the panes
   are already documents/TextKit where it matters). This removes the substrate
   the storm runs on, the same way each converted pane went quiet. Scoped as
   roadmap phases; not started until the OS test reads out.
3. **File the Apple report regardless** — `make soak-ax` plus tonight's
   empty-content samples (a 5.5s alignment storm over `msgs=0`) are a clean
   reproduction artifact.

---

## 2026-08-19, 06:06Z: the OS test READS OUT — FAILED — and the companion-mount
## experiment is armed

The load watcher caught what it was armed for: a STALL→HANG at
`load=6.76/16c` — clean, unsaturated — on macOS 26.6.2. **The OS update did
not fix the class.** The structural exit (chrome off SwiftUI) remains the
committed path.

Two qualifications, recorded so the readout is used correctly:

1. **The 06:06Z wedge predates the doc-renderer configuration.** The user's
   next relaunch carries build 1219 with the document chat renderer enabled
   (post visual pass) — chat, roadmap, log and History all off SwiftUI's
   scroll path. That configuration has no field data yet; the chrome
   migration's go/no-go should read against it, not against 06:06Z.
2. **`lastReassign=second[companion] (mid-wedge)` has now appeared at wedge
   onset in FOUR separate launch wedges tonight** (01:37, 04:30, 05:14,
   06:06) — always ~5–10s post-launch, exactly when the first snapshot lands.
   The beacons cannot attribute an alignment pass (their recorded blind
   spot), so this stays correlation — but it is now the strongest one left.

**The experiment (shipped, default-on):** the companion mount is gated behind
a launch-settle latch — first snapshot plus 4 seconds — so the full-pane
remount no longer coincides with the first-snapshot layout storm. This
converts the correlation into a testable prediction: if the launch wedge
MOVES ~4s later, the companion mount is causal; if it keeps firing at
snapshot-time with no companion mounted, the companion is exonerated for
real. Either outcome is information; a silent tweak would have been neither.
