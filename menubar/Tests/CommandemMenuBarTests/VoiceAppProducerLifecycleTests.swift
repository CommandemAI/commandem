import XCTest
@testable import CommandemMenuBar

final class VoiceAppProducerLifecycleTests: XCTestCase {
    private var directory: URL!
    private var defaults: UserDefaults!
    private var suite: String!
    private var now: TimeInterval = 100
    private let release = AppResponsivenessEvidence.Release(version: "7.0.0", build: "71", revision: "fixture-revision")

    override func setUp() {
        super.setUp()
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        suite = UUID().uuidString
        defaults = ScratchDefaults(suiteName: suite)!
        InteractionEventJournal.pathOverride = directory.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        admit()
    }
    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        VoiceInteractionEvidence.resetForTesting()
        AppResponsivenessEvidence.resetForTesting()
        InteractionEventJournal.pathOverride = nil
        InteractionEventJournal.resetForTesting()
        defaults.removePersistentDomain(forName: suite)
        try? FileManager.default.removeItem(at: directory)
        super.tearDown()
    }
    private func admit(primary: Bool = true) {
        XCTAssertTrue(VoiceInteractionEvidence.configureForTesting(directory: directory, defaults: defaults))
        XCTAssertTrue(AppResponsivenessEvidence.configureForTesting(directory: directory, defaults: defaults,
            release: release, clock: { [unowned self] in self.now }, primary: primary))
    }
    private func rows() throws -> [InteractionEventRecord] {
        InteractionEventJournal.flushForTesting()
        guard let bytes = try? Data(contentsOf: InteractionEventJournal.url) else { return [] }
        return try bytes.split(separator: 10).map { try JSONDecoder().decode(InteractionEventRecord.self, from: Data($0)) }
    }
    private func marker() throws -> AppResponsivenessEvidence.LaunchMarker {
        try JSONDecoder().decode(AppResponsivenessEvidence.LaunchMarker.self,
            from: Data(contentsOf: directory.appendingPathComponent("app_lifecycle_state.json")))
    }
    @MainActor private func drainMainQueue() async {
        await withCheckedContinuation { continuation in DispatchQueue.main.async { continuation.resume() } }
    }

    func testRepeatedActualStartCannotManufactureAbnormalRecovery() throws {
        AppResponsivenessEvidence.start()
        let first = try marker()
        AppResponsivenessEvidence.start()
        XCTAssertEqual(try marker().launchID, first.launchID)
        XCTAssertEqual(try rows().map(\.stage), ["launched"])
    }

    func testActualProjectSwitchAdmissionUsesPrivatePaneIdentity() throws {
        AppResponsivenessEvidence.start()
        for mode in [PrivacyMode.incognito, .strict] {
            defaults.set(mode.rawValue, forKey: PrivacyModePrefs.paneKey("private-pane"))
            AppResponsivenessEvidence.beginProjectSwitch(project: "PRIVATE_PROJECT_CANARY", paneKey: "private-pane")
            AppResponsivenessEvidence.beginPaneLoad(project: "PRIVATE_PROJECT_CANARY", paneKey: "private-pane", pane: "notes")
            XCTAssertFalse(try rows().contains { $0.stage == "project_switch_started" || $0.stage == "pane_load_started" })
        }
        AppResponsivenessEvidence.beginProjectSwitch(project: "PUBLIC_PROJECT_CANARY", paneKey: "public-pane")
        AppResponsivenessEvidence.beginPaneLoad(project: "PUBLIC_PROJECT_CANARY", paneKey: "public-pane", pane: "notes")
        XCTAssertEqual(try rows().filter { $0.stage == "project_switch_started" || $0.stage == "pane_load_started" }.count, 2)
    }

    @MainActor func testActualRenderTransactionPreservesReleaseTimingAndExactPane() async throws {
        AppResponsivenessEvidence.start()
        now += 0.08
        AppResponsivenessEvidence.didFinishLaunching()
        AppResponsivenessEvidence.beginProjectSwitch(project: "PROJECT_CONTENT_CANARY", paneKey: "pane")
        AppResponsivenessEvidence.beginPaneLoad(project: "PROJECT_CONTENT_CANARY", paneKey: "pane", pane: "notes")
        now += 0.05
        AppResponsivenessEvidence.markPaneBody(project: "PROJECT_CONTENT_CANARY", paneKey: "other", pane: "notes")
        await drainMainQueue()
        XCTAssertEqual(try rows().filter { $0.stage == "pane_ready" }.count, 0)
        AppResponsivenessEvidence.markPaneBody(project: "PROJECT_CONTENT_CANARY", paneKey: "pane", pane: "notes")
        await drainMainQueue()
        AppResponsivenessEvidence.markPaneBody(project: "PROJECT_CONTENT_CANARY", paneKey: "pane", pane: "notes")
        await drainMainQueue()
        let output = try rows()
        XCTAssertEqual(output.filter { $0.stage == "first_usable" }.count, 1)
        let ready = output.filter { $0.stage == "pane_ready" }
        XCTAssertEqual(ready.count, 2)
        XCTAssertTrue(ready.allSatisfy { $0.elapsed_ms == 50 && $0.app_build == "71" && $0.app_revision == "fixture-revision" })
        XCTAssertEqual(output.first { $0.stage == "launch_ready" }?.elapsed_ms, 80)
        XCTAssertFalse(try String(contentsOf: InteractionEventJournal.url, encoding: .utf8).contains("PROJECT_CONTENT_CANARY"))
        AppResponsivenessEvidence.terminationRequested()
        AppResponsivenessEvidence.willTerminate()
        XCTAssertTrue(try marker().gracefulTermination)
        XCTAssertEqual(try rows().suffix(2).map(\.stage), ["termination_requested", "terminated"])
        let attributes = try FileManager.default.attributesOfItem(atPath: directory.appendingPathComponent("app_lifecycle_state.json").path)
        XCTAssertEqual((attributes[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }

    func testPreviousMarkerRecoveryBelongsToPreviousReleaseOnly() throws {
        let previous = AppResponsivenessEvidence.LaunchMarker(launchID: "prior-launch", appVersion: "6.0.0", appBuild: "60", appRevision: "prior-revision", startedAt: "2026-10-09T00:00:00Z", gracefulTermination: false)
        let url = directory.appendingPathComponent("app_lifecycle_state.json")
        try JSONEncoder().encode(previous).write(to: url)
        AppResponsivenessEvidence.start()
        let recovery = try XCTUnwrap(rows().first { $0.stage == "recovered" })
        XCTAssertEqual(recovery.parent_event_id, "prior-launch")
        XCTAssertEqual(recovery.app_build, "60")
        XCTAssertEqual(recovery.app_revision, "prior-revision")
        AppResponsivenessEvidence.willTerminate()
        admit()
        AppResponsivenessEvidence.start()
        XCTAssertEqual(try rows().filter { $0.stage == "recovered" }.count, 1)
    }

    func testPrivateGlobalStartAndVoiceWriterPersistNothing() throws {
        for mode in [PrivacyMode.strict, .incognito] {
            defaults.set(mode.rawValue, forKey: PrivacyModePrefs.globalKey)
            AppResponsivenessEvidence.start()
            VoiceInteractionEvidence.record(id: "private-voice", stage: "capture_started", source: "microphone", surface: "composer", outcome: "started")
            XCTAssertTrue(try rows().isEmpty)
            XCTAssertFalse(FileManager.default.fileExists(atPath: directory.appendingPathComponent("app_lifecycle_state.json").path))
        }
        defaults.removeObject(forKey: PrivacyModePrefs.globalKey)
        for mode in [PrivacyMode.strict, .incognito] {
            defaults.set(mode.rawValue, forKey: PrivacyModePrefs.projectKey("PRIVATE_PROJECT_CANARY"))
            VoiceInteractionEvidence.record(id: "private-project", stage: "recognized", source: "speech_recognizer", surface: "composer", outcome: "completed", project: "PRIVATE_PROJECT_CANARY")
            XCTAssertTrue(try rows().isEmpty)
        }
        AppResponsivenessEvidence.start()
        AppResponsivenessEvidence.beginProjectSwitch(project: "PRIVATE_PROJECT_CANARY", paneKey: "project-private")
        AppResponsivenessEvidence.beginPaneLoad(project: "PRIVATE_PROJECT_CANARY", paneKey: "project-private", pane: "notes")
        XCTAssertFalse(try rows().contains { $0.stage == "project_switch_started" || $0.stage == "pane_load_started" })
    }

    func testActualVoiceWriterRejectsRawCategoriesAndDeduplicatesIdentity() throws {
        for _ in 0..<2 {
            VoiceInteractionEvidence.record(id: "voice", stage: "previewed", source: "preview", surface: "composer", outcome: "shown", action: "queue")
        }
        VoiceInteractionEvidence.record(id: "voice", stage: "decision", source: "spoken", surface: "confirmation", outcome: "confirmed", action: "queue")
        VoiceInteractionEvidence.record(id: "voice", stage: "executed", source: "command", surface: "composer", outcome: "succeeded", action: "queue", elapsedMS: 31)
        VoiceInteractionEvidence.record(id: "invalid", stage: "recognized", source: "RAW_TRANSCRIPT_CANARY", surface: "composer", outcome: "completed")
        let output = try rows()
        XCTAssertEqual(output.map(\.stage), ["previewed", "decision", "executed"])
        XCTAssertEqual(Set(output.map(\.event_id)), ["voice"])
        XCTAssertEqual(output.last?.elapsed_ms, 31)
        XCTAssertFalse(try String(contentsOf: InteractionEventJournal.url, encoding: .utf8).contains("RAW_TRANSCRIPT_CANARY"))
    }

    func testCategoricalPressureHandlersDoNotDuplicateEpisodes() throws {
        AppResponsivenessEvidence.start()
        AppResponsivenessEvidence.observeMemoryPressureForTesting(.warning)
        AppResponsivenessEvidence.observeMemoryPressureForTesting(.critical)
        now += 0.3
        AppResponsivenessEvidence.observeMemoryPressureForTesting(.normal)
        AppResponsivenessEvidence.observeMemoryPressureForTesting(.normal)
        AppResponsivenessEvidence.observeThermalPressureForTesting(.serious)
        now += 0.1
        AppResponsivenessEvidence.observeThermalPressureForTesting(.nominal)
        let pressure = try rows().filter { $0.stage.hasPrefix("pressure_") }
        XCTAssertEqual(pressure.count, 4)
        XCTAssertEqual(pressure.filter { $0.stage == "pressure_recovered" }.map(\.elapsed_ms), [300, 100])
        XCTAssertEqual(Set(pressure.filter { $0.stage == "pressure_started" }.map(\.event_id)), Set(pressure.filter { $0.stage == "pressure_recovered" }.map(\.event_id)))
    }

    func testDefaultExclusionAndInvalidFixtureCannotReachUserState() throws {
        VoiceInteractionEvidence.resetForTesting()
        AppResponsivenessEvidence.resetForTesting()
        VoiceInteractionEvidence.record(id: "excluded", stage: "capture_started", source: "microphone", surface: "composer", outcome: "started")
        AppResponsivenessEvidence.start()
        XCTAssertTrue(try rows().isEmpty)
        XCTAssertFalse(AppResponsivenessEvidence.configureForTesting(directory: directory.appendingPathComponent("wrong"), defaults: defaults, release: release, clock: { 100 }))
        XCTAssertFalse(VoiceInteractionEvidence.configureForTesting(directory: directory.appendingPathComponent("wrong"), defaults: defaults))
        admit(primary: false)
        AppResponsivenessEvidence.start()
        XCTAssertTrue(try rows().isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: directory.appendingPathComponent("app_lifecycle_state.json").path))
    }
}
