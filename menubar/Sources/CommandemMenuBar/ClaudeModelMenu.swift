import Foundation

/// Pure presentation of already-admitted choices. IDs remain the action and
/// checkbox identity; a rolling alias never consumes its exact target's row.
enum ClaudeModelMenu {
    static let latestAliases = ["fable", "opus", "sonnet", "haiku"]

    enum Row: Equatable {
        case heading(String)
        case separator
        case model(id: String, title: String, checked: Bool)
    }

    private struct Pinned {
        let id: String
        let family: String
        let version: [Int]
        let date: String?
        var familyOrder: Int { ClaudeModelMenu.latestAliases.firstIndex(of: family) ?? ClaudeModelMenu.latestAliases.count }
        var name: String { family.capitalized + " " + version.map(String.init).joined(separator: ".") }
    }

    private static func decimal(_ value: String) -> Int? {
        guard !value.isEmpty, value.utf8.allSatisfy({ $0 >= 48 && $0 <= 57 }) else { return nil }
        return Int(value)
    }

    private static func dateLabel(_ value: String) -> String? {
        guard value.utf8.count == 8, let _ = decimal(value) else { return nil }
        let yearText = String(value.prefix(4)), monthText = String(value.dropFirst(4).prefix(2))
        let dayText = String(value.suffix(2))
        guard let year = Int(yearText), let month = Int(monthText), let day = Int(dayText) else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        let components = DateComponents(year: year, month: month, day: day)
        guard let date = calendar.date(from: components) else { return nil }
        let checked = calendar.dateComponents([.year, .month, .day], from: date)
        guard checked.year == year, checked.month == month, checked.day == day else { return nil }
        return yearText + "-" + monthText + "-" + dayText
    }

    private static func parsePinnedID(_ id: String) -> Pinned? {
        let parts = id.split(separator: "-", omittingEmptySubsequences: false).map(String.init)
        guard parts.first == "claude", let familyIndex = parts.firstIndex(where: latestAliases.contains),
              (1...3).contains(familyIndex) else { return nil }
        let family = parts[familyIndex]
        var versionText: [String]
        var date: String? = nil
        if familyIndex == 1 {
            versionText = Array(parts.dropFirst(2))
            if versionText.count > 1, let last = versionText.last, last.utf8.count == 8 {
                guard let parsed = dateLabel(last) else { return nil }
                date = parsed; versionText.removeLast()
            }
        } else {
            versionText = Array(parts[1..<familyIndex])
            let tail = Array(parts.dropFirst(familyIndex + 1))
            guard tail.count <= 1 else { return nil }
            if let last = tail.first {
                guard let parsed = dateLabel(last) else { return nil }
                date = parsed
            }
        }
        guard (1...2).contains(versionText.count) else { return nil }
        let version = versionText.compactMap(decimal)
        guard version.count == versionText.count, let major = version.first, major > 0 else { return nil }
        return Pinned(id: id, family: family, version: version, date: date)
    }

    private static func newestFirst(_ left: Pinned, _ right: Pinned) -> Bool {
        if left.familyOrder != right.familyOrder { return left.familyOrder < right.familyOrder }
        for index in 0..<max(left.version.count, right.version.count) {
            let lhs = index < left.version.count ? left.version[index] : 0
            let rhs = index < right.version.count ? right.version[index] : 0
            if lhs != rhs { return lhs > rhs }
        }
        if left.date != right.date { return (left.date ?? "") > (right.date ?? "") }
        return left.id < right.id
    }

    private static func latestTitle(_ alias: String, label: String?) -> String {
        let family = alias.capitalized
        guard let label, !label.isEmpty else { return family + " (latest)" }
        let prefix = family + " "
        let resolution = label.hasPrefix(prefix) ? String(label.dropFirst(prefix.count)) : label
        return family + " (latest: " + resolution + ")"
    }

    static func rows(choices: [String], selected: String, aliasLabels: [String: String]) -> [Row] {
        var seen = Set<String>()
        let ids = (["default"] + latestAliases + choices + (selected.isEmpty ? [] : [selected]))
            .filter { !$0.isEmpty && seen.insert($0).inserted }
        let explicit = ids.filter { $0 != "default" && !latestAliases.contains($0) }
        let pinned = explicit.compactMap(parsePinnedID).sorted(by: newestFirst)
        let pinnedIDs = Set(pinned.map(\.id))
        let unknown = explicit.filter { !pinnedIDs.contains($0) }
        let nameCounts = Dictionary(grouping: pinned, by: \.name).mapValues(\.count)
        var rows: [Row] = [.model(id: "default", title: ChatAgentPrefs.label("claude") + "'s default", checked: selected == "default"), .heading("Latest")]
        rows += latestAliases.map { .model(id: $0, title: latestTitle($0, label: aliasLabels[$0]), checked: $0 == selected) }
        if !explicit.isEmpty {
            rows += [.separator, .heading("Pinned versions")]
            rows += pinned.map { item in
                let qualifier = (nameCounts[item.name] ?? 0) > 1 ? item.date : nil
                let title = item.name + " (pinned" + (qualifier.map { ", " + $0 } ?? "") + ")"
                return .model(id: item.id, title: title, checked: item.id == selected)
            }
            rows += unknown.map { .model(id: $0, title: $0, checked: $0 == selected) }
        }
        // Unknown IDs stay literal. Reserve those titles first; known rows can
        // append their exact ID if normalization or vendor labels collide.
        let counts = Dictionary(grouping: rows.compactMap { row -> String? in
            if case let .model(_, title, _) = row { return title }; return nil
        }, by: { $0 }).mapValues(\.count)
        let literalIDs = Set(unknown)
        var used = literalIDs
        return rows.map { row in
            guard case let .model(id, original, checked) = row, !literalIDs.contains(id) else { return row }
            var title = original
            if (counts[title] ?? 0) > 1 || used.contains(title) { title += " [" + id + "]" }
            while used.contains(title) { title += " [" + id + "]" }
            used.insert(title)
            return .model(id: id, title: title, checked: checked)
        }
    }

    struct Choice: Equatable {
        let id: String
        let title: String
        let checked: Bool
    }

    /// The same admitted rows, grouped for a short root menu: the default and
    /// the rolling aliases, then pinned versions by family (newest first), then
    /// literal IDs that match no known shape.
    struct Layout: Equatable {
        var latest: [Choice] = []
        var pinned: [(family: String, rows: [Choice])] = []
        var unknown: [Choice] = []
        static func == (l: Layout, r: Layout) -> Bool {
            l.latest == r.latest && l.unknown == r.unknown
                && l.pinned.map(\.family) == r.pinned.map(\.family)
                && l.pinned.map(\.rows) == r.pinned.map(\.rows)
        }
    }

    static func layout(choices: [String], selected: String, aliasLabels: [String: String]) -> Layout {
        var out = Layout()
        var inPinned = false
        for row in rows(choices: choices, selected: selected, aliasLabels: aliasLabels) {
            switch row {
            case let .heading(title): if title == "Pinned versions" { inPinned = true }
            case .separator: break
            case let .model(id, title, checked):
                let choice = Choice(id: id, title: title, checked: checked)
                if !inPinned { out.latest.append(choice) }
                else if let pinned = parsePinnedID(id) {
                    if let index = out.pinned.firstIndex(where: { $0.family == pinned.family }) {
                        out.pinned[index].rows.append(choice)
                    } else {
                        out.pinned.append((pinned.family, [choice]))
                    }
                } else { out.unknown.append(choice) }
            }
        }
        return out
    }
}
