import AppKit
import SwiftUI

// WorkPane: working views that open as an elevated SUPER-PANE over the main
// window's detail area, the same presentation Home / Settings / Inbox use
// (sidebar stays, slide-down entrance via Motion.animation, Esc / the x close).
// The enum starts EMPTY: each conversion adds its case.
//
// WHY ONE ENUM: CommandemWindow.body sits at the Swift release type-check
// ceiling, so a converted view must not add a @State, a modifier or an
// overlay to it. One optional `workPane` state, one `if let` inside the
// EXISTING overlay closure and one switch (`workPaneBody`) serve every
// converted view, and "only one pane up at a time" holds by construction.
//
// RULE for leaving a pane: opening any other super-pane (Home, Settings, Week,
// Inbox, another work pane) closes it; selecting a project (sidebar, palette,
// a row inside the pane that navigates) closes it, like Home; Esc / the x close
// it. Unmounting cancels the view's `.task` polls.
//
// RECIPE to convert a view:
//   1. Add a case below with its title, SF Symbol and the existing
//      pendingWindowCommand string (keep it so saved shortcuts keep working).
//   2. In the view, take `paneHost: WorkPaneHost? = nil` (NOT an onClose
//      closure and NOT per-hand-off closures: see WorkPaneHost) and
//      `private var inPane: Bool { paneHost != nil }`. Where it called
//      dismiss(), call `paneHost.close()` when inPane; every hand-off out
//      (open a sheet, another pane, Approvals) is `paneHost.handoff(...)`.
//      A view with unsaved work sets `paneHost.hasUnsavedWork` (and
//      `unsavedWorkSummary`) in onAppear and calls
//      `paneHost.reset(generation:)` in onDisappear with the `paneHost.generation`
//      it read in onAppear (a bare `reset()` can wipe a replacement pane's
//      guard in a pane-to-pane swap); a view that wants Esc to clear a filter sets
//      `paneHost.escapeConsumer`. Esc itself is bound once in the chrome. When
//      inPane hide the view's own Done button and own title (the chrome owns
//      both) and replace any fixed `.frame(minWidth:idealWidth:...)` with
//      maxWidth/maxHeight .infinity.
//   3. The main window can be ~650pt wide beside the sidebar: wrap wide
//      content (toolbar rows, multi-column bodies) in
//      `.paneHorizontallyScrollable(minWidth:enabled: inPane)` so it scrolls
//      instead of pushing the pane past the window edge.
//   4. Keep polls in `.task` (cancelled when the pane unmounts), assign @State
//      only on change, reset per-view state in `.onDisappear`; no Timer or
//      Task outliving the view.
//   5. In CommandemWindow.swift: delete the `.sheet(isPresented:)` and its
//      `@State`; point every entry point (palette, onX callbacks) at
//      `openWorkPane(.case)`; the pendingWindowCommand route is automatic
//      through `WorkPane.forCommand`. Add the case to `workPaneBody`, and
//      give `workPaneContent`'s `contentKey` every input that should rebuild
//      the pane (the chrome is Equatable and ignores its content closure).
//   6. Nested sheets in the view attach to the main window; the pane stays
//      mounted beneath them.
//   7. Do NOT put an accessibilityIdentifier on a container: on a plain stack
//      it propagates to (and hides) the children's own identifiers, which the
//      live harness looks up. SuperPaneChrome's close button is
//      "workpane.close".
//   8. MEASURE IDLE RENDER RATE with RenderWatch before shipping: a list of
//      composed rows (e.g. a 1,500-row table) mounted in the main window must
//      sit near zero renders/s when nothing changes (see WorkPaneHost).
//   9. Snapshot case: render the view inside `SuperPaneChrome` at ~650x560 and
//      at a wide size. LiveSnapshot step: set
//      `model.pendingWindowCommand = case.command`, settle, capture, then
//      `pendingWindowCommand = WorkPane.closeCommand`.
//  10. Extend WorkPaneRoutingTests with the new case's entry points.
enum WorkPane: String, CaseIterable, Identifiable {
    // Cases are added by conversions, e.g.
    //   case monitor
    // with a matching arm in title, icon and command below.
    case _placeholderNeverPresented
    case monitor, usage, activity
    case agents, reviews, automations, experiments, runner
    case discover, branchReview, gitRollup, brief, insights, matrix
    case receipts, replay, context
    case plan
    case bots
    case fleetTerminal
    case credentials
    /// Bridge and Review: the live hosts of BridgeDoc and ReviewDoc (design-review 10).
    case bridge, review

