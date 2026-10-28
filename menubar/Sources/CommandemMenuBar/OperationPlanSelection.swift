import Foundation

/// Retained exact board identities. No registry, filesystem or preference reads.
enum OperationPlanSelection {
    struct Item: Hashable, Sendable, Identifiable {
        let project: String
        let root: String
        let missionID: String
        let title: String
        var ref: String { "\(project)@\(missionID)" }
        var id: String { "\(ref.utf8.count):\(ref)\(root.utf8.count):\(root)" }
    }

    enum Invalid: Error { case empty, identity, duplicate, tooMany }

    static func item(for mission: CommandemRoadmapBoard.Mission) -> Item? {
        guard let missionID = mission.missionID else { return nil }
        let value = Item(project: mission.project, root: mission.workingDir,
                         missionID: missionID, title: mission.title)
        return valid(value) ? value : nil
    }

    static func sorted(_ items: Set<Item>) throws -> [Item] {
        guard !items.isEmpty else { throw Invalid.empty }
        guard items.count <= 256 else { throw Invalid.tooMany }
        var refs = Set<String>()
        for value in items {
            guard valid(value) else { throw Invalid.identity }
            guard refs.insert(value.ref).inserted else { throw Invalid.duplicate }
        }
        return items.sorted { $0.ref < $1.ref }
    }

    static func reconcile(_ selected: Set<Item>, against missions: [CommandemRoadmapBoard.Mission]) -> Set<Item> {
        var byRef: [String: [Item]] = [:]
        for mission in missions {
            if let value = item(for: mission) { byRef[value.ref, default: []].append(value) }
        }
        // Ambiguous board refs invalidate selection even when the duplicate rows
        // look identical. A changed title/root requires an explicit new choice.
        return Set(selected.filter { value in
            guard valid(value), let matches = byRef[value.ref], matches.count == 1 else { return false }
            return matches[0] == value
        })
    }

    /// Check the current catalog at a selection change or explicit Preview,
    /// rather than scanning it from every row/body evaluation. Set membership
    /// alone cannot distinguish two identical rows with the same Mission ref.
    static func admissionIssue(_ selected: Set<Item>, against missions: [CommandemRoadmapBoard.Mission]) -> String? {
        guard !selected.isEmpty else { return nil }
        guard let requested = try? sorted(selected) else {
            return "The selected Mission identities are ambiguous or stale. Clear the selection and refresh Plan."
        }
        let refs = Set(requested.map(\.ref))
        var matches: [String: [CommandemRoadmapBoard.Mission]] = [:]
        for mission in missions {
            guard let id = mission.missionID else { continue }
            let ref = "\(mission.project)@\(id)"
            if refs.contains(ref) { matches[ref, default: []].append(mission) }
        }
        for item in requested {
            let current = matches[item.ref] ?? []
            if current.count > 1 {
                return "Duplicate Mission \(item.ref). Clear the selection, repair the duplicate in commandem.toml, then refresh Plan."
            }
            guard current.count == 1, self.item(for: current[0]) == item else {
                return "Mission \(item.ref) changed or is unavailable. Clear the selection and refresh Plan."
            }
        }
        return nil
    }

    private static func valid(_ value: Item) -> Bool {
        func clean(_ text: String, maximum: Int) -> Bool {
            !text.isEmpty && text.utf8.count <= maximum
                && text == text.trimmingCharacters(in: .whitespacesAndNewlines)
                && !text.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0) }
        }
        guard clean(value.project, maximum: 256), !value.project.contains("@"),
              clean(value.root, maximum: 4096), value.root.hasPrefix("/"),
              clean(value.title, maximum: 4096),
              value.missionID.range(of: "^m-[0-9a-f]{8}$", options: .regularExpression) != nil else { return false }
        return !value.root.split(separator: "/", omittingEmptySubsequences: false).contains { $0 == "." || $0 == ".." }
    }
}
