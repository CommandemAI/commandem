import Foundation

/// "How to ask this agent": when to use it, what to ask it for, what never to
/// ask it. The same shape and caps as the Go `internal/asknote` package, which
/// re-validates every note it reads. Guidance for the owner and for delegating
/// agents only: what an agent may do stays decided by its permission mode and
/// the tool floor.
struct AskNote: Codable, Equatable {
    static let maxWhenChars = 200
    static let maxItems = 5
    static let maxItemChars = 120

    var when: String
    var askFor: [String]
    var neverAsk: [String]

    init(when: String, askFor: [String] = [], neverAsk: [String] = []) {
        self.when = when; self.askFor = askFor; self.neverAsk = neverAsk
    }

    enum CodingKeys: String, CodingKey {
        case when
        case askFor = "ask_for"
        case neverAsk = "never_ask"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        when = try c.decodeIfPresent(String.self, forKey: .when) ?? ""
        askFor = try c.decodeIfPresent([String].self, forKey: .askFor) ?? []
        neverAsk = try c.decodeIfPresent([String].self, forKey: .neverAsk) ?? []
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(when, forKey: .when)
        if !askFor.isEmpty { try c.encode(askFor, forKey: .askFor) }
        if !neverAsk.isEmpty { try c.encode(neverAsk, forKey: .neverAsk) }
    }

    /// Mirrors Go `AskNote.Validate`: first problem, naming its field.
    var validationError: String? {
        if let e = Self.singleLine("when", when, Self.maxWhenChars) { return e }
        if when.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return "when is required: say in one line when to use this agent"
        }
        return Self.items("ask_for", askFor) ?? Self.items("never_ask", neverAsk)
    }

    /// For a team list, for example "audits; never: write code".
    var oneLine: String {
        var out = when.trimmingCharacters(in: .whitespacesAndNewlines)
        if !neverAsk.isEmpty { out += "; never: " + neverAsk.joined(separator: ", ") }
        return out
    }

    private static func items(_ field: String, _ list: [String]) -> String? {
        if list.count > maxItems { return "\(field) has \(list.count) entries, at most \(maxItems) allowed" }
        for (i, s) in list.enumerated() {
            let name = "\(field)[\(i)]"
            if s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                return "\(name) is empty: remove it or write a short phrase"
            }
            if let e = singleLine(name, s, maxItemChars) { return e }
        }
        return nil
    }

    private static func singleLine(_ name: String, _ s: String, _ max: Int) -> String? {
        if s.unicodeScalars.contains(where: { $0 == "\n" || $0 == "\r" || $0 == "\0" }) {
            return "\(name) must be a single line"
        }
        if s.unicodeScalars.count > max { return "\(name) exceeds \(max) characters" }
        return nil
    }
}

/// Editor-side shaping: one item per line in the field, blank lines dropped, a
/// note with nothing in it is no note. Validation stays in `AskNote`.
enum AskNoteDraft {
    static func lines(_ items: [String]) -> String { items.joined(separator: "\n") }

    static func items(_ text: String) -> [String] {
        text.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    static func note(when: String, askFor: String, neverAsk: String) -> AskNote? {
        let w = when.trimmingCharacters(in: .whitespacesAndNewlines)
        let a = items(askFor), n = items(neverAsk)
        if w.isEmpty && a.isEmpty && n.isEmpty { return nil }
        return AskNote(when: w, askFor: a, neverAsk: n)
    }
}
