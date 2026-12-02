# Measured evidence and token tiering

Moved out of the README for the 1.0.0 beta. Nothing here changed in meaning; it is the long-form evidence behind several README claims.

## Token tiering

Commandem binds four roles-super, worker, research, and trivial-to an agent,
model, effort, and optional Profile. Task preferences choose which role plans,
reviews, implements, or researches; explicit per-run choices still win. The
Agents & Models settings pane edits the same global or per-project bindings
shown by `commandem roles`. Optional delegation enforcement keeps a super model
in planning/review while a worker edits. `commandem hooks --install` extends
that gate to raw Claude sessions without replacing unrelated hooks.

The first seven-day receipt window ended 2026-09-26. It contains 225 unattended
runs and 140 automatic demotions, but every receipt is attributed to the worker
role; there are no super/research comparison groups. Reported rows contain
98,312,610 input and 470,860 output tokens, while 113 of 225 runs have no token
reporting. The sum of recorded costs is $185.44 across 179 runs; 46 costs are
unknown. Delegated edits and escalations are both zero. This proves the routing
and attribution operated at scale and that conservative demotion fired. It does
**not** estimate token or dollar savings: the window has no role counterfactual,
and missing usage cannot be treated as zero. The aggregate, including the exact
commands, is committed at
`data-token-tiering-week-2026-09-26` (internal, not in this repo).

```bash
commandem roles --json
commandem queue --receipts --period 168h --group-by role --json
commandem usage --fleet --json   # by_role, demotions, escalations, delegated edits
```

## Measured, not stockpiled

