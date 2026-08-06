# AppRelaunch

Detects when the installed app bundle is **newer than the running process**, and
lets the user relaunch on their own terms.

macOS, no dependencies, ~180 lines. Extracted from Commandem so sibling apps get
the behavior instead of re-deriving it.

## The problem it solves

A developer-installed Mac app can silently run stale code for hours. The
incident that produced this package: a bundle was rebuilt at 13:11 while the
running process had started at 03:47. For nine hours the window on screen
executed pre-fix code, and the only symptom was "the app is not responding" —
which sent everyone hunting a bug that had already been fixed.

**When debugging "I fixed it but it's still broken", compare the running
process's start time against the bundle mtime before re-diagnosing anything.**

## Why not just restart the app on install?

Because that is worse, and it was tried. An installer that kills the running app
shoots the user's session down mid-thought — and with parallel agent sessions
committing, that happens at unpredictable moments.

So the rule is: **an install must never force a restart.** The app notices, says
so persistently, and the user picks the moment.

## Usage

```swift
// Package.swift
.package(path: "../scarcrux-commandem/packages/AppRelaunch"),
// ...
.product(name: "AppRelaunch", package: "AppRelaunch"),
```

```swift
import AppRelaunch

// At launch:
AppRelaunch.watch(.init(
    appName: "pathem",
    suppressWhenEnvSet: ["PATHEM_SNAPSHOT"]   // your test harnesses
)) { stale in
    // Persist this in your model. See "Surfacing it" below.
    model.updateBanner = AppRelaunch.describe(stale)
}

// From the surface the user clicks:
AppRelaunch.relaunch()
```

## Surfacing it (the part that actually matters)

The detection is easy; the presentation is what failed before. Two rules:

1. **Persistent, not transient.** A notification or a one-time flash is missable
   — that is precisely how nine hours went unnoticed. Add a durable affordance:
   a menu item, a banner, a status row. It stays until acted on.
2. **The user chooses when.** Never auto-relaunch. They may be mid-edit, and the
   whole point is that you did not take the decision from them.

Commandem uses both: a one-time flash *and* a permanent "Relaunch to Update"
menu item.

## Design notes worth keeping

- **Reads the bundle by PATH, not through the open file handle.** That is what
  makes it see an atomic install swap: the installer moves the old bundle aside,
  so the running process keeps its unlinked inode while the path resolves to the
  new build. Reading the handle would report the *old* mtime forever.
- **A grace margin (default 5s) is required, not a nicety.** The bundle you
  launched *from* is written moments before you start, so an exact-or-near match
  is your own build. Without the margin, every launch nags immediately.
- **Fires at most once per process.** Staleness cannot un-happen, so polling
  stops on the first hit — one `stat` every 30s on a utility queue until then,
  never on main.
- **A failed relaunch does not terminate.** Quitting into nothing leaves the user
  with no app at all, which is worse than a stale one. `relaunch()` returns
  `false` and stays alive so the surface can offer a retry.
- **The relaunch path is passed as an argv element**, never interpolated into
  shell text, so a bundle path containing shell metacharacters cannot execute.

## Testing

`swift test` — 9 tests covering the staleness policy, the grace boundary, env
suppression, idempotent `watch()`, and the terminate-only-on-success contract.

The policy is unit-tested rather than eyeballed because **both** failure modes
are invisible in a build: too eager nags constantly, too lax never fires at all.
