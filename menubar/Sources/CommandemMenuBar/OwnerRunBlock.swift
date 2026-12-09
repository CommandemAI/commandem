import Foundation

// Owner-run command blocks (Mission m-a169a43c, "Run in Terminal").
//
// TRIGGER: agent replies often carry a shell command the OWNER must run outside the agent's sandbox.
// MARKING: only a fence tagged `owner-run`. A plain sh/bash block is an example, not a request, and gets
// Copy only.
// POLICY: Run in Terminal PREFILLS the command at the prompt of a Commandem terminal session and never
// presses Return. The owner's Return is the approval. Nothing here executes anything.
//
// THE BOUNDARY is `OwnerRunCommand.sanitize`: a pure function whose `.ok` value is the only text ever
// written to the pty. The pty write is a raw byte stream, so any control byte is a way to do more than
// type text: CR/LF run the line, ESC starts escape sequences (an ESC[201~ closes a bracketed paste early,
// OSC and DCS strings talk to the terminal), tab triggers shell completion, and C1 / separator / format
// characters can hide or reorder what the owner reads before pressing Return. All of them are REJECTED,
// never silently removed, so the prefilled text is exactly what the card showed. The single alteration is
// backslash-newline continuation joining, which is what the shell itself does to that pair.
//
// MULTI-LINE POLICY: one logical line only. A block of several commands is rejected (Copy stays). Why not
// bracketed paste: whether the foreground program has enabled it is unknowable from here, and a terminal
// that has not enabled it receives the ESC bytes as typed input. Why not " && " or "; ": that edits what
// runs. A rejected block shows a disabled chip whose tooltip names the reason.
enum OwnerRunCommand {
    static let fenceTag = "owner-run"
    /// The longest command that is prefilled. A line editor handles more, but an owner cannot review it.
    static let maxLength = 4000

    /// True for the one fence tag that gets a Run in Terminal control (case-insensitive, nothing else).
    static func isOwnerRun(lang: String?) -> Bool {
        lang?.trimmingCharacters(in: .whitespaces).lowercased() == fenceTag
    }

    enum Verdict: Equatable {
        case ok(String)
        case rejected(String)
        var command: String? { if case .ok(let c) = self { return c }; return nil }
        var reason: String? { if case .rejected(let r) = self { return r }; return nil }
    }

    static func sanitize(_ raw: String) -> Verdict {
        // Line endings first: CRLF and lone CR from a pasted block are line breaks, not control bytes.
        let unified = raw.replacingOccurrences(of: "\r\n", with: "\n")
        let trimmed = unified.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return .rejected("The command is empty.") }

        var joined = ""
        var singleQuoted = false
        let chars = Array(trimmed.unicodeScalars)
        var i = 0
        while i < chars.count {
            let c = chars[i]
            if c == "\\" {
                // `\<newline>` is a continuation; `\\` and `\x` are an escaped pair kept as written.
                if i + 1 < chars.count, chars[i + 1] == "\n" {
                    if singleQuoted { return .rejected("A line continuation inside single quotes cannot be joined safely.") }
                    i += 2
                    continue
                }
                joined.unicodeScalars.append(c)
                if !singleQuoted, i + 1 < chars.count, chars[i + 1] != "\n" {
                    joined.unicodeScalars.append(chars[i + 1])
                    i += 2
                    continue
                }
                i += 1
                continue
            }
            if c == "\'" { singleQuoted.toggle() }
            joined.unicodeScalars.append(c)
            i += 1
        }
        if joined.unicodeScalars.contains("\n") {
            return .rejected("This block has several lines. Copy it and run it yourself; only a single command can be prefilled.")
        }
        if joined.unicodeScalars.count > maxLength {
            return .rejected("The command is longer than \(maxLength) characters.")
        }
        for s in joined.unicodeScalars {
            if let why = forbidden(s) { return .rejected("The command contains \(why).") }
        }
        let result = joined.trimmingCharacters(in: .whitespaces)
        // A dangling backslash would leave the prompt waiting for a continuation line.
        if result.reversed().prefix(while: { $0 == "\\" }).count % 2 == 1 {
            return .rejected("The command ends with a lone backslash.")
        }
        return result.isEmpty ? .rejected("The command is empty.") : .ok(result)
    }

    /// The reason a scalar may not be written to the pty, nil when it is plain text.
    private static func forbidden(_ s: Unicode.Scalar) -> String? {
        switch s.value {
        case 0x0A, 0x0D: return "a line break"
        case 0x1B: return "an escape character"
        case 0x09: return "a tab"
        case 0x00...0x1F: return "a control character"
        case 0x7F: return "a delete character"
        case 0x80...0x9F: return "a control character"
        case 0x2028, 0x2029: return "a line or paragraph separator"
        default: break
        }
        switch s.properties.generalCategory {
        case .control: return "a control character"
        case .lineSeparator, .paragraphSeparator: return "a line or paragraph separator"
        // Bidi overrides, zero-width marks and the BOM can change what the owner reads; none belongs in a command.
        case .format: return "an invisible formatting character"
        default: return nil
        }
    }
}

/// Hands a verified command from the chat to the project's Terminal tab. The click records the request;
/// the terminal view, which owns session creation, consumes it once it has a live session.
@MainActor
enum OwnerRunPrefill {
    static let requested = Notification.Name("CommandemOwnerRunPrefill")
    private static var pending: [String: String] = [:]

    enum Outcome: Equatable { case queued, rejected(String) }

    /// Sanitize and queue. Nothing reaches a pty here.
    static func request(project: String, raw: String) -> Outcome {
        switch OwnerRunCommand.sanitize(raw) {
        case .rejected(let why):
            return .rejected(why)
        case .ok(let command):
            pending[project] = command
            NotificationCenter.default.post(name: requested, object: project)
            return .queued
        }
    }

    static func hasPending(project: String) -> Bool { pending[project] != nil }

    /// The queued command for a project, removed as it is taken (a request is delivered at most once).
    static func take(project: String) -> String? { pending.removeValue(forKey: project) }
}