    var id: String { rawValue }

    var title: String {
        switch self {
        case ._placeholderNeverPresented: return ""
        case .monitor: return ProductWorkspace.monitor.title
        case .usage: return "Usage"
        case .activity: return "Log"
        case .agents: return "Agent work"
        case .bridge: return ProductWorkspace.bridge.title
        case .review: return ProductWorkspace.review.title
        case .reviews: return "Peer review"
        case .automations: return ProductWorkspace.automations.title
        case .experiments: return ProductWorkspace.experiments.title
        case .runner: return "Runner settings"
        case .discover: return "Discover"
        case .branchReview: return "Review & Merge"
        case .gitRollup: return ProductPaneName.gitAcrossProjects
        case .brief: return ProductPaneName.standingDirectives
        case .insights: return "Activity"
        case .matrix: return ProductWorkspace.matrix.title
        case .receipts: return "Run Reports"
        case .replay: return ProductWorkspace.replay.title
        case .context: return "Context"
        case .credentials: return "Credentials"
        case .fleetTerminal: return "Fleet terminal"
        case .plan: return "Plan"
        case .bots: return "Bots"
        }
    }

    var icon: String {
        switch self {
        case ._placeholderNeverPresented: return "questionmark"
        case .monitor: return ProductWorkspace.monitor.systemImage
        case .usage: return "chart.bar"
        case .activity: return "clock.arrow.circlepath"
        case .agents: return "brain"
        case .bridge: return ProductWorkspace.bridge.systemImage
        case .review: return ProductWorkspace.review.systemImage
        case .reviews: return "checkmark.seal"
        case .automations: return ProductWorkspace.automations.systemImage
        case .experiments: return ProductWorkspace.experiments.systemImage
        case .runner: return "play.circle"
        case .discover: return "square.grid.2x2"
        case .branchReview: return "arrow.triangle.merge"
        case .gitRollup: return "point.3.connected.trianglepath.dotted"
        case .brief: return "doc.text.magnifyingglass"
        case .insights: return "chart.bar.xaxis"
        case .matrix: return ProductWorkspace.matrix.systemImage
        case .receipts: return "receipt"
        case .replay: return ProductWorkspace.replay.systemImage
        case .context: return "books.vertical"
        case .credentials: return "key"
        case .fleetTerminal: return "terminal"
        case .plan: return "rectangle.3.group"
        case .bots: return "person.3"
        }
    }

    /// The `model.pendingWindowCommand` string that opens this pane.
    var command: String {
        switch self {
        case ._placeholderNeverPresented: return "workPane:placeholder"
        case .monitor: return "monitor"
        case .usage: return "usageDetails"
        case .activity: return "activity"
        // The command string is frozen; forCommand routes it to the Bridge now
        // (R04/R11/R18). The Agent runs pane stays until the fallback is deleted.
        case .agents: return "agents"
        case .bridge: return "bridge"
        case .review: return "review"
        case .reviews: return "reviews"
        case .automations: return "automations"
        case .experiments: return "experiments"
        case .runner: return "runner"
        case .discover: return "discover"
        case .branchReview: return "reviewMerge"
        case .gitRollup: return "gitRollup"
        case .brief: return "brief"
        case .insights: return "insights"
        case .matrix: return "allGraph"
        case .receipts: return "receipts"
        case .replay: return "replay"
        case .context: return "context"
        // Same command the sheet used, so saved shortcuts keep working.
        case .credentials: return "credentials"
        case .fleetTerminal: return "fleetTerminal"
        case .plan: return "roadmapBoard"
        case .bots: return "bots"
        }
    }

