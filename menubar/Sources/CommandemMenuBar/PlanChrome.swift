import Foundation

/// Pure rules for the Plan tab's chrome (design-review 13 section 2 and 3, build
/// order 18 slices P1 and P2). Kept out of the views so each rule is a test.

/// The one-line "Next" suggestion that replaces the four pulse tiles and the
/// tall Next card.
enum PlanNextLine {
    static let cap = 140

    /// One physical line: newlines collapse to spaces, then the display cap.
    static func text(_ nextAction: String) -> String {
        let flat = nextAction.split(whereSeparator: \.isNewline).joined(separator: " ")
            .trimmingCharacters(in: .whitespaces)
        return flat.count > cap ? String(flat.prefix(cap)) + "\u{2026}" : flat
    }

    /// Hidden when the suggestion names the Mission already selected in the list
    /// (it would repeat the highlighted row), and when there is nothing to say.
    static func hidden(nextAction: String, selectedTitle: String?) -> Bool {
        if nextAction.trimmingCharacters(in: .whitespaces).isEmpty { return true }
        guard let t = selectedTitle?.trimmingCharacters(in: .whitespaces), !t.isEmpty else { return false }
        return nextAction.localizedCaseInsensitiveContains(t)
    }
}

/// The single counts row: `Now 3 · Next 4 · Later 14 · Done 45`, one vocabulary.
/// "At risk" appears only when above zero; an over-full Now is a tint, not a tile.
enum PlanCountsRow {
    struct Stat: Equatable {
        let label: String
        let count: Int
        let tone: Tone
        let help: String?
    }
    enum Tone: Equatable { case normal, warn, bad }

    static let vocabulary = ["Now", "Next", "Later", "Done", "At risk"]

    static func stats(counts: [String: Int], atRisk: Int, wipSoftLimit: Int) -> [Stat] {
        var out: [Stat] = []
        let now = counts["now"] ?? 0
        out.append(Stat(label: "Now", count: now, tone: now > wipSoftLimit ? .warn : .normal,
                        help: now > wipSoftLimit
                            ? "More than \(wipSoftLimit) Missions in Now. Finishing beats starting." : nil))
        out.append(Stat(label: "Next", count: counts["next"] ?? 0, tone: .normal, help: nil))
        if (counts["later"] ?? 0) > 0 {
            out.append(Stat(label: "Later", count: counts["later"] ?? 0, tone: .normal, help: nil))
        }
        out.append(Stat(label: "Done", count: counts["done"] ?? 0, tone: .normal, help: nil))
        if atRisk > 0 {
            out.append(Stat(label: "At risk", count: atRisk, tone: .bad,
                            help: "Missions due within \(PlanDeadline.defaultRiskDays) days that still need to land or pass a verified check."))
        }
        return out
    }
}

/// Source problems the Plan reads report (`source_errors`). One quiet footer
/// line, never a top banner (13 section 3).
enum PlanSourceIssues {
    /// A standing, by-design note rather than a failure.
    static func isByDesign(_ value: String) -> Bool { value.hasPrefix("PR reviews omitted") }

    /// True when `project` appears in `text` as a whole name. "commandem.toml" is a
    /// file name, not the project Commandem, so a '.', '-', '_' or alphanumeric
    /// beside the match means it is part of a longer token.
    static func names(_ project: String, in text: String) -> Bool {
        let hay = text.lowercased(), needle = project.lowercased()
        guard !needle.isEmpty else { return false }
        func part(_ c: Character) -> Bool { c.isLetter || c.isNumber || "-_.".contains(c) }
        var from = hay.startIndex
        while let r = hay.range(of: needle, range: from..<hay.endIndex) {
            let before = r.lowerBound == hay.startIndex ? nil : hay[hay.index(before: r.lowerBound)]
            let after = r.upperBound == hay.endIndex ? nil : hay[r.upperBound]
            if !(before.map(part) ?? false) && !(after.map(part) ?? false) { return true }
            from = r.upperBound
        }
        return false
    }

    /// nil when there is nothing worth saying. In project scope only a problem
    /// that names THIS project counts.
    static func line(_ errors: [String: String], project: String?) -> String? {
        let relevant = errors.filter { _, value in
            if isByDesign(value) { return false }
            guard let project else { return true }
            return names(project, in: value)
        }
        guard !relevant.isEmpty else { return nil }
        let text = RoadmapBoardView.partialSourceMessage(relevant)
        return text.count > 260 ? String(text.prefix(260)) + "\u{2026}" : text
    }

    static let generalSentence = "Some sources could not be read"

    /// Footer lines: the project-specific line when one matches, and ALWAYS the
    /// general line when the read was partial (non-zero exit) or any source
    /// reported an error other than the documented by-design note. It names the
    /// kinds, so a failure that does not name this project is never hidden.
    static func lines(_ errors: [String: String], project: String?, partialRead: Bool) -> [String] {
        var out: [String] = []
        if let specific = line(errors, project: project) { out.append(specific) }
        let kinds = errors.filter { !isByDesign($0.value) }.keys.sorted()
        if partialRead || !kinds.isEmpty {
            out.append(kinds.isEmpty ? generalSentence + "."
                                     : generalSentence + " (" + kinds.joined(separator: ", ") + ").")
        }
        return out
    }
}
