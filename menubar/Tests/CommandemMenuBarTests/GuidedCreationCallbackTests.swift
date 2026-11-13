#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Candidate-only callback controls using the same DEBUG installed-State
/// probe as baseline. Programmatic actual pipeline, not native Create/Done
/// delivery or full Window navigation. The six semantic controls are retained.
@MainActor
final class GuidedCreationCallbackTests: XCTestCase {
    private final class Parent: ObservableObject {
        @Published var presented = true
        var targets: [CreatedProjectOpenTarget] = []
        var actionCountsAtCallback: [Int] = []
        var callbackReadFailed = false
    }
    private struct Root: View {
        @ObservedObject var parent: Parent
        let model: CommandemModel
        let name: String
        let blueprint: String
        let brief: String
        let privateDirectory: String?
        let ledger: URL
        let probe: GuidedCreationFixtureProbe
        var body: some View {
            Color.clear.frame(width: 760, height: 660)
                .sheet(isPresented: $parent.presented) {
                    GuidedNewView(fixtureCreationProbe: probe, model: model,
                        fixtureBlueprints: [GuidedBlueprint(name: blueprint, description: "Synthetic starter.")],
                        fixtureStep: .review, fixtureSelection: blueprint, fixtureName: name,
                        fixtureBrief: brief, privateDemoParentDirectory: privateDirectory,
                        onCreated: { target in
                            parent.targets.append(target)
                            do {
                                let rows = try String(contentsOf: ledger, encoding: .utf8).split(separator: "\n").map {
                                    try JSONDecoder().decode([String].self, from: Data($0.utf8))
                                }
                                parent.actionCountsAtCallback.append(rows.filter { $0 != ["status", "--json"] }.count)
                            } catch { parent.callbackReadFailed = true }
                        })
                        .environment(\.accessibilityEnabled, true)
                }
        }
    }
    private struct RetainedOwnedFixture {
        let parent: Parent
        let model: CommandemModel
        let window: NSWindow
        let host: NSView
        let probe: GuidedCreationFixtureProbe
        let root: URL
        let defaults: UserDefaults
    }
    private static var retainedOwnedFixtures: [RetainedOwnedFixture] = []
    private enum Invalid: Error { case nativeSheet, delivery, probeAdmission }
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private func wait(_ predicate: () throws -> Bool) throws {
        let deadline = ProcessInfo.processInfo.systemUptime + 4
        while ProcessInfo.processInfo.systemUptime < deadline {
            if try predicate() { return }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        throw Invalid.delivery
    }
    private func drain(for seconds: TimeInterval) {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        while ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
    }
    private func requireOffscreen(_ window: NSWindow) throws {
        let frame = window.frame
        guard !window.isKeyWindow, !window.isMainWindow, !frame.isEmpty,
              [frame.minX, frame.minY, frame.width, frame.height].allSatisfy({ $0.isFinite }),
              !NSScreen.screens.contains(where: { $0.frame.intersects(frame) }) else { throw Invalid.nativeSheet }
    }
    private func withWizard(blueprint: String = "workspace-blank", brief: String = "",
        failure: String? = nil, warnQuality: Bool = false, privateMode: Bool = false,
        _ body: (Parent, CommandemModel, NSWindow, URL, String, URL, String, GuidedCreationFixtureProbe) throws -> Void) throws {
        _ = NSApplication.shared
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("guided-completion-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        var retainOwnedFixtureUntilProcessExit = false
        defer {
            if !retainOwnedFixtureUntilProcessExit { try? FileManager.default.removeItem(at: root) }
        }
        let name = "created-fixture-" + UUID().uuidString.lowercased()
        let ledger = root.appendingPathComponent("calls.jsonl")
        let cli = root.appendingPathComponent("fake-commandem")
        let release = root.appendingPathComponent("release-failure")
        let releaseLiteral = String(data: try JSONSerialization.data(withJSONObject: release.path,
            options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        let failureLiteral = try failure.map {
            String(data: try JSONSerialization.data(withJSONObject: $0, options: [.fragmentsAllowed]), encoding: .utf8)!
        } ?? "None"
        let pathLiteral = String(data: try JSONSerialization.data(withJSONObject: ledger.path,
            options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        let fake = """
        #!/usr/bin/python3
        import json, os, sys, time
        args = sys.argv[1:]
        fd = os.open(\(pathLiteral), os.O_WRONLY | os.O_CREAT | os.O_APPEND | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'a') as f:
            f.write(json.dumps(args) + '\\n'); f.flush(); os.fsync(f.fileno())
        if args == ['status', '--json']:
            print('{"sources":{"polaris":[]}}')
            sys.exit(0)
        if not args or args[0] not in ['new', 'health', 'recipe', 'enqueue']:
            sys.exit(91)
        if args[0] == \(failureLiteral):
            deadline = time.monotonic() + 8
            while not os.path.exists(\(releaseLiteral)):
                if time.monotonic() >= deadline:
                    sys.exit(92)
                time.sleep(0.01)
            print('Synthetic hard-step refusal')
            sys.exit(9)
        if args[0] == 'health' and \(warnQuality ? "True" : "False"):
            print('Synthetic remaining quality findings')
            sys.exit(7)
        print('Synthetic planned build task' if args[0] == 'recipe' else 'Synthetic success')
        sys.exit(0)
        """
        try Data(fake.utf8).write(to: cli, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        let suite = "guided-completion-defaults-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active; TestPrefsOverride.active = defaults
        defer {
            if !retainOwnedFixtureUntilProcessExit {
                TestPrefsOverride.active = previous
                defaults.removePersistentDomain(forName: suite)
            }
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in XCTFail("INVALID_OWNER_MIRROR") })
        model.commandemPath = cli.path
        let parent = Parent()
        let probe = GuidedCreationFixtureProbe()
        let projectDir = (privateMode ? root.path : "/Users/dev/Workspaces") + "/" + name
        let host = NSHostingView(rootView: Root(parent: parent, model: model, name: name,
            blueprint: blueprint, brief: brief, privateDirectory: privateMode ? root.path : nil, ledger: ledger, probe: probe)
            .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true))
        host.frame = NSRect(x: 0, y: 0, width: 760, height: 660)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 760, height: 660),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host; window.setIsVisible(true)
        var ownedSheet: NSWindow?
        defer {
            // Same failed-join retention contract as the R2 baseline: release
            // only this fake reply, join first, then uninstall/unmount safely.
            if !FileManager.default.fileExists(atPath: release.path) {
                do {
                    try Data("release\n".utf8).write(to: release, options: [.withoutOverwriting])
                    try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: release.path)
                } catch { XCTFail("INVALID_PROBE_CLEANUP_RELEASE") }
            }
            let joinDeadline = ProcessInfo.processInfo.systemUptime + 4
            while probe.isRunning && ProcessInfo.processInfo.systemUptime < joinDeadline {
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            let joined = !probe.isRunning
            let uninstalled = joined && probe.uninstall()
            if !joined || !uninstalled {
                retainOwnedFixtureUntilProcessExit = true
                Self.retainedOwnedFixtures.append(.init(parent: parent, model: model,
                    window: window, host: host, probe: probe, root: root, defaults: defaults))
                XCTFail(joined ? "INVALID_PROBE_UNINSTALL_FAILED_RETAINED" : "INVALID_PROBE_OWNED_TASK_NOT_JOINED_RETAINED")
                FileHandle.standardError.write(Data("GUIDED_CALLBACK_INVALID owned fixture retained until process exit; no unmount/root deletion\n".utf8))
            } else {
                if let sheet = ownedSheet, window.attachedSheet === sheet {
                    window.endSheet(sheet)
                    sheet.orderOut(nil)
                }
                parent.presented = false
                drain(for: 0.2)
                window.contentView = nil
                window.orderOut(nil)
                window.close()
                drain(for: 0.1)
            }
        }
        try wait {
            guard let sheet = window.attachedSheet else { return false }
            ownedSheet = sheet
            return sheet.contentView != nil
        }
        let sheetWindow = try XCTUnwrap(ownedSheet, "INVALID_NATIVE_SHEET")
        try requireOffscreen(window); try requireOffscreen(sheetWindow)
        _ = try XCTUnwrap(sheetWindow.contentView, "INVALID_NATIVE_SHEET")
        try wait { probe.isInstalled && probe.snapshot?.canCreate == true }
        guard probe.startOnce(), probe.startCount == 1, !probe.startOnce() else { throw Invalid.probeAdmission }
        try body(parent, model, window, ledger, name, release, projectDir, probe)
        try requireOffscreen(window)
        if window.attachedSheet === sheetWindow { try requireOffscreen(sheetWindow) }
    }
    private func calls(_ ledger: URL) throws -> [[String]] {
        guard FileManager.default.fileExists(atPath: ledger.path) else { return [] }
        return try String(contentsOf: ledger, encoding: .utf8).split(separator: "\n").map {
            try JSONDecoder().decode([String].self, from: Data($0.utf8))
        }
    }
    private func hardCalls(_ ledger: URL) throws -> [[String]] {
        try calls(ledger).filter { $0 != ["status", "--json"] }
    }
    private func releaseRefusal(_ probe: GuidedCreationFixtureProbe, ledger: URL,
                                expectedHardCalls: Int, release: URL) throws {
        try wait { try hardCalls(ledger).count == expectedHardCalls
            && probe.snapshot?.creating == true && probe.isRunning }
        try Data("release\n".utf8).write(to: release, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: release.path)
        try wait {
            guard let state = probe.terminalSnapshot else { return false }
            return probe.completionCount == 1 && !probe.isRunning && !state.creating
                && !state.finished && state.canCreate
                && state.progress.last == .fail("Synthetic hard-step refusal")
        }
    }
    private func completed(_ probe: GuidedCreationFixtureProbe, ledger: URL,
                           hardCount: Int, statusCount: Int) throws {
        try wait {
            guard let state = probe.terminalSnapshot else { return false }
            return try probe.completionCount == 1 && !probe.isRunning && state.finished && !state.creating
                && hardCalls(ledger).count == hardCount
                && calls(ledger).filter { $0 == ["status", "--json"] }.count == statusCount
        }
    }
    private func settleDismissal(_ parent: Parent, _ window: NSWindow) {
        let deadline = ProcessInfo.processInfo.systemUptime + 1
        while (parent.presented || window.attachedSheet != nil) && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
    }
    // Named invalid prerequisites throw before the policy assertion. A broken
    // fixture/delivery must never also emit the intended semantic RED.
    private struct RoadmapFirstAdmissionError: Error, CustomStringConvertible {
        let criterion: String
        var description: String { "INVALID_ROADMAP_FIRST_" + criterion }
    }
    private func requireRoadmapFirstAdmission(_ admitted: Bool, _ criterion: String) throws {
        guard admitted else { throw RoadmapFirstAdmissionError(criterion: criterion) }
    }

    // Stable delivered-input contract, not generated-roadmap quality or agent behavior.
    private func assertRoadmapFirstPayload(_ payload: String, reason: String,
                                          file: StaticString = #filePath, line: UInt = #line) {
        let required = [
            "During planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.",
            "After explicit approval, persist the reviewed roadmap before feature implementation.",
            "Do not automatically start or approve agent work.",
        ]
        XCTAssertTrue(required.allSatisfy { payload.contains($0) }, reason, file: file, line: line)
    }

    func testCodingEnqueueCarriesRoadmapFirstInstructions() throws {
        try withWizard(blueprint: "app-cli", brief: "A bounded synthetic tool.") {
            parent, _, window, ledger, name, _, projectDir, probe in
            try completed(probe, ledger: ledger, hardCount: 4, statusCount: 1)
            settleDismissal(parent, window)
            try requireRoadmapFirstAdmission(!parent.presented && window.attachedSheet == nil,
                                             "CODING_DISMISSAL")
            try requireRoadmapFirstAdmission(!parent.callbackReadFailed && parent.targets.count == 1
                && parent.actionCountsAtCallback == [4], "CODING_CALLBACK_ORDER")
            let target = parent.targets[0]
            try requireRoadmapFirstAdmission(target.expectedName == name && target.displayName == name
                && target.directory == projectDir, "CODING_CALLBACK_IDENTITY")
            let actual = try hardCalls(ledger)
            try requireRoadmapFirstAdmission(actual.count == 4, "CODING_BUSINESS_COUNT")
            try requireRoadmapFirstAdmission(actual[0] == ["new", projectDir, "--template", "go"]
                && actual[1] == ["health", name, "--apply"]
                && actual[2] == ["recipe", "run", "app-cli", name, "A bounded synthetic tool."],
                "CODING_BUSINESS_ARGV_AND_BRIEF")
            let enqueue = actual[3]
            try requireRoadmapFirstAdmission(enqueue.count == 3 && enqueue[0] == "enqueue"
                && enqueue[1] == name, "CODING_ENQUEUE_SHAPE")
            try requireRoadmapFirstAdmission(enqueue[2].contains("Synthetic planned build task"),
                                             "CODING_RENDERED_TASK_DELIVERED")
            let all = try calls(ledger)
            try requireRoadmapFirstAdmission(!all.contains {
                ["run", "approve", "runner", "ask", "chat", "conduct", "orchestrate", "autopilot"].contains($0.first ?? "")
            }, "CODING_FORBIDDEN_AUTOMATIC_DISPATCH")
            assertRoadmapFirstPayload(enqueue[2], reason: "NEW_PROJECT_ENQUEUE_MISSING_ROADMAP_FIRST_CONTRACT")
        }
    }

    func testCreationOnlyDoesNotStageRoadmapOrAgentInstructions() throws {
        try withWizard { parent, _, window, ledger, name, _, projectDir, probe in
            try completed(probe, ledger: ledger, hardCount: 1, statusCount: 1)
            settleDismissal(parent, window)
            try requireRoadmapFirstAdmission(!parent.presented && window.attachedSheet == nil,
                                             "CREATION_ONLY_DISMISSAL")
            try requireRoadmapFirstAdmission(!parent.callbackReadFailed && parent.targets.count == 1
                && parent.actionCountsAtCallback == [1], "CREATION_ONLY_CALLBACK_ORDER")
            try requireRoadmapFirstAdmission(parent.targets == [CreatedProjectOpenTarget(
                directory: projectDir, expectedName: name, displayName: name)],
                "CREATION_ONLY_CALLBACK_IDENTITY")
            try requireRoadmapFirstAdmission(try hardCalls(ledger) == [["new", projectDir, "--template", "blank"]],
                                             "CREATION_ONLY_EXACT_BUSINESS")
        }
    }

    func testDesignGoalCarriesRoadmapFirstInstructionsInProductionPlan() throws {
        // PURE existing production construction only; no mounted design input
        // seam, fake CLI delivery, provider or file read is claimed.
        let plan = GuidedCreationPlan(blueprint: "site-landing", name: "synthetic-site",
            projectDir: "/tmp/synthetic-site", brief: "A bounded synthetic site.",
            designRef: "/tmp/synthetic-mockup.html")
        try requireRoadmapFirstAdmission(!plan.creationOnly && plan.actions.count == 3,
                                         "DESIGN_PLAN_SHAPE")
        try requireRoadmapFirstAdmission(plan.actions[0] == .create(["new", "/tmp/synthetic-site", "--template", "astro"])
            && plan.actions[1] == .quality(["health", "synthetic-site", "--apply"]),
            "DESIGN_CREATE_AND_QUALITY_ARGV")
        guard case .design(let actual) = plan.actions[2], actual.count == 5,
              actual[0] == "design", actual[1] == "synthetic-site",
              actual[2] == "/tmp/synthetic-mockup.html", actual[3] == "--goal" else {
            throw RoadmapFirstAdmissionError(criterion: "DESIGN_GOAL_ARGV")
        }
        try requireRoadmapFirstAdmission(actual[4].contains("A bounded synthetic site.")
            && actual[4].contains("commandem recipe show site-landing"), "DESIGN_BRIEF_AND_CONVENTIONS")
        assertRoadmapFirstPayload(actual[4], reason: "NEW_PROJECT_DESIGN_GOAL_MISSING_ROADMAP_FIRST_CONTRACT")
    }

    func testCreateFailureKeepsWizardAndDoesNotPublishTarget() throws {
        try withWizard(failure: "new") { parent, _, window, ledger, _, release, projectDir, probe in
            try releaseRefusal(probe, ledger: ledger, expectedHardCalls: 1, release: release)
            XCTAssertEqual(parent.targets, []); XCTAssertTrue(parent.presented); XCTAssertNotNil(window.attachedSheet)
            XCTAssertEqual(try calls(ledger), [["new", projectDir, "--template", "blank"]])
        }
    }
    func testWorkspaceSuccessPublishesOneExactTargetAfterCreation() throws {
        try withWizard { parent, _, window, ledger, name, _, projectDir, probe in
            try completed(probe, ledger: ledger, hardCount: 1, statusCount: 1)
            settleDismissal(parent, window)
            XCTAssertTrue(!parent.presented && window.attachedSheet == nil, "SUCCESSFUL_CALLBACK_CREATION_LEFT_WIZARD_OPEN")
            XCTAssertFalse(parent.callbackReadFailed)
            XCTAssertEqual(parent.targets, [CreatedProjectOpenTarget(directory: projectDir, expectedName: name, displayName: name)])
            XCTAssertEqual(parent.actionCountsAtCallback, [1])
            XCTAssertEqual(try hardCalls(ledger), [["new", projectDir, "--template", "blank"]])
            XCTAssertEqual(try calls(ledger).filter { $0 == ["status", "--json"] }.count, 1)
        }
    }
    func testCodingSuccessWaitsForEveryHardStepAndToleratesQualityFindings() throws {
        try withWizard(blueprint: "app-cli", brief: "A bounded synthetic tool.", warnQuality: true) {
            parent, _, window, ledger, name, _, projectDir, probe in
            try completed(probe, ledger: ledger, hardCount: 4, statusCount: 1)
            settleDismissal(parent, window)
            XCTAssertTrue(!parent.presented && window.attachedSheet == nil, "SUCCESSFUL_CALLBACK_CREATION_LEFT_WIZARD_OPEN")
            XCTAssertFalse(parent.callbackReadFailed)
            XCTAssertEqual(parent.targets, [CreatedProjectOpenTarget(directory: projectDir, expectedName: name, displayName: name, postOpenHint: .buildTaskStaged)])
            XCTAssertEqual(parent.actionCountsAtCallback, [4], "Callback must wait for create, quality, render and enqueue")
            XCTAssertEqual(try hardCalls(ledger), [
                ["new", projectDir, "--template", "go"], ["health", name, "--apply"],
                ["recipe", "run", "app-cli", name, "A bounded synthetic tool."],
                ["enqueue", name, "Synthetic planned build task\n\nDuring planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.\nAfter explicit approval, persist the reviewed roadmap before feature implementation.\nDo not automatically start or approve agent work."]])
            XCTAssertEqual(try calls(ledger).filter { $0 == ["status", "--json"] }.count, 1)
        }
    }
    func testRenderFailureKeepsWizardAndDoesNotPublishTarget() throws {
        try withWizard(blueprint: "app-cli", brief: "A bounded synthetic tool.", failure: "recipe") {
            parent, _, window, ledger, name, release, projectDir, probe in
            try releaseRefusal(probe, ledger: ledger, expectedHardCalls: 3, release: release)
            XCTAssertEqual(parent.targets, []); XCTAssertTrue(parent.presented); XCTAssertNotNil(window.attachedSheet)
            XCTAssertEqual(try hardCalls(ledger), [
                ["new", projectDir, "--template", "go"], ["health", name, "--apply"],
                ["recipe", "run", "app-cli", name, "A bounded synthetic tool."]])
        }
    }
    func testEnqueueFailureKeepsWizardAndDoesNotPublishTarget() throws {
        try withWizard(blueprint: "app-cli", brief: "A bounded synthetic tool.", failure: "enqueue") {
            parent, _, window, ledger, name, release, projectDir, probe in
            try releaseRefusal(probe, ledger: ledger, expectedHardCalls: 4, release: release)
            XCTAssertEqual(parent.targets, []); XCTAssertTrue(parent.presented); XCTAssertNotNil(window.attachedSheet)
            XCTAssertEqual(try hardCalls(ledger), [
                ["new", projectDir, "--template", "go"], ["health", name, "--apply"],
                ["recipe", "run", "app-cli", name, "A bounded synthetic tool."],
                ["enqueue", name, "Synthetic planned build task\n\nDuring planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.\nAfter explicit approval, persist the reviewed roadmap before feature implementation.\nDo not automatically start or approve agent work."]])
        }
    }
    func testPrivateCreationCompletesWithDoneWithoutOrdinaryTargetOrAutoDismiss() throws {
        try withWizard(privateMode: true) { parent, _, window, ledger, _, _, projectDir, probe in
            // finished is the production Done-footer branch; this control
            // does not assert native Done button materialization/delivery.
            try completed(probe, ledger: ledger, hardCount: 1, statusCount: 0)
            XCTAssertEqual(probe.terminalSnapshot?.progress, [.ok])
            XCTAssertEqual(parent.targets, []); XCTAssertTrue(parent.presented); XCTAssertNotNil(window.attachedSheet)
            XCTAssertEqual(try calls(ledger), [["new", projectDir, "--template", "blank"]])
        }
    }
}

// Additional metadata controls reuse the installed callback fixture above.
// They do not mount the full Window or certify native Create delivery.
extension GuidedCreationCallbackTests {
    func testCodingCallbackCarriesStagedHintOnlyAfterSuccessfulStaging() throws {
        try withWizard(blueprint: "app-cli", brief: "A bounded synthetic tool.", warnQuality: true) {
            parent, _, window, ledger, name, _, projectDir, probe in
            try completed(probe, ledger: ledger, hardCount: 4, statusCount: 1)
            settleDismissal(parent, window)
            let target = try XCTUnwrap(parent.targets.first)
            XCTAssertEqual(parent.targets.count, 1)
            XCTAssertEqual(target.postOpenHint, .buildTaskStaged)
            XCTAssertEqual(target.expectedName, name)
            XCTAssertEqual(target.directory, projectDir)
            XCTAssertEqual(parent.actionCountsAtCallback, [4])
            XCTAssertFalse(parent.callbackReadFailed)
            XCTAssertEqual(try hardCalls(ledger), [
                ["new", projectDir, "--template", "go"], ["health", name, "--apply"],
                ["recipe", "run", "app-cli", name, "A bounded synthetic tool."],
                ["enqueue", name, "Synthetic planned build task\n\nDuring planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.\nAfter explicit approval, persist the reviewed roadmap before feature implementation.\nDo not automatically start or approve agent work."]])
            XCTAssertFalse(parent.presented)
            XCTAssertNil(window.attachedSheet)
        }
    }

    func testWorkspaceAndPrivateCallbacksNeverCarryStagedHint() throws {
        try withWizard { parent, _, window, ledger, _, _, _, probe in
            try completed(probe, ledger: ledger, hardCount: 1, statusCount: 1)
            settleDismissal(parent, window)
            XCTAssertEqual(parent.targets.count, 1)
            XCTAssertNil(try XCTUnwrap(parent.targets.first).postOpenHint)
        }
        try withWizard(privateMode: true) { parent, _, window, ledger, _, _, _, probe in
            try completed(probe, ledger: ledger, hardCount: 1, statusCount: 0)
            XCTAssertTrue(parent.targets.isEmpty)
            XCTAssertTrue(parent.presented)
            XCTAssertNotNil(window.attachedSheet)
        }
    }
}

#endif
