import SwiftUI

// NeedsYouView: the unified (owner request) destination (owner decision
// 2026-10-28, Option C from the menu-redundancy audit -- see
// ~/Library/Application Support/commandem/orchestration/evidence/
// menu-redundancy-20261028/{INVENTORY,PROPOSAL}.md and this workbench's
// own docs/design-needs-you-view.md affordance ledger).
//
// Trigger: the owner reported "there seems to be redundancy in some of the
// menu options.. like there's a pending notifications button and an inbox
// and a notification button" -- three adjacently-placed titlebar icons
// (Inbox tray.full, Notifications bell, Approvals hand.raised), each
// independently badged, each duplicated again into the overflow menu and
// onto Home.
//
// Mechanism (per PROPOSAL.md's "conceptual difference that actually
// exists"): there are genuinely two jobs, not three. "Act on this now"
// (approvals + inbox work items -- `commandem inbox --json` already folds
// approvals in) and "what happened while I wasn't looking" (the
// notification history, a superset with its own dismiss/preference
// state). Approvals is not a third category; it is the sharpest, richest
// kind of inbox row. This view keeps the real distinction (hence three
// TABS) while presenting ONE destination, ONE badge, ONE titlebar icon.
//
// Each tab reuses its EXISTING content view unchanged in substance --
// ApprovalsInboxView (rich ApprovalCard + keyboard flow), InboxView (the
// keyboard-driven, Equatable-row work queue), NotificationCenterView (the
// history/dismiss/preference machinery) -- via each view's own `embedded`
// seam. Nothing here converts a row list into a document, and nothing
// here adds a Picker/Menu to a frequently-changing view: the tab switcher
// below is a plain Button row, matching CoreStageButtonsBar's own
// render-doctrine-compliant pattern (CLAUDE.md's render-performance
// doctrine: "keep expensive AppKit-backed leaves out of any view that
// subscribes to frequently-changing state").
//
// RENAMED 2026-10-29 (owner decision): the combined destination's own
// user-facing title is now "Inbox", not "Needs You" -- and because its
// middle tab was ALSO called "Inbox", that inner tab is now "Review" (it
// is the work/review queue; Home already called it the "Review queue").
// The Swift type name (`NeedsYouView`/`NeedsYouTab`/`NeedsYouCount`) and
// every internal identifier (accessibilityIdentifier strings, the
// `pendingWindowCommand`/`NeedsYouTab.inbox` case name, this file's own
// name) are UNCHANGED -- only the strings a user actually reads moved.
enum NeedsYouTab: String, CaseIterable, Identifiable, Equatable {
    case approvals, inbox, notifications

    var id: String { rawValue }

    var title: String {
        switch self {
        case .approvals: "Approvals"
        // Renamed from (owner request) to (owner request) 2026-10-29 (owner decision):
        // the outer combined super-pane took the "Inbox" name this tab
        // used to have, so this middle tab (the work/review queue -- Home
        // already calls it the "Review queue") is now "Review" to avoid
        // the two colliding.
        case .inbox: "Review"
        case .notifications: "Notifications"
        }
    }

    var systemImage: String {
        switch self {
        case .approvals: "hand.raised"
        case .inbox: "tray.full"
        case .notifications: "bell"
        }
    }

    var accessibilityIdentifier: String { "needsyou.tab.\(rawValue)" }

    /// Pure decision (no view, no model instance required): which tab
    /// NeedsYouView opens to when no explicit tab is requested. Urgency
    /// order per the owner's spec (owner request): a live pending tool
    /// approval is blocking an agent turn right now, so it always wins;
    /// otherwise a non-empty inbox (review_total already folds approvals
    /// in -- see NeedsYouCount's doc comment -- so a positive total with
    /// zero live approvals means a NON-approval item, e.g. a plan or a
    /// killed run, is what's waiting); otherwise unread notification
    /// history. All three empty is the one stable fallback (Approvals),
    /// so the default is never "whichever tab happens to be empty".
    static func defaultTab(pendingApprovals: Int, reviewTotal: Int?, notificationCount: Int) -> NeedsYouTab {
        if pendingApprovals > 0 { return .approvals }
        if (reviewTotal ?? 0) > 0 { return .inbox }
        if notificationCount > 0 { return .notifications }
        return .approvals
    }
}

