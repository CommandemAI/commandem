import Foundation

/// Content-free evidence for on-device recognition, reviewed voice commands,
/// and system speech playback. Raw audio, transcripts, command text, project
/// names, microphone names, and speech voice identifiers never enter a row.
enum VoiceInteractionEvidence {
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
        if NSClassFromString("XCTestCase") != nil { return }
        let env = ProcessInfo.processInfo.environment
        if env["POLARIS_SNAPSHOT"] != nil || env["COMMANDEM_SNAPSHOT"] != nil { return }
        let privacyMode = PrivacyModePrefs.effective(project: project)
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
