import Foundation

enum ChatCapacityError {
    enum Kind: Equatable { case limit, credits }

    private static let creditPatterns = ["insufficient_quota", "insufficient credits", "credit balance is too low", "no credits remaining", "out of credits"]
    private static let limitPatterns = ["you've hit your", "hit your usage limit", "usage_limit_reached", "rate_limit_exceeded", "usage limit reached", "quota exceeded", "quota reached", "exhausted your daily quota", "session limit"]
    private static let modelCapacityPatterns = [
        "selected model is at capacity",
        "selected model is currently at capacity",
        "model is temporarily at capacity",
    ]
    // Claude's own wording, verified live (2026-09-30). A context-window
    // overflow, not a quota/capacity refusal: there is no reset to wait for,
    // so it is classified separately from `kind(_:)` and retried immediately
    // (see CommandemChat.contextOverflowRetries) rather than entering a
    // quotaHold with a meaningless reset countdown.
    private static let contextOverflowPatterns = ["prompt is too long"]

    /// Model saturation is transient provider routing pressure, not evidence
    /// that the selected Profile exhausted a quota window.
    static func isModelCapacity(_ raw: String) -> Bool {
        let lower = sanitized(raw).lowercased()
        return modelCapacityPatterns.contains(where: lower.contains)
    }

    /// A PER-MODEL limit: the account still has headroom on other models, so
    /// switching model helps. Claude words it "You've reached your Fable
    /// limit. Switch to another model, or manage usage credits at ..."
    /// (verified live 2026-11-16, an assistant message with error
    /// "rate_limit", isApiErrorMessage true, status 429). Account-wide
    /// wording ("you've hit your session limit", "usage limit reached",
    /// "weekly limit") is NOT this: switching model does not help, so it stays
    /// with `kind(_:)` and the quota hold. Ambiguous text (no model word, or
    /// an account-scope word where the model should be) returns nil, the safe
    /// side: never auto-switch on an account-wide limit.
    struct ModelLimit: Equatable {
        /// Display word as the provider wrote it, capitalized ("Fable").
        let model: String
    }

    private static let accountScopeWords: Set<String> = [
        "usage", "weekly", "daily", "monthly", "hourly", "session", "sessions", "rate", "plan",
        "free", "message", "messages", "token", "tokens", "credit", "credits", "spending",
        "extra", "overage", "current", "5-hour", "five-hour", "7-day", "seven-day", "api",
        "account", "monthly", "quota", "request", "requests", "concurrency", "context",
    ]

    /// A provider that rejects a model selector it does not recognize and lists
    /// what it does offer. Seen from Antigravity (owner, 2026-11-17, a saved
    /// Gemini 4 selection the account lacks): "invalid model selection (--model
    /// "gemini-4-argon-medium" ...): model ... is not recognized ... Available
    /// models: Gemini 3.8 Flash (High) ... GPT-OSS 120B (Medium)". Resending the
    /// same selector can never work, so this is its own kind of refusal.
    struct InvalidModelSelection: Equatable {
        let requested: String?
        /// Display labels as the provider listed them, in its order.
        let available: [String]
    }

    static func invalidModelSelection(_ raw: String) -> InvalidModelSelection? {
        let cleaned = sanitized(raw)
        let lower = cleaned.lowercased()
        guard lower.contains("invalid model selection"), lower.contains("not recognized") else { return nil }
        var requested: String?
        if let r = cleaned.range(of: #"--model\s+"([^"]{1,200})""#, options: .regularExpression) {
            let piece = String(cleaned[r])
            if let q1 = piece.firstIndex(of: "\""), let q2 = piece.lastIndex(of: "\""), q1 < q2 {
                requested = String(piece[piece.index(after: q1)..<q2])
            }
        }
        var available: [String] = []
        if let marker = lower.range(of: "available models:") {
            let tail = String(cleaned[marker.upperBound...])
            for entry in tail.split(whereSeparator: { $0 == "\n" || $0 == "," || $0 == ";" }) {
                var label = entry.trimmingCharacters(in: .whitespacesAndNewlines)
                while let first = label.first, "-*\u{2022}".contains(first) { label.removeFirst(); label = label.trimmingCharacters(in: .whitespaces) }
                if label.hasSuffix(".") { label.removeLast() }
                if !label.isEmpty, label.count <= 80, !available.contains(label) { available.append(label) }
                if available.count >= 64 { break }
            }
        }
        return InvalidModelSelection(requested: requested, available: available)
    }

