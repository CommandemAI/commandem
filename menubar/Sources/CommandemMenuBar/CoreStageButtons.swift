import SwiftUI

// Owner ask (2026-10-27): buttons for the core stages (Plan, Monitor, and
// the other first-class workspaces) next to the Home button. Owner chose
// the "full" option from the mock in Snapshot.swift's
// renderCoreStageButtonsMock: Home, Plan, Monitor, Week, Inbox, Notifications.
// This file originally supplied FOUR new destinations (Plan/Monitor/Week/
// Inbox); Inbox was REMOVED from this set 2026-10-28 (owner decision,
// Option C from the menu-redundancy audit -- see
// ~/Library/Application Support/commandem/orchestration/evidence/
// menu-redundancy-20261028/{INVENTORY,PROPOSAL}.md and this workbench's
// docs/design-needs-you-view.md): Inbox's own tray.full icon duplicated
// the adjacent Notifications bell and the Approvals hand.raised icon, so
// all three collapsed into the single combined button (titled "Needs
// You" from 2026-10-28 to 2026-10-29, "Inbox" since) that now sits
// where Notifications used to (see CommandemWindow.swift's
// titlebarCenterGroup). This file now supplies the THREE remaining new
// destinations; Home and the combined Inbox button are unchanged by
// this file.

/// The core-stage destinations surfaced as one-tap chrome buttons. Each
/// case's `command` is the EXACT string `CommandemWindow`'s
/// `pendingWindowCommand` switch already handles
/// (CommandemWindow.swift: "roadmapBoard" -> openWorkPane(.plan),
/// "monitor" -> openMonitor(nil), "week" -> openWeek()) -- this type
/// invents no new dispatch path, it only NAMES the existing one, so a
/// button and the matching ellipsis-overflow-menu item can never drift
/// apart silently. Same role as `ProductWorkspace`/`KBCommandAction`: a
/// single source of truth for a destination's identity, reused by the
/// test suite.
enum CoreStageDestination: String, CaseIterable, Identifiable {
    case plan, bridge, review, monitor, week

    var id: String { rawValue }

    /// The exact `model.pendingWindowCommand` value CommandemWindow's
    /// existing switch (CommandemWindow.swift:4050-4230) already handles.
    var command: String {
        switch self {
        case .plan: "roadmapBoard"
        case .bridge: "bridge"
        case .review: "review"
        case .monitor: "monitor"
        case .week: "week"
        }
    }

    var systemImage: String {
        switch self {
        // Reuses the exact glyph already used for "Plan" in the overflow
        // menu (CommandemWindow.swift:3040) -- no new icon vocabulary.
        case .plan: "rectangle.3.group"
        case .bridge: ProductWorkspace.bridge.systemImage
        case .review: ProductWorkspace.review.systemImage
        // ProductWorkspace.monitor.systemImage (ProductLanguage.swift) --
        // the canonical Monitor icon already.
        case .monitor: "antenna.radiowaves.left.and.right"
        // Week has no canonical icon anywhere in the app today. A timeline
        // glyph distinct from the plain "calendar" already used for
        // due-date tags inside Roadmap/Plan views (RoadmapBoardView.swift,
        // RoadmapView.swift), so "a due date" and "the weekly review
        // workspace" don't read as the same thing.
        case .week: "calendar.day.timeline.leading"
        }
    }

    var help: String {
        switch self {
        case .plan: "Plan: all projects. The cross-project roadmap (table, kanban, timeline)"
        case .bridge: "Bridge: what is waiting, broken, running and queued. Cmd-Opt-B or Cmd-Shift-H"
        case .review: "Review: finished work to merge, reject or debrief"
        case .monitor: "All signals: all projects. Health, activity, and recovery across every project"
        case .week: "Week: your weekly review"
        }
    }

    var accessibilityIdentifier: String { "commandcenter.toolbar.\(rawValue)" }
}

/// One-tap row of the core-stage buttons, next to the
/// combined Inbox button (titled "Needs You" from 2026-10-28 to
/// 2026-10-29) in `CommandemWindow`'s `titlebarCenterGroup`. Deliberately
/// a separate, stateless file/type (not inlined into `CommandemWindow.body`
/// the way the original Home/Notifications buttons were): `CommandemWindow`
/// is at the documented Swift release type-check ceiling (see its own
/// `titlebarCenterGroup` doc comment), so every decision here (which
/// destination is "active", what a tap does) is supplied by the caller
/// through plain closures/values -- the mapping logic is testable WITHOUT a
/// live window or AX (`CoreStageButtonsBarTests`), and `CommandemWindow`
/// only ever references this type by name, never grows its own body
/// expression to host the new buttons' logic.
///
/// Narrow-width behavior: below `narrowWidthThreshold` this renders
/// nothing. The three destinations stay reachable through the existing
/// `ellipsis.circle` overflow menu, which already lists every one of
/// them -- "collapsing" needs no NEW menu entry, only hiding this
/// shortcut row. See the core-stage-buttons proposal
/// (~/Library/Application Support/commandem/orchestration/evidence/
/// core-stage-buttons-20261027/PROPOSAL.md) for the narrow-width math
/// this threshold is based on.
///
/// `windowWidth` is a caller-supplied value, not a `GeometryReader` or new
/// `@State`/modifier on `CommandemWindow.body` -- a plain, cheap read
/// (render-performance doctrine's "a single stat() is tolerated" rule).
/// DISCLOSED LIMITATION: `TitlebarBarAccessory` only re-renders its hosted
/// SwiftUI content when its `key` changes (CommandemApp.swift's
/// `Coordinator.updateNSView`), not on every AppKit resize tick (a live
/// resize only repositions the already-hosted views via `layout()`). So a
/// mid-drag resize can leave this stale until the next `key`-changing
/// render (switching projects, toggling a super-pane, etc.); it is not
/// reactive to every pixel of a live drag. Initial layout and any
/// `key`-changing state transition still reads it fresh.
struct CoreStageButtonsBar: View {
    static let narrowWidthThreshold: CGFloat = 1000

    /// Pure decision function, kept separate from `body` so a test can
    /// assert the threshold without rendering a View (the "assert
    /// state/controller, not AX discovery" testing doctrine).
    static func fitsStageButtons(windowWidth: CGFloat) -> Bool {
        windowWidth >= narrowWidthThreshold
    }

    @Environment(\.titlebarDensity) private var density
    var windowWidth: CGFloat
    var isActive: (CoreStageDestination) -> Bool
    var onSelect: (CoreStageDestination) -> Void

    var body: some View {
        if Self.fitsStageButtons(windowWidth: windowWidth), density.showsStageButtons {
            ForEach(CoreStageDestination.allCases) { destination in
                Button {
                    onSelect(destination)
                } label: {
                    Image(systemName: destination.systemImage)
                }
                .buttonStyle(.borderless)
                .foregroundStyle(isActive(destination) ? Color.accentColor : .secondary)
                .accessibilityIdentifier(destination.accessibilityIdentifier)
                .help(destination.help)
            }
        }
    }
}
