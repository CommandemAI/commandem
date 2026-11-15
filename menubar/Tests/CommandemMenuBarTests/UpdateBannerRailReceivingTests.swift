import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual owned component only. Never invokes the relaunch/changelog actions.
@MainActor
final class UpdateBannerRailReceivingTests: XCTestCase {
    private enum Admission: Error { case graphBound, missingNativeControls, unsafeOutput }
    private func nodes(_ root: NSView) throws -> [AnyObject] {
        var queue: [AnyObject] = [root], result: [AnyObject] = []
        var seen = Set<ObjectIdentifier>()
        while !queue.isEmpty && seen.count < 2048 {
            let node = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            if let a = node as? any NSAccessibilityProtocol {
                queue += (a.accessibilityChildren() ?? []).map { $0 as AnyObject }
                queue += (a.accessibilityChildrenInNavigationOrder() ?? []).map { $0 as AnyObject }
            } else {
                queue += (node.accessibilityChildren?() ?? []).map { $0 as AnyObject }
                queue += (node.accessibilityChildrenInNavigationOrder?() ?? []).map { $0 as AnyObject }
            }
        }
        guard queue.isEmpty else { XCTFail("INSTRUMENT_INVALID: update AX graph bound2048"); throw Admission.graphBound }
        return result
    }
    private func label(_ node: AnyObject) -> String {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityLabel() ?? a.accessibilityTitle() ?? "" }
        return node.accessibilityLabel?() ?? node.accessibilityTitle?() ?? ""
    }
    private func help(_ node: AnyObject) -> String {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityHelp() ?? "" }
        return node.accessibilityHelp?() ?? ""
    }
    private func frame(_ node: AnyObject) -> NSRect {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityFrame() }
        return node.accessibilityFrame?() ?? .zero
    }
    private func button(_ node: AnyObject) -> Bool {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityRole() == .button }
        return node.accessibilityRole?() == .button
    }
    private func mounted(width: CGFloat, compact: Bool, dark: Bool, update: Bool = true,
                         waiting: Int = 0, colourLevel: ChatColourLevel = .chatDefault, name: String,
                         inspectPaint: ((NSBitmapImageRep, NSRect) throws -> Void)? = nil,
                         receive: ([AnyObject], NSRect) throws -> Void) async throws {
        _ = NSApplication.shared
        let suite = "UpdateBannerRailReceivingTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set(colourLevel.rawValue, forKey: TranscriptLookPrefs.colourKey)
        let priorPrefs = TestPrefsOverride.active
        let priorNames = TranscriptDoc.knownProjectNames
        let priorProgress = RelaunchProgress.shared.inProgress
        let priorWaiting = RelaunchProgress.shared.waitingChats
        TestPrefsOverride.active = defaults
        RelaunchProgress.shared.inProgress = waiting > 0
        RelaunchProgress.shared.waitingChats = waiting
        defer {
            RelaunchProgress.shared.inProgress = priorProgress
            RelaunchProgress.shared.waitingChats = priorWaiting
            TranscriptDoc.knownProjectNames = priorNames
            TestPrefsOverride.active = priorPrefs
            defaults.removePersistentDomain(forName: suite)
        }
        let store = NotificationCenterStore(defaults: defaults)
        store.loading = false
        let model = CommandemModel(notificationCenter: store, privacyRecoveryInbox: PrivacyRecoveryInboxStore(),
                                   synchronizeManifestPreferences: false)
        model.updateAvailable = update
        let host = NSHostingView(rootView: AnyView(
            UpdateBanner(model: model, compact: compact) { XCTFail("Passive receiver executed changelog") }
                .defaultAppStorage(defaults)
                .frame(width: width, height: 64, alignment: .top)
                .environment(\.colorScheme, dark ? .dark : .light)
                .environment(\.accessibilityEnabled, true)
                .accessibilityElement(children: .contain)))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 64)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 64),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = host; window.orderFront(nil)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        let deadline = ContinuousClock.now.advanced(by: .seconds(3))
        var buttons: [AnyObject] = []
        repeat {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            buttons = try nodes(host).filter(button)
            if !update || !buttons.isEmpty { break }
            try await Task.sleep(for: .milliseconds(10))
        } while ContinuousClock.now < deadline
        if update && buttons.isEmpty {
            XCTFail("INSTRUMENT_INVALID: old or new actual update controls were not published")
            throw Admission.missingNativeControls
        }
        if update && buttons.contains(where: { frame($0).width <= 0 || frame($0).height <= 0 }) {
            XCTFail("INSTRUMENT_INVALID: published update button has no native hit frame")
            throw Admission.missingNativeControls
        }
        // Pre-treatment component sample is retained BEFORE the semantic assertions.
        if let out = ProcessInfo.processInfo.environment["COMMANDEM_UPDATE_BANNER_COMPONENT_DIR"] {
            guard out.hasPrefix("/tmp/") || out.hasPrefix("/private/tmp/") else { throw Admission.unsafeOutput }
            let directory = URL(fileURLWithPath: out, isDirectory: true)
            let attrs = try FileManager.default.attributesOfItem(atPath: out)
            guard attrs[.type] as? FileAttributeType == .typeDirectory,
                  (attrs[.posixPermissions] as? NSNumber)?.intValue == 0o700,
                  (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == getuid() else { throw Admission.unsafeOutput }
            let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: rep)
            let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]))
            try png.write(to: directory.appendingPathComponent(name + ".png"), options: .withoutOverwriting)
            let receipt: [String: Any] = ["componentOnly": true, "widthPoints": width, "heightPoints": 64,
                                         "pixelsWide": rep.pixelsWide, "pixelsHigh": rep.pixelsHigh,
                                         "buttons": buttons.map { ["label": label($0), "help": help($0), "frame": NSStringFromRect(frame($0))] }]
            try JSONSerialization.data(withJSONObject: receipt, options: [.prettyPrinted, .sortedKeys])
                .write(to: directory.appendingPathComponent(name + ".json"), options: .withoutOverwriting)
        }
        let screenBounds = window.convertToScreen(host.convert(host.bounds, to: nil))
        if let inspectPaint {
            guard buttons.count == 1 else { throw Admission.missingNativeControls }
            let globalHit = frame(buttons[0])
            let localHit = NSRect(x: globalHit.minX - screenBounds.minX,
                                  y: screenBounds.maxY - globalHit.maxY,
                                  width: globalHit.width, height: globalHit.height)
            let image = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil,
                pixelsWide: Int(width * 4), pixelsHigh: 256, bitsPerSample: 8,
                samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
            image.size = host.bounds.size
            window.effectiveAppearance.performAsCurrentDrawingAppearance {
                host.cacheDisplay(in: host.bounds, to: image)
            }
            try inspectPaint(image, localHit)
        }
        try receive(buttons, screenBounds)
    }

    func testCompactUpdateIsOneContainedIconButtonWithExactHelpAndAX() async throws {
        for dark in [false, true] {
            try await mounted(width: 58, compact: true, dark: dark,
                              name: "red-or-green-rail58-\(dark ? "dark" : "light")") { buttons, bounds in
                XCTAssertEqual(buttons.count, 1, "Expanded two-action layout cannot fit the 58 pt rail")
                XCTAssertEqual(buttons.map { label($0) }, ["Relaunch to update"])
                for control in buttons {
                    XCTAssertEqual(help(control), "Relaunch to update")
                    let rect = frame(control)
                    XCTAssertGreaterThanOrEqual(rect.width, 24)
                    XCTAssertGreaterThanOrEqual(rect.height, 24)
                    XCTAssertTrue(bounds.insetBy(dx: -0.5, dy: -0.5).contains(rect),
                                  "Actual native hit frame \(rect) must stay inside rail \(bounds)")
                }
            }
        }
    }
    func testExpanded258RetainsItsTwoActionsAndExistingRelaunchTitle() async throws {
        try await mounted(width: 258, compact: false, dark: true, name: "expanded258-receiver") { buttons, _ in
            XCTAssertEqual(buttons.count, 2)
            XCTAssertTrue(buttons.contains { label($0) == "Relaunch to Update" })
        }
    }
    func testNoUpdatePublishesNoRelaunchButton() async throws {
        try await mounted(width: 58, compact: true, dark: false, update: false, name: "no-update58-receiver") { buttons, _ in
            XCTAssertTrue(buttons.isEmpty)
        }
    }
    func testOwnedComponentMatrix() async throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_UPDATE_BANNER_COMPONENT_DIR"] != nil else { return }
        for dark in [false, true] {
            let theme = dark ? "dark" : "light"
            for width in [CGFloat(58), CGFloat(258)] {
                try await mounted(width: width, compact: width == 58, dark: dark,
                                  name: "matrix-update-\(Int(width))-\(theme)") { _, _ in }
            }
            try await mounted(width: 58, compact: true, dark: dark, waiting: 3,
                              name: "matrix-waiting3-58-\(theme)") { controls, bounds in
                XCTAssertEqual(controls.count, 1)
                for control in controls { XCTAssertTrue(bounds.insetBy(dx: -0.5, dy: -0.5).contains(frame(control))) }
            }
            try await mounted(width: 58, compact: true, dark: dark, update: false,
                              name: "matrix-no-update-58-\(theme)") { controls, _ in XCTAssertTrue(controls.isEmpty) }
        }
    }
    func testCompactUpdatePaintsTheExistingBadgeIncludingNeutralSolidOff() async throws {
        for dark in [false, true] {
            for level in [ChatColourLevel.balanced, .off] {
                let theme = dark ? "dark" : "light"
                try await mounted(width: 58, compact: true, dark: dark,
                    colourLevel: level, name: "marker-58-\(level.rawValue)-\(theme)",
                    inspectPaint: { image, hit in
                        // The SF glyph's16pt optical box is centred in the
                        // existing40x32 rail hit frame. Reuse the one badge
                        // geometry policy, not a second indicator renderer.
                        let icon = CGRect(x: hit.midX - 8, y: hit.midY - 8, width: 16, height: 16)
                        let badge = IconStatusBadgeGeometry.frame(on: icon, flipped: true)
                        let sx = CGFloat(image.pixelsWide) / 58
                        let sy = CGFloat(image.pixelsHigh) / 64
                        let x = Int((badge.midX * sx).rounded(.down))
                        let y = Int((badge.midY * sy).rounded(.down))
                        let painted = try XCTUnwrap(image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
                        var expected = NSColor.black
                        NSAppearance(named: dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
                            let colour = NSColor(IconStatusBadgeAppearance.statusColour(
                                signal: .attention, style: StatusPalette.style, theme: ThemeStore.current))
                                .usingColorSpace(.sRGB)!
                            let ground = NSColor(Surface.sidebar.color ?? Color(nsColor: .windowBackgroundColor))
                                .usingColorSpace(.sRGB)!
                            expected = IconStatusBadgeAppearance.ink(colour: colour, ground: ground, level: level)
                                .usingColorSpace(.sRGB)!
                        }
                        let distance = abs(painted.redComponent - expected.redComponent)
                            + abs(painted.greenComponent - expected.greenComponent)
                            + abs(painted.blueComponent - expected.blueComponent)
                        print("UPDATE-MARKER-PAINT \(theme) \(level.rawValue) centre=\(x),\(y) rgb=\(painted) expected=\(expected) distance=\(distance)")
                        XCTAssertLessThanOrEqual(distance, 0.18,
                            "UPDATE_MARKER_ABSENT: installed update must paint the shared solid badge at its existing icon position")
                        if level == .off {
                            XCTAssertLessThanOrEqual(abs(painted.redComponent - painted.greenComponent), 0.04)
                            XCTAssertLessThanOrEqual(abs(painted.greenComponent - painted.blueComponent), 0.04,
                                "The shared Off update marker uses neutral ink, never hue")
                        }
                    }) { controls, bounds in
                        XCTAssertEqual(controls.count, 1)
                        XCTAssertEqual(controls.map { label($0) }, ["Relaunch to update"])
                        for control in controls {
                            XCTAssertEqual(help(control), "Relaunch to update")
                            XCTAssertTrue(bounds.insetBy(dx: -0.5, dy: -0.5).contains(frame(control)))
                        }
                    }
            }
        }
    }
}
