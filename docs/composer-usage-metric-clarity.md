---
mission_id: m-d2804bfb
---

# Composer usage measures

The owner saw roughly 80% in the composer while its hover described a 3%
session allowance. Those values can both be correct, but the presentation did
not explain their different measures.

The wide composer selects the seven-day window for its meter, while its help
previously began with the provider's session-first breakdown. At compact widths
the weekly meter is intentionally absent: the other control showed an unnamed
context percentage, also followed by session-first help. These are two separate
presentation paths, not evidence of incorrect provider accounting.

The weekly control now says `Weekly 80%`; the telemetry control says `Context
80%`, `Turn spend`, or `Cost $1.25`, according to the existing selection rules.
Each hover starts with the measure that control displays. The existing provider
breakdown remains below, including session and weekly values. Stale and missing
weekly reports remain identified as stale or unavailable, never replaced with
session usage or zero. Cost retains its estimate and flat-rate caveats.

The weekly control keeps its 76-point allocation and shared numeric typography.
Its name and value replace the tiny decorative progress bar. This makes room
for the measure without increasing the strip's fixed allocation. The existing
thresholds, quota selection, detail popovers, subscriptions, and refresh cadence
are unchanged.

Seven synchronous mounted controls use existing APIs so they can run unchanged
against the pre-treatment source. Their first-line expectations must fail there
and pass after treatment; healthy admission waits for existing quota help, not
the new copy. Opposites cover swapped session/weekly values, missing and stale
weekly reports, cumulative turn spend, cost, and connection-only state.

The actual composer snapshots use synthetic session 3%, weekly 80%, and context
80% at 820 and 360 points. A separate bounded weekly sample includes unknown
and `999+%` values. The host must review the original images for legibility,
containment, and control reachability. At 360 points, weekly is intentionally
hidden; context must remain readable. Images cannot prove tooltip text, which
the mounted controls inspect separately.

This source change was integrated in `911395fb`; its integration commit records
the acceptance evidence. The earlier validation plan above describes the
authored candidate. A documentation review against `ef581497` on October 23,
2026 confirms the labels and measure-first hover ordering in source. It does
not change usage calculations or establish installed-runtime behavior.