    // Claude only. Gemini and Antigravity per-model refusals are UNCLASSIFIED
    // pending a real captured error: the repo holds only account-level wording
    // ("Individual quota reached", RESOURCE_EXHAUSTED) and an owner-seen product
    // notice (a trial plan not including a model) that is not a chat error. Their
    // errors that merely name a catalogue model get the manual banner only
    // (CommandemChat.namedModelError); nothing switches model automatically.
    static func modelLimit(_ raw: String, knownModels: [String] = []) -> ModelLimit? {
        let cleaned = sanitized(raw)
        guard kind(cleaned) == nil, !isModelCapacity(cleaned), !isContextOverflow(cleaned) else { return nil }
        let lower = cleaned.lowercased()
            .replacingOccurrences(of: "\u{2019}", with: "'")
            .replacingOccurrences(of: "\u{2018}", with: "'")
        let pattern = #"\byou(?:'ve| have) reached (?:your|the) ([a-z0-9][a-z0-9.\-]*(?: [a-z0-9][a-z0-9.\-]*){0,2}?) limit\b"#
        guard let regex = try? NSRegularExpression(pattern: pattern),
              let match = regex.firstMatch(in: lower, range: NSRange(lower.startIndex..., in: lower)),
              let range = Range(match.range(at: 1), in: lower) else { return nil }
        let words = lower[range].split(separator: " ").map(String.init)
        guard !words.isEmpty, !words.contains(where: accountScopeWords.contains) else { return nil }
        // The captured words must name a model: a family (Fable, Opus, Sonnet,
        // Haiku) or a catalogue id. "Claude Max" or "organization's" is an
        // account or plan limit, where switching model does not help.
        let known = Set(knownModels.map { $0.lowercased() })
        guard words.contains(where: { ChatModelFallback.rank(of: $0) != nil || known.contains($0) }) else { return nil }
        let display = words.map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: " ")
        return ModelLimit(model: display)
    }

    static func isContextOverflow(_ raw: String) -> Bool {
        let lower = sanitized(raw).lowercased()
        return contextOverflowPatterns.contains(where: lower.contains)
    }

    // Commandem's OWN concurrency refusals (agents.ErrBusy). They are not a
    // provider quota: there is no reset to wait for, and the fix is to stop
    // another chat. Older binaries worded the per-project one "project chat
    // session limit (2) reached", which the bare "session limit" pattern read
    // as Claude's 5-hour window, so the pane entered a quota hold and stored
    // every message instead of saying a third chat was refused (2026-10-05).
    private static let localConcurrencyPatterns = [
        "project chat session limit (", "project chat limit (",
        "project agent limit (", "global agent limit (",
    ]

    static func isLocalConcurrencyLimit(_ raw: String) -> Bool {
        let lower = raw.lowercased()
        return localConcurrencyPatterns.contains(where: lower.contains)
    }

    /// Typographic apostrophes to ASCII so wording matches survive a provider
    /// that sends U+2019 (Codex 2026-11-30: "You\u{2019}ve hit your usage limit").
    static func foldQuotes(_ raw: String) -> String {
        var v = raw
        for c in ["\u{2018}", "\u{2019}", "\u{02BC}"] { v = v.replacingOccurrences(of: c, with: "'") }
        return v
    }

    // Classify only explicit provider diagnostics, never ordinary tool errors
    // or conversational mentions of a budget.
    static func kind(_ raw: String) -> Kind? {
        if isLocalConcurrencyLimit(raw) { return nil }
        let lower = foldQuotes(raw).lowercased()
        if creditPatterns.contains(where: lower.contains) { return .credits }
        if limitPatterns.contains(where: lower.contains) { return .limit }
        return nil
    }

    // Keep the original reset detail.
    static func message(_ raw: String) -> String {
        let cleaned = sanitized(raw)
        let lower = cleaned.lowercased()
        if isModelCapacity(cleaned) {
            return cleaned + "\nThe selected model is temporarily unavailable. Choose another model to retry this prompt, or retry this model later."
        }
        if isContextOverflow(cleaned) {
            return cleaned + "\nThis session's history is too large for the model to resume, even after Commandem retried once with its invisible resume context trimmed. Start a new chat to continue, or open this session in `commandem sessions --view` to read it."
        }
        // Codex can return its transport worker's stderr as the turn error.
        // HTTP 451/no_biscuit is a provider rejection, not an actionable tool
        // trace; collapse the repeated ANSI log into one recovery state while
        // retaining the exact status that explains why the turn stopped.
        let isCodexFailure = lower.contains("codex turn failed")
            || lower.contains("no_biscuit_no_service")
        if isCodexFailure
            && (lower.contains("http 451") || lower.contains("no_biscuit_no_service")) {
            return "Codex's provider rejected the connection (HTTP 451) before the turn completed. Reconnect and retry. If it repeats, sign in to Codex again and check whether your account or network permits the service."
        }
        if lower.contains("codex turn failed") && lower.contains("stream disconnected before completion") {
            return "Codex disconnected before the turn completed. Reconnect to retry the turn."
        }
        switch kind(cleaned) {
        case .credits:
            return cleaned + "\nThis turn stopped because the provider has no available quota or credits. Check the provider account or switch agents, then resend your message."
        case .limit:
            return cleaned + "\nThis turn stopped at the provider's usage limit. Wait for the limit to reset or switch agents, then resend your message. Paid continuation requires available provider credits."
        case nil:
            return cleaned
        }
    }

    /// Remove terminal control sequences and adjacent duplicate worker lines
    /// before any chat-facing error is rendered. The proxy may legitimately
    /// carry stderr diagnostics, but terminal styling and transport retries do
    /// not belong in SwiftUI text.
    static func sanitized(_ raw: String) -> String {
        var value = raw
        value = value.replacingOccurrences(
            // OSC ends at BEL or ESC-backslash. The old greedy class included
            // ESC, so two ESC-backslash-terminated links could consume every
            // diagnostic between them. Stop at either terminator explicitly.
            of: "\u{001B}\\](?:[^\u{0007}\u{001B}]|\u{001B}(?!\\\\))*(?:\u{0007}|\u{001B}\\\\)",
            with: "", options: .regularExpression)
        value = value.replacingOccurrences(
            // Captured provider stderr can be torn between writes after the
            // OSC opener but before BEL/ST. Strip only the contaminated tail
            // of that physical line so the following diagnostic survives.
            of: "\u{001B}\\][^\\r\\n]*",
            with: "", options: .regularExpression)
        value = value.replacingOccurrences(
            of: "\u{001B}\\[[0-?]*[ -/]*[@-~]",
            with: "", options: .regularExpression)
        var seen = Set<String>()
        let lines = value.split(whereSeparator: \.isNewline).map {
            String($0).trimmingCharacters(in: .whitespacesAndNewlines)
        }.filter { !$0.isEmpty && seen.insert($0).inserted }
        return lines.joined(separator: "\n")
    }

    // The provider's own reset hint, when the message carries one. Two shapes
    // observed live: claude's "resets 1am (America/New_York)" / "resets 1:30pm",
    // and antigravity's "Resets in 3h23m36s". Absolute clock times resolve to
    // the NEXT occurrence in the named zone (else the local one); relative
    // durations add to `now`. Nil when nothing parseable is present -- the
    // rate_limit_event's resetsAt is the preferred source anyway.
    static func resetDate(in raw: String, now: Date = Date(), calendar: Calendar = .current) -> Date? {
        let lower = raw.lowercased()
        // Relative: "resets in 3h23m36s", "resets in 2h 13m", "resets in 45m"
        if let r = lower.range(of: #"resets? in\s+((?:\d+\s*[dhms]\s*)+)"#, options: .regularExpression) {
            let spec = String(lower[r])
            var secs = 0.0
            let units: [(String, Double)] = [("d", 86_400), ("h", 3_600), ("m", 60), ("s", 1)]
            for (u, mult) in units {
                if let m = spec.range(of: #"(\d+)\s*"# + u, options: .regularExpression) {
                    let digits = spec[m].filter(\.isNumber)
                    secs += (Double(digits) ?? 0) * mult
                }
            }
            return secs > 0 ? now.addingTimeInterval(secs) : nil
        }
        // Absolute: "resets 1am", "resets 1:30pm (America/New_York)"
        guard let r = lower.range(of: #"resets?\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)"#, options: .regularExpression) else {
            return nil
        }
        let m = String(lower[r])
        let nums = m.split(whereSeparator: { !$0.isNumber }).compactMap { Int($0) }
        guard let hour12 = nums.first, (1...12).contains(hour12) else { return nil }
        let minute = nums.count > 1 ? nums[1] : 0
        let pm = m.hasSuffix("pm")
        var hour = hour12 % 12
        if pm { hour += 12 }
        var cal = calendar
        if let z = lower.range(of: #"\(([a-z_]+/[a-z_]+)\)"#, options: .regularExpression) {
            let name = String(lower[z]).trimmingCharacters(in: CharacterSet(charactersIn: "()"))
            if let tz = TimeZone(identifier: name.split(separator: "/").map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: "/")) {
                cal.timeZone = tz
            }
        }
        var comps = cal.dateComponents([.year, .month, .day], from: now)
        comps.hour = hour; comps.minute = minute; comps.second = 0
        guard var date = cal.date(from: comps) else { return nil }
        if date <= now { date = cal.date(byAdding: .day, value: 1, to: date) ?? date }
        return date
    }
}
