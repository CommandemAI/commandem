import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// DIAGNOSTIC ONLY: one raw first-arm host image before the original geometry guard.
/// No candidate acceptance, new layout treatment, color fix, or automatic follow-up.
@MainActor
final class ChatNoticeCollapsedLeafDiagnosticTests: XCTestCase {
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
                ChatNoticeRow(items: ChatNoticeCollapsedLeafDiagnosticTests.items,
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
            .frame(width: CGFloat(width), height: CGFloat(ChatNoticeCollapsedLeafDiagnosticTests.height),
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
    private struct DiagnosticFacts: Codable {
        let state: String
        let file: String
        let pngSHA256: String
        let pngBytes: Int
        let pixelWidth: Int
        let pixelHeight: Int
        let frozenHostBounds: FrameEvidence
        let frozenRowBounds: FrameEvidence
        let frozenGuardAccepted: Bool
        let postDrawRowBounds: FrameEvidence
        let primaryCalls: Int
        let detailsCalls: Int
        let controls: [String: Bool]
        let inputIDs: [String]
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
    /// Direct stderr avoids XCTest/stdout buffering obscuring unwind order.
    private func phase(_ stage: String, _ facts: String = "") {
        let line = "NOTICE_LEAF_DIAGNOSTIC stage=\(stage) \(facts)\n"
        FileHandle.standardError.write(Data(line.prefix(1024).utf8))
    }

    private func captureFirst(output: URL, controls: [String: Bool], weakWindow: WeakWindow) throws {
        let width = 360
        let dark = false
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
        var stage = "host-prepared"
        defer {
            phase("teardown-orderOut-begin")
            window.orderOut(nil)
            phase("teardown-detach-begin")
            window.contentView = nil
            phase("teardown-close-begin")
            window.close()
            phase("teardown-returned")
        }
        do {
            stage = "settle"
            // EXACT original first-arm visibility/layout and 4x50ms budget.
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            for _ in 0..<4 {
                host.layoutSubtreeIfNeeded()
                RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            }
            host.layoutSubtreeIfNeeded()
            // Freeze the admission inputs BEFORE the diagnostic draw. The draw
            // cannot turn a rejected original measurement into an accepted one.
            let frozenHost = host.bounds
            let frozenRow = readings.rowRect
            let frozenAccepted = rowIsContained(frozenRow, in: frozenHost)
            phase("frozen-admission", "host=\(NSStringFromRect(frozenHost)) row=\(NSStringFromRect(frozenRow)) accepted=\(frozenAccepted) primaryCalls=\(readings.primaryCalls) detailsCalls=\(readings.detailsCalls)")

            stage = "raw-cacheDisplay"
            let rep = try bitmap(width: width, height: Self.height)
            host.cacheDisplay(in: host.bounds, to: rep)
            phase("raw-cacheDisplay-returned", "postDrawRow=\(NSStringFromRect(readings.rowRect))")
            stage = "raw-PNG-export"
            guard let png = rep.representation(using: .png, properties: [:]) else {
                throw Invalid.bitmapUnavailable
            }
            let name = "diagnostic-360-light-raw.png"
            try png.write(to: output.appendingPathComponent(name), options: .withoutOverwriting)
            let digest = SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined()
            phase("raw-PNG-written", "file=\(name) bytes=\(png.count) sha256=\(digest)")
            stage = "diagnostic-facts-write"
            let facts = DiagnosticFacts(state: "RAW_HOST_DIAGNOSTIC_ONLY_NO_CANDIDATE_ACCEPTANCE",
                file: name, pngSHA256: digest, pngBytes: png.count,
                pixelWidth: rep.pixelsWide, pixelHeight: rep.pixelsHigh,
                frozenHostBounds: FrameEvidence(frozenHost), frozenRowBounds: FrameEvidence(frozenRow),
                frozenGuardAccepted: frozenAccepted, postDrawRowBounds: FrameEvidence(readings.rowRect),
                primaryCalls: readings.primaryCalls, detailsCalls: readings.detailsCalls, controls: controls, inputIDs: Self.items.map(\.id))
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            try encoder.encode(facts).write(to: output.appendingPathComponent("DIAGNOSTIC_FACTS.json"),
                                          options: .withoutOverwriting)
            // Original geometry predicate, enforced against its frozen original
            // inputs even if raw cacheDisplay affected subsequent publication.
            stage = "original-frozen-geometry-guard"
            guard frozenAccepted else { throw Invalid.rowBoundsInvalid }
            stage = "original-cold-callback-guard"
            guard readings.primaryCalls == 0, readings.detailsCalls == 0 else { throw Invalid.eagerCallback }
            phase("returned-from-original-guards", "diagnosticOnly=true candidateAcceptance=false")
        } catch {
            // The original throw must be recorded BEFORE defer/AppKit teardown
            // can mask it with a lifecycle InvalidTransition exception.
            phase("original-error-before-teardown", "at=\(stage) error=\(String(reflecting: error).prefix(512))")
            throw error
        }
    }

    func testDiagnoseFirstCollapsedHostBeforeGeometryAdmission() throws {
        phase("output-admission")
        let output = try outputRoot()
        _ = NSApplication.shared
        phase("unchanged-blank-control-begin")
        let controlResults = try controls()
        phase("unchanged-blank-control-returned")
        let weakWindow = WeakWindow()
        try autoreleasepool {
            try captureFirst(output: output, controls: controlResults, weakWindow: weakWindow)
        }
        phase("autoreleasepool-returned", "ownedWindowNil=\(weakWindow.value == nil)")
        guard weakWindow.value == nil else { throw Invalid.ownedWindowRetained }
        phase("diagnostic-method-returned", "candidateAcceptance=false")
    }
}
