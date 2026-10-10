import Foundation

/// Content-free evidence for on-device recognition, reviewed voice commands,
/// and system speech playback. Raw audio, transcripts, command text, project
/// names, microphone names, and speech voice identifiers never enter a row.
enum VoiceInteractionEvidence {
#if DEBUG
    private struct TestingContext {
        var directory: URL
        var defaults: UserDefaults
    }
    private static var testingContext: TestingContext?

    static func configureForTesting(directory: URL, defaults: UserDefaults) -> Bool {
        guard NSClassFromString("XCTestCase") != nil,
              fixtureDirectoryMatchesJournal(directory) else { return false }
        testingContext = TestingContext(directory: directory, defaults: defaults)
        return true
    }

    static func resetForTesting() { testingContext = nil }

    private static var activeTestingContext: TestingContext? {
        guard NSClassFromString("XCTestCase") != nil, let context = testingContext,
              fixtureDirectoryMatchesJournal(context.directory) else { return nil }
        return context
    }

    private static func fixtureDirectoryMatchesJournal(_ directory: URL) -> Bool {
        guard let journal = InteractionEventJournal.pathOverride else { return false }
        let root = directory.resolvingSymlinksInPath().standardizedFileURL
        let temporary = FileManager.default.temporaryDirectory.resolvingSymlinksInPath().standardizedFileURL
        return root.path.hasPrefix(temporary.path + "/")
            && journal.resolvingSymlinksInPath().standardizedFileURL
                == root.appendingPathComponent("interaction_events.jsonl")
    }
#endif

    static func newID() -> String {
        "voice-" + UUID().uuidString.lowercased()
    }

    static func row(id: String, stage: String, source: String, surface: String,
                    outcome: String, action: String? = nil,
                    failureClass: String? = nil, attempt: Int = 1,
                    elapsedMS: Int64? = nil, privacyMode: PrivacyMode = .standard)
        -> InteractionEventRecord {
        InteractionEventRecord(
            eventID: id, family: "voice", stage: stage, attempt: attempt,
            outcome: outcome, failureClass: failureClass, elapsedMS: elapsedMS,
            surface: surface, source: source, actionClass: action,
            privacyMode: privacyMode.rawValue)
    }

    static func record(id: String, stage: String, source: String, surface: String,
                       outcome: String, action: String? = nil,
                       failureClass: String? = nil, attempt: Int = 1,
                       elapsedMS: Int64? = nil, project: String? = nil) {
        var defaults = UserDefaults.standard
#if DEBUG
        if let context = activeTestingContext { defaults = context.defaults }
        else if NSClassFromString("XCTestCase") != nil { return }
#else
        if NSClassFromString("XCTestCase") != nil { return }
#endif
        let env = ProcessInfo.processInfo.environment
        if env["POLARIS_SNAPSHOT"] != nil || env["COMMANDEM_SNAPSHOT"] != nil { return }
        let privacyMode = PrivacyModePrefs.effective(project: project, defaults: defaults)
        InteractionEventJournal.append(
            row(id: id, stage: stage, source: source, surface: surface,
                outcome: outcome, action: action, failureClass: failureClass,
                attempt: attempt, elapsedMS: elapsedMS, privacyMode: privacyMode),
            incognito: privacyMode.usesEphemeralRetention)
    }

    static func elapsedMS(since start: ContinuousClock.Instant?) -> Int64? {
        guard let start else { return nil }
        let duration = start.duration(to: .now)
        let components = duration.components
        let secondsMS = components.seconds.multipliedReportingOverflow(by: 1_000)
        guard !secondsMS.overflow else { return nil }
        let attosecondsMS = components.attoseconds / 1_000_000_000_000_000
        return max(0, secondsMS.partialValue + attosecondsMS)
    }
}