    static let closeCommand = "closeWorkPane"

    /// Every real pane; the compile-only placeholder is never routable.
    static var presentable: [WorkPane] { allCases.filter { $0 != ._placeholderNeverPresented } }

    static func forCommand(_ command: String) -> WorkPane? {
        // Saved shortcuts and menus that say "agents" mean the screen that replaced it.
        if command == "agents" { return .bridge }
        return presentable.first { $0.command == command }
    }

    /// What a project selection does while a pane is up: leave it, like Home.
    static func shouldDismiss(onSelection selection: String?, current: WorkPane?) -> Bool {
        selection != nil && current != nil
    }
}

/// Where a pane sends the user next. Pure data, so the mapping to window
/// actions is unit-testable (`steps`) and the window only executes steps.
///
/// MERGE POINT for lane A (agent/claude-panes-a*): Replay and Run Reports are
/// panes now (lane D). Monitor's `.sheet(.replay(runID: x))` and
/// `.sheet(.receipts(filter: x))` hand-offs become `.replay(runID: x)` and
/// `.receipts(filter: x)`; the two WorkPaneSheet cases and their
/// performWorkPaneHandoff arms are gone.
///
/// MERGE POINT (lane order A, B, C): `WorkPaneSheet` names the destinations
/// that are still SHEETS on the window. A lane that converts one to a pane
/// deletes its `WorkPaneSheet` case and its `performWorkPaneHandoff` arm and
/// switches the caller to `.pane(.thatPane)`; nothing else changes.
enum WorkPaneHandoff: Equatable {
    case pane(WorkPane)
    /// Replay for one run / Run Reports filtered to a string. Parameterised
    /// panes cannot be a bare `.pane(...)`: the window sets the pane's inputs,
    /// then opens it.
    case replay(runID: String)
    case receipts(filter: String)
    case sheet(WorkPaneSheet)
    /// The Inbox super-pane on its Approvals tab.
    case approvals
    /// Replay opened from a pane whose state the user will want back (Run
    /// Reports with its filter and period, or Monitor). Replay then offers a
    /// way back to it.
    case replayFrom(runID: String, back: ReplayReturn)
    /// Replay's back control.
    case backFromReplay

    var steps: [WorkPaneStep] {
        switch self {
        // Super-panes replace one another through the window's own opener.
        case .pane(let p): return [.openPane(p)]
        case .replay(let id): return [.openReplay(runID: id)]
        case .receipts(let f): return [.openReceipts(filter: f)]
        case .approvals: return [.openNeedsYouApprovals]
        case .replayFrom(let id, let back): return [.openReplayFrom(runID: id, back: back)]
        case .backFromReplay: return [.returnFromReplay]
        // The pane closes BEFORE a sheet is presented: a sheet is never opened
        // from a closing presentation.
        case .sheet(let s): return [.closePane, .openSheet(s)]
        }
    }
}

enum WorkPaneSheet: Equatable {
    case profiles
}

enum WorkPaneStep: Equatable {
    case closePane
    case openPane(WorkPane)
    case openReplay(runID: String)
    case openReceipts(filter: String)
    case openSheet(WorkPaneSheet)
    case openNeedsYouApprovals
    case openReplayFrom(runID: String, back: ReplayReturn)
    case returnFromReplay
}

/// Where Replay's back control returns to. Run Reports carries its filter and
/// period so the same report is rebuilt (group selection and scroll position are
/// not restored). Monitor restores its last-used scope from its own pref.
enum ReplayReturn: Equatable {
    case receipts(filter: String, period: ReceiptReportPeriod)
    case monitor

    var title: String {
        switch self {
        case .receipts: return "Run Reports"
        case .monitor: return ProductWorkspace.monitor.title
        }
    }
}

/// What the window does when a route (palette, menu, notification) asks to
/// replace the pane that is up. Pure so the order is unit-tested: a sheet
/// attached to the window means the route cannot be answered now (the
/// confirmation could not present, and the pane would be replaced beneath the
/// sheet), unsaved work asks first, anything else opens.
enum WorkPaneAdmission: Equatable {
    case open, askFirst, refuseSheetUp

