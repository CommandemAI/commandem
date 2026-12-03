import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Behavioural tests for the defects an independent review found in the
/// Discover / Review & Merge / Git rollup / Brief / Insights / Matrix panes.
/// (WorkPaneRoutingTests only scans source text; these exercise the logic.)
@MainActor
final class PaneDefectTests: XCTestCase {

    // MARK: stacked loads (generation guard)

    func testLoadGateRejectsAStaleResultAfterANewerLoadBegan() {
        let gate = LoadGate()
        let older = gate.begin()
        let newer = gate.begin()          // reopen / refresh while the first is in flight
        XCTAssertFalse(gate.isCurrent(older), "an older load must not overwrite a newer one")
        XCTAssertTrue(gate.isCurrent(newer))
    }

    func testLoadGateRejectsEverythingOnceThePaneDisappeared() {
        let gate = LoadGate()
        let t = gate.begin()
        gate.invalidate()
        XCTAssertFalse(gate.isCurrent(t), "a load finishing after close must not touch state")
        XCTAssertFalse(gate.isCurrent(gate.current - 1))
    }

    func testMatrixBusyRefreshIsPlainLanguageAndKeepsTheLastResult() {
        let raw = "commandem: Matrix refresh is already in progress and no compatible cache is available"
        XCTAssertEqual(MatrixLoadMessage.text(raw: raw, hasData: true, title: "Matrix"),
                       "A refresh is running. Showing the last result.")
        XCTAssertEqual(MatrixLoadMessage.text(raw: raw, hasData: false, title: "Matrix"),
                       "A refresh is running. Try again in a moment.")
        XCTAssertFalse(MatrixLoadMessage.text(raw: raw, hasData: false, title: "Matrix")!
            .contains("no compatible cache"), "raw CLI text must not reach the owner")
        // A different failure with data on screen says so over the older graph
        // (audit 2026-12-03: it used to stay silent); without data it is shown.
        XCTAssertEqual(MatrixLoadMessage.text(raw: "boom", hasData: true, title: "Matrix"),
                       "Couldn't refresh the Matrix. Showing the last result.")
        XCTAssertEqual(MatrixLoadMessage.text(raw: " boom \n", hasData: false, title: "Matrix"), "boom")
        XCTAssertEqual(MatrixLoadMessage.text(raw: "", hasData: false, title: "Matrix"),
                       "Couldn't load the Matrix.")
    }

    // MARK: Matrix read failures (audit 2026-12-03, source review item 5)

    func testAnUndecodableMatrixReadIsAnErrorNotABlankGraph() {
        let r = MatrixLoadResolution.resolve(ok: true, output: "{\"nodes\": [", combined: "", hasData: false, title: "Matrix")
        XCTAssertNil(r.graph)
        XCTAssertEqual(r.error, "Couldn't read the Matrix. Its output was not valid.")
    }

    func testAnUndecodableRefreshOverAnOlderGraphSaysSo() {
        let r = MatrixLoadResolution.resolve(ok: true, output: "garbage", combined: "", hasData: true, title: "Matrix")
        XCTAssertNil(r.graph)
        XCTAssertNil(r.error)
        XCTAssertEqual(r.notice, "Couldn't read the refreshed Matrix. Showing the last result.")
    }

    func testAFailedRefreshOverAnOlderGraphSaysSo() {
        let r = MatrixLoadResolution.resolve(ok: false, output: "", combined: "boom", hasData: true, title: "Matrix")
        XCTAssertEqual(r.notice, "Couldn't refresh the Matrix. Showing the last result.")
    }

    func testAReadableEmptyMatrixIsAGraphNotAFailure() {
        let r = MatrixLoadResolution.resolve(ok: true, output: "{\"nodes\":[],\"edges\":[]}", combined: "", hasData: false, title: "Matrix")
        XCTAssertEqual(r.graph?.nodes.count, 0)
        XCTAssertNil(r.error)
        XCTAssertNil(r.notice)
    }

