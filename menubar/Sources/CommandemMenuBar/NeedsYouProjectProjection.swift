import AppKit
import SwiftUI

/// An original raw Inbox item plus a closed, factual explanation of its
/// absence from this window's project list. No new Review/dismiss identity.
struct NeedsYouInboxOnlyItem: Identifiable, Equatable {
    enum Absence: Equatable {
        case projectUnavailable, workbenchBaseUnavailable, outsideScope
        var explanation: String {
            switch self {
            case .projectUnavailable: "Project is not available in the current project list."
            case .workbenchBaseUnavailable: "Workbench base is not available in the current project list."
            case .outsideScope: "Outside the current sidebar scope."
            }
        }
    }
    let item: NeedsYouItem
    let absence: Absence
    var id: String { item.id }
    var project: String { item.project }
    var reason: String { item.reason }
    var line: String {
        (project.isEmpty ? "Unassigned project" : project) + ": " + reason + " (" + absence.explanation + ")"
    }
}

/// Sidebar PROJECT navigation only. Raw Inbox items and its badge stay global.
struct NeedsYouProjectProjection {
    let projects: [CommandemProject]
    let rawItemCount: Int
    let rawItemCountIsKnown: Bool
    let inboxOnlyItems: [NeedsYouInboxOnlyItem]
    var projectCount: Int { projects.count }
    var inboxOnlyItemCount: Int { inboxOnlyItems.count }
    var filterLabel: String { "\(BucketLabel.attention.long) (\(projectCount))" }
    var shortFilterLabel: String { "\(BucketLabel.attention.short) \(projectCount)" }
    var sidebarLine: String? {
        guard rawItemCountIsKnown, rawItemCount > 0 else { return nil }
        let items = "\(rawItemCount) \(rawItemCount == 1 ? "item" : "items")"
        let shown = "\(projectCount) \(projectCount == 1 ? "project" : "projects")"
        let need = projectCount == 1 ? "needs" : "need"
        guard inboxOnlyItemCount > 0 else { return "\(shown) \(need) you, \(items)" }
        guard projectCount > 0 else { return "0 projects here, \(items) in Inbox" }
        return "\(shown) \(need) you, \(items) (\(inboxOnlyItemCount) in Inbox only)"
    }
    var inboxOnlyText: String {
        inboxOnlyItems.map(\.line)
            .joined(separator: "\n")
    }

    static func build(summary: NeedsYouSummary, registered: [CommandemProject],
                      visibleNames: Set<String>, fallback: [CommandemProject],
                      cachedWorkbenchParents: [String: String]) -> Self {
        let byName = Dictionary(registered.map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        var rows: [CommandemProject] = [], seen = Set<String>(), outside: [NeedsYouInboxOnlyItem] = []
        func append(_ name: String) -> NeedsYouInboxOnlyItem.Absence? {
            let base: String
            if let original = byName[name] {
                if SidebarTree.isWorkbench(original) {
                    guard let parent = SidebarTree.parent(of: original, among: registered) else {
                        return .workbenchBaseUnavailable
                    }
                    base = parent
                } else { base = original.name }
            } else if let parent = cachedWorkbenchParents[name], let known = byName[parent],
                      !SidebarTree.isWorkbench(known) {
                // This exact mapping came from the existing lane cache. Never
                // classify an unregistered dash-prefixed name by its spelling.
                base = parent
            } else { return .projectUnavailable }
            guard let project = byName[base] else { return .projectUnavailable }
            guard visibleNames.contains(base) else { return .outsideScope }
            if seen.insert(base).inserted { rows.append(project) }
            return nil
        }
        if summary.isKnown {
            for item in summary.items {
                if let absence = append(item.project) {
                    outside.append(NeedsYouInboxOnlyItem(item: item, absence: absence))
                }
            }
        } else {
            for project in fallback { _ = append(project.name) }
        }
        return Self(projects: rows, rawItemCount: summary.itemCount,
                    rawItemCountIsKnown: summary.isKnown, inboxOnlyItems: outside)
    }
}

/// A bounded, read-only name/reason disclosure. These raw items do not acquire
/// Review identities, clearing authority, or another badge/count store.
struct NeedsYouInboxOnlyDisclosure: View {
    struct Group: Equatable {
        let heading: String
        let text: String
        let items: [NeedsYouInboxOnlyItem]
    }
    let items: [NeedsYouInboxOnlyItem]

    /// Read-only presentation consumed by the actual native field below.
    var groups: [Group] {
        guard !items.isEmpty else { return [] }
        let scoped = items.filter { $0.absence == .outsideScope }
        let unavailable = items.filter { $0.absence != .outsideScope }
        return [("Outside this sidebar scope", scoped), ("Project not in your list", unavailable)]
            .filter { !$0.1.isEmpty }
            .map { heading, rows in
                Group(heading: heading, text: rows.map {
                    ($0.project.isEmpty ? "Unassigned project" : $0.project) + ": " + $0.reason
                }.joined(separator: "\n"), items: rows)
            }
    }

    @MainActor var document: NSAttributedString {
        let text = NSMutableAttributedString(string: "")
        let rowFont = NSFont.systemFont(ofSize: NSFont.smallSystemFontSize)
        let row: [NSAttributedString.Key: Any] = [.font: rowFont, .foregroundColor: NSColor.secondaryLabelColor]
        let heading: [NSAttributedString.Key: Any] = [
            .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize, weight: .semibold),
            .foregroundColor: NSColor.secondaryLabelColor]
        for group in groups {
            if text.length > 0 { text.append(NSAttributedString(string: "\n\n", attributes: row)) }
            if !group.heading.isEmpty {
                text.append(NSAttributedString(string: group.heading + "\n", attributes: heading))
            }
            text.append(NSAttributedString(string: group.text, attributes: row))
        }
        return text
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("Outside the visible project list").font(.caption.weight(.semibold))
            Text("Read-only details. Items keep their original workflows.")
                .font(.caption2).foregroundStyle(.secondary)
            NeedsYouInboxOnlyText(text: document, toolTip: items.map(\.line).joined(separator: "\n"),
                                  maximumLines: 8).frame(height: 112)
        }
        .padding(.horizontal).padding(.vertical, Space.sm)
        .accessibilityIdentifier("inbox.outside-projects")
    }
}

private struct NeedsYouInboxOnlyText: NSViewRepresentable {
    let text: NSAttributedString
    let toolTip: String
    let maximumLines: Int
    func makeNSView(context: Context) -> NSTextField {
        let field = NSTextField(wrappingLabelWithString: text.string)
        field.identifier = NSUserInterfaceItemIdentifier("inbox.outside-projects.items")
        field.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        field.textColor = .secondaryLabelColor
        field.isSelectable = true
        field.maximumNumberOfLines = maximumLines
        field.lineBreakMode = .byTruncatingTail
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        field.attributedStringValue = text
        field.toolTip = toolTip
        return field
    }
    func updateNSView(_ field: NSTextField, context: Context) {
        if !field.attributedStringValue.isEqual(to: text) { field.attributedStringValue = text }
        if field.toolTip != toolTip { field.toolTip = toolTip }
        if field.maximumNumberOfLines != maximumLines { field.maximumNumberOfLines = maximumLines }
    }
}
