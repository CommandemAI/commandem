import AppKit
import SwiftUI
import Vision
import XCTest
@testable import CommandemMenuBar

/// Mount only the production notice child. No chat startup, registry, process,
/// provider, application activation or system input is involved in this fixture.
@MainActor
final class ChatNoticeBannerTests: XCTestCase {
    @MainActor
    private final class Driver: ObservableObject {
        @Published var calibrations = 0
        @Published var dismissals = 0
        let chat = CommandemChat()
    }

    private struct Host: View {
        @ObservedObject var driver: Driver

        var body: some View {
            VStack(alignment: .leading, spacing: 16) {
                Button("Calibrate notice button") { driver.calibrations += 1 }
                if let notice = driver.chat.noticeOccurrence {
                    ChatNoticeBanner(notice: notice, onDismiss: {
                        driver.dismissals += 1
                        driver.chat.dismissNotice(notice)
                    }).equatable()
                }
                Spacer(minLength: 0)
            }
            .padding(16)
        }
    }

    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func settle(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        host.layoutSubtreeIfNeeded()
    }

    private func accessibleObjects(_ host: NSView) -> [NSObject] {
        var queue: [Any] = [host]
        var seen = Set<ObjectIdentifier>()
        var result: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            } else {
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func buttons(_ label: String, in host: NSView) -> [NSObject] {
        accessibleObjects(host).filter { object in
            if let accessible = object as? any NSAccessibilityProtocol {
                return accessible.accessibilityRole() == .button
                    && [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                        accessible.accessibilityValue() as? String].contains(label)
            }
            let dynamic: AnyObject = object
            return dynamic.accessibilityRole?() == .button
                && [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()].contains(label)
        }
    }

    /// Vision reads only this process's cached hosting-view bitmap, not a
    /// desktop capture. The nil-notice sample below must lack the exact text.
    private func containsRenderedNotice(_ text: String, in host: NSView) throws -> Bool {
        guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else {
            throw invalidInstrument("OWNED_BITMAP_UNAVAILABLE", code: 1)
        }
        host.cacheDisplay(in: host.bounds, to: bitmap)
        guard let image = bitmap.cgImage else {
            throw invalidInstrument("OWNED_CGIMAGE_UNAVAILABLE", code: 2)
        }
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.usesLanguageCorrection = false
        request.recognitionLanguages = ["en-US"]
        do {
            try VNImageRequestHandler(cgImage: image, options: [:]).perform([request])
        } catch {
            throw invalidInstrument("LOCAL_OCR_FAILED", code: 3)
        }
        // Diagnostic output is bounded and comes only from this owned host's
        // fixed synthetic notice/calibration text; no AX or desktop tree dump.
        print("NOTICE_INSTRUMENT LOCAL_OCR_OBSERVATION_COUNT \((request.results ?? []).count)")
        for (index, observation) in (request.results ?? []).prefix(8).enumerated() {
            if let candidate = observation.topCandidates(1).first {
                print("NOTICE_INSTRUMENT LOCAL_OCR_CANDIDATE \(index) \(String(reflecting: String(candidate.string.prefix(160))))")
            }
        }
        return (request.results ?? []).contains { observation in
            observation.topCandidates(1).first?.string == text
        }
    }

    private func invalidInstrument(_ reason: String, code: Int) -> NSError {
        print("NOTICE_INSTRUMENT INVALID_INSTRUMENT_\(reason)")
        return NSError(domain: "ChatNoticeInstrument", code: code,
            userInfo: [NSLocalizedDescriptionKey: "INVALID_INSTRUMENT: \(reason)"])
    }

    private func requireNoticeRenderWitness(_ text: String, in host: NSView) throws {
        guard try containsRenderedNotice(text, in: host) else {
            throw invalidInstrument("EXACT_SYNTHETIC_NOTICE_OCR_ABSENT", code: 4)
        }
        print("NOTICE_INSTRUMENT NOTICE_RENDER_WITNESS_PASS")
    }

    private func press(_ label: String, in host: NSView) throws {
        let matches = buttons(label, in: host)
        XCTAssertEqual(matches.count, 1, "mounted production action must have one exact AXButton")
        let target = try XCTUnwrap(matches.first, "mounted AXButton \(label) must exist; missing is a failure, not a skip")
        guard matches.count == 1 else {
            throw NSError(domain: "ChatNoticeButtonFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "ambiguous mounted button"])
        }
        if let accessible = target as? any NSAccessibilityProtocol {
            XCTAssertTrue(accessible.isAccessibilityEnabled())
            XCTAssertTrue(accessible.accessibilityPerformPress(), "in-process AX press must be delivered")
        } else {
            XCTAssertTrue((target as AnyObject).accessibilityPerformPress?() == true,
                          "in-process AX press must be delivered")
        }
        settle(host)
    }

    private func snapshot(_ host: NSView, name: String) throws {
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        XCTAssertGreaterThan(bitmap.pixelsWide, 0)
        XCTAssertGreaterThan(bitmap.pixelsHigh, 0)
        var darkest: CGFloat = 1
        var lightest: CGFloat = 0
        for y in stride(from: 0, to: bitmap.pixelsHigh, by: 3) {
            for x in stride(from: 0, to: bitmap.pixelsWide, by: 3) {
                guard let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { continue }
                let luminance = (color.redComponent + color.greenComponent + color.blueComponent) / 3
                darkest = min(darkest, luminance)
                lightest = max(lightest, luminance)
            }
        }
        XCTAssertGreaterThan(lightest - darkest, 0.05, "owned hosting-view bitmap must contain rendered contrast")
        guard let directory = ProcessInfo.processInfo.environment["COMMANDEM_NOTICE_SNAPSHOT"] else { return }
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        let destination = URL(fileURLWithPath: directory, isDirectory: true).appendingPathComponent("notice-\(name).png")
        try png.write(to: destination, options: .atomic)
    }

    func testMountedDismissButtonClearsNoticeAndFutureNoticeAppears() async throws {
        if ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1" {
            try await OCRWarmupFixture.prepare()
        }
        _ = NSApplication.shared
        let driver = Driver()
        driver.chat.notice = "Synthetic notice for this test."
        let host = NSHostingView(rootView: Host(driver: driver)
            .environment(\.accessibilityEnabled, true)
            .frame(width: 640, height: 160)
            .scaleEffect(3, anchor: .topLeading)
            .frame(width: 1920, height: 480, alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = .init(x: 0, y: 0, width: 1920, height: 480)
        let window = OffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 1920, height: 480),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        XCTAssertEqual(window.frame.origin, .init(x: -10000, y: -10000))
        defer { window.contentView = nil; window.close() }
        settle(host)

        try press("Calibrate notice button", in: host)
        XCTAssertEqual(driver.calibrations, 1, "separate native Button proves mounted AX action delivery")
        guard driver.calibrations == 1 else {
            throw NSError(domain: "ChatNoticeButtonFixture", code: 2,
                userInfo: [NSLocalizedDescriptionKey: "native calibration did not deliver"])
        }
        print("NOTICE_INSTRUMENT CALIBRATION_PASS")
        XCTAssertEqual(driver.dismissals, 0)
        XCTAssertNotNil(driver.chat.notice)

        // A blank notice uses the same host and instrument. If the expected
        // text remains readable, the instrument cannot grade this baseline.
        driver.chat.notice = nil
        settle(host)
        guard try !containsRenderedNotice("Synthetic notice for this test.", in: host) else {
            throw invalidInstrument("BLANK_NOTICE_NEGATIVE_FAILED", code: 5)
        }
        print("NOTICE_INSTRUMENT BLANK_NOTICE_OCR_NEGATIVE_PASS")
        driver.chat.notice = "Synthetic notice for this test."
        settle(host)
        try snapshot(host, name: "render-witness")
        try requireNoticeRenderWitness("Synthetic notice for this test.", in: host)
        try snapshot(host, name: "before")

        try press("Dismiss notice", in: host)
        XCTAssertEqual(driver.dismissals, 1)
        XCTAssertNil(driver.chat.notice)
        XCTAssertTrue(buttons("Dismiss notice", in: host).isEmpty)
        try snapshot(host, name: "dismissed")

        driver.chat.notice = "New synthetic notice for this test."
        settle(host)
        try requireNoticeRenderWitness("New synthetic notice for this test.", in: host)
        XCTAssertEqual(buttons("Dismiss notice", in: host).count, 1,
                       "dismissal must not hide future informational notices")
        try snapshot(host, name: "future")
        try press("Dismiss notice", in: host)
        XCTAssertEqual(driver.dismissals, 2)
        XCTAssertNil(driver.chat.notice)
        XCTAssertEqual(driver.calibrations, 1)
    }
}
