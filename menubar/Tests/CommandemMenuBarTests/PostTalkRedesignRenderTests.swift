import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class PostTalkRedesignRenderTests: XCTestCase {
    func testDefaultPlanStillUsesTheProductionDocument() throws {
        let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift")
        let text = try String(contentsOf: source, encoding: .utf8)
        XCTAssertTrue(text.contains("case .plan: return AnyView(RoadmapBoardView"))
        XCTAssertFalse(text.contains("PlanReviewPrototype("))
        XCTAssertFalse(text.contains("HomeReviewPrototype("))
    }
    @MainActor func testRenderReviewPrototypes() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("docs/redesign-renders")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        for wide in [false, true] {
            for dark in [false, true] {
                let width: CGFloat = wide ? 1100 : 700
                let height: CGFloat = wide ? 760 : 900
                let suffix = (wide ? "wide" : "narrow") + (dark ? "-dark" : "-light")
                try capture(AnyView(PlanReviewPrototype(missions: RedesignMissionFixture.sample)), width, height, dark, root.appendingPathComponent("plan-" + suffix + ".png"))
                try capture(AnyView(HomeReviewPrototype()), width, height, dark, root.appendingPathComponent("home-" + suffix + ".png"))
            }
        }
    }
    @MainActor private func capture(_ view: AnyView, _ width: CGFloat, _ height: CGFloat, _ dark: Bool, _ path: URL) throws {
        let host = NSHostingView(rootView: view.frame(width: width, height: height).background(Color(nsColor: .windowBackgroundColor)).environment(\.colorScheme, dark ? .dark : .light))
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        let window = NSWindow(contentRect: NSRect(x: -12000, y: -12000, width: width, height: height), styleMask: [.borderless], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.5)); host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds)); host.cacheDisplay(in: host.bounds, to: bitmap)
        let data = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(data.count, 10000); try data.write(to: path)
    }
}