    static func decide(current: WorkPane?, requested: WorkPane,
                       dirty: Bool, sheetUp: Bool, handoffApproved: Bool) -> WorkPaneAdmission {
        guard let current, current != requested, !handoffApproved else { return .open }
        if sheetUp { return .refuseSheetUp }
        return dirty ? .askFirst : .open
    }
}

/// The ONE stable object a pane view and its chrome share. Everything a pane
/// needs to do to the window goes through it, so no pane view or chrome takes a
/// per-evaluation closure: a closure property is never equal to its previous
/// value, so every CommandemWindow body evaluation (about once a second)
/// would force the pane's body, and every row, to re-render (Plan prototype:
/// 45-47 PlanTableRow renders/s idle). A reference that is the same instance
/// compares equal, so SwiftUI can skip the body.
///
/// Observable only for `confirmingDiscard`, which only the chrome reads.
@MainActor
@Observable
final class WorkPaneHost {
    /// Set once by the window's opener (`openWorkPane`).
    @ObservationIgnored var close: () -> Void = {}
    @ObservationIgnored var handoff: (WorkPaneHandoff) -> Void = { _ in }

    /// The window installs `close`/`handoff` as closures over itself, and the
    /// window holds this host in @State: host -> closure -> window -> host. A
    /// struct cannot be captured weakly, so the cycle is broken explicitly when
    /// the window really closes. The next open re-installs both, so this never
    /// breaks a live pane; it is not tied to a pane's disappearance.
    func detachOwner() {
        close = {}
        handoff = { _ in }
        pendingTransition = nil
    }

    // MARK: Unsaved work guard
    /// A pane with unsaved work (a Brief draft, a Reviews comment, a paid AI
    /// result) sets this. User-initiated closes (x, Esc, selecting a project)
    /// then ask before closing. Programmatic hand-offs close without asking:
    /// the pane chose them.
    @ObservationIgnored var hasUnsavedWork: () -> Bool = { false }
    @ObservationIgnored var unsavedWorkSummary: String = "This pane has unsaved work."
    /// Drives the chrome's confirmation dialog.
    var confirmingDiscard = false

    /// x button / sidebar selection: close, or ask first when dirty.
    func requestClose() {
        if hasUnsavedWork() { confirmingDiscard = true } else { close() }
    }

    /// Called when the owner confirms (owner request) (before closing), so a pane can
    /// drop any copy it keeps for forced dismissals (Brief's draft stash).
    @ObservationIgnored var onDiscard: (() -> Void)?

    /// The dialog's "Discard": close regardless, or carry on to the route that
    /// asked (a palette/notification open of another pane) when one is pending.
    func confirmDiscard() {
        confirmingDiscard = false
        onDiscard?()
        if let go = pendingTransition {
            pendingTransition = nil
            go()
        } else {
            close()
        }
    }

    func cancelDiscard() {
        confirmingDiscard = false
        pendingTransition = nil
    }

    // MARK: Transition admission
    /// A non-pane route (palette, menu, notification) that would replace this
    /// pane while it holds unsaved work. Kept so "Discard and continue" still
    /// opens what was asked for and "Keep editing" drops it. Cleared on detach.
    @ObservationIgnored var pendingTransition: (() -> Void)?
    /// True while the window executes a hand-off the pane itself chose: those
    /// close without asking (see `hasUnsavedWork`).
    @ObservationIgnored var approvingHandoff = false

    /// Ask first for `go`; returns false (caller proceeds) when nothing is at risk.
    func askBeforeTransition(_ go: @escaping () -> Void) -> Bool {
        guard hasUnsavedWork() else { return false }
        pendingTransition = go
        confirmingDiscard = true
        return true
    }

    /// Hand the window a fresh mount token. Every mounted pane instance claims
    /// one when it installs its handlers, so a re-mount of the SAME pane (a new
    /// `.id`, e.g. a second Run Reports notification) is distinguishable from its
    /// predecessor: the predecessor's late `reset(generation:)` is then ignored
    /// instead of wiping the replacement's handlers. Claiming clears the previous
    /// instance's handlers, which is right: they belong to a view going away.
    func claimMount() -> Int {
        generation += 1
        clearHandlers()
        return generation
    }