    // MARK: unsaved Brief text

    func testBriefDraftIsDirtyOnlyWhenTheTextDiffersFromWhatIsSaved() {
        var d = BriefDraft(saved: "a", current: "a")
        XCTAssertFalse(d.isDirty)
        d.current = "ab"
        XCTAssertTrue(d.isDirty)
        d.markSaved()
        XCTAssertFalse(d.isDirty)
    }

    func testDirtyBriefAsksBeforeAUserCloseAndCleanBriefClosesAtOnce() {
        let host = WorkPaneHost()
        var closed = 0
        host.close = { closed += 1 }
        var draft = BriefDraft(saved: "x", current: "x")
        host.hasUnsavedWork = { draft.isDirty }
        host.requestClose()
        XCTAssertEqual(closed, 1, "clean: closes at once")
        draft.current = "x edited"
        host.requestClose()
        XCTAssertEqual(closed, 1, "dirty Brief must keep the pane")
        XCTAssertTrue(host.confirmingDiscard, "and raise the chrome's confirmation")
        host.cancelDiscard()
        XCTAssertEqual(closed, 1)
        draft.markSaved()
        host.requestClose()
        XCTAssertEqual(closed, 2)
    }

    func testConfirmedDiscardClearsTheStashSoTheDiscardedTextIsNotRestored() {
        let host = WorkPaneHost()
        host.close = {}
        BriefDraftStash.stash("discarded text")
        host.onDiscard = { BriefDraftStash.clear() }
        host.confirmDiscard()
        XCTAssertNil(BriefDraftStash.take(), "a confirmed Discard must not come back on the next open")
        host.reset()
        XCTAssertNil(host.onDiscard, "reset drops the hook so it cannot leak into the next pane")
    }

    func testBriefStashSurvivesAForcedDismissalAndIsTakenOnce() {
        BriefDraftStash.clear()
        BriefDraftStash.stash("unsaved text")
        XCTAssertEqual(BriefDraftStash.take(), "unsaved text")
        XCTAssertNil(BriefDraftStash.take(), "restored once, not on every open")
    }

