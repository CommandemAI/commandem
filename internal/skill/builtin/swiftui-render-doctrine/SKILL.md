---
name: swiftui-render-doctrine
title: SwiftUI Render Doctrine
description: >-
  Keep a SwiftUI app responsive by rendering scrolled content as a document, not
  a stack of composed rows. Use when a pane freezes or stutters while scrolling,
  when building a list/transcript/log view, or when a "make each row cheaper"
  fix isn't working. Distilled from a five-week freeze campaign (~90 measured
  arms) where row-based scrolled regions were the recurring culprit.
---

# SwiftUI Render Doctrine

**The rule: a scrolled region renders as a DOCUMENT, never as a stack of composed
rows.** One `NSTextView` (or one `Text` over an `AttributedString`) — not a
`ForEach` of composed rows inside a `ScrollView`/`LazyVStack`.

Measured: a matched scroll of `ScrollView`+`LazyVStack` cost **229×** an
`NSScrollView`+`NSTextView` rendering the same content. The mechanism is
SwiftUI's layout negotiation — alignment-guide queries trigger full recursive
placement passes that compound with nesting depth × children, re-run every
scroll tick.

## When you hit a freeze

1. Read the newest `hang_samples/` file **and its pane label** — it names the
   exact wedged view.
2. Convert THAT view's scrolled region to a document builder (one attributed
   string with color/link runs), not more row optimization.

## Failed levers — do not retry (they're measured)

- Fixed frames + `lineLimit(1)` made a diff pane **3× worse**.
- Flattening the stack chain measured **5–6% worse, twice**.
- Every row-count / row-cost cap was null — a wedge reproduced with the painted
  content removed entirely. Row count is itself a cost; "cheaper rows" can lose.

## Port the content caps

A read/IO cap is **not** a render cap. Any document builder for arbitrary-length
content needs a fold/slice cap ported in (a byte or line budget), or one
unbounded string re-creates the freeze inside the fix.

## Exceptions (so it's a rule, not a ritual)

A short, shallow, static list (a few flat rows) doesn't need converting — the
cost is rows × depth × re-proposal. Convert where a probe shows a real delta, and
write the affordance ledger (what stays per-row, what moves to link runs) BEFORE
the code.