    // MARK: Pane identity (generation)
    /// Bumped each time a DIFFERENT pane becomes the presented one. A pane view
    /// reads it when it mounts and passes it back to `reset(generation:)`, so
    /// the unmount of a pane that was already replaced cannot wipe the guard
    /// and Esc consumer the new pane just installed.
    @ObservationIgnored private(set) var generation = 0

    /// The window's opener calls this for EVERY open. Re-opening the pane that
    /// is already up (palette, menu, toolbar, shortcut) keeps its handlers: it
    /// is the same mounted view, whose `.task` will not run again. Opening a
    /// different pane (or one from nothing) starts a new generation.
    func willOpen(_ pane: WorkPane, current: WorkPane?) {
        guard current != pane else { return }
        generation += 1
        clearHandlers()
    }

    /// Reset when the pane unmounts so a stale guard never leaks into the next
    /// pane. A view passes the generation it read at mount; a stale value is
    /// ignored. `nil` (legacy callers) resets unconditionally.
    func reset(generation g: Int? = nil) {
        if let g, g != generation { return }
        clearHandlers()
    }

    private func clearHandlers() {
        hasUnsavedWork = { false }
        unsavedWorkSummary = "This pane has unsaved work."
        escapeConsumer = nil
        onDiscard = nil
        confirmingDiscard = false
    }

    // MARK: Esc
    /// A view may absorb Esc (e.g. clear a filter). Returns true when it did.
    @ObservationIgnored var escapeConsumer: (() -> Bool)?

    /// Esc, in this order, one step per press:
    ///   1. a nested sheet or alert owns Esc: do nothing here;
    ///   2. the view's own consumer (clear a filter) ;
    ///   3. a focused text input resigns first (never clears: it may hold work);
    ///   4. close, asking first when there is unsaved work.
    /// The three environment reads are seams so the order is unit-tested.
    func escape(sheetIsUp: () -> Bool = WorkPaneHost.systemSheetIsUp,
                textInputFocused: () -> Bool = WorkPaneHost.systemTextInputFocused,
                resignTextInput: () -> Void = WorkPaneHost.systemResignTextInput) {
        if sheetIsUp() { return }
        if escapeConsumer?() == true { return }
        if textInputFocused() { resignTextInput(); return }
        requestClose()
    }

    static func systemSheetIsUp() -> Bool {
        guard let key = NSApp.keyWindow else { return false }
        return key.isSheet || key.attachedSheet != nil
    }

    static func systemTextInputFocused() -> Bool {
        NSApp.keyWindow?.firstResponder is NSTextView
    }

    static func systemResignTextInput() {
        NSApp.keyWindow?.makeFirstResponder(nil)
    }
}

