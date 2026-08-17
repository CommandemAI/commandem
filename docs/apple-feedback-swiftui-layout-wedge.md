# Feedback Assistant report: SwiftUI multi-second main-thread layout wedge on scroll

**Status: ready to file.** Paste the sections below into Feedback Assistant.
Every number here was measured; nothing is estimated or inferred. Where a
claim is bounded, the bound is stated inline rather than dropped.

---

## Title

SwiftUI: scrolling a `ScrollView`/`LazyVStack` wedges the main thread for 5.5s
in `explicitAlignment` / `StackLayout.placeChildren` recursion, with no app
code on the stack

## Area

SwiftUI (macOS) — Layout

## Summary

A SwiftUI macOS app freezes its main thread for ~5.5 seconds while the user
scrolls a chat transcript. During the freeze the main thread is entirely inside
SwiftUI's layout machinery: a 164-level recursion whose largest frame family is
`explicitAlignment` (1409 occurrences in a 1090-sample capture), with
**zero application frames** — no view bodies are evaluated during the wedge.

The wedge is **not** caused by content volume. It reproduces at full magnitude
with the painted content removed (7 painted rows, measured window cost 0).

We have eliminated eleven view-level causes by measurement (table below) and
can reproduce the freeze on demand with a single command that requires no
accessibility client, no network, and no special hardware.

## Steps to reproduce

1. Build the attached sample/harness (`make soak SOAKSECOND=roadmap`).
2. The harness launches the app, mounts a chat transcript beside a second pane,
   streams synthetic messages, types into a composer, and **drives programmatic
   scrolling of the transcript's `ScrollView`** (~1900 scroll steps over 75s).
3. Watch `render_storms.log` in the harness's support directory.

Reproduction rate: **~8% of 75-second runs** (1 in 12 measured arms), and it
reproduced on the first run of the harness after scroll driving was added. It
is stochastic, not deterministic.

## Expected result

Scrolling a lazy stack re-uses cached geometry for rows whose size has not
changed, and remains responsive.

## Actual result

Main thread becomes unresponsive for 5.4–5.5 seconds. Sampled during the
freeze, the main thread is in:

```
GraphHost.flushTransactions
 -> AG::Subgraph::update -> AG::Graph::UpdateStack::update
 -> RootGeometry.value.getter
 -> StackLayout.UnmanagedImplementation.placeChildren(in:)
    -> placeChildren1 -> sizeChildrenGenerallyWithConcreteMajorProposal
    -> resize/prioritize -> LayoutEngineBox.sizeThatFits
    -> ViewLayoutEngine.sizeThatFits -> (next nested StackLayout)   [~5 levels]
 -> _FlexFrameLayout.sizeThatFits
 -> ScrollViewLayoutComputer.Engine.sizeThatFits -> ScrollViewUtilities.sizeThatFits
 -> _PaddingLayout.sizeThatFits
 -> LazyLayoutComputer.Engine.sizeThatFits -> LazyStack.measureEstimates
 -> _LazyLayout_Subviews.apply -> ForEachList.applyNodes -> BaseViewList.applyNodes
 -> LazyHVStack.lengthAndSpacing -> StackLayout.sizeChildrenIdeally
 -> [~38 CONSECUTIVE LEVELS of explicitAlignment recursion]
```

The alignment tail is the dominant structure. Read off the frames, the cycle is:

```
StackLayout.resize
 -> ViewDimensions.subscript.getter
 -> LayoutEngineBox/UnaryLayoutEngine/LayoutProxy.explicitAlignment
 -> protocol witness for Layout.explicitAlignment ... in conformance _HStackLayout
 -> StackLayout.explicitAlignment
 -> StackLayout.UnmanagedImplementation.placeChildren(in:)   <- FULL PLACEMENT PASS
```

**Resolving a single alignment guide on a stack child appears to run that
stack's entire `placeChildren` pass**, which in turn re-queries its own
children's guides. Nesting depth of `_HStackLayout` `explicitAlignment`
witnesses along one path, by inclusive sample count:
**L1=381, L2=172, L3=38, L4=9, L5=3, L6=1.**

Note there is **no `.alignmentGuide(...)` and no `.firstTextBaseline`
anywhere in this view path** (all 89 source files checked). This is default
centre-guide resolution on plain `VStack`/`HStack`.

## Frame census (1090 main-thread samples, one representative capture)

