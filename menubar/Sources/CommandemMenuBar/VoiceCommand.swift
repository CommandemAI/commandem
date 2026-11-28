import Foundation

enum VoiceCommandConfirmation: Equatable {
    case execute
    case cancel
}

enum VoiceCommandPrefs {
    static let handsFreeConfirmationKey = "commandem.audio.handsFreeVoiceConfirmation"
}

// Deterministic, zero-token routing for the high-frequency spoken commands.
// Anything outside this narrow allowlist remains ordinary chat text. The
// result is always previewed by VoiceInputButton before these argv are run.
struct VoiceCommand: Identifiable, Equatable {
    enum Kind: String, Equatable {
        case attention, queue, projectStatus, openProject, snoozeProject, stopEverything
    }

    let kind: Kind
    let project: String?
    var id: String { kind.rawValue + ":" + (project ?? "") }

    var title: String {
        switch kind {
        case .attention: return "Show what needs attention"
        case .queue: return "Show the agent queue"
        case .projectStatus: return "Show status for \(project ?? "project")"
        case .openProject: return "Open \(project ?? "project")"
        case .snoozeProject: return "Snooze \(project ?? "project") for 24 hours"
        case .stopEverything: return "Stop every agent run"
        }
    }

    var arguments: [String] {
        switch kind {
        case .attention: return ["status", "--top", "5"]
        case .queue: return ["queue"]
        case .projectStatus: return ["status", project ?? ""]
        case .openProject: return ["open", project ?? ""]
        case .snoozeProject: return ["snooze", project ?? "", "--for", "24h"]
        case .stopEverything: return ["kill", "--all"]
        }
    }

    var destructive: Bool { kind == .stopEverything }

    /// Changes state without being destructive (owner decision 2026-11-28:
    /// a lone "run" mis-heard from "runt" must not authorize these, so they
    /// need a two-word phrase). Read-only commands keep the single words.
    var changesState: Bool { kind == .snoozeProject || kind == .openProject }

    var spokenConfirmationPrompt: String {
        if destructive {
            return "I heard: \(title). Say confirm stop everything to run it, or say cancel."
        }
        return "I heard: \(title). Say \(confirmationHint) to execute it, or say cancel."
    }

    /// What the listener tells the user to say, for status lines.
    var confirmationHint: String {
        destructive ? "confirm stop everything" : (changesState ? "run it" : "run")
    }

    var spokenReprompt: String { "Please say \(confirmationHint), or cancel." }

    /// Voice capture is dictation by default. Only an explicit wake phrase may
    /// enter command parsing (including the fuzzy local-model fallback), so an
    /// ordinary sentence can never be coerced into an unrelated CLI action.
    static func explicitRequest(in transcript: String, agentName: String) -> String? {
        if let exact = CommanderSummon.parse(transcript, agentName: agentName) {
            return exact
        }
        return tolerantSpokenRequest(in: transcript, agentName: agentName)
    }

    static func parse(_ transcript: String) -> VoiceCommand? {
        let original = transcript.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !original.isEmpty else { return nil }
        let lowered = normalized(original)

        if ["what needs my attention", "what needs attention", "show attention", "attention"].contains(lowered) {
            return VoiceCommand(kind: .attention, project: nil)
        }
        if ["queue", "show queue", "show the queue", "what is queued", "what's queued"].contains(lowered) {
            return VoiceCommand(kind: .queue, project: nil)
        }
        if ["stop everything", "stop all agents", "kill everything", "kill all agents"].contains(lowered) {
            return VoiceCommand(kind: .stopEverything, project: nil)
        }
        if let target = target(afterAny: ["open project ", "open "], in: original) {
            return VoiceCommand(kind: .openProject, project: target)
        }
        if let target = target(afterAny: ["snooze project ", "snooze "], in: original) {
            return VoiceCommand(kind: .snoozeProject, project: target)
        }
        if let target = target(afterAny: ["show status for ", "status for ", "status of ", "status "], in: original) {
            return VoiceCommand(kind: .projectStatus, project: target)
        }
        return nil
    }

    /// A second, independent utterance authorizes the command shown in the
    /// preview. This is deliberately a closed vocabulary: no model gets to
    /// infer that conversational speech meant "yes". Destructive commands use
    /// a command-specific phrase rather than the short affirmative vocabulary.
    static func confirmation(in transcript: String,
                             for command: VoiceCommand) -> VoiceCommandConfirmation? {
        let phrase = normalized(transcript)
        let cancellations = ["cancel", "no", "never mind", "nevermind",
                             "do not run", "don't run", "stop"]
        if cancellations.contains(phrase) { return .cancel }
        if command.destructive {
            return ["confirm stop everything", "confirm stop all agents"]
                .contains(phrase) ? .execute : nil
        }
        if command.changesState {
            return ["run it", "execute it", "do it", "go ahead"]
                .contains(phrase) ? .execute : nil
        }
        return ["run", "run it", "yes", "confirm", "execute", "execute it",
                "do it", "go ahead"].contains(phrase) ? .execute : nil
    }