/// Header + surface shared by every work pane: Home's chrome (title row, x
/// close, hairline + shadow at the sidebar seam, slide-down). Esc is bound once
/// here (see WorkPaneHost.escape); no view handles it.
///
/// Equatable on (title, icon, host identity, contentKey) and applied with
/// `.equatable()`, so a window re-evaluation that changes nothing does not
/// re-run this body or rebuild the pane's content: `content` is deliberately
/// NOT compared (a fresh closure each time). `contentKey` is therefore part
/// of the contract: it MUST change whenever the pane's content should be
/// rebuilt (e.g. "monitor|<scope>").
struct SuperPaneChrome<Content: View>: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let title: String
    let icon: String
    let host: WorkPaneHost
    var contentKey: String = ""
    @ViewBuilder let content: () -> Content

    static func == (a: SuperPaneChrome, b: SuperPaneChrome) -> Bool {
        a.title == b.title && a.icon == b.icon && a.host === b.host && a.contentKey == b.contentKey
    }

    var body: some View {
        let _ = RenderWatch.tick("SuperPaneChrome", context: renderContext)
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: icon).foregroundStyle(Color.accentColor)
                Text(title).font(.headline)
                Spacer()
                Button { host.requestClose() } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary).font(.title3)
                }
                .buttonStyle(.borderless)
                .accessibilityIdentifier("workpane.close")
                .help("Close \(title) (Esc)")
                .background {
                    // The one Esc binding. A nested sheet or alert is its own
                    // key window and takes Esc before this main-window button.
                    Button("") { host.escape() }.keyboardShortcut(.cancelAction)
                        .opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
            Divider()
            content()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .themedSurface(.surface, fallback: .regularMaterial)
        .overlay(alignment: .leading) {
            Rectangle().fill(.black.opacity(0.12)).frame(width: 0.5)
        }
        .shadow(color: .black.opacity(0.18), radius: 16, x: -2)
        .transition(.move(edge: .top).combined(with: .opacity))
        .confirmationDialog("Discard unsaved work?",
                            isPresented: Binding(get: { host.confirmingDiscard },
                                                 set: { if !$0 { host.cancelDiscard() } }),
                            titleVisibility: .visible) {
            Button(host.pendingTransition == nil ? "Discard and close" : "Discard and continue",
                   role: .destructive) { host.confirmDiscard() }
            Button("Keep editing", role: .cancel) { host.cancelDiscard() }
        } message: {
            Text(host.unsavedWorkSummary)
        }
        // No container-level accessibilityIdentifier: see the recipe, item 7.
    }
}

extension View {
    /// Scrolls `self` horizontally when the available width is below
    /// `minWidth` and fills the width otherwise (Spacers still expand), so a
    /// wide toolbar or multi-column body never pushes a pane past the window
    /// edge. With `enabled == false` it is a no-op (sheet / embedded use).
    @ViewBuilder
    func paneHorizontallyScrollable(minWidth: CGFloat, enabled: Bool = true,
                                    showsIndicators: Bool = true) -> some View {
        if enabled {
            ScrollView(.horizontal, showsIndicators: showsIndicators) {
                self.containerRelativeFrame(.horizontal, alignment: .leading) { width, _ in
                    max(width, minWidth)
                }
            }
        } else {
            self
        }
    }
}

/// Cmd-R refresh in a sheet; in a work pane it is dropped because the main
/// window keeps other Cmd-R refresh buttons mounted beneath the pane (Files,
/// Diff), and a duplicate shortcut there is ambiguous. The refresh button
/// itself stays. (Unconvicted precaution: the collision was not reproduced.)
struct PaneAwareRefreshShortcut: ViewModifier {
    let inPane: Bool
    @ViewBuilder func body(content: Content) -> some View {
        if inPane { content } else { content.keyboardShortcut("r", modifiers: .command) }
    }
}

/// Generation guard for a pane's async loads. A pane can be opened, closed and
/// reopened faster than `commandem` returns, and `CommandemExec` does not kill
/// a child when its awaiting Task is cancelled, so an OLDER load can finish
/// AFTER a newer one. `begin()` hands out a ticket; only the newest ticket
/// `isCurrent`. `invalidate()` (pane disappeared) makes every ticket stale.
/// (Identical to lane C's PaneSupport.swift LoadGate: delete that copy on merge.)
@MainActor
final class LoadGate {
    private var generation = 0
    var current: Int { generation }
    func begin() -> Int { generation += 1; return generation }
    func isCurrent(_ ticket: Int) -> Bool { ticket == generation }
    func invalidate() { generation += 1 }
}

extension WorkPane {
    /// The run a Replay/Context command opens. A pending id wins; with none, an
    /// already-open pane keeps its own (a bare command must not blank it), and a
    /// closed pane has nothing to open. Never returns an empty id.
    static func resolveRunInput(pending: String?, current: String?, alreadyOpen: Bool) -> String? {
        if let pending, !pending.isEmpty { return pending }
        if alreadyOpen, let current, !current.isEmpty { return current }
        return nil
    }

    /// What the owner is told when a command names no run.
    var missingInputMessage: String {
        switch self {
        case .replay: return "Name a run to replay."
        case .context: return "Name a run to inspect its context."
        default: return ""
        }
    }
}
