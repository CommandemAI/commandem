import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Trigger: the the study demo frames (2026-12-06) showed the Plan pane's Resources and Accounts strip
/// drawn over the window toolbar at 1024pt wide. Mechanism under test: at that width the header wraps to
/// its tallest form, the pane content becomes taller than the pane, and a centered overflow pushes the
/// top of the content above the pane (under the toolbar). The check: the header's search field must
/// start at or below the pane's top edge. The window is created offscreen and never ordered front,
/// so nothing activates or takes focus.
@MainActor
final class PlanPaneTopEdgeTests: XCTestCase {
    private func nodes(_ root: NSView) -> [NSObject] {
        var pending: [NSObject] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !pending.isEmpty, seen.count < 8192 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            if let ax = node as? any NSAccessibilityProtocol, let kids = ax.accessibilityChildren() as NSArray? {
                for k in kids { if let k = k as? NSObject { pending.append(k) } }
            }
            if let v = node as? NSView { pending.append(contentsOf: v.subviews) }
        }
        return result
    }

    private func identifier(_ n: NSObject) -> String? {
        (n as? any NSAccessibilityProtocol)?.accessibilityIdentifier()
    }

    private func frame(_ n: NSObject, in window: NSWindow) -> NSRect? {
        if let v = n as? NSView { return window.convertToScreen(v.convert(v.bounds, to: nil)) }
        return (n as? any NSAccessibilityProtocol)?.accessibilityFrame()
    }

    /// Top edge (screen y, bottom-left origin, so larger = higher) of the header search field versus the
    /// pane window's top edge.
    private func headerOverflow(width: CGFloat, height: CGFloat) throws -> CGFloat {
        let suite = "commandem-plan-top-edge-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("all", forKey: "commandem.plan.scope")
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest write") })
        let host = WorkPaneHost()
        let capacity: [CommandemRoadmapBoard.CapacityRow] = [
            .init(provider: "claude", account: "default", kind: "subscription", window: "7d", usedPct: 34, amountUSD: nil, resetsAt: nil, freshness: 5, source: "fixture"),
            .init(provider: "claude", account: "work", kind: "subscription", window: "7d", usedPct: 34, amountUSD: nil, resetsAt: nil, freshness: 5, source: "fixture"),
            .init(provider: "codex", account: "personal", kind: "subscription", window: "5h", usedPct: 18, amountUSD: nil, resetsAt: nil, freshness: 5, source: "fixture"),
        ]
        let resources: [CommandemRoadmapBoard.ResourceCapacityRow] = [
            .init(id: "concurrency:agents", kind: "concurrency", name: "Agent slots", state: "available", detail: "1 active · 1 queued", used: nil, total: nil, usedPct: nil, source: "fixture"),
            .init(id: "local:host", kind: "local", name: "This Mac", state: "busy", detail: "4 cores", used: nil, total: nil, usedPct: 73, source: "fixture"),
        ]
        let content = SuperPaneChrome(title: WorkPane.plan.title, icon: WorkPane.plan.icon, host: host) {
            RoadmapBoardView(model: model, paneHost: host, previewCards: PlanLoadFixture.missions(),
                             coordinationProject: "Harbor Pocket",
                             previewCapacity: capacity, previewResourceCapacity: resources)
        }
        .defaultAppStorage(defaults)
        .frame(width: width, height: height)
        let hosting = NSHostingView(rootView: AnyView(content))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: width, height: height), styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        defer { window.contentView = nil }
        for _ in 0..<8 {
            hosting.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.12))
        }
        let all = nodes(hosting)
        // The search field is found by its accessibility identifier, or as the AppKit text field
        // SwiftUI backs it with (placeholder text), whichever the offscreen window exposes.
        let search = try XCTUnwrap(all.first { identifier($0) == "plan.header.search" }
            ?? all.first { ($0 as? NSTextField)?.placeholderString == "Find mission or campaign" }
            ?? all.first { ($0 as? NSTextField)?.placeholderAttributedString?.string == "Find mission or campaign" },
            "INSTRUMENT_INVALID: the header search field was not found among \(all.count) nodes; classes: "
            + Set(all.map { NSStringFromClass(type(of: $0)) }).sorted().prefix(40).joined(separator: ","))
        let rect = try XCTUnwrap(frame(search, in: window), "INSTRUMENT_INVALID: no frame")
        XCTAssertTrue(rect.height > 0 && rect.width > 0, "INSTRUMENT_INVALID: empty frame")
        return rect.maxY - window.frame.maxY   // > 0 means the header sits above the pane top
    }

    // Measured in the VM on the 1024x680 Harbor window (2026-12-06): the Plan header sat at y=8 with the
    // window top at y=30, the Resources strip at y=41 inside the 40pt toolbar band, and the operation
    // footer at y=809 below the window bottom (710). The horizontal ScrollView around the Plan body
    // hands its content an unbounded height, so the body takes its ideal height, the pane overflows,
    // and the centered overflow pushes the top above the pane. The property is independent of the
    // pane height, so it is checked at several heights, small enough that the fixture overflows.
    func testPlanHeaderStaysBelowThePaneTopAtThe1024WindowWidth() throws {
        for height in [420 as CGFloat, 560, 680] {
            let overflow = try headerOverflow(width: 706, height: height)
            XCTAssertLessThanOrEqual(overflow, 0.5,
                                     "the Plan header must not start above the pane top (706x\(Int(height)): overflow \(overflow)pt)")
        }
    }

    func testPlanHeaderStaysBelowThePaneTopInATallWindow() throws {
        let overflow = try headerOverflow(width: 706, height: 1500)
        XCTAssertLessThanOrEqual(overflow, 0.5, "control: a tall pane keeps the header at the top (overflow \(overflow)pt)")
    }
}
