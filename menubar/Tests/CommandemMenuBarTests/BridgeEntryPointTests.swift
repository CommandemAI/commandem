import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Entry points and live hosting for the Bridge and Review screens
/// (design-review 10 relabel table, mission 1017). Window wiring is pinned by
/// source scans because CommandemWindow.body sits at the type-check ceiling;
/// the pure parts (routing, action mapping, loaders) are asserted directly.
final class BridgeEntryPointTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    // MARK: each entry point opens the right screen

    func testCommandsRouteToTheRightScreen() {
        XCTAssertEqual(WorkPane.forCommand("bridge"), .bridge)
        XCTAssertEqual(WorkPane.forCommand("review"), .review)
        // The frozen "agents" command (saved shortcuts, deep links) lands on the Bridge.
        XCTAssertEqual(WorkPane.forCommand("agents"), .bridge)
        // The branch-focusing route Home uses keeps reaching Review & Merge.
        XCTAssertEqual(WorkPane.forCommand("reviewMerge"), .branchReview)
        XCTAssertEqual(WorkPane.bridge.title, "Bridge")
        XCTAssertEqual(WorkPane.review.title, "Review")
    }

    func testToolbarStageButtonsOpenBridgeAndReview() {
        XCTAssertEqual(CoreStageDestination.bridge.command, "bridge")
        XCTAssertEqual(CoreStageDestination.review.command, "review")
        XCTAssertEqual(CoreStageDestination.allCases.map(\.rawValue), ["plan", "bridge", "review", "monitor", "week"],
                       "the app follows Plan, then Bridge, then Review")
        for d in [CoreStageDestination.bridge, .review] {
            XCTAssertNotNil(WorkPane.forCommand(d.command), "\(d) command must route to a pane")
        }
    }

    func testToolbarHasOneBridgeControlAndKeepsTheLegacyShortcut() throws {
        let window = try source("CommandemWindow.swift")
        let start = try XCTUnwrap(window.range(of: "@ViewBuilder private var titlebarCenterGroup"))
        let end = try XCTUnwrap(window.range(of: "CoreStageButtonsBar(", range: start.upperBound..<window.endIndex))
        let beforeStages = window[start.upperBound..<end.lowerBound]
        let bridgeStages = CoreStageDestination.allCases.filter { WorkPane.forCommand($0.command) == .bridge }
        let legacyButtons = beforeStages.contains(#"accessibilityIdentifier("commandcenter.toolbar.home")"#) ? 1 : 0
        XCTAssertEqual(bridgeStages.count + legacyButtons, 1)
        let alias = try XCTUnwrap(KBCommandAction.palette.first { $0.id == "home" })
        let shortcuts = try XCTUnwrap(window.range(of: "@ViewBuilder private var shortcutButtons"))
        let shortcutEnd = try XCTUnwrap(window.range(of: ".accessibilityHidden(true)", range: shortcuts.upperBound..<window.endIndex))
        let hidden = window[shortcuts.upperBound..<shortcutEnd.upperBound]
        XCTAssertTrue(hidden.contains("""
            Button("") { openHome() }
                            .keyboardShortcut("h", modifiers: [.command, .shift])
            """))
        XCTAssertEqual(alias.command, "home")
        XCTAssertTrue(window.contains(#"case "home": openHome()"#))
        let route = try XCTUnwrap(window.range(of: "private func openHome("))
        let routeEnd = try XCTUnwrap(window.range(of: "private func admit(", range: route.upperBound..<window.endIndex))
        XCTAssertTrue(window[route.upperBound..<routeEnd.lowerBound].contains("openWorkPane(.bridge)"))
    }

    func testPaletteMenuAndKeyBindingEntriesExist() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: ProductWorkspace.bridge.title, command: "bridge")))
        XCTAssertTrue(PaletteTable.rows.contains(PaletteRow(title: ProductWorkspace.review.title, command: "review")))
        XCTAssertTrue(w.contains("Button { openWorkPane(.bridge) } label: { Label(ProductWorkspace.bridge.title"))
        XCTAssertTrue(w.contains("Button { openWorkPane(.review) } label: { Label(ProductWorkspace.review.title"))
        let paneBody = try XCTUnwrap(w.range(of: "private func workPaneBody("))
        let bridgeArm = try XCTUnwrap(w.range(of: "case .bridge:", range: paneBody.upperBound..<w.endIndex))
        let nextArm = try XCTUnwrap(w.range(of: "case .review:", range: bridgeArm.upperBound..<w.endIndex))
        let bridgeRoute = w[bridgeArm.upperBound..<nextArm.lowerBound]
        for input in ["return AnyView(BridgePopOutSlot(model: model, paneHost: workPaneHost,",
                      "coordinationProject: coordinationProject,",
                      "coordinationCache: workbenchLaneCache))"] {
            XCTAssertTrue(bridgeRoute.contains(input), "Bridge entry is missing \(input)")
        }
        let bridgeSlot = try source("PopOutBridge.swift")
        for input in ["BridgePaneView(model: model, paneHost: paneHost, previewInput: ClickWindowCapture.bridge,",
                      "coordinationProject: coordinationProject, coordinationCache: coordinationCache,",
                      "popOut: popOut)"] {
            XCTAssertTrue(bridgeSlot.contains(input), "Bridge slot is missing \(input)")
        }
        // Live Review capture supplies both the queue and its matching diff.
        let reviewEnd = try XCTUnwrap(w.range(of: "case .runner:", range: nextArm.upperBound..<w.endIndex))
        let reviewRoute = w[nextArm.upperBound..<reviewEnd.lowerBound]
        XCTAssertTrue(reviewRoute.contains("ReviewPaneView(model: model, paneHost: workPaneHost"))
        XCTAssertTrue(reviewRoute.contains("previewInput: ClickWindowCapture.review,"))
        XCTAssertTrue(reviewRoute.contains("previewDiff: ClickWindowCapture.reviewDiff ?? .loading"))
        let app = try source("CommandemApp.swift")
        XCTAssertTrue(app.contains(#"Button(ProductWorkspace.bridge.title + "…") { run("bridge") }"#))
        XCTAssertTrue(app.contains(#"Button(ProductWorkspace.review.title + "…") { run("review") }"#))
        let bridge = try XCTUnwrap(KBCommandAction.palette.first { $0.command == "bridge" })
        let review = try XCTUnwrap(KBCommandAction.palette.first { $0.command == "review" })
        XCTAssertEqual(bridge.title, "Bridge")
        XCTAssertEqual(review.title, "Review")
        // Frozen ids keep saved shortcuts working.
        XCTAssertEqual(bridge.id, "agentRuns")
        XCTAssertEqual(review.id, "branchReview")
        let b = try XCTUnwrap(bridge.defaultBinding)
        let r = try XCTUnwrap(review.defaultBinding)
        XCTAssertNotEqual(b, r)
        // No default chord is shared with another command.
        let all = (KBCommandAction.palette + KBCommandAction.navigation).compactMap(\.defaultBinding)
        XCTAssertEqual(all.filter { $0 == b }.count, 1)
        XCTAssertEqual(all.filter { $0 == r }.count, 1)
    }

    func testReplacedEntriesAreGone() throws {
        let w = try source("CommandemWindow.swift")
        for gone in [#"title: "Agent runs""#, #"title: "Runner control""#, #"title: "Review & merge agent branches""#,
                     #"Label("Agents""#, #"Label("Runner""#, #"Label("Review & merge""#,
                     #"Label("Run receipts""#, #"toolbar.receipts"#,
                     "Button { openMonitor(.runs) } label: { Label(\"Run signals\""] {
            XCTAssertFalse(w.contains(gone), "R-table removal still present: \(gone)")
        }
        let app = try source("CommandemApp.swift")
        for gone in ["Agent Runs…", "Queue Runner…", "Branch Review…", "run(\"monitor:runs\")"] {
            XCTAssertFalse(app.contains(gone), gone)
        }
        let kb = try source("KeyBindings.swift")
        XCTAssertFalse(kb.contains("\"Agent runs\""))
        XCTAssertFalse(kb.contains("Agent runs (live monitor)"))
    }

    func testNewLabelsAvoidRetiredScreenNames() {
        let labels = [ProductWorkspace.bridge.title, ProductWorkspace.review.title, ProductWorkspace.bridge.explanation,
                      ProductWorkspace.review.explanation, WorkPane.runner.title]
        for l in labels {
            for word in ["Runs", "Monitor", "Team", "Swarm"] {
                XCTAssertFalse(l.contains(word), "\(l) uses retired word \(word)")
            }
            XCTAssertFalse(l.contains("—"), "no em-dash in a user-facing string")
        }
    }

    // MARK: actions

    private var context: BridgeActionContext {
        BridgeActionContext(runProjects: ["run-1": "Pathem"], squadronProjects: ["sq-1": "Commandem"],
                            pullRequestIDs: ["Pathem#7"], stopWithoutAsking: false)
    }

    func testSquadronStopUsesTheExistingArgumentBuilders() {
        XCTAssertEqual(BridgeActionMap.effect(verb: .stopMember, id: "sq-1/claude-2", context: context),
                       .cli(SquadronStopCommand.member(project: "Commandem", squadron: "sq-1", member: "claude-2"),
                            success: "Stop sent"))
        XCTAssertEqual(BridgeActionMap.effect(verb: .stopSquadron, id: "sq-1", context: context),
                       .stopSquadron(project: "Commandem", squadron: "sq-1", confirm: true))
        var remembered = context
        remembered.stopWithoutAsking = true
        XCTAssertEqual(BridgeActionMap.effect(verb: .stopSquadron, id: "sq-1", context: remembered),
                       .stopSquadron(project: "Commandem", squadron: "sq-1", confirm: false))
        // A squadron that left the list is a message, never a guessed command.
        XCTAssertEqual(BridgeActionMap.effect(verb: .stopSquadron, id: "gone", context: context),
                       .flash("That squadron is no longer listed."))
        XCTAssertEqual(BridgeActionMap.effect(verb: .stopMember, id: "malformed", context: context),
                       .flash("That squadron is no longer listed."))
    }

    func testEveryVerbMapsToAnEffect() {
        for verb in BridgeAction.Verb.allCases {
            // Must not trap, and a CLI effect never carries an empty argument list.
            if case .cli(let args, _) = BridgeActionMap.effect(verb: verb, id: "sq-1/m1", context: context) {
                XCTAssertFalse(args.isEmpty, "\(verb)")
            }
        }
        XCTAssertEqual(BridgeActionMap.effect(verb: .stop, id: "run-1", context: context),
                       .cli(["kill", "--run", "run-1"], success: "Run stopped"))
        XCTAssertEqual(BridgeActionMap.effect(verb: .diff, id: "Pathem#7", context: context), .handoff(.pane(.reviews)))
        XCTAssertEqual(BridgeActionMap.effect(verb: .merge, id: "run-9", context: context), .handoff(.pane(.branchReview)))
        XCTAssertEqual(BridgeActionMap.effect(verb: .allow, id: "appr-1", context: context), .handoff(.approvals))
        XCTAssertEqual(BridgeActionMap.effect(verb: .debrief, id: "run-1", context: context), .debrief("run-1"))
        XCTAssertEqual(BridgeActionMap.effect(verb: .fix, id: "s", context: context), .handoff(.pane(.monitor)))
    }

    // MARK: live data (decoders, no fixtures in the pane)

    func testSquadronListAndPreferenceDecode() {
        let list = #"{"squadrons":[{"id":"sq-1","title":"T","project":"Commandem","open":true,"members":[]}]}"#
        XCTAssertEqual(BridgeLive.decodeSquadrons(list)?.map(\.id), ["sq-1"])
        XCTAssertNil(BridgeLive.decodeSquadrons("not json"), "a failed read is nil, never an empty list")
        XCTAssertTrue(BridgeLive.stopWithoutAsking(prefsJSON: #"{"settings":{"squadron_stop_without_asking":true}}"#))
        XCTAssertTrue(BridgeLive.stopWithoutAsking(prefsJSON: #"{"settings":{"squadron_stop_without_asking":"true"}}"#))
        XCTAssertFalse(BridgeLive.stopWithoutAsking(prefsJSON: #"{"settings":{}}"#))
        XCTAssertFalse(BridgeLive.stopWithoutAsking(prefsJSON: "garbage"))
    }

    func testFinishedAndDecidedCountsComeFromReceiptsAndStayUnknownWithoutThem() {
        let now = BridgeFixtures.now
        let receipts = BridgeFixtures.review.receipts
        let finished = BridgeLive.finished(from: receipts, now: now)
        XCTAssertEqual(finished?.count, 4)
        XCTAssertEqual(finished?.failed, 1)
        XCTAssertEqual(finished?.withBranch, 3)
        XCTAssertNil(BridgeLive.finished(from: nil, now: now), "unread stays nil")
        let decided = ReviewLive.decided(from: receipts, now: now)
        XCTAssertEqual(decided.merged, 1)
        XCTAssertEqual(decided.rejected, 0)
        let noState = ReviewLive.decided(from: receipts.map { var r = $0; r.branch_state = nil; return r }, now: now)
        XCTAssertNil(noState.count, "no branch_state anywhere is unknown, not zero")
    }

    func testFirstBridgeFrameOffersAgentSetupAndAddProject() throws {
        let pane = try source("BridgePane.swift")
        let body = try XCTUnwrap(pane.range(of: "var body: some View"))
        let loadingGate = try XCTUnwrap(pane.range(of: "if let result, firstFrameDone || previewInput != nil",
                                                    range: body.upperBound..<pane.endIndex))
        let firstFrame = pane[body.upperBound..<loadingGate.lowerBound]
        XCTAssertTrue(firstFrame.contains("FirstRunSetupWizard("), "show both choices before dashboard loading completes")
        XCTAssertTrue(firstFrame.contains("fixedInput == nil"), "leave synthetic dashboard fixtures unchanged")
        XCTAssertTrue(firstFrame.contains("scope == .all"), "keep project-scoped Bridge unchanged")
        // The gate (loaded, empty, no feed issue) is behavior-tested in FirstRunSetupGateTests.
        XCTAssertTrue(firstFrame.contains("model.showsFirstRunSetup"), "setup only after the project list loaded empty")
        let model = try source("CommandemModel.swift")
        XCTAssertTrue(model.contains("hasProjectFeedSnapshot && projects.isEmpty && projectFeedIssue == nil"))
        XCTAssertTrue(firstFrame.contains(#"model.queueWindowCommand("add""#), "use the existing Add Project sheet")

        let card = try source("FirstRunAgentSetupCard.swift")
        XCTAssertTrue(card.contains(#"Text("Set up agents")"#))
        XCTAssertTrue(card.contains(#"Button("Add a project""#))
    }

    func testFirstRunInstallerHandsCompletedSelectionToAccountsBeforeSignIn() throws {
        let card = try source("FirstRunAgentSetupCard.swift")
        let advance = try XCTUnwrap(card.range(of: "private func advance("))
        let details = card[advance.lowerBound...]
        let install = try XCTUnwrap(details.range(of: "await wizard.confirmInstall()"))
        let handoff = try XCTUnwrap(details.range(of: "onInstalled(ids.compactMap(agent))"))
        let signIn = try XCTUnwrap(details.range(of: "phase = awaiting == id"))
        XCTAssertLessThan(install.upperBound, handoff.lowerBound)
        XCTAssertLessThan(handoff.upperBound, signIn.lowerBound)
        XCTAssertTrue(details[handoff.upperBound..<signIn.lowerBound].contains("return"))
    }

    func testHostedPanesTakeLiveInputsAndNoFixtures() throws {
        let pane = try source("BridgePane.swift")
        XCTAssertFalse(pane.contains("BridgeFixtures"), "the hosts must not read fixtures")
        XCTAssertFalse(pane.contains("@AppStorage"), "no preference subscription in a pane body")
        XCTAssertTrue(pane.contains("RenderWatch.tick(\"BridgeView\", context: renderContext.inPane(\"bridge\"))"))
        XCTAssertTrue(pane.contains("RenderWatch.tick(\"ReviewView\", context: renderContext.inPane(\"review\"))"))
        // Mission 1374: the Bridge reads squadrons itself, brief first, full after.
        XCTAssertTrue(pane.contains(#"["squadron", "ls", "--json", "--brief"]"#))
        XCTAssertTrue(pane.contains(#"["squadron", "ls", "--json"]"#))
        let store = try source("SquadronStore.swift")
        let listLoader = try XCTUnwrap(store.range(of: "nonisolated static func load(commandemPath:"))
        let listBody = store[listLoader.upperBound...]
        XCTAssertTrue(listBody.contains(#"let args = ["squadron", "ls"]"#))
        XCTAssertTrue(listBody.contains(#"+ ["--json"] + (brief ? ["--brief"] : [])"#))
        XCTAssertTrue(pane.contains("model.needsYou.items"), "the needs-you list is read, never recounted")
    }

    func testDocumentCacheReusesTheBuildForTheSameKey() {
        let cache = BridgeDocCache()
        var builds = 0
        let key = BridgeDocKey(input: BridgeFixtures.idle, scope: "", sections: [], squadrons: [], minute: 1)
        _ = cache.document(key: key) { builds += 1; return BridgeDoc.Document() }
        _ = cache.document(key: key) { builds += 1; return BridgeDoc.Document() }
        XCTAssertEqual(builds, 1)
        let next = BridgeDocKey(input: BridgeFixtures.idle, scope: "", sections: [.running], squadrons: [], minute: 1)
        _ = cache.document(key: next) { builds += 1; return BridgeDoc.Document() }
        XCTAssertEqual(builds, 2, "a changed key rebuilds")
    }

    // MARK: no dead-end controls

    func testNoControlThatCannotWorkIsOffered() {
        for input in [BridgeFixtures.busy, BridgeFixtures.trouble] {
            let plan = BridgePlan.plan(input: input, scope: .all)
            for section in plan.sections {
                for row in section.rows { XCTAssertFalse(row.actions.contains { $0.verb == .fix }, "no Fix with an agent yet") }
            }
        }
        // The live loader never learns the stop state, so Allow runs again stays hidden.
        var live = BridgeFixtures.busy
        live.stopInForce = nil
        XCTAssertFalse(BridgePlan.plan(input: live, scope: .all).showAllowAgain)
        live.stopInForce = true
        XCTAssertTrue(BridgePlan.plan(input: live, scope: .all).showAllowAgain)
    }
}
