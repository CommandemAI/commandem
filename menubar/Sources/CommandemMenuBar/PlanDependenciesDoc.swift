import AppKit
import SwiftUI

/// The Plan Dependencies view as ONE document of blocking chains (design-review
/// 13 section 5, 18 slice P3). It replaces a LazyVStack of composed cards
/// (`dependencyRow`): the doctrine says a scrolled region is a document.
///
/// Affordance ledger (written before the code):
/// - Stays: click a Mission to select it (the same `selectedCardID` the inspector
///   reads), double-click or Return opens it, arrows move, right-click offers the
///   per-Mission menu the list already has.
/// - Moves: "NEEDS" and "BLOCKS" columns become text lines under the Mission:
///   "Waiting on A, then B" (the chain, nearest blocker first) and "Blocks N: ...".
/// - Lost: the per-card Blocked/Ready pill and the hourglass/check glyph per
///   prerequisite. The words "Waiting on" and "Not blocked by another Mission."
///   carry the same fact without a per-line view.
enum PlanDependenciesDoc {
    /// The exact sentence for a Mission that nothing unfinished stands in front of.
    static let notBlocked = "Not blocked by another Mission."
    static let titleCap = 160
    static let issueCap = 160
    static let chainDepth = 6
    static let chainsPerMission = 3
    static let dependentsShown = 3

    struct Block: Equatable {
        let id: String
        let header: String
        let lines: [String]
    }

    private static func cap(_ s: String, _ n: Int) -> String {
        s.count > n ? String(s.prefix(n)) + "\u{2026}" : s
    }

    /// One Mission's chain of unfinished prerequisites, nearest first, following
    /// each node's first unfinished prerequisite. Cycle-safe and depth-capped.
    static func chain(from first: CommandemRoadmapBoard.Mission,
                      nodes: [String: CommandemRoadmapBoard.DependencyNode]) -> (titles: [String], truncated: Bool) {
        var titles: [String] = []
        var seen = Set<String>()
        var current: CommandemRoadmapBoard.Mission? = first
        while let m = current {
            if !seen.insert(m.id).inserted { return (titles, true) }
            titles.append(cap(m.title, titleCap))
            if titles.count >= chainDepth {
                return (titles, !(nodes[m.id]?.blockedBy.isEmpty ?? true))
            }
            current = nodes[m.id]?.blockedBy.first
        }
        return (titles, false)
    }

    /// Blocked Missions first, then by project and position, like the old view.
    static func blocks(_ all: [CommandemRoadmapBoard.DependencyNode],
                       visible: Set<String>) -> [Block] {
        let byID = Dictionary(all.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let shown = all.filter { visible.contains($0.id) && $0.isConnected }.sorted {
            if $0.isBlocked != $1.isBlocked { return $0.isBlocked }
            let p = $0.mission.project.localizedCaseInsensitiveCompare($1.mission.project)
            if p != .orderedSame { return p == .orderedAscending }
            return $0.mission.index < $1.mission.index
        }
        return shown.map { node in
            var lines: [String] = []
            if !node.isBlocked {
                lines.append(notBlocked)
            } else {
                for blocker in node.blockedBy.prefix(chainsPerMission) {
                    let c = chain(from: blocker, nodes: byID)
                    lines.append("Waiting on " + c.titles.joined(separator: ", then ")
                                 + (c.truncated ? ", and more" : ""))
                }
                if node.blockedBy.count > chainsPerMission {
                    lines.append("and \(node.blockedBy.count - chainsPerMission) more Missions in the way")
                }
                for ref in node.unresolved.prefix(chainsPerMission) { lines.append("Missing \(cap(ref, issueCap))") }
                for issue in node.issues where !node.unresolved.contains(where: { issue.contains($0) }) {
                    lines.append(cap(issue, issueCap))
                }
            }
            if !node.dependents.isEmpty {
                let names = node.dependents.prefix(dependentsShown).map { cap($0.title, 60) }.joined(separator: ", ")
                let extra = node.dependents.count > dependentsShown ? " and \(node.dependents.count - dependentsShown) more" : ""
                lines.append("Blocks \(node.dependents.count): \(names)\(extra)")
            }
            let word = node.mission.status.prefix(1).uppercased() + node.mission.status.dropFirst()
            return Block(id: node.id, header: "\(cap(node.mission.title, titleCap))   \(word)", lines: lines)
        }
    }

    static func key(_ blocks: [Block], selectedID: String?) -> Int {
        var h = Hasher()
        h.combine(selectedID)
        for b in blocks { h.combine(b.id); h.combine(b.header); h.combine(b.lines) }
        return h.finalize()
    }

    static func build(_ blocks: [Block], selectedID: String?) -> PlanMissionsDoc.Built {
        let out = NSMutableAttributedString()
        var ranges: [String: NSRange] = [:]
        var ids: [String] = []
        let head = NSFont.systemFont(ofSize: 13, weight: .medium)
        let small = NSFont.systemFont(ofSize: 11)
        for b in blocks {
            let start = out.length
            let selected = b.id == selectedID
            func para(first: Bool) -> NSParagraphStyle {
                let ps = NSMutableParagraphStyle()
                ps.paragraphSpacingBefore = first ? 8 : 0
                ps.paragraphSpacing = 1
                ps.firstLineHeadIndent = DocDecor.cardContentIndent + (first ? 0 : 14)
                ps.headIndent = DocDecor.cardContentIndent + (first ? 0 : 14)
                ps.tailIndent = -DocDecor.cardContentIndent
                ps.lineBreakMode = .byTruncatingTail
                return ps
            }
            out.append(NSAttributedString(string: (selected ? "\u{25B8} " : "") + b.header + "\n", attributes: [
                .font: head, .foregroundColor: NSColor.labelColor, .paragraphStyle: para(first: true)]))
            for line in b.lines {
                let blocked = line != notBlocked && !line.hasPrefix("Blocks ")
                out.append(NSAttributedString(string: line + "\n", attributes: [
                    .font: small,
                    .foregroundColor: blocked ? NSColor.systemOrange : NSColor.secondaryLabelColor,
                    .paragraphStyle: para(first: false)]))
            }
            let range = NSRange(location: start, length: out.length - start)
            out.addAttribute(PlanMissionsDoc.missionIDAttr, value: b.id, range: range)
            if selected {
                out.addAttribute(DocDecor.cardAttr, value: CardDecoration(
                    fill: NSColor.controlAccentColor.withAlphaComponent(0.14),
                    stroke: NSColor.controlAccentColor.withAlphaComponent(0.35),
                    edge: .controlAccentColor), range: range)
            }
            ranges[b.id] = range
            ids.append(b.id)
        }
        return PlanMissionsDoc.Built(text: out, ids: ids, ranges: ranges)
    }
}

@MainActor enum PlanDependenciesMemo {
    private static var entry: (key: Int, built: PlanMissionsDoc.Built)?
    static func built(key: Int, _ build: () -> PlanMissionsDoc.Built) -> PlanMissionsDoc.Built {
        if let e = entry, e.key == key { return e.built }
        let b = build()
        entry = (key, b)
        return b
    }
}
