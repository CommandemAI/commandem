import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Observe only an owned native provider. The legacy positive must publish its
/// real help before absence on the card-capable arm can mean anything.
@MainActor
final class SidebarProjectTooltipHostedTests: XCTestCase {
    private static let legacyHelp = "Synthetic project legacy help, retained without a card"
    private static let rowLabel = "Synthetic project row"

    private enum FixtureFailure: Error { case nativeProviderNotPublished }

    private final class Actions { var presses = 0 }

    private struct Row: View {
        let showsCard: Bool
        let actions: Actions
        var body: some View {
            VStack {
                Button("Synthetic project") { actions.presses += 1 }
                    .sidebarProjectTooltip(showsCard: showsCard,
                                           legacyText: SidebarProjectTooltipHostedTests.legacyHelp)
                    .accessibilityLabel(SidebarProjectTooltipHostedTests.rowLabel)
                    .accessibilityIdentifier("tooltip.fixture.project")
            }
            .padding(20)
            .frame(width: 300, height: 90)
            // Public provider-publication precondition, matching the picker
            // fixture. A legacy native-help positive is still mandatory.
            .environment(\.accessibilityEnabled, true)
            .accessibilityElement(children: .contain)
        }
    }

    private struct Mounted {
        let window: NSWindow
        let host: NSHostingView<Row>
        let actions: Actions
        @MainActor func close() {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
    }

    private func mount(showsCard: Bool) -> Mounted {
        _ = NSApplication.shared
        let actions = Actions()
        let host = NSHostingView(rootView: Row(showsCard: showsCard, actions: actions))
        host.frame = NSRect(x: 0, y: 0, width: 300, height: 90)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.hasShadow = false
        window.animationBehavior = .none
        window.contentView = host
        window.setFrameOrigin(NSPoint(x: 120, y: showsCard ? 180 : 300))
        window.orderFront(nil)
        host.layoutSubtreeIfNeeded()
        return Mounted(window: window, host: host, actions: actions)
    }

    private func nodes(_ root: NSView) -> [AnyObject] {
        var queue: [Any] = [root]
        var seen: Set<ObjectIdentifier> = []
        var result: [AnyObject] = []
        while !queue.isEmpty && result.count < 2048 {
            let object = queue.removeFirst() as AnyObject
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else {
                queue += object.accessibilityChildren?() ?? []
                queue += object.accessibilityChildrenInNavigationOrder?() ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        XCTAssertTrue(queue.isEmpty, "INVALID_TOOLTIP_OBSERVER: local provider traversal exceeded its bound")
        return result
    }

    private func identifier(_ node: AnyObject) -> String? {
        if let accessible = node as? any NSAccessibilityProtocol {
            return accessible.accessibilityIdentifier()
        }
        return node.accessibilityIdentifier?()
    }

    private func help(_ node: AnyObject) -> String? {
        if let accessible = node as? any NSAccessibilityProtocol {
            return accessible.accessibilityHelp()
        }
        return node.accessibilityHelp?()
    }

    private func helpStrings(_ root: NSView) -> [String] {
        nodes(root).flatMap { node -> [String] in
            var values: [String] = []
            if let value = help(node), !value.isEmpty { values.append(value) }
            if let view = node as? NSView, let value = view.toolTip, !value.isEmpty {
                values.append(value)
            }
            return values
        }
    }

    private func target(_ root: NSView) -> AnyObject? {
        nodes(root).first { identifier($0) == "tooltip.fixture.project" }
    }

    private func ready(_ predicate: () -> Bool) async throws {
        for _ in 0..<300 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw FixtureFailure.nativeProviderNotPublished
    }

    private func pressAndObserve(_ mounted: Mounted) async throws {
        let button = try XCTUnwrap(target(mounted.host), "INVALID_TOOLTIP_OBSERVER: actual button unavailable")
        let label: String?
        let enabled: Bool
        let delivered: Bool
        if let accessible = button as? any NSAccessibilityProtocol {
            label = accessible.accessibilityLabel()
            enabled = accessible.isAccessibilityEnabled()
            delivered = accessible.accessibilityPerformPress()
        } else {
            label = button.accessibilityLabel?()
            enabled = button.isAccessibilityEnabled?() ?? false
            delivered = button.accessibilityPerformPress?() ?? false
        }
        XCTAssertEqual(label, Self.rowLabel, "Tooltip policy must preserve the actual native label")
        XCTAssertTrue(enabled, "Actual action must remain enabled")
        XCTAssertTrue(delivered, "Actual native press must accept the action")
        try await ready { mounted.actions.presses == 1 }
        XCTAssertEqual(mounted.actions.presses, 1, "Observe delivery rather than trusting AX press return")
    }

    private func record(_ mounted: Mounted, arm: String) throws {
        let observed = nodes(mounted.host)
        let rows: [[String: Any]] = observed.map { node in
            ["class": String(describing: type(of: node)),
             "identifier": identifier(node) ?? "",
             "ax_help": help(node) ?? "",
             "native_tooltip": (node as? NSView)?.toolTip ?? ""]
        }
        let payload: [String: Any] = ["arm": arm, "node_count": rows.count,
                                      "presses": mounted.actions.presses, "nodes": rows]
        let bytes = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
        print("SIDEBAR_TOOLTIP_NATIVE", String(decoding: bytes, as: UTF8.self))
    }

    func testCardCapabilityRemovesNativeHelpWithoutLosingFallbackLabelOrAction() async throws {
        let legacy = mount(showsCard: false)
        defer { legacy.close() }
        let card = mount(showsCard: true)
        defer { card.close() }
        // Native legacy help is the instrument's required positive control.
        // If it is unavailable, this throws INVALID rather than treating two
        // empty provider trees as a successful suppression.
        do {
            try await ready {
                self.target(legacy.host) != nil && self.target(card.host) != nil
                    && self.helpStrings(legacy.host).contains(Self.legacyHelp)
            }
        } catch {
            try record(legacy, arm: "legacy-observer-invalid")
            try record(card, arm: "card-observer-invalid")
            throw error
        }
        try await pressAndObserve(legacy)
        try await pressAndObserve(card)
        try record(legacy, arm: "legacy-fallback")
        try record(card, arm: "card-capable")
        XCTAssertTrue(helpStrings(legacy.host).contains(Self.legacyHelp))
        XCTAssertTrue(helpStrings(card.host).isEmpty,
                      "A card-capable row must not register a second native help surface")
    }
}