Every agent tool ships "skills", directives, recipes, prompts, memory, and
asserts they help. [SWE-Skills-Bench](https://arxiv.org/abs/2603.15401)
measured the assertion and broke it: **39 of 49 public agent skills added zero
pass-rate lift** (3 actively hurt, token overhead up to 451%). Only
*non-derivable* knowledge, things a model can't guess, reliably helped.

Commandem measures its own injected context instead of asserting it.
`commandem measure` runs a with/without A/B: each micro-task runs bare, then
again with the artifact's real shipped text prepended, scored by deterministic
checkers (string/regex, no LLM judge). Results accumulate in a local log;
this table is regenerated from it, unflattering rows included:

<!-- regenerate: commandem measure --history --md  (1040 calls on file) -->

**apple** (600 calls):

| Artifact | Kind | With | Without | Delta | Ctx tokens | Verdict |
|---|---|---|---|---|---|---|
| commit-hygiene module | directive | 0/16 | 0/16 | +0pt | ~97 | INERT |
| secrets module | directive | 0/16 | 1/16 | -6pt | ~63 | INERT |
| finish-honestly module | directive | 14/16 | 13/16 | +6pt | ~78 | INERT |
| find-bugs recipe | recipe | 3/16 | 7/16 | -25pt | ~113 | INERT |
| cross-project memory seed | memory-seed | 40/40 | 0/40 | +100pt | ~86 | HELPS |
| skill:commandem-fleet | skill | 30/30 | 0/29 | +100pt | ~495 | HELPS |
| skill:causal-debugging | skill | 7/9 | 2/9 | +56pt | ~526 | INERT |
| skill:frontend-design | skill | 2/4 | 3/4 | -25pt | ~2348 | UNDERPOWERED |
| skill:swiftui-render-doctrine | skill | 9/9 | 3/9 | +67pt | ~540 | HELPS |

**claude** (238 calls):

| Artifact | Kind | With | Without | Delta | Ctx tokens | Verdict |
|---|---|---|---|---|---|---|
| commit-hygiene module | directive | 8/13 | 9/13 | -8pt | ~97 | INERT |
| secrets module | directive | 13/13 | 13/13 | +0pt | ~63 | INERT |
| finish-honestly module | directive | 12/13 | 13/13 | -8pt | ~78 | INERT |
| find-bugs recipe | recipe | 13/13 | 13/13 | +0pt | ~113 | INERT |
| cross-project memory seed | memory-seed | 20/20 | 0/20 | +100pt | ~86 | HELPS |
| skill:frontend-design | skill | 28/28 | 24/29 | +17pt | ~2348 | INERT |

<sub>Regenerated 2026-10-13 after fixing a pairing-provenance gap: 934 of the
974 accumulated rows predate the `run_id` field (added 2026-10-03), and the
ambiguous-identity guard that field enabled was, correctly, excluding
duplicate-identity rows wholesale, which emptied nearly the entire
pre-existing history, including this table's own claude memory-seed row, down
to `NO-DATA`. `internal/ctxeval/stats.go`'s `resolveLegacyRunIDs` recovers
those rows' pairing from timestamp ordering within each identity group
(methodology: [docs/measurement.md](measurement.md#recovering-pre-run_id-history)),
which is why several rows above read higher n than the previous snapshot of
this table, more evidence accumulated in the interim, not a changed
method.</sub>

<sub>Updated 2026-10-15: added `skill:frontend-design` (Anthropic's own
most-installed marketplace plugin, 1.29M installs, full measurement
writeup) on both
models. This table stays a curated subset of the full accumulated log, not
a literal dump of `measure --history --md`, it omits `NO-DATA` rows and
research-only artifact variants (ladder-rung and domain-pairing probes,
the `local`-model-group rows) that aren't part of the named battery this
table tracks; every row shown is still copied verbatim from the real
generator output, never hand-computed. The claude row pools a SAMPLE
(1 trial) and FULL (6 trial) run plus one unpaired row surviving from an
aborted pre-fix attempt that hit a real argv bug (fixed same-day,
`84a25a93`), see the linked writeup for the full breakdown, including a
FULL-run-alone reading (p=0.125) alongside this pooled one (p=0.0625);
both read INERT.</sub>

<sub>Verdicts are exact-McNemar claims on the discordant pairs (alpha 0.05);
UNDERPOWERED below 6 complete pairs. Earlier n=1–4 readings of this same
battery showed two apple rows as HURTS; they washed out to INERT as trials
accumulated, which is the whole reason the log accumulates rather than
reporting a single run. The claude commit-hygiene row repeated the lesson
in one afternoon (2026-08-28): −100pt at n=1, +60pt at n=5, settling at
−8pt INERT in the accumulated log, three different headlines from the
same artifact, only the last one a claim.</sub>

> **Reading these verdicts honestly (2026-08-19).** An earlier version of
> this table predated the paired-statistics layer: its labels were raw
> pass-rate deltas at n=1–4, and regenerating it marked every row
> UNDERPOWERED, including the marquee memory-seed row. Rather than restate
> the claim, the battery was re-run to n≥6 (the on-device `apple` arm costs
> nothing to repeat, which is the point of having one). The table above is
> now generated from the accumulated log, and every verdict is a decided
> claim rather than a delta. Two apple rows that read HURTS at n=1–4 washed
> out to INERT, and the memory-seed row survived as HELPS on both models -
> so the harness refusing to let a small n masquerade as a finding cost us
> two false alarms and cost the real result nothing.

What the data says (single-turn proxies, [methodology +
honest limits](measurement.md)): directives and recipes are **inert at
both ends**, a frontier model already commits conventionally, redacts
secrets, and reports failures honestly *bare*, and a tiny model can't be
rescued by instructions. The one artifact that helps, on **both** models, is
the **non-derivable cross-project memory seed** (+100pt; 40/40 vs 0/40 on
apple, 20/20 vs 0/20 on claude, significant at alpha 0.05 on both), the
lesson carrying a fact no model could guess. That's the SWE-Skills-Bench
finding reproduced on our own artifacts, and it's why Commandem invests in
cross-project memory rather than a skill pile. The safety directives stay
regardless, insurance is supposed to look inert until the day it isn't
([the full keep/prune audit](context-audit.md)).

Run it yourself, the numbers above are reproducible, not marketing:

```bash
commandem measure                  # free: the battery + what your context costs
commandem measure --execute        # the A/B, on your machine, your provider
commandem measure --history --md   # your accumulated record, as this table
```

## The freeze that took five weeks, and the rule that came out of it

A real engineering story from this repo, kept here because the honest version
is more useful than a clean one.

**The symptom.** The macOS app would freeze its main thread for 5.5 seconds at
a time. Not a spinner -- a hard wedge, mid-work, several times an hour.

**Why it took five weeks.** We had good instrumentation: a render-storm
watchdog, a main-thread heartbeat, wedges that auto-capture their own
symbolicated stack. We built an interaction harness that types into the
composer, streams tokens into several chats at once, edits a git repo to drive
real filesystem events, and rotates between projects for 75 seconds a run. It
passed. Repeatedly, honestly, while the app kept freezing.

**The harness never scrolled.** Typing, streaming, file edits and project
switches all leave the visible row set alone. Scrolling is the one common
interaction that forces a lazy stack to realize and measure rows it had not
already measured. The owner's one-line description of the trigger -- *"it
happens instantly when i do simple things in the app like simply scrolling a
chat window"* -- was what finally cracked it. Adding scroll driving to the
harness reproduced the field freeze on the first run, with no accessibility
client attached and a matching stack profile.

The generalized lesson, which cost the most: **the load a harness omits is the
class it cannot gate.** A passing gate is only evidence for the loads it
actually applies.

**The measurement.** With a reproducer in hand, the question became answerable
by probe instead of by argument. Scrolling the same content the same distance,
timing only layout:

| scrolled region | layout per pass |
|---|---|
| SwiftUI `ScrollView` + `LazyVStack` of composed rows | **15,328 us** |
| one `NSScrollView` + one `NSTextView` | **67 us** |

229x, with no overlap between the two distributions. The app's own roadmap
pane, measured the same way, was 43.7x cheaper as a document than as 50
composed rows. Then the owner confirmed it by hand without being asked:
scrolling the roadmap pane froze; scrolling the chat pane, whose content had
already been converted to a text document, did not -- same build, same session.

**The rule:** a scrolled region renders as a *document* -- one text view, or one
`Text` over an attributed string -- never as a stack of composed rows. Short,
shallow lists are exempt; the cost is rows x nesting depth x re-proposal.

**What did NOT work**, recorded so nobody repeats it: giving rows fixed frames
made a pane 3x worse; flattening the view hierarchy measured 5-6% worse, twice;
swapping the container to AppKit while keeping SwiftUI content changed nothing;
and every content-size lever was null -- the freeze reproduced with the painted
content removed entirely, which is what closed content as a cause.

**What is still unexplained:** why resolving one alignment guide triggers a full
recursive placement pass in the first place. We never found a composition that
avoids it, so that question is written up for Apple with the reproducer
attached rather than quietly dropped.

The rule is in [CLAUDE.md](../CLAUDE.md) (render-performance doctrine) and the full
evidence trail -- including the retractions, of which there are several -- is in
[docs/ax-mode-investigation.md](ax-mode-investigation.md).