/// ONE titlebar badge count, replacing three independently-sourced,
/// disagreeing numbers (INVENTORY.md section 0: `model.pendingApprovals
/// .count`, `model.reviewTotal`, `model.notificationCount`).
///
/// Trigger: the design brief's own constraint -- "one titlebar button with
/// ONE count... the notification-history count must not inflate it."
///
/// Mechanism: `cmd/commandem/inbox.go`'s `reviewQueueTotal` already folds
/// every pending approval INTO `review_total` (`gatherInbox` calls
/// `inboxApprovals()`), so `model.reviewTotal` is already a de-duplicated
/// "approvals + inbox action items" base -- no new Go field or endpoint is
/// needed (the lane-rules constraint: don't change Go contracts unless
/// necessary). But `reviewTotal` is a polled/stream SNAPSHOT value that
/// can lag a few seconds behind `model.pendingApprovals`, which the chat
/// stream's `approvals` event updates the INSTANT a tool call blocks.
/// Taking the larger of the two never under-counts the moment a fresh
/// approval lands (it only ever reads the two actionable fields), and
/// never reaches for `model.notificationCount` at all -- that field is a
/// strict superset (history + per-category preference + locally
/// dismissed/seen state, see NotificationCenterView.swift's own doc
/// comment) and must not inflate the actionable badge.
enum NeedsYouCount {
    static func badge(pendingApprovals: Int, reviewTotal: Int?) -> Int {
        max(pendingApprovals, reviewTotal ?? 0)
    }
}

struct NeedsYouView: View {
    let model: CommandemModel
    // `tab` is an EXTERNALLY-OWNED Binding (CommandemWindow's own
    // `needsYouTab` @State), not a locally-seeded @State. Trigger: the
    // first live-snapshot run of this view (live-09-notification-center
    // vs live-09b-needsyou-approvals) produced BYTE-IDENTICAL PNGs --
    // proof the "approvals" entry point was not actually switching tabs
    // while the pane was already open. Mechanism: the pane stays mounted
    // across repeated `openNeedsYou(tab)` calls (`needsYouActive` never
    // toggles false->true->false between them), so SwiftUI never
    // re-invokes NeedsYouView's initializer -- a one-time `@State
    // initialValue: initialTab` seed is read exactly once, at the pane's
    // FIRST mount, and every later `openNeedsYou(.inbox)`/`(.approvals)`
    // call while it is still open silently no-ops on tab selection. A
    // Binding reflects the owner's state reactively on every change,
    // fixing this for both an already-open pane and a fresh one.
    @Binding var tab: NeedsYouTab
    var onOpenProject: ((String) -> Void)? = nil
    var onOpenReview: ((String, Int) -> Void)? = nil
    var onClose: () -> Void = {}
    // Fixture seams for the snapshot harness -- render each tab without a
    // live fetch, mirroring ApprovalsInboxView/InboxView/
    // NotificationCenterView's own existing `preview` seams.
    var inboxPreview: [CommandemInbox.Item]? = nil
    var notificationsPreview: [NotifItem]? = nil
    /// Read-only raw items outside this window’s visible project scope.
    var inboxOnlyItems: [NeedsYouInboxOnlyItem] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            NeedsYouTabBar(tab: $tab, counts: tabCounts,
                incomplete: model.effectiveReviewProjection.isComplete ? [] : [.inbox])
            Divider()
            content
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var tabCounts: [NeedsYouTab: Int] {
        [.approvals: model.pendingApprovals.count,
         .inbox: model.needsYou.isKnown ? model.needsYou.itemCount : (model.effectiveReviewTotal ?? 0),
         .notifications: model.notificationCount]
    }

    private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: "bell.badge").foregroundStyle(Color.accentColor)
            Text("Inbox").font(.headline)
            Spacer()
            Button {
                onClose()
            } label: {
                Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary).font(.title3)
            }
            .buttonStyle(.borderless)
            .keyboardShortcut(.cancelAction)
            .help("Close Inbox (Esc)")
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
    }

    @ViewBuilder private var content: some View {
        switch tab {
        case .approvals:
            ApprovalsInboxView(model: model, embedded: true)
        case .inbox:
            InboxView(model: model, onOpenProject: onOpenProject, preview: inboxPreview, embedded: true,
                      inboxOnlyItems: inboxOnlyItems)
        case .notifications:
            NotificationCenterView(
                model: model,
                onOpenProject: onOpenProject ?? { _ in },
                onOpenReview: onOpenReview ?? { _, _ in },
                preview: notificationsPreview)
        }
    }
}

/// Equatable-friendly tab-bar row: plain Buttons, no Picker/Menu (see this
/// file's header doc comment for why -- mirrors CoreStageButtonsBar).
struct NeedsYouTabBar: View {
    @Binding var tab: NeedsYouTab
    let counts: [NeedsYouTab: Int]
    var incomplete: Set<NeedsYouTab> = []

    var body: some View {
        HStack(spacing: Space.md) {
            ForEach(NeedsYouTab.allCases) { t in
                Button {
                    tab = t
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: t.systemImage)
                        Text(t.title)
                        if let n = counts[t], n > 0 {
                            Text("\(n)" + (incomplete.contains(t) ? "+" : ""))
                                .font(.caption2.weight(.semibold))
                                .padding(.horizontal, 5).padding(.vertical, 1)
                                .background(Capsule().fill(Color.secondary.opacity(0.2)))
                        }
                    }
                }
                .buttonStyle(.borderless)
                .foregroundStyle(tab == t ? Color.accentColor : .secondary)
                .accessibilityIdentifier(t.accessibilityIdentifier)
            }
            Spacer()
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
    }
}
