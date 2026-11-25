import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Scaffolding for the WorkPane super-pane helper (SuperPane.swift). Each
/// converted view adds its case to `WorkPane` and extends the entry-point
/// scan below. The window wiring is pinned by source scans because
/// CommandemWindow.body is at the type-check ceiling and cannot be hosted.
final class WorkPaneRoutingTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testEveryPresentablePaneHasAUniqueCommandAndTheCloseCommandIsDistinct() {
        let commands = WorkPane.presentable.map(\.command)
        XCTAssertEqual(Set(commands).count, commands.count)
        XCTAssertFalse(commands.contains(WorkPane.closeCommand))
        for pane in WorkPane.presentable {
            // "agents" is the one alias: its frozen command lands on the Bridge.
            XCTAssertEqual(WorkPane.forCommand(pane.command), pane == .agents ? .bridge : pane)
            XCTAssertFalse(pane.title.isEmpty)
            XCTAssertFalse(pane.icon.isEmpty)
        }
        XCTAssertNil(WorkPane.forCommand("not-a-pane"))
        XCTAssertNil(WorkPane.forCommand(WorkPane.closeCommand))
    }

    func testDesignMenuAndWindowCommandOpenTheSharedDesignDraft() throws {
        XCTAssertEqual(WorkPane.forCommand("design"), .design)
        let window = try source("CommandemWindow.swift")
        XCTAssertTrue(window.contains("Button { openWorkPane(.design) }"))
        XCTAssertTrue(window.contains("case .design: return AnyView(DesignPaneView(draft: designDraft, model: model, paneHost: workPaneHost))"))
    }

    func testThePlaceholderIsNeverRoutable() {
        XCTAssertNil(WorkPane.forCommand(WorkPane._placeholderNeverPresented.command))
        XCTAssertFalse(WorkPane.presentable.contains(._placeholderNeverPresented))
    }

    func testSelectingAProjectLeavesAPaneButNothingElseDoes() {
        let any = WorkPane._placeholderNeverPresented
        XCTAssertTrue(WorkPane.shouldDismiss(onSelection: "Commandem", current: any))
        XCTAssertFalse(WorkPane.shouldDismiss(onSelection: nil, current: any))
        XCTAssertFalse(WorkPane.shouldDismiss(onSelection: "Commandem", current: nil))
    }

    @MainActor
    func testPaneHostIsAStableReferenceThatCloses() {
        let host = WorkPaneHost()
        var closed = 0
        host.close = { closed += 1 }
        host.close(); host.close()
        XCTAssertEqual(closed, 2)
    }

    /// One state, mounted once inside the EXISTING overlay, opened only through
    /// openWorkPane, closed by every sibling opener, routed by pendingWindowCommand.
    func testWindowWiringIsSingleInstanceAndExclusive() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertEqual(w.components(separatedBy: "@State private var workPane: WorkPane?").count - 1, 1)
        XCTAssertEqual(w.components(separatedBy: "@State private var workPaneHost = WorkPaneHost()").count - 1, 1)
        XCTAssertEqual(w.components(separatedBy: "workPaneContent(workPane)").count - 1, 1)
        XCTAssertTrue(w.contains("if let workPane { workPaneContent(workPane) }"))
        XCTAssertTrue(w.contains("case WorkPane.closeCommand: closeWorkPane()"))
        XCTAssertTrue(w.contains("case let c where WorkPane.forCommand(c) != nil:"))
        XCTAssertTrue(w.contains("WorkPane.shouldDismiss(onSelection: sel, current: workPane)"))
        let open = try XCTUnwrap(w.range(of: "private func openWorkPane"))
        let openBody = String(w[open.lowerBound...].prefix(420))
        for flag in ["homeActive = false", "weekActive = false", "settingsActive = false", "needsYouActive = false"] {
            XCTAssertTrue(openBody.contains(flag), flag)
        }
        for opener in ["private func showSettingsPane", "private func openWeek", "private func openNeedsYou"] {
            let r = try XCTUnwrap(w.range(of: opener), opener)
            XCTAssertTrue(String(w[r.lowerBound...].prefix(420)).contains("workPane = nil"), opener)
        }
        // The stored Home route continues to open the Bridge work pane.
        let home = try XCTUnwrap(w.range(of: "private func openHome"))
        XCTAssertTrue(String(w[home.lowerBound...].prefix(200)).contains("openWorkPane(.bridge)"))
    }

    /// The helper adds no modifier to the window body: only an `if` inside the
    /// existing overlay closure and state declarations.
    func testHelperIsNotAnExtraOverlayOrSheetOnTheWindow() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertFalse(w.contains(".sheet(isPresented: Binding(get: { workPane"))
        XCTAssertFalse(w.contains(".overlay { workPane") )
        XCTAssertFalse(w.contains("if let workPane { workPaneContent(workPane) }\n                }\n                .overlay"))
    }

    func testChromeHasNoContainerAccessibilityIdentifier() throws {
        let c = try source("SuperPane.swift")
        XCTAssertTrue(c.contains(#".accessibilityIdentifier("workpane.close")"#))
        XCTAssertFalse(c.contains(#".accessibilityIdentifier("workpane.\(title"#))
    }

    // MARK: Helper v2: stable chrome, hand-offs, Esc order, unsaved-work guard

    func testHandoffStepsCloseThePaneBeforeAnySheet() {
        XCTAssertEqual(WorkPaneHandoff.pane(.agents).steps, [.openPane(.agents)], "Agents is a pane now, not a sheet")
        XCTAssertEqual(WorkPaneHandoff.sheet(.profiles).steps, [.closePane, .openSheet(.profiles)])
        XCTAssertEqual(WorkPaneHandoff.approvals.steps, [.openNeedsYouApprovals])
        XCTAssertEqual(WorkPaneHandoff.pane(._placeholderNeverPresented).steps, [.openPane(._placeholderNeverPresented)])
        for sheet: WorkPaneSheet in [.profiles] {
            XCTAssertEqual(WorkPaneHandoff.sheet(sheet).steps.first, .closePane, "\(sheet)")
        }
    }

    @MainActor
    func testHostDispatchesHandoffsToTheOneStableHandler() {
        let host = WorkPaneHost()
        var seen: [WorkPaneHandoff] = []
        host.handoff = { seen.append($0) }
        host.handoff(.pane(.agents)); host.handoff(.approvals)
        XCTAssertEqual(seen, [.pane(.agents), .approvals])
    }

    /// Esc, one step per press: a sheet owns it; then the view's consumer; then
    /// a focused text input resigns; only then the pane closes.
    @MainActor
    func testEscapeOrder() {
        let host = WorkPaneHost()
        var closed = 0
        host.close = { closed += 1 }
        var consumed = true
        host.escapeConsumer = { let c = consumed; consumed = false; return c }
        var focused = true
        var resigned = 0

        host.escape(sheetIsUp: { true }, textInputFocused: { focused }, resignTextInput: { resigned += 1 })
        XCTAssertEqual(closed, 0); XCTAssertEqual(resigned, 0); XCTAssertTrue(consumed, "a nested sheet takes Esc first")

        host.escape(sheetIsUp: { false }, textInputFocused: { focused }, resignTextInput: { resigned += 1; focused = false })
        XCTAssertFalse(consumed, "view consumer first"); XCTAssertEqual(resigned, 0); XCTAssertEqual(closed, 0)

        host.escape(sheetIsUp: { false }, textInputFocused: { focused }, resignTextInput: { resigned += 1; focused = false })
        XCTAssertEqual(resigned, 1, "then the focused text input resigns"); XCTAssertEqual(closed, 0)

        host.escape(sheetIsUp: { false }, textInputFocused: { focused }, resignTextInput: { resigned += 1 })
        XCTAssertEqual(closed, 1, "only a later Esc closes")
    }

    @MainActor
    func testDirtyPaneAsksBeforeUserInitiatedCloseAndCleanPaneDoesNot() {
        let host = WorkPaneHost()
        var closed = 0
        host.close = { closed += 1 }
        host.requestClose()
        XCTAssertEqual(closed, 1); XCTAssertFalse(host.confirmingDiscard, "clean: closes without asking")

        host.hasUnsavedWork = { true }
        host.requestClose()
        XCTAssertEqual(closed, 1, "dirty: does not close"); XCTAssertTrue(host.confirmingDiscard)
        host.cancelDiscard()
        XCTAssertFalse(host.confirmingDiscard); XCTAssertEqual(closed, 1, "Keep editing")
        host.escape(sheetIsUp: { false }, textInputFocused: { false }, resignTextInput: {})
        XCTAssertTrue(host.confirmingDiscard, "Esc on a dirty pane asks too")
        host.confirmDiscard()
        XCTAssertEqual(closed, 2, "Discard closes"); XCTAssertFalse(host.confirmingDiscard)

        host.hasUnsavedWork = { true }; host.escapeConsumer = { true }
        host.reset()
        XCTAssertFalse(host.hasUnsavedWork()); XCTAssertNil(host.escapeConsumer)
    }

    /// The chrome ignores its (fresh-every-time) content closure and compares
    /// only identity inputs, so an unchanged window evaluation rebuilds nothing.
    @MainActor
    func testChromeIsEqualAcrossFreshClosuresAndDiffersOnRealInputs() {
        let host = WorkPaneHost()
        let a = SuperPaneChrome(title: "T", icon: "i", host: host, contentKey: "k") { Text("one") }
        let b = SuperPaneChrome(title: "T", icon: "i", host: host, contentKey: "k") { Text("two") }
        XCTAssertEqual(a, b)
        XCTAssertNotEqual(a, SuperPaneChrome(title: "T", icon: "i", host: host, contentKey: "k2") { Text("one") })
        XCTAssertNotEqual(a, SuperPaneChrome(title: "T2", icon: "i", host: host, contentKey: "k") { Text("one") })
        XCTAssertNotEqual(a, SuperPaneChrome(title: "T", icon: "i", host: WorkPaneHost(), contentKey: "k") { Text("one") })
    }

    func testWindowRoutesUserClosesThroughTheGuard() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains("workPaneHost.handoff = { performWorkPaneHandoff($0) }"))
        XCTAssertTrue(w.contains("{ workPaneHost.requestClose() }"), "sidebar selection asks when dirty")
        XCTAssertTrue(w.contains(".equatable()"))
        let nav = try XCTUnwrap(w.range(of: "private func navigateToProject"))
        XCTAssertTrue(String(w[nav.lowerBound...].prefix(400)).contains("workPaneHost.requestClose()"),
                      "navigating to the already selected project still leaves the pane")
    }

    // MARK: Monitor, Usage, Activity

    func testMonitorUsageActivityCommands() {
        XCTAssertEqual(WorkPane.monitor.command, "monitor")
        XCTAssertEqual(WorkPane.activity.command, "activity")
        XCTAssertEqual(WorkPane.usage.command, "usageDetails")
        // "usage" still means Monitor scoped to Providers, not the Usage pane.
        XCTAssertNil(WorkPane.forCommand("usage"))
    }

    func testMonitorUsageActivityWiring() throws {
        let w = try source("CommandemWindow.swift")
        for gone in ["showMonitor", "showUsage", "showActivity"] {
            XCTAssertFalse(w.contains(gone), "\(gone) sheet state removed")
        }
        // Home merged into the Bridge (Mission m-fd46e6ce): its Usage quick link
        // and the Usage tile open the Usage pane through the pane host.
        let bridge = try source("BridgeDashboardView.swift")
        XCTAssertTrue(bridge.contains("link(\"Usage\", \"chart.bar\") { openPane(.usage) }"), "Bridge usage link")
        let opener = try XCTUnwrap(w.range(of: "private func openUsage(project: String?)"))
        XCTAssertTrue(String(w[opener.lowerBound...].prefix(300)).contains("openWorkPane(.usage)"), "openUsage opens the Usage pane")
        XCTAssertTrue(w.contains("openWorkPane(.activity)"), "activity entry")
        XCTAssertTrue(w.contains("openWorkPane(.monitor)"), "monitor entry")
        XCTAssertTrue(w.contains("case .monitor: workPane == .monitor"), "stage tint")
        // The Monitor and Usage content depend on window state, so they are in the content key.
        XCTAssertTrue(w.contains(#"case .monitor: return "monitor|"#))
        XCTAssertTrue(w.contains(#"case .usage: return "usage|"#))
        let arm = try XCTUnwrap(w.range(of: "// Only stable inputs"))
        let armText = String(w[arm.lowerBound...].prefix(700))
        XCTAssertTrue(armText.contains("paneHost: workPaneHost"))
        XCTAssertFalse(armText.contains("onOpen")); XCTAssertFalse(armText.contains("onClose"))
    }

    func testPaneModeViewsTakeTheStableHostAndNoClosure() throws {
        for (file, fixed) in [("MonitorDialog.swift", "minWidth: inPane ? nil : 980"),
                              ("UsageDialog.swift", "minWidth: inPane ? nil : 920"),
                              ("ActivityDialog.swift", "minWidth: inPane ? nil : 680")] {
            let t = try source(file)
            XCTAssertTrue(t.contains(fixed), file)
            XCTAssertTrue(t.contains("paneHost: WorkPaneHost?"), file)
            XCTAssertTrue(t.contains("if !inPane"), file)
            XCTAssertFalse(t.contains("onClose"), "\(file) takes the stable host, not a closure")
            XCTAssertTrue(t.contains("RenderWatch.tick"), "\(file) is measurable")
        }
        XCTAssertFalse(try source("MonitorDialog.swift").contains("@AppStorage(\""), "no defaults subscription in the main window")
        XCTAssertTrue(try source("ProviderAccountView.swift").contains("UsageView(model: model"), "Settings keeps its sheet")
    }

    // MARK: Agents, Reviews, Automations, Experiments, Runner

    private let group: [WorkPane] = [.agents, .reviews, .automations, .experiments, .runner]

    func testGroupKeepsTheSavedShortcutCommands() {
        XCTAssertEqual(WorkPane.agents.command, "agents")
        XCTAssertEqual(WorkPane.reviews.command, "reviews")
        XCTAssertEqual(WorkPane.automations.command, "automations")
        XCTAssertEqual(WorkPane.experiments.command, "experiments")
        XCTAssertEqual(WorkPane.runner.command, "runner")
        // "agents" is a frozen command string that now lands on the Bridge (R04/R11/R18).
        XCTAssertEqual(WorkPane.forCommand("agents"), .bridge)
        for pane in group where pane != .agents { XCTAssertEqual(WorkPane.forCommand(pane.command), pane) }
    }

    /// The five sheets and their @State are gone; every entry point reaches the one opener.
    func testGroupEntryPointsRouteThroughOpenWorkPane() throws {
        let w = try source("CommandemWindow.swift")
        for flag in ["showAgents", "showRunner", "showExperiments", "showAutomations", "showReviews"] {
            XCTAssertFalse(w.contains(flag), "leftover sheet flag \(flag)")
        }
        for v in ["AgentsView(model: model", "RunnerPanelView(model: model", "AutomationsView(model: model",
                  "ExperimentsView(model: model", "ReviewsDialog(model: model"] {
            XCTAssertEqual(w.components(separatedBy: v).count - 1, 1, "\(v) mounted exactly once")
        }
        XCTAssertTrue(w.contains("PaletteCommand(title: ProductWorkspace.bridge.title) { openWorkPane(.bridge) }"), "palette bridge")
        XCTAssertTrue(w.contains(#"PaletteCommand(title: "Runner settings") { openWorkPane(.runner) }"#), "palette runner")
        XCTAssertTrue(w.contains("PaletteCommand(title: ProductWorkspace.automations.title) { openWorkPane(.automations) }"), "palette automations")
        XCTAssertTrue(w.contains("PaletteCommand(title: ProductWorkspace.experiments.title) { openWorkPane(.experiments) }"), "palette experiments")
        XCTAssertTrue(w.contains("Button { openWorkPane(.bridge) } label: { Label(ProductWorkspace.bridge.title"), "toolbar bridge")
        XCTAssertFalse(w.contains("Button { openWorkPane(.runner) } label"), "toolbar runner is a Bridge header button now (R19)")
        XCTAssertTrue(w.contains("Button { openWorkPane(.automations) } label"), "toolbar automations")
        XCTAssertTrue(w.contains("SidebarAgentRunsPanel(model: model) { openWorkPane(.bridge) }"), "sidebar panel")
        XCTAssertTrue(w.contains("case .agents: return AnyView(AgentsView(model: model, paneHost: workPaneHost))"))
        XCTAssertTrue(w.contains("case .runner: return AnyView(RunnerPanelView(model: model, paneHost: workPaneHost))"))
        XCTAssertTrue(w.contains("case .automations: return AnyView(AutomationsView(model: model, paneHost: workPaneHost))"))
        XCTAssertTrue(w.contains("case .experiments: return AnyView(ExperimentsView(model: model, paneHost: workPaneHost))"))
        // Panes use the stable host reference, never a per-evaluation closure.
        XCTAssertFalse(w.contains("onClose: { closeWorkPane() })\n            case"), "no closure handed to a pane view")
    }

    /// Opening Reviews focused on a PR (Needs You rows, `reviewsFocus:` from the
    /// next-item walker) goes through one function that sets the focus; the
    /// plain "reviews" command clears any earlier focus.
    func testReviewsStillOpensFocusedOnAPR() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains(#"openReviews(focus: "\(project)#\(number)")"#), "Needs You row")
        XCTAssertTrue(w.contains(#"openReviews(focus: String(c.dropFirst("reviewsFocus:".count)))"#), "reviewsFocus: command")
        XCTAssertTrue(w.contains(#"case "reviews": openReviews(focus: nil)"#), "plain reviews clears focus")
        XCTAssertTrue(w.contains(#"PaletteCommand(title: "Peer review workspace") {"#))
        let r = try XCTUnwrap(w.range(of: "private func openReviews(focus: String?)"))
        let body = String(w[r.lowerBound...].prefix(160))
        XCTAssertTrue(body.contains("initialReviewID = focus") && body.contains("openWorkPane(.reviews)"))
        XCTAssertFalse(w.contains(".id(initialReviewID"), "re-focusing must not remount the pane")
        // The plain "reviews" arm must come BEFORE the generic forCommand arm.
        let plain = try XCTUnwrap(w.range(of: #"case "reviews": openReviews(focus: nil)"#))
        let generic = try XCTUnwrap(w.range(of: "case let c where WorkPane.forCommand(c) != nil:"))
        XCTAssertTrue(plain.lowerBound < generic.lowerBound, "plain reviews arm precedes the generic pane arm")
    }

    /// In pane mode each view drops its own title and Done/Close and its fixed frame.
    func testGroupViewsHideOwnChromeAndFixedFramesInPane() throws {
        let files = ["AgentsDialog.swift", "ReviewsDialog.swift", "AutomationsView.swift",
                     "ExperimentsView.swift", "RunnerDialog.swift"]
        for f in files {
            let t = try source(f)
            XCTAssertTrue(t.contains("var paneHost: WorkPaneHost? = nil"), f)
            XCTAssertTrue(t.contains("private var inPane: Bool { paneHost != nil }"), f)
            XCTAssertFalse(t.contains("onClose"), "\(f) must not take a closure")
            XCTAssertTrue(t.contains("minWidth: inPane ? nil"), "\(f) fixed width only outside a pane")
            XCTAssertTrue(t.contains("maxWidth: inPane ? .infinity"), f)
            XCTAssertTrue(t.contains("if !inPane"), "\(f) own title/button hidden in pane")
        }
        let a = try source("AutomationsView.swift")
        XCTAssertTrue(a.contains(".paneHorizontallyScrollable(minWidth: 520, enabled: inPane, showsIndicators: false)"))
    }

    // MARK: group C (Discover, Branch review, Git rollup, Brief, Insights, Matrix)

    private static let groupC: [(WorkPane, String, [String])] = [
        (.discover, "discover", ["showDiscover"]),
        (.branchReview, "reviewMerge", ["showBranchReview"]),
        (.gitRollup, "gitRollup", ["showGitRollup"]),
        (.brief, "brief", ["showBrief"]),
        (.insights, "insights", ["showInsights"]),
        (.matrix, "allGraph", ["showAllGraph"]),
    ]

    func testGroupCKeepsSavedShortcutCommands() {
        for (pane, command, _) in Self.groupC { XCTAssertEqual(pane.command, command, "\(pane)") }
    }

    func testGroupCSheetsAreGoneAndEveryEntryPointOpensThePane() throws {
        let w = try source("CommandemWindow.swift")
        for (pane, command, flags) in Self.groupC {
            for flag in flags {
                XCTAssertFalse(w.contains(flag), "\(flag) sheet state/binding must be removed")
            }
            // The pendingWindowCommand route is automatic through WorkPane.forCommand,
            // so an explicit per-command case would be a stale second route.
            XCTAssertFalse(w.contains("case \"\(command)\":"), "\(command) must route via forCommand only")
            XCTAssertEqual(WorkPane.forCommand(command), pane, "\(command) routes to \(pane)")
            XCTAssertTrue(w.contains("case .\(pane):"), "\(pane) arm in workPaneBody")
        }
        for view in ["DiscoverView(commandemPath: model.commandemPath, model: model)\n",
                     "BranchReviewView(model: model)\n", "GitRollupView(model: model)\n",
                     "BriefEditorView(model: model)\n", "InsightsView(model: model)\n"] {
            XCTAssertFalse(w.contains(view), "no sheet-hosted \(view)")
        }
        // Each arm hands the view the STABLE host reference, never a closure.
        // At least group C's six; other groups' arms share the same reference.
        XCTAssertGreaterThanOrEqual(w.components(separatedBy: "paneHost: workPaneHost").count - 1, 6)
        // Review & Merge is reached from the Review screen's Merge/Reject links and the
        // frozen "reviewMerge" command (Home deep links focus a branch); its own palette
        // and toolbar entries were replaced by Review (R07/R20/R24).
        XCTAssertTrue(w.contains("PaletteCommand(title: ProductWorkspace.review.title) { openWorkPane(.review) }"))
        XCTAssertEqual(ProductPaneName.gitAcrossProjects, "Git across projects")
        XCTAssertEqual(ProductPaneName.standingDirectives, "Standing Directives")
        XCTAssertTrue(w.contains(#"PaletteCommand(title: ProductPaneName.gitAcrossProjects) { openWorkPane(.gitRollup) }"#))
        XCTAssertTrue(w.contains(#"PaletteCommand(title: ProductPaneName.standingDirectives) { openWorkPane(.brief) }"#))
        XCTAssertTrue(w.contains(#"PaletteCommand(title: "Activity chart") { openWorkPane(.insights) }"#))
    }

    /// In pane mode each view hides its own Done/title and drops the fixed sheet frame.
    func testGroupCViewsDeferToTheChromeInPaneMode() throws {
        for file in ["DiscoverView.swift", "BranchReviewDialog.swift", "GitRollupDialog.swift",
                     "BriefDialog.swift", "Insights.swift", "AllSessionsGraphView.swift"] {
            let v = try source(file)
            XCTAssertTrue(v.contains("var paneHost: WorkPaneHost? = nil"), file)
            XCTAssertTrue(v.contains("private var inPane: Bool { paneHost != nil }"), file)
            XCTAssertFalse(v.contains("onClose"), "\(file) must not take a closure (see WorkPaneHost)")
            XCTAssertTrue(v.contains("!inPane"), "\(file) hides own chrome")
            XCTAssertTrue(v.contains("maxHeight: inPane ? .infinity") || v.contains("maxHeight: .infinity)"), file)
        }
        XCTAssertFalse(try source("Insights.swift").contains(".frame(width: 580, height: 480)"))
    }

    // MARK: generation / re-open (behavioural)

    // Only the compile placeholder exists on the bare helper, so "a different
    // pane" is modelled as current == nil (the pane was closed or swapped out).
    private var placeholder: WorkPane { ._placeholderNeverPresented }

    @MainActor
    func testReopeningThePresentedPaneKeepsItsHandlers() {
        let host = WorkPaneHost()
        host.willOpen(placeholder, current: nil)       // first open
        host.escapeConsumer = { true }
        host.hasUnsavedWork = { true }
        let g = host.generation
        host.willOpen(placeholder, current: placeholder) // palette / menu / toolbar re-open
        XCTAssertEqual(host.generation, g, "same pane: same generation")
        XCTAssertNotNil(host.escapeConsumer, "Esc consumer must survive a re-open")
        XCTAssertTrue(host.hasUnsavedWork(), "the unsaved-work guard must survive a re-open")
    }

    @MainActor
    func testOpeningADifferentPaneStartsAFreshGeneration() {
        let host = WorkPaneHost()
        host.willOpen(placeholder, current: nil)
        host.escapeConsumer = { true }
        host.hasUnsavedWork = { true }
        let g = host.generation
        host.willOpen(placeholder, current: nil)        // a different pane (or reopened from nothing)
        XCTAssertEqual(host.generation, g + 1)
        XCTAssertNil(host.escapeConsumer)
        XCTAssertFalse(host.hasUnsavedWork())
    }

    @MainActor
    func testAStaleUnmountCannotWipeTheReplacementPanesGuard() {
        let host = WorkPaneHost()
        host.willOpen(placeholder, current: nil)
        let oldGeneration = host.generation             // the old view read this at mount
        host.willOpen(placeholder, current: nil)        // pane-to-pane swap
        host.escapeConsumer = { true }                  // the new pane's .task ran first
        host.hasUnsavedWork = { true }
        host.reset(generation: oldGeneration)           // the old pane's late onDisappear
        XCTAssertNotNil(host.escapeConsumer)
        XCTAssertTrue(host.hasUnsavedWork())
        host.reset(generation: host.generation)         // the CURRENT pane unmounting
        XCTAssertNil(host.escapeConsumer)
        XCTAssertFalse(host.hasUnsavedWork())
    }

    // MARK: Run Reports, Replay, Context

    func testRunPanesCommandsAndHandoffs() {
        XCTAssertEqual(WorkPane.receipts.command, "receipts")
        XCTAssertEqual(WorkPane.replay.command, "replay")
        XCTAssertEqual(WorkPane.context.command, "context")
        // A pane replaces a pane: no closePane step, never a sheet.
        XCTAssertEqual(WorkPaneHandoff.replay(runID: "r1").steps, [.openReplay(runID: "r1")])
        XCTAssertEqual(WorkPaneHandoff.receipts(filter: "r2").steps, [.openReceipts(filter: "r2")])
    }

    // MARK: Batch 4 review fixes

    func testWindowBreaksTheHostAndMatrixOwnerCyclesWhenItCloses() throws {
        // host -> close/handoff closure -> window value -> its @State host is a
        // retain cycle, and a closure over a struct cannot be weak. The window's
        // existing onDisappear (a real window close) therefore detaches them.
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains("workPaneHost.detachOwner()"))
        XCTAssertTrue(w.contains("matrixPaneActions.detach()"))
    }

    func testMonitorHonoursANewRequestedScopeWhileOpen() throws {
        let m = try source("MonitorDialog.swift")
        XCTAssertTrue(m.contains(".onChange(of: scopeRequest)"),
                      "only the original .task read initialScope; a retarget must apply it")
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains("monitorScopeRequest += 1"))
        XCTAssertTrue(w.contains("|\\(monitorScopeRequest)\""), "the content key carries the request counter")
        // The generic pane-command arm used to capture "monitor" before openMonitor(nil).
        XCTAssertTrue(w.contains("case .monitor: monitorInitialScope = nil"),
                      "a bare monitor command must not reuse the previous scope request")
    }

    func testNoPaneClearsTheEscapeConsumerDirectly() throws {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        for f in try FileManager.default.contentsOfDirectory(atPath: dir.path)
        where f.hasSuffix(".swift") && f != "SuperPane.swift" {
            let text = try String(contentsOf: dir.appendingPathComponent(f), encoding: .utf8)
            XCTAssertFalse(text.contains("escapeConsumer = nil"),
                           "\(f) must use reset(generation:), which rejects a stale teardown")
        }
    }

    func testReplayHasAWayBackToTheStateItWasOpenedFrom() throws {
        let r = try source("ReceiptsView.swift")
        XCTAssertTrue(r.contains(".replayFrom(runID: runID, back: .receipts(filter: filter, period: period))"))
        XCTAssertTrue(r.contains("initialPeriod"), "the period is restored on return")
        let m = try source("MonitorDialog.swift")
        XCTAssertTrue(m.contains(".replayFrom(runID: runID, back: .monitor)"))
        let d = try source("ReplayDoc.swift")
        XCTAssertTrue(d.contains("backTitle"))
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains("case .returnFromReplay"))
    }

    func testSecondReviewFindingsAreWired() throws {
        let plan = try source("RoadmapBoardView.swift")
        XCTAssertTrue(plan.contains("rowActions.detach()"), "Plan's row actions retain the view that owns them")
        XCTAssertFalse(plan.contains(".id(card.planningRevision)"),
                       "re-keying on the planning revision wipes unrelated typed fields")
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(w.contains("WorkPaneAdmission.decide"), "routes must be admitted before replacing a pane")
        XCTAssertTrue(w.contains("guard admit(pane) else { return }"))
        let r = try source("ReceiptsView.swift")
        XCTAssertTrue(r.contains("DebriefOpenPlan.readiness"))
        XCTAssertFalse(r.contains("sheetUp: windows.contains { $0.attachedSheet != nil }"),
                       "the Debrief must not be blocked by another window's sheet")
        for f in ["BriefDialog.swift", "DiscoverView.swift", "MonitorDialog.swift",
                  "ReceiptsView.swift", "RoadmapBoardView.swift"] {
            let text = try source(f)
            XCTAssertTrue(text.contains("claimMount()"), "\(f) must claim a per-mount token")
            XCTAssertFalse(text.contains("= paneHost?.generation") || text.contains("= paneHost.generation"),
                           "\(f) reads the shared per-pane generation, which two mounts of one pane alias")
        }
    }

    func testQuotaPopoversLinkToTheUsagePane() throws {
        let codex = try source("CodexQuotaIndicator.swift")
        XCTAssertTrue(codex.contains("struct SeeUsageDetailsButton"))
        XCTAssertTrue(codex.contains("SeeUsageDetailsButton(model: model, isPresented: isPresented)"),
                      "the Codex popover offers the link")
        let composer = try source("ComposerWeeklyQuotaMeter.swift")
        XCTAssertTrue(composer.contains("SeeUsageDetailsButton(model: model, isPresented: $showDetail)"),
                      "the weekly meter's popover (Claude and Codex) offers the link")
        let chat = try source("CommandemChatPane.swift")
        XCTAssertTrue(chat.contains("model: model)"))
        let settings = try source("ProviderAccountView.swift")
        XCTAssertFalse(settings.contains("SeeUsageDetailsButton"), "Settings omits the link: nothing to route to")
        // The bare "usage" command goes to Monitor's Providers; only "usageDetails" is the pane.
        XCTAssertFalse(codex.contains("pendingWindowCommand = \"usage\""))
    }

    func testRunPanesWindowWiring() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertFalse(w.contains("showReceipts"), "the Run Reports sheet state is gone")
        XCTAssertFalse(w.contains("{ replayRunID != nil }"), "no Replay sheet")
        XCTAssertFalse(w.contains("{ contextOwner != nil }"), "no Context sheet")
        XCTAssertTrue(w.contains("openWorkPane(.receipts)"), "openReceipts routes through the pane opener")
        XCTAssertTrue(w.contains(#"case .receipts:"#) && w.contains("paneHost: workPaneHost"))
        XCTAssertTrue(w.contains(#"case .replay: return "replay|"#), "content key carries the run")
        XCTAssertTrue(w.contains(#"case .context: return "context|"#))
        XCTAssertTrue(w.contains("case .receipts:\n            return \"receipts|"), "content key carries filter, focus, open count and debrief")
        XCTAssertTrue(w.contains("consumePendingWorkPaneInputs(pane)"))
        // The explicit command arms that used to open sheets are gone.
        XCTAssertFalse(w.contains("case \"receipts\":"))
        XCTAssertFalse(w.contains("case \"replay\":"))
        XCTAssertFalse(w.contains("case \"context\":"))
        // The debrief route still lands on Run Reports.
        XCTAssertTrue(w.contains("openReceipts(debrief: id)"))
    }

    func testRunPaneViewsTakeTheStableHost() throws {
        for (file, fixed) in [("ReceiptsView.swift", "minWidth: inPane ? 0 : 640"),
                              ("ReplayDoc.swift", "minWidth: inPane ? 0 : 860"),
                              ("ContextDoc.swift", "minWidth: inPane ? 0 : 900")] {
            let t = try source(file)
            XCTAssertTrue(t.contains(fixed), file)
            XCTAssertTrue(t.contains("paneHost: WorkPaneHost?"), file)
            XCTAssertTrue(t.contains("if !inPane"), file)
            XCTAssertFalse(t.contains("onClose"), file)
            XCTAssertTrue(t.contains("RenderWatch.tick"), file)
            XCTAssertTrue(t.contains("gate.invalidate()"), file)
        }
    }
}