```
1409 explicitAlignment      1014 StackLayout        1007 sizeThatFits
 369 UnaryLayoutEngine       266 placeChildren        91 LazyLayout
  87 HStackLayout             64 _FlexFrameLayout     55 _PaddingLayout
  27 LazyLayoutViewCache      22 _FrameLayout         12 TextLayout
  10 ZStackLayout              9 ScrollViewLayout      5 VStackLayout
   2 GeometryReaderLayout      1 AttributeGraph
```

Absent from every capture: `NSLayoutManager` (0), `AppKitPopUpAdaptor` (0),
`NSTableView` (0). Text/glyph layout is **not** involved — `CoreText` appears
1–3 times.

## Key evidence that this is not application content or structure

**1. It reproduces with the content removed.** With the transcript's painted
window clamped to 7 rows and a measured window cost of **0**, the wedge still
fired at full magnitude (`HANG main unresponsive 5.5s`), with the same frame
profile (`explicitAlignment` 1031, top family). Content volume, row count,
row cost and transcript size are therefore excluded as a class.

**2. Eleven view-level levers were measured and none fixed it:**

| lever | result |
|---|---|
| Painted content (`layoutBudget`, dose verified 29x, then re-derived against the scroll reproducer) | flat; wedges at window cost 0 |
| Row count / tail rows (6 → 1 → 0) | tail=0 still wedged |
| Row element merging (`.accessibilityElement(children: .combine)`) | 3/3 vs 3/3 |
| Wrapper depth (`LazyVStack` → `VStack` around one child) | 3/3 vs 3/3 |
| Layout shape (simplified pane structure) | still wedged |
| Second pane removed entirely | still wedged 2/4 |
| Streaming/churn rate (50 → 4 events/s) | 3/3 vs 3/3 |
| AppKit container (`NSScrollView` hosting the same content) | 6/7 vs 6/8, p=0.88 |
| Stack alignment matched / one level collapsed | **worse** (+5.9% / +5.4%) |
| Follow-mode scroll-position tracking | ~1 state write/second — cannot drive a 5.5s wedge |
| Doc/tail seam crossing | crossing measured **cheaper** than not crossing |

**3. No application code runs during the wedge.** Our per-view render counters
record **zero body evaluations** for the window during the freeze, and our own
frames are absent from the sample apart from `main()`. The layout runs on the
tree as declared.

**4. It is not an accessibility-mode effect.** An earlier hypothesis blamed an
attached accessibility client. With the scroll reproducer the wedge occurs at
**4 accessibility requests** in the whole run (versus ~812 when a walker is
deliberately attached), and no client is blocked in an accessibility call.

## Environment

- macOS 26.6.1 (25G76), Apple Silicon (arm64)
- SwiftUI, SwiftPM app bundle, deployment target macOS 14
- Reproduced on both debug and release builds; the debug build was used for
  the symbolicated captures
- Machine **idle** during field occurrences: load 3.1–3.4 on 16 cores
  (~0.20/core). Saturation is not required.

## View structure (simplified)

```
VStack(alignment: .leading, spacing: 0)        // detail pane root
  VStack(spacing: 0)                           // chat pane root
    HStack(spacing: 8) { ...header leaves... } // pane header
      .padding(8)
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 10) {
        <one TextKit-hosted settled document>
        ForEach(liveTail) { row }              // ~6 rows
        Color.clear.frame(height: 12).id("bottom")
      }
      .padding(8)
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity)   // greedy, decoupled
```

The transcript already carries a greedy flex frame specifically so the parent
stack answers with a definite proposal instead of consulting the scroll view's
ideal length. Measured effect: the `ScrollViewUtilities.sizeThatFits` branch is
50–73 samples of 1090 (4.6–6.7%), i.e. decoupling is working and is not where
the time goes.

## Attachments to include when filing

1. `hang_2026-08-16T23-35-29Z_stall-detail:Chat.txt` — symbolicated 1090-sample
   `/usr/bin/sample` capture of a field wedge (debug build).
2. `hang_2026-08-16T23-21-33Z_stall-detail:Chat.txt` — second field capture.
3. `hang_2026-08-17T06-40-33Z_stall-detail:Chat.txt` — harness reproduction,
   same profile.
4. `render_storms.log` excerpt — wedge lines with per-graph layout-pass
   counters, all reading zero during the freeze.
5. The harness (`LiveSoak.swift` + `make soak`) as the one-command reproducer.

## The question for Apple

Is the observed behaviour — **an alignment-guide query on a stack child
triggering that stack's full `placeChildren` pass, recursively, ~38 levels
deep, on scroll** — expected? If so, what composition avoids it? We have found
no view-level change that reduces it: flattening the tree made it worse,
removing the content did not help, and replacing the container with AppKit
changed nothing.
