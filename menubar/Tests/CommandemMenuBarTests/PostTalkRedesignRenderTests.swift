import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Test-only output seam: rendering/encoding remain in capture. The baseline
// deliberately retains the default write until the separate treatment patch.
enum PostTalkPrototypePNGOutput {
    static let environmentKey = "COMMANDEM_POST_TALK_RENDER_DIR"
    static func write(_ data: Data, to legacyPath: URL, environment: [String: String]) throws {
        let root: URL
        if let raw = environment[environmentKey] {
            guard raw.hasPrefix("/"), !raw.isEmpty else {
                throw NSError(domain: "PostTalkRenderOutput", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "render output must be an absolute directory"])
            }
            root = URL(fileURLWithPath: raw, isDirectory: true)
        } else {
            return // No export opt-in: capture still rendered and checked PNG data.
        }
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        try data.write(to: root.appendingPathComponent(legacyPath.lastPathComponent))
    }
}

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
        for wide in [false, true] {
            for dark in [false, true] {
                let width: CGFloat = wide ? 1100 : 700
                let height: CGFloat = wide ? 760 : 900
                let suffix = (wide ? "wide" : "narrow") + (dark ? "-dark" : "-light")
                try capture(AnyView(PlanReviewPrototype(missions: RedesignMissionFixture.sample, activeNow: RedesignMissionFixture.activeNow)), width, height, dark, root.appendingPathComponent("plan-" + suffix + ".png"))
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
        XCTAssertGreaterThan(data.count, 10000)
        try PostTalkPrototypePNGOutput.write(data, to: path, environment: ProcessInfo.processInfo.environment)
    }
}
