import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Four originals of the production collapsed leaf only. No pane/model/store.
/// Pixel delivery and measured row bounds are automatic; visual acceptance is separate.
@MainActor
final class ChatNoticeCollapsedLeafRenderTests: XCTestCase {
    private static let height = 96
    private static let items: [ChatNoticeItem] = [
        .init(id: "leaf-privacy-1", kind: .privacyIssue,
              title: "Privacy needs your attention", primaryActionTitle: "Review",
              primaryOpensDetails: true, hasDetails: true, hasAvailableDetailAction: true),
        .init(id: "leaf-interrupted-1", kind: .interrupted,
              title: "A previous chat may have been interrupted", primaryActionTitle: "Continue",
              hasDetails: true, hasAvailableDetailAction: true),
        .init(id: "leaf-generic-1", kind: .information,
              title: "Synthetic generic chat notice", hasDetails: true)
    ]

    private final class Readings {
        var rowRect = CGRect.zero
        var primaryCalls = 0
        var detailsCalls = 0
        func primary(_ owner: String, _ id: String) { primaryCalls += 1 }
        func details(_ owner: String, _ id: String) -> EmptyView {
            detailsCalls += 1
            return EmptyView()
        }
    }
    private struct RowBoundsKey: PreferenceKey {
        static var defaultValue = CGRect.zero
        static func reduce(value: inout CGRect, nextValue: () -> CGRect) { value = nextValue() }
    }
    private struct Scene: View {
        let width: Int
        let dark: Bool
        let readings: Readings
        var body: some View {
            VStack(alignment: .leading, spacing: 0) {
                ChatNoticeRow(items: ChatNoticeCollapsedLeafRenderTests.items,
                              owner: "notice-leaf-owner",
                              onPrimaryAction: readings.primary,
                              details: { readings.details($0, $1) })
                    .id("notice-leaf-owner")
                    .background(GeometryReader { geometry in
                        Color.clear.preference(key: RowBoundsKey.self,
                            value: geometry.frame(in: .named("notice-leaf")))
                    })
                Spacer(minLength: 0)
            }
            .padding(16)
            .frame(width: CGFloat(width), height: CGFloat(ChatNoticeCollapsedLeafRenderTests.height),
                   alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor))
            .coordinateSpace(name: "notice-leaf")
            .environment(\.colorScheme, dark ? .dark : .light)
            .onPreferenceChange(RowBoundsKey.self) { readings.rowRect = $0 }
        }
    }
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private final class WeakWindow { weak var value: NSWindow? }
    private struct PixelEvidence: Codable {
        let width: Int
        let height: Int
        let inkPixels: Int
        let inkSpanWidth: Int
        let inkSpanHeight: Int
        var nonempty: Bool { inkPixels >= 24 && inkSpanWidth >= 20 && inkSpanHeight >= 6 }
    }
    private struct FrameEvidence: Codable {
        let x: Double
        let y: Double
        let width: Double
        let height: Double
        init(_ r: CGRect) { x = Double(r.minX); y = Double(r.minY); width = Double(r.width); height = Double(r.height) }
    }
    private struct ArmFacts: Codable {
        let file: String
        let scheme: String
        let hostBounds: FrameEvidence
        let rowBounds: FrameEvidence
        let pngSHA256: String
        let pixels: PixelEvidence
        let inputIDs: [String]
        let expectedPrimaryID: String
        let expectedPrimaryTitle: String
        let expectedPrimaryButton: String
        let expectedCollapsedRemainder: Int
        let primaryCalls: Int
        let detailsCalls: Int
        var ownedWindowDeallocated = false
    }
    private struct Facts: Codable {
        let state: String
        let arms: [ArmFacts]
        let controls: [String: Bool]
        let limits: [String]
    }
    private enum Invalid: Error {
        case explicitEmptyOutputDirectoryRequired
        case bitmapUnavailable
        case colorUnavailable
        case emptyPixels
        case rowBoundsInvalid
        case eagerCallback
        case ownedWindowRetained
        case counterfactualControlFailed
    }

    private func outputRoot() throws -> URL {
        guard let raw = ProcessInfo.processInfo.environment["COMMANDEM_NOTICE_LEAF_OUTPUT_DIR"] else {
            throw XCTSkip("Set COMMANDEM_NOTICE_LEAF_OUTPUT_DIR to run this opt-in capture instrument.")
        }
        guard !raw.isEmpty else { throw Invalid.explicitEmptyOutputDirectoryRequired }
        let root = URL(fileURLWithPath: raw, isDirectory: true)
        var isDirectory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: root.path, isDirectory: &isDirectory),
              isDirectory.boolValue,
              try FileManager.default.contentsOfDirectory(atPath: root.path).isEmpty else {
            throw Invalid.explicitEmptyOutputDirectoryRequired
        }
        return root
    }
    private func rowIsContained(_ row: CGRect, in host: CGRect) -> Bool {
        row.minX.isFinite && row.minY.isFinite && row.width.isFinite && row.height.isFinite
            && row.width >= 200 && row.height > 0 && row.height <= 36
            && host.insetBy(dx: -0.5, dy: -0.5).contains(row)
    }
    private func bitmap(width: Int, height: Int) throws -> NSBitmapImageRep {
        guard let value = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: width,
            pixelsHigh: height, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
            isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else {
            throw Invalid.bitmapUnavailable
        }
        value.size = NSSize(width: CGFloat(width), height: CGFloat(height))
        return value
    }
    private func pixelEvidence(_ rep: NSBitmapImageRep) throws -> PixelEvidence {
        guard let corner = rep.colorAt(x: 0, y: 0)?.usingColorSpace(.deviceRGB) else {
            throw Invalid.colorUnavailable
        }
        var count = 0, minX = rep.pixelsWide, minY = rep.pixelsHigh, maxX = -1, maxY = -1
        for y in 0..<rep.pixelsHigh {
            for x in 0..<rep.pixelsWide {
                guard let color = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else {
                    throw Invalid.colorUnavailable
                }
                let difference = max(abs(color.redComponent - corner.redComponent),
                    max(abs(color.greenComponent - corner.greenComponent),
                        abs(color.blueComponent - corner.blueComponent)))
                if color.alphaComponent >= 0.9 && difference > 0.08 {
                    count += 1
                    minX = min(minX, x); minY = min(minY, y)
                    maxX = max(maxX, x); maxY = max(maxY, y)
                }
            }
        }
        return PixelEvidence(width: rep.pixelsWide, height: rep.pixelsHigh, inkPixels: count,
            inkSpanWidth: count == 0 ? 0 : maxX - minX + 1,
            inkSpanHeight: count == 0 ? 0 : maxY - minY + 1)
    }
    private func controls() throws -> [String: Bool] {
        // Run deliberately bad inputs through the very validators used below.
        // These validate discrimination, not AppKit publication or text semantics.
        let blank = try bitmap(width: 360, height: Self.height)
        for y in 0..<Self.height {
            for x in 0..<360 { blank.setColor(.white, atX: x, y: y) }
        }
        let host = CGRect(x: 0, y: 0, width: 360, height: CGFloat(Self.height))
        let blankEvidence = try pixelEvidence(blank)
        let result = [
            "blankBitmapRejected": !blankEvidence.nonempty,
            "oneLineFrameAccepted": rowIsContained(CGRect(x: 16, y: 16, width: 328, height: 22), in: host),
            "twoLineHeightRejected": !rowIsContained(CGRect(x: 16, y: 16, width: 328, height: 72), in: host),
            "outsideHostRejected": !rowIsContained(CGRect(x: 350, y: 16, width: 328, height: 22), in: host)
        ]
        guard result.values.allSatisfy({ $0 }) else { throw Invalid.counterfactualControlFailed }
        return result
    }
    private func capture(width: Int, dark: Bool, output: URL, weakWindow: WeakWindow) throws -> ArmFacts {
        let readings = Readings()
        let host = NSHostingView(rootView: Scene(width: width, dark: dark, readings: readings))
        host.frame = NSRect(x: 0, y: 0, width: CGFloat(width), height: CGFloat(Self.height))
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000,
            width: CGFloat(width), height: CGFloat(Self.height)), styleMask: [.borderless], backing: .buffered, defer: false)
        weakWindow.value = window
        window.isReleasedWhenClosed = false
        window.hasShadow = false
        window.animationBehavior = .none
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.initialFirstResponder = nil
        window.contentView = host
        defer {
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
        // Same offscreen native cacheDisplay path as Snapshot.shot; never key/main.
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        for _ in 0..<4 {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        host.layoutSubtreeIfNeeded()
        print("NOTICE_LEAF_LAYOUT", width, dark ? "dark" : "light",
              "host", NSStringFromRect(host.bounds), "row", NSStringFromRect(readings.rowRect),
              "primaryCalls", readings.primaryCalls, "detailsCalls", readings.detailsCalls)
        guard rowIsContained(readings.rowRect, in: host.bounds) else { throw Invalid.rowBoundsInvalid }
        guard readings.primaryCalls == 0, readings.detailsCalls == 0 else { throw Invalid.eagerCallback }
        let rep = try bitmap(width: width, height: Self.height)
        host.cacheDisplay(in: host.bounds, to: rep)
        guard let png = rep.representation(using: .png, properties: [:]),
              let decoded = NSBitmapImageRep(data: png),
              decoded.pixelsWide == width, decoded.pixelsHigh == Self.height else {
            throw Invalid.bitmapUnavailable
        }
        let pixels = try pixelEvidence(decoded)
        print("NOTICE_LEAF_PIXELS", width, dark ? "dark" : "light",
              "ink", pixels.inkPixels, "span", pixels.inkSpanWidth, pixels.inkSpanHeight)
        guard pixels.nonempty else { throw Invalid.emptyPixels }
        let name = "collapsed-\(width)-\(dark ? "dark" : "light").png"
        try png.write(to: output.appendingPathComponent(name), options: .withoutOverwriting)
        print("NOTICE_LEAF_CAPTURE", name, "row", NSStringFromRect(readings.rowRect),
              "pixels", pixels.inkPixels, "inputIDs", Self.items.map(\.id))
        return ArmFacts(file: name, scheme: dark ? "dark" : "light",
            hostBounds: FrameEvidence(host.bounds), rowBounds: FrameEvidence(readings.rowRect),
            pngSHA256: SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined(),
            pixels: pixels, inputIDs: Self.items.map(\.id), expectedPrimaryID: "leaf-privacy-1",
            expectedPrimaryTitle: "Privacy needs your attention", expectedPrimaryButton: "Review",
            expectedCollapsedRemainder: 2, primaryCalls: readings.primaryCalls, detailsCalls: readings.detailsCalls)
    }

    func testFourCollapsedProductionRowOriginals() throws {
        let output = try outputRoot()
        // Ordinary process-local toolkit initialization only: no delegate, run,
        // activate, Commandem app scene, model, pane, persistence or registry.
        _ = NSApplication.shared
        let controlResults = try controls()
        var arms: [ArmFacts] = []
        for width in [360, 720] {
            for dark in [false, true] {
                let weakWindow = WeakWindow()
                var arm = try autoreleasepool {
                    try capture(width: width, dark: dark, output: output, weakWindow: weakWindow)
                }
                guard weakWindow.value == nil else { throw Invalid.ownedWindowRetained }
                arm.ownedWindowDeallocated = true
                arms.append(arm)
            }
        }
        let facts = Facts(state: "FOUR_ORIGINALS_REQUIRE_INDEPENDENT_VISUAL_REVIEW", arms: arms,
            controls: controlResults, limits: [
                "Only the collapsed ChatNoticeRow leaf is mounted; three literal items are supplied to each original.",
                "No title/action OCR or AX discovery. Expected labels are expectations, not observations.",
                "Row bounds/height and nonempty pixels are automated. Review/plus2/ellipsis containment requires original-image review.",
                "No controls pressed; no mounted callback, expansion, dismissal, details, timer or ownerApp acceptance claim.",
                "No strict owner-defaults/registry isolation claim: this fixture constructs no Commandem model, pane, store or registry; toolkit side effects are not audited."
            ])
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(facts).write(to: output.appendingPathComponent("ARTIFACTS.json"),
                                      options: .withoutOverwriting)
    }
}
