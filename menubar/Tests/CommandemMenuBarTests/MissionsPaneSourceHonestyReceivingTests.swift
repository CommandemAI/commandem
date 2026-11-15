#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Receivers inspect the real mounted project pane and native Missions document.
/// These compile against the baseline fixture inputs, before layout treatment.
@MainActor
final class MissionsPaneSourceHonestyReceivingTests: XCTestCase {
    private var received: [String: MissionsPaneFrameObservation] = [:]
    private var fixtureManifest: URL?
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private func withPane(width: CGFloat = 700, open: Bool = true, dark: Bool = false,
                          roadmapErrors: [String: String] = [:], planErrors: [String: String] = [:],
                          _ body: (NSHostingView<AnyView>) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "missions-pane-receiver-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("list", forKey: "commandem.roadmapPhaseView")
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let priorKnownProjectNames = TranscriptDoc.knownProjectNames
        defer { TranscriptDoc.knownProjectNames = priorKnownProjectNames }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let projectRoot = FileManager.default.temporaryDirectory.appendingPathComponent("missions-pane-project-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: projectRoot, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let manifest = projectRoot.appendingPathComponent("commandem.toml")
        try Data("name = \"Harbor\"\n".utf8).write(to: manifest)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: manifest.path)
        fixtureManifest = manifest
        defer { fixtureManifest = nil; try? FileManager.default.removeItem(at: projectRoot) }
        let projectData = try JSONSerialization.data(withJSONObject: [
            "name": MissionsPaneFixture.project, "working_dir": projectRoot.path, "is_periodic": false])
        model.projects = [try JSONDecoder().decode(CommandemProject.self, from: projectData)]
        defaults.set("system", forKey: FileLinkOpen.prefKey)
        received = [:]
        let root = MissionsPaneFixture.root(model: model, open: open, dark: dark,
            roadmapErrors: roadmapErrors, planErrors: planErrors,
            frames: { [weak self] values in self?.received.merge(values, uniquingKeysWith: { _, newer in newer }) })
            .defaultAppStorage(defaults)
        let host = NSHostingView(rootView: AnyView(root))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 700)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 700),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = host
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        guard !NSScreen.screens.isEmpty, NSScreen.screens.allSatisfy({ !window.frame.intersects($0.frame) }) else {
            throw NSError(domain: "MissionsPaneFixtureInvalid", code: 1)
        }
        window.setIsVisible(true)
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            host.layoutSubtreeIfNeeded(); RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        } while (textViews(host).first?.string.contains(MissionsPaneFixture.longTitle) != true
            || received["count:Done"]?.text != "789") && ProcessInfo.processInfo.systemUptime < deadline
        let tv = try XCTUnwrap(textViews(host).first, "INSTRUMENT_INVALID: actual native Missions document absent")
        XCTAssertTrue(tv.string.contains(MissionsPaneFixture.longTitle), "INSTRUMENT_INVALID: initial rows not installed")
        XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
        host.layoutSubtreeIfNeeded()
        try body(host)
    }
    private func textViews(_ view: NSView) -> [PlanMissionsTextView] {
        (view as? PlanMissionsTextView).map { [$0] } ?? view.subviews.flatMap { textViews($0) }
    }
    private func string(_ object: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard object.responds(to: selector) else { return "" }
        return object.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }
    private func frame(_ object: NSObject) -> NSRect? {
        if let ax = object as? any NSAccessibilityProtocol { return ax.accessibilityFrame() }
        let ax: AnyObject = object
        return ax.accessibilityFrame?()
    }
    private func nodes(_ host: NSView) throws -> [NSObject] { try LiveSnapshotOperationAX.nodes(host, hitTesting: false) }
    private func texts(_ host: NSView) throws -> Set<String> {
        Set(try nodes(host).flatMap { n in
            [string(n, "accessibilityLabel"), string(n, "accessibilityValue"), string(n, "accessibilityTitle")]
        }.filter { !$0.isEmpty })
    }

    private func sourceObservation(_ host: NSView) throws -> (messages: [String], text: Set<String>) {
        let actual = try nodes(host)
        let calibration = actual.filter { [string($0, "accessibilityLabel"), string($0, "accessibilityTitle")].contains("Show Done") }
        guard calibration.contains(where: { node in
            guard let r = frame(node) else { return false }
            return r.width > 0 && r.height > 0 && r.width.isFinite && r.height.isFinite
        }) else {
            XCTFail("INSTRUMENT_INVALID: existing Show Done AX frame unavailable")
            throw NSError(domain: "MissionsPaneFixtureInvalid", code: 3)
        }
        let sources = received.filter { $0.key.hasPrefix("source:") }.values
        guard sources.allSatisfy({ $0.frame.width > 0 && $0.frame.height > 0 }) else {
            XCTFail("INSTRUMENT_INVALID: source warning did not lay out")
            throw NSError(domain: "MissionsPaneFixtureInvalid", code: 4)
        }
        let text = Set(actual.flatMap { [string($0, "accessibilityLabel"), string($0, "accessibilityValue"), string($0, "accessibilityTitle")] }.filter { !$0.isEmpty })
        return (sources.map(\.text), text)
    }
    func testTypedRegistryFailureRemainsVisibleWithoutAManifestAction() throws {
        try withPane(roadmapErrors: ["registry": "project registry could not be read"],
                     planErrors: ["roadmaps": "roadmap sources unavailable: registry"]) { host in
            let sample = try sourceObservation(host)
            XCTAssertTrue(sample.messages.contains { $0.localizedCaseInsensitiveContains("registry") }, "A registry failure is not a foreign-project manifest failure")
            XCTAssertFalse(sample.text.contains("Open manifest"), "A registry failure must not offer a project-manifest repair")
        }
    }
    func testUnattributedRoadmapFailureRemainsVisibleWithoutAManifestAction() throws {
        try withPane(planErrors: ["roadmaps": "unattributed fixture read failure"]) { host in
            let sample = try sourceObservation(host)
            XCTAssertFalse(sample.messages.isEmpty, "A partial roadmap read without typed attribution must not look complete")
            XCTAssertTrue(sample.messages.contains { $0.contains("could not be read") && ($0.contains("roadmaps") || $0.localizedCaseInsensitiveContains("sources")) })
            XCTAssertFalse(sample.text.contains("Open manifest"), "Unknown attribution is not an owning-manifest diagnosis")
        }
    }
    func testUsedContextFailuresStayNamedAndByDesignOmissionStaysQuiet() throws {
        try withPane(planErrors: ["committed": "fixture Week state unreadable", "activity": "fixture run store unreadable",
                                 "inbox": "PR reviews omitted from Plan; use commandem inbox to request PR reviews."]) { host in
            let sample = try sourceObservation(host)
            XCTAssertTrue(sample.messages.contains { $0.contains("activity, committed") }, "The project still consumes agent activity and Week commitment context")
            XCTAssertFalse(sample.messages.contains { $0.contains("inbox") || $0.contains("fixture") }, "Name the failed context kinds, not raw aggregate prose or intentional omissions")
            XCTAssertFalse(sample.text.contains("Open manifest"))
        }
        try withPane(planErrors: ["inbox": "PR reviews omitted from Plan; use commandem inbox to request PR reviews."]) { host in
            let sample = try sourceObservation(host)
            XCTAssertTrue(sample.messages.isEmpty)
            XCTAssertFalse(sample.text.contains("Open manifest"))
        }
    }
}
#endif
