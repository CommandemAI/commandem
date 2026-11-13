import XCTest
@testable import CommandemMenuBar

final class VoiceAppProducerAdmissionTests: XCTestCase {
    private var directory: URL!

    override func setUp() {
        super.setUp()
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        InteractionEventJournal.pathOverride = directory.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        let defaults = ScratchDefaults(suiteName: UUID().uuidString)!
        XCTAssertTrue(VoiceInteractionEvidence.configureForTesting(directory: directory, defaults: defaults))
        XCTAssertTrue(AppResponsivenessEvidence.configureForTesting(directory: directory, defaults: defaults,
            release: .init(version: "7.0.0", build: "71", revision: "fixture-revision"), clock: { 100 }))
    }

    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        VoiceInteractionEvidence.resetForTesting()
        AppResponsivenessEvidence.resetForTesting()
        InteractionEventJournal.pathOverride = nil
        InteractionEventJournal.resetForTesting()
        try? FileManager.default.removeItem(at: directory)
        super.tearDown()
    }

    func testVoiceActualWriterRecordsExplicitTemporaryLifecycle() throws {
        VoiceInteractionEvidence.record(id: "voice-admission", stage: "capture_started",
            source: "microphone", surface: "composer", outcome: "started")
        VoiceInteractionEvidence.record(id: "voice-admission", stage: "recognized",
            source: "speech_recognizer", surface: "composer", outcome: "completed", elapsedMS: 17)
        InteractionEventJournal.flushForTesting()
        let rows = try readRows()
        XCTAssertEqual(rows.map(\.stage), ["capture_started", "recognized"])
    }

    func testAppActualLaunchRecordsExplicitTemporaryLifecycle() throws {
        AppResponsivenessEvidence.start()
        AppResponsivenessEvidence.didFinishLaunching()
        InteractionEventJournal.flushForTesting()
        let rows = try readRows()
        XCTAssertEqual(rows.map(\.stage), ["launched", "launch_ready"])
    }

    private func readRows() throws -> [InteractionEventRecord] {
        guard let bytes = try? Data(contentsOf: InteractionEventJournal.url) else { return [] }
        return try bytes.split(separator: 10).map {
            try JSONDecoder().decode(InteractionEventRecord.self, from: Data($0))
        }
    }
}
