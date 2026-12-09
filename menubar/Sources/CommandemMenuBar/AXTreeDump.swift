import AppKit

/// In-process twin of `scripts/axwalk.swift --dump`: one bounded traversal of
/// the app's OWN accessibility tree (NSAccessibility on its own windows needs
/// no Accessibility permission), reporting the role histogram plus a few
/// sample labels per role. Written next to the window capture as
/// `diagnostics/window-latest-ax.json`. Runs only when a capture is requested,
/// never on a render path. Output is bounded; truncation is recorded.
enum AXTreeDump {
    struct Limits: Equatable {
        var maxNodes = 4000
        var maxDepth = 12
        var maxChildrenPerNode = 64
        var maxSamplesPerRole = 4
        var maxRoles = 40
        var maxLabelLength = 60
    }

    struct Report: Codable, Equatable {
        var schema = 1
        var source = "in-process NSAccessibility of the app's own main window (no Accessibility permission)"
        var total = 0
        var maxDepthSeen = 0
        var truncated = false
        var truncatedBy: [String] = []
        var roles: [String: Int] = [:]
        var samples: [String: [String]] = [:]
        var limits: LimitsCodable
    }

    struct LimitsCodable: Codable, Equatable {
        let maxNodes: Int, maxDepth: Int, maxChildrenPerNode: Int, maxSamplesPerRole: Int
    }

    /// Walks `root` (an NSView, NSWindow or other NSAccessibility element).
    @MainActor
    static func build(root: Any, limits: Limits = Limits()) -> Report {
        var report = Report(limits: LimitsCodable(
            maxNodes: limits.maxNodes, maxDepth: limits.maxDepth,
            maxChildrenPerNode: limits.maxChildrenPerNode,
            maxSamplesPerRole: limits.maxSamplesPerRole))
        var reasons = Set<String>()

        func walk(_ el: Any, depth: Int) {
            guard report.total < limits.maxNodes else { reasons.insert("maxNodes"); return }
            guard depth <= limits.maxDepth else { reasons.insert("maxDepth"); return }
            report.total += 1
            report.maxDepthSeen = max(report.maxDepthSeen, depth)
            let ax = el as? NSAccessibilityProtocol
            let role = ax?.accessibilityRole()?.rawValue ?? "AXUnknown"
            if report.roles[role] != nil || report.roles.count < limits.maxRoles {
                report.roles[role, default: 0] += 1
                let text = [ax?.accessibilityTitle(), ax?.accessibilityLabel(),
                            ax?.accessibilityValue() as? String]
                    .compactMap { $0 }.first { !$0.isEmpty }
                if let text, (report.samples[role]?.count ?? 0) < limits.maxSamplesPerRole {
                    report.samples[role, default: []].append(
                        String(text.prefix(limits.maxLabelLength))
                            .replacingOccurrences(of: "\n", with: " "))
                }
            } else {
                reasons.insert("maxRoles")
            }
            var kids: [Any] = ax?.accessibilityChildren() ?? []
            if kids.isEmpty, let view = el as? NSView { kids = view.subviews }
            if kids.count > limits.maxChildrenPerNode { reasons.insert("maxChildrenPerNode") }
            for kid in kids.prefix(limits.maxChildrenPerNode) { walk(kid, depth: depth + 1) }
        }
        walk(root, depth: 0)
        report.truncated = !reasons.isEmpty
        report.truncatedBy = reasons.sorted()
        return report
    }

    static func write(_ report: Report, to destination: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        let data = try encoder.encode(report)
        let manager = FileManager.default
        try manager.createDirectory(
            at: destination.deletingLastPathComponent(),
            withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        try data.write(to: destination, options: .atomic)
        try manager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }
}
