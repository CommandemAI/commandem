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
    var filterLabel: String { "Needs you (\(projectCount))" }
    var shortFilterLabel: String { "Needs \(projectCount)" }
    var sidebarLine: String? {
        guard rawItemCountIsKnown, rawItemCount > 0 else { return nil }
        let items = "\(rawItemCount) \(rawItemCount == 1 ? "item" : "items")"
        let shown = "\(projectCount) \(projectCount == 1 ? "project" : "projects")"
        guard inboxOnlyItemCount > 0 else { return items + " · " + shown }
        return items + " · " + shown + " · \(inboxOnlyItemCount) \(inboxOnlyItemCount == 1 ? "item" : "items") only in Inbox"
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
    let items: [NeedsYouInboxOnlyItem]
    private var text: String {
        items.map(\.line)
            .joined(separator: "\n")
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("Outside the visible project list").font(.caption.weight(.semibold))
            Text("Read-only details. Items keep their original workflows.")
                .font(.caption2).foregroundStyle(.secondary)
            NeedsYouInboxOnlyText(text: text).frame(height: 58)
        }
        .padding(.horizontal).padding(.vertical, Space.sm)
        .accessibilityIdentifier("inbox.outside-projects")
    }
}

private struct NeedsYouInboxOnlyText: NSViewRepresentable {
    let text: String
    func makeNSView(context: Context) -> NSTextField {
        let field = NSTextField(wrappingLabelWithString: text)
        field.identifier = NSUserInterfaceItemIdentifier("inbox.outside-projects.items")
        field.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        field.textColor = .secondaryLabelColor
        field.isSelectable = true
        field.maximumNumberOfLines = 4
        field.lineBreakMode = .byTruncatingTail
        field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        field.toolTip = text
        return field
    }
    func updateNSView(_ field: NSTextField, context: Context) {
        guard field.stringValue != text else { return }
        field.stringValue = text; field.toolTip = text
    }
}