    func testBriefAndDiscoverUseTheHelperMechanismsNotTheirOwn() throws {
        func read(_ n: String) throws -> String {
            let url = URL(fileURLWithPath: #filePath)
                .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
                .appendingPathComponent("Sources/CommandemMenuBar/\(n)")
            return try String(contentsOf: url, encoding: .utf8)
        }
        let brief = try read("BriefDialog.swift")
        XCTAssertTrue(brief.contains("paneHost?.hasUnsavedWork = { draft.isDirty }"))
        XCTAssertFalse(brief.contains("closeGuard"))
        let discover = try read("DiscoverView.swift")
        XCTAssertTrue(discover.contains("paneHost?.escapeConsumer"))
        XCTAssertFalse(discover.contains("onExitCommand"), "one Esc mechanism: the helper's")
        XCTAssertFalse(try read("SuperPane.swift").contains("closeGuard"))
    }

    func testDiscoverAndMatrixRebuildWhenTheCommandemPathResolves() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift")
        let w = try String(contentsOf: url, encoding: .utf8)
        XCTAssertTrue(w.contains(#"case .discover, .matrix: return "\(pane.rawValue)|\(model.commandemPath ?? "")""#))
    }

    // MARK: closures stored on a pane view (the idle re-render defect)

    /// Names of stored properties whose value is a function type.
    private func closureFields(_ value: Any) -> [String] {
        Mirror(reflecting: value).children.compactMap { child in
            String(describing: type(of: child.value)).contains("->") ? child.label : nil
        }
    }

    private struct ClosureProbe: View {
        var onSomething: () -> Void
        var body: some View { Text("x") }
    }

    func testTheClosureCheckCanSeeAClosureField() {
        // Control: a check that has never been red proves nothing.
        XCTAssertEqual(closureFields(ClosureProbe(onSomething: {})), ["onSomething"])
    }

    func testNoPaneViewStoresAClosureInPaneMode() throws {
        let host = WorkPaneHost()
        let model = CommandemModel()
        let data = try JSONDecoder().decode(SessionGraphData.self,
            from: Data(#"{"nodes":[{"id":"s1","title":"t","root":true,"source":"codex","project":"P"}],"edges":[]}"#.utf8))
        XCTAssertEqual(closureFields(DiscoverView(commandemPath: nil, model: model, paneHost: host)), [])
        XCTAssertEqual(closureFields(BranchReviewView(model: model, paneHost: host)), [])
        XCTAssertEqual(closureFields(GitRollupView(model: model, paneHost: host)), [])
        XCTAssertEqual(closureFields(BriefEditorView(model: model, paneHost: host)), [])
        XCTAssertEqual(closureFields(InsightsView(model: model, paneHost: host)), [])
        XCTAssertEqual(closureFields(AllSessionsGraphView(commandemPath: nil, preview: data,
                                                          actions: MatrixPaneActions(), paneHost: host)), [])
        // The closure-taking convenience init must not leave closures on the view either.
        XCTAssertEqual(closureFields(AllSessionsGraphView(commandemPath: nil, preview: data,
                                                          onSelectProject: { _ in })), [])
    }

    // MARK: measured parent-churn (reported; see the caveat in PaneRowBodyEvalTests)

    final class Driver: ObservableObject { @Published var n = 0 }

    struct Harness: View {
        @ObservedObject var driver: Driver
        let data: SessionGraphData
        let actions: MatrixPaneActions
        let host: WorkPaneHost
        let stable: Bool
        var body: some View {
            VStack {
                Text("tick \(driver.n)")
                if stable {
                    AllSessionsGraphView(commandemPath: nil, preview: data, actions: actions, paneHost: host)
                } else {
                    // What the window did before: fresh closures every evaluation.
                    AllSessionsGraphView(commandemPath: nil, preview: data,
                                         onSelectProject: { _ in }, onOpenSession: { _ in }, paneHost: host)
                }
            }
        }
    }

    private func evals(_ name: String) -> Int {
        for item in RenderWatch.evalReport(top: 500).components(separatedBy: ", ") {
            if item.hasPrefix(name + " x"), let n = Int(item.dropFirst(name.count + 2)) { return n }
        }
        return 0
    }

    private func graphEvalsAfterParentChurn(stable: Bool, bumps: Int) throws -> Int {
        let data = try JSONDecoder().decode(SessionGraphData.self,
            from: Data(#"{"nodes":[{"id":"s1","title":"t","root":true,"source":"codex","project":"P"},{"id":"s2","title":"u","root":false,"source":"claude","project":"Q"}],"edges":[]}"#.utf8))
        let driver = Driver()
        let hosting = NSHostingView(rootView: Harness(driver: driver, data: data, actions: MatrixPaneActions(),
                                                      host: WorkPaneHost(), stable: stable))
        hosting.frame = NSRect(x: 0, y: 0, width: 650, height: 560)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        let before = evals("AllSessionsGraphView")
        for _ in 0..<bumps {
            driver.n += 1
            hosting.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
        }
        return evals("AllSessionsGraphView") - before
    }

    func testMatrixDoesNotReevaluateWithTheParentWhenItsInputsAreStable() throws {
        let stable = try graphEvalsAfterParentChurn(stable: true, bumps: 20)
        let fresh = try graphEvalsAfterParentChurn(stable: false, bumps: 20)
        print("PANE-CHURN matrix body evals over 20 parent changes: stable=\(stable) fresh-closures=\(fresh)")
        XCTAssertLessThan(stable, fresh,
                          "stable inputs must evaluate the Matrix body less than fresh closures do")
        XCTAssertLessThanOrEqual(stable, 2, "stable inputs: the Matrix body should be skipped")
    }
}