    // Rung two: ask the local Apple model to rewrite fuzzy speech into ONE of
    // the deterministic grammar forms above. The model never supplies argv and
    // never executes anything; its output must pass parse() or it is discarded
    // and the original transcript falls through to chat.
    static func mapWithApple(_ transcript: String, commandemPath: String?) async -> VoiceCommand? {
        guard let commandemPath else { return nil }
        let directory = URL(fileURLWithPath: commandemPath).deletingLastPathComponent()
        let candidates = ["commandem-generate", "polaris-generate"]
            .map { directory.appendingPathComponent($0).path }
        guard let helper = candidates.first(where: { FileManager.default.isExecutableFile(atPath: $0) })
        else { return nil }
        let check = await CommandemExec.captureRaw(binary: helper, args: ["--check"], cwd: nil)
        guard check.ok else { return nil }
        let mapped = await CommandemExec.captureRaw(binary: helper, args: [], cwd: nil,
                                                    stdin: appleMappingPrompt(transcript))
        guard mapped.ok else { return nil }
        return parse(mapped.output)
    }

    static func appleMappingPrompt(_ transcript: String) -> String {
        """
        Map the spoken request to exactly one canonical command line below, or output NONE.
        Do not explain. Do not invent a project name.

        what needs my attention
        queue
        status PROJECT
        open PROJECT
        snooze PROJECT
        stop everything

        Spoken request: \(transcript)
        """
    }

    private static func normalized(_ value: String) -> String {
        value.lowercased()
            .trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters))
            .split(whereSeparator: { $0.isWhitespace })
            .joined(separator: " ")
    }

    private static func target(afterAny prefixes: [String], in original: String) -> String? {
        let lowered = original.lowercased()
        for prefix in prefixes where lowered.hasPrefix(prefix) {
            let start = original.index(original.startIndex, offsetBy: prefix.count)
            let value = original[start...]
                .trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters))
            if !value.isEmpty,
               value.caseInsensitiveCompare("PROJECT") != .orderedSame {
                return value
            }
        }
        return nil
    }

    /// Speech recognition commonly pluralizes or slightly misspells a name.
    /// Keep that tolerance at the microphone boundary so typed summons retain
    /// their exact token semantics. The command grammar and confirmation sheet
    /// remain the authority after this wake-word check.
    private static func tolerantSpokenRequest(in transcript: String, agentName: String) -> String? {
        let text = transcript.trimmingCharacters(in: .whitespacesAndNewlines)
        let name = agentName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !text.hasPrefix("@"),
              !name.isEmpty, !name.contains(where: { $0.isWhitespace }),
              name.count >= 6 else { return nil }

        guard let boundary = text.firstIndex(where: {
            $0 == "," || $0 == ":" || $0.isWhitespace
        }) else { return nil }
        let spokenName = String(text[..<boundary]).foldedWakeWord
        let configuredName = name.foldedWakeWord
        let possessives = [configuredName + "s", configuredName + "'s"]
        guard possessives.contains(spokenName)
                || editDistanceAtMostOne(spokenName, configuredName) else { return nil }

        let task = text[boundary...]
            .drop(while: { $0 == "," || $0 == ":" || $0.isWhitespace })
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return task.isEmpty ? nil : task
    }

    private static func editDistanceAtMostOne(_ lhs: String, _ rhs: String) -> Bool {
        if lhs == rhs { return true }
        let left = Array(lhs)
        let right = Array(rhs)
        guard abs(left.count - right.count) <= 1 else { return false }

        var i = 0
        var j = 0
        var edits = 0
        while i < left.count, j < right.count {
            if left[i] == right[j] {
                i += 1
                j += 1
                continue
            }
            edits += 1
            guard edits <= 1 else { return false }
            if left.count > right.count { i += 1 }
            else if right.count > left.count { j += 1 }
            else {
                i += 1
                j += 1
            }
        }
        if i < left.count || j < right.count { edits += 1 }
        return edits <= 1
    }
}

private extension String {
    var foldedWakeWord: String {
        folding(options: [.caseInsensitive, .diacriticInsensitive], locale: .current)
            .replacingOccurrences(of: "’", with: "'")
    }
}
