import AppKit
import Foundation
import ObjectiveC
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// A real owned host measures the button's visible bounds. It does not claim
/// that model-menu snapshots prove live NSMenu behavior.
@MainActor
final class ProfileEditorMoreGeometryTests: XCTestCase {
    // The retained dispatch diagnostic found More on the very first frozen
    // children+contents node list via public selectors, while the formal
    // NSAccessibilityProtocol filter rejected that same virtual SwiftUI node.
    private func nodes(_ host: NSObject, includingContents: Bool = true) -> [NSObject] {
        var pending: [NSObject] = [host]
        var seen = Set<ObjectIdentifier>()
        var result: [NSObject] = []
        while !pending.isEmpty && result.count < 2048 {
            let item = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(item)).inserted else { continue }
            result.append(item)
            if let view = item as? NSView { pending.append(contentsOf: view.subviews) }
            if NSStringFromClass(type(of: item)).contains("NSAccessibilityTextLink") { continue }
            let selectors = includingContents ? ["accessibilityChildren", "accessibilityContents"] : ["accessibilityChildren"]
            for name in selectors {
                let selector = NSSelectorFromString(name)
                if item.responds(to: selector),
                   let children = item.perform(selector)?.takeUnretainedValue() as? NSArray {
                    for child in children { if let node = child as? NSObject { pending.append(node) } }
                }
            }
        }
        return result
    }


    /// Opposed reader control: a contents-only virtual node is present once
    /// through the measured route and absent through the old children-only one.
    /// No real window, owner values or global accessibility access is involved.
    private final class ContentsOnlyNode: NSObject {
        let child = NSObject()
        @objc func accessibilityChildren() -> NSArray { [] }
        @objc func accessibilityContents() -> NSArray { [child] }
    }

    func testContentsOnlyNodeIsReadAndChildrenOnlyOppositeMissesIt() {
        let root = ContentsOnlyNode()
        XCTAssertEqual(nodes(root).filter { $0 === root.child }.count, 1,
                       "the measured contents route must retain its unique virtual node")
        XCTAssertEqual(nodes(root, includingContents: false).filter { $0 === root.child }.count, 0,
                       "the old child-only reader must miss the opposing contents-only node")
    }

    /// SwiftUI virtual nodes can publish the public selectors without adopting
    /// the formal NSAccessibilityProtocol. Object getters use object dispatch;
    /// frame uses its real struct-return ABI after validating the signature.
    private func nullaryMethod(_ node: NSObject, _ selector: Selector) -> Method? {
        guard node.responds(to: selector),
              let method = class_getInstanceMethod(object_getClass(node), selector),
              method_getNumberOfArguments(method) == 2,
              let receiver = method_copyArgumentType(method, 0) else { return nil }
        defer { free(receiver) }
        guard let command = method_copyArgumentType(method, 1) else { return nil }
        defer { free(command) }
        guard String(cString: receiver) == "@", String(cString: command) == ":" else { return nil }
        return method
    }

    private func text(_ node: NSObject, _ name: String) -> String? {
        let selector = NSSelectorFromString(name)
        guard let method = nullaryMethod(node, selector) else { return nil }
        let encoding = method_copyReturnType(method)
        defer { free(encoding) }
        guard String(cString: encoding).hasPrefix("@") else { return nil }
        let result = node.perform(selector)?.takeUnretainedValue()
        return (result as? String) ?? (result as? NSAttributedString)?.string
    }

    private func frame(_ node: NSObject) -> NSRect? {
        let selector = NSSelectorFromString("accessibilityFrame")
        guard let method = nullaryMethod(node, selector) else { return nil }
        let encoding = method_copyReturnType(method)
        defer { free(encoding) }
        // NSValue uses this target architecture's exact NSRect Objective-C
        // encoding. A different struct or an object return is not callable here.
        guard String(cString: encoding) == String(cString: NSValue(rect: .zero).objCType) else { return nil }
        typealias RectGetter = @convention(c) (AnyObject, Selector) -> NSRect
        let call = unsafeBitCast(method_getImplementation(method), to: RectGetter.self)
        return call(node, selector)
    }

    private func moreTargets(_ host: NSObject) -> [NSObject] {
        nodes(host).filter {
            text($0, "accessibilityRole") == NSAccessibility.Role.button.rawValue &&
                text($0, "accessibilityLabel") == "More avatars"
        }
    }

    private final class InformalNode: NSObject {
        let role: String
        let label: String
        let measuredFrame: NSRect
        private(set) var frameCalls = 0
        init(role: String, label: String, frame: NSRect) {
            self.role = role; self.label = label; measuredFrame = frame
            super.init()
        }
        @objc func accessibilityRole() -> String { role }
        @objc func accessibilityLabel() -> String { label }
        @objc func accessibilityFrame() -> NSRect { frameCalls += 1; return measuredFrame }
    }

    private final class InformalRoot: NSObject {
        let children: [NSObject]
        init(_ children: [NSObject]) { self.children = children; super.init() }
        @objc func accessibilityChildren() -> NSArray { children as NSArray }
        @objc func accessibilityContents() -> NSArray { [] }
    }

    private final class ObjectFrameNode: NSObject {
        private(set) var calls = 0
        @objc func accessibilityFrame() -> NSString { calls += 1; return "not a rect" }
    }

    private final class SizeFrameNode: NSObject {
        private(set) var calls = 0
        @objc func accessibilityFrame() -> NSSize { calls += 1; return NSSize(width: 13, height: 29) }
    }

    func testInformalPublicNodeIsSelectedAndTypedRectMatchesWhileProtocolOppositeMissesIt() throws {
        let expected = NSRect(x: -12000.5, y: -11963.25, width: 55.75, height: 13.5)
        let child = InformalNode(role: NSAccessibility.Role.button.rawValue, label: "More avatars", frame: expected)
        let wrongRole = InformalNode(role: NSAccessibility.Role.staticText.rawValue, label: "More avatars", frame: expected)
        let wrongLabel = InformalNode(role: NSAccessibility.Role.button.rawValue, label: "Other avatars", frame: expected)
        let root = InformalRoot([wrongRole, child, wrongLabel])
        XCTAssertFalse(child is any NSAccessibilityProtocol, "opposing fixture must model the measured informal SwiftUI node")
        let old = nodes(root).compactMap { $0 as? any NSAccessibilityProtocol }.filter {
            $0.accessibilityRole() == .button && $0.accessibilityLabel() == "More avatars"
        }
        XCTAssertTrue(old.isEmpty, "the old formal-protocol reader must miss this actual opposing node")
        let selected = moreTargets(root)
        XCTAssertEqual(selected.count, 1, "INFORMAL_PUBLIC_AX_NODE_FILTERED_OUT")
        XCTAssertTrue(selected.first === child, "exact role plus exact label select only the intended node")
        // Independent of selection RED: this verifies the full rect-return ABI,
        // including fractional negative origin and all four fields.
        XCTAssertEqual(try XCTUnwrap(frame(child)), expected)
        XCTAssertEqual(child.frameCalls, 1)
    }

    func testFrameReaderRefusesObjectAndDifferentStructWithoutInvokingThem() {
        let object = ObjectFrameNode(), size = SizeFrameNode()
        XCTAssertNil(frame(object), "object-return getter must never be called through a rect IMP")
        XCTAssertNil(frame(size), "different-struct getter must never be called through a rect IMP")
        XCTAssertEqual(object.calls, 0, "the signature fence must precede invocation")
        XCTAssertEqual(size.calls, 0, "the signature fence must precede invocation")
    }

    private struct NativeGeometry: Equatable {
        let bounds: NSRect
        let frame: NSRect
        let windowFrame: NSRect
        let isKey: Bool
        let isMain: Bool
        let ownsHost: Bool
    }

    private struct LandmarkGeometry {
        let label: String
        let count: Int
        let frame: NSRect?
    }

    private struct StableGeometry {
        let before: NativeGeometry
        let after: NativeGeometry
        let viewport: NSRect
        let fitting: NSSize
        let buttonFrame: NSRect?
        let landmarks: [LandmarkGeometry]
    }

    private func nativeGeometry(_ host: NSView, window: NSWindow) -> NativeGeometry {
        NativeGeometry(bounds: host.bounds, frame: host.frame, windowFrame: window.frame,
                       isKey: window.isKeyWindow, isMain: window.isMainWindow,
                       ownsHost: window.contentView === host)
    }

    private func admitsGeometry(_ before: NativeGeometry, _ after: NativeGeometry) -> Bool {
        before == after && after.ownsHost && !after.isKey && !after.isMain
    }

    private func sampleGeometry(_ host: NSView, window: NSWindow, target: NSObject) -> StableGeometry? {
        let before = nativeGeometry(host, window: window)
        // Bind the conversion's input to the captured pre-state. Converting or
        // asking fittingSize can synchronously resize the native SwiftUI host.
        let viewport = NSAccessibility.screenRect(fromView: host, rect: before.bounds)
        let fitting = host.fittingSize
        let buttonFrame = frame(target)
        let captureNodes = nodes(host)
        let landmarks = [("Your profile", NSAccessibility.Role(rawValue: "AXHeading")), ("Done", .button)].map { item in
            let (label, role) = item
            let matches = captureNodes.filter {
                text($0, "accessibilityRole") == role.rawValue && text($0, "accessibilityLabel") == label
            }
            return LandmarkGeometry(label: label, count: matches.count, frame: matches.first.flatMap { frame($0) })
        }
        let after = nativeGeometry(host, window: window)
        guard admitsGeometry(before, after) else { return nil }
        return StableGeometry(before: before, after: after, viewport: viewport, fitting: fitting,
                              buttonFrame: buttonFrame, landmarks: landmarks)
    }

    func testMixedRequestedAndFittedFramesAreRejectedWhileIdenticalFramesAreAdmitted() {
        let requested = NativeGeometry(bounds: NSRect(x: 0, y: 0, width: 380, height: 400),
            frame: NSRect(x: 0, y: 0, width: 380, height: 400),
            windowFrame: NSRect(x: -12000, y: -12000, width: 380, height: 400),
            isKey: false, isMain: false, ownsHost: true)
        let fitted = NativeGeometry(bounds: NSRect(x: 0, y: 0, width: 380, height: 361),
            frame: NSRect(x: 0, y: 0, width: 380, height: 361),
            windowFrame: NSRect(x: -12000, y: -11961, width: 380, height: 361),
            isKey: false, isMain: false, ownsHost: true)
        XCTAssertFalse(admitsGeometry(requested, fitted), "MIXED_REQUESTED_AND_FITTED_GEOMETRY_ADMITTED")
        XCTAssertTrue(admitsGeometry(fitted, fitted), "an unchanged real tuple is the healthy opposite")
    }

    func testMoreAvatarTextFitsInBothThemesAtTheActualEditorWidth() throws {
        _ = NSApplication.shared
        let suite = "profile-more-geometry-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let output = FileManager.default.temporaryDirectory.appendingPathComponent("profile-more-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        for (name, scheme) in [("light", ColorScheme.light), ("dark", ColorScheme.dark)] {
            let view = ProfileEditorSheet().defaultAppStorage(defaults)
                .environment(\.colorScheme, scheme).environment(\.accessibilityEnabled, true)
                // Cache the real window-colored component, not transparent
                // black text over the image viewer's arbitrary alpha backdrop.
                .background(Color(nsColor: .windowBackgroundColor))
            let host = NSHostingView(rootView: view)
            host.frame = NSRect(x: 0, y: 0, width: 380, height: 400)
            let window = NSWindow(contentRect: NSRect(x: -12000, y: -12000, width: 380, height: 400),
                                  styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.appearance = NSAppearance(named: scheme == .dark ? .darkAqua : .aqua)
            window.contentView = host
            window.setIsVisible(true)
            defer { window.makeFirstResponder(nil); window.contentView = nil; window.orderOut(nil); window.close() }
            XCTAssertFalse(window.isKeyWindow)
            XCTAssertTrue(NSScreen.screens.allSatisfy { !$0.frame.intersects(window.frame) })
            let end = ProcessInfo.processInfo.systemUptime + 1.5
            var targets: [NSObject] = []
            var admitted: StableGeometry?
            var sampleAttempts = 0, driftRejections = 0
            repeat {
                host.layoutSubtreeIfNeeded()
                targets = moreTargets(host)
                if targets.count == 1, ProcessInfo.processInfo.systemUptime <= end {
                    sampleAttempts += 1
                    if let sampled = sampleGeometry(host, window: window, target: targets[0]) {
                        // Sampling work shares the lookup's ORIGINAL deadline.
                        // A late consistent pair does not extend the allowance.
                        if ProcessInfo.processInfo.systemUptime <= end { admitted = sampled; break }
                    } else { driftRejections += 1 }
                }
                let remaining = end - ProcessInfo.processInfo.systemUptime
                if remaining > 0 { RunLoop.main.run(until: Date().addingTimeInterval(min(0.01, remaining))) }
            } while ProcessInfo.processInfo.systemUptime < end
            XCTAssertEqual(targets.count, 1, "the real named button must be published before geometry is judged")
            _ = try XCTUnwrap(targets.first)
            let sampled = try XCTUnwrap(admitted, "the owned viewport geometry must converge within the original 1.5-second lookup deadline")
            let buttonFrame = try XCTUnwrap(sampled.buttonFrame, "the public AX frame getter must have the exact NSRect signature")
            let textWidth = ("More…" as NSString).size(withAttributes: [.font: NSFont.systemFont(ofSize: 11)]).width
            XCTAssertGreaterThanOrEqual(buttonFrame.width, textWidth - 1, "More… must have enough width for its whole label")
            XCTAssertTrue(sampled.after.windowFrame.insetBy(dx: -1, dy: -1).contains(buttonFrame), "the action must fit inside the editor")
            // Supplement the original More criteria with complete capture
            // admission. Compare screen-space AX frames to the actual viewport,
            // including its top/bottom edges with the existing one-point tolerance.
            func finitePositive(_ rect: NSRect) -> Bool {
                [rect.minX, rect.minY, rect.width, rect.height].allSatisfy(\.isFinite)
                    && rect.width > 0 && rect.height > 0
            }
            func includes(_ outer: NSRect, _ inner: NSRect) -> Bool {
                finitePositive(outer) && finitePositive(inner)
                    && inner.minX >= outer.minX - 1 && inner.maxX <= outer.maxX + 1
                    && inner.minY >= outer.minY - 1 && inner.maxY <= outer.maxY + 1
            }
            func parts(_ rect: NSRect) -> [Double] {
                [Double(rect.minX), Double(rect.minY), Double(rect.width), Double(rect.height)]
            }
            let viewport = sampled.viewport
            let fitting = sampled.fitting
            XCTAssertTrue(finitePositive(viewport), "the actual capture viewport must be finite and nonempty")
            XCTAssertTrue(includes(sampled.after.windowFrame, viewport), "the whole captured viewport must fit inside its owned window")
            XCTAssertTrue(fitting.width.isFinite && fitting.height.isFinite && fitting.width > 0 && fitting.height > 0)
            XCTAssertLessThanOrEqual(fitting.width, sampled.after.bounds.width + 1,
                                     "the capture must contain the editor's full preferred width")
            XCTAssertLessThanOrEqual(fitting.height, sampled.after.bounds.height + 1,
                                     "the capture must contain the editor's full preferred height")
            XCTAssertTrue(includes(viewport, buttonFrame), "More must fit in the actual captured viewport")
            var landmarks: [String: [Double]] = [:]
            for landmark in sampled.landmarks {
                XCTAssertEqual(landmark.count, 1, "the complete capture requires one top heading and bottom Done action")
                let landmarkFrame = try XCTUnwrap(landmark.frame, "the public landmark frame must have the exact NSRect signature")
                XCTAssertTrue(includes(viewport, landmarkFrame), "the editor's top and Done action must fit inside the actual captured viewport")
                landmarks[landmark.label] = parts(landmarkFrame)
            }
            let captureBefore = nativeGeometry(host, window: window)
            XCTAssertEqual(captureBefore, sampled.after, "the admitted geometry must still be current immediately before capture")
            let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: sampled.after.bounds))
            host.cacheDisplay(in: sampled.after.bounds, to: image)
            let captureAfter = nativeGeometry(host, window: window)
            XCTAssertEqual(captureAfter, sampled.after, "capture must not change the admitted host or window geometry")
            let corner = try XCTUnwrap(image.colorAt(x: 0, y: 0))
            XCTAssertGreaterThanOrEqual(corner.alphaComponent, 0.999,
                                         "the fixture capture background must be opaque for image inspection")
            let png = try XCTUnwrap(image.representation(using: .png, properties: [:]))
            let path = output.appendingPathComponent("editor-" + name + ".png")
            try png.write(to: path)
            let geometry: [String: Any] = ["theme": name, "targets": targets.count,
                "requested_width": 380, "requested_height": 400,
                "host_bounds": parts(sampled.after.bounds), "host_frame": parts(sampled.after.frame),
                "host_screen_bounds": parts(viewport), "window_frame": parts(sampled.after.windowFrame),
                "fitting_size": [Double(fitting.width), Double(fitting.height)],
                "button_frame": parts(buttonFrame), "landmarks": landmarks,
                "sample_pre_host_bounds": parts(sampled.before.bounds), "sample_pre_host_frame": parts(sampled.before.frame),
                "sample_pre_window_frame": parts(sampled.before.windowFrame),
                "capture_pre_host_bounds": parts(captureBefore.bounds), "capture_pre_window_frame": parts(captureBefore.windowFrame),
                "capture_post_host_bounds": parts(captureAfter.bounds), "capture_post_window_frame": parts(captureAfter.windowFrame),
                "sample_attempts": sampleAttempts, "drift_rejections": driftRejections,
                "raster_pixels": [image.pixelsWide, image.pixelsHigh],
                "label_text_width": Double(textWidth), "minimum_button_width": Double(textWidth - 1),
                "is_key": sampled.after.isKey, "is_main": sampled.after.isMain,
                "offscreen": NSScreen.screens.allSatisfy { !$0.frame.intersects(sampled.after.windowFrame) }]
            let geometryPath = output.appendingPathComponent("geometry-" + name + ".json")
            try JSONSerialization.data(withJSONObject: geometry, options: [.sortedKeys]).write(to: geometryPath)
            print("PROFILE_EDITOR_GEOMETRY_FILE theme=\(name) path=\(geometryPath.path)")
            print("PROFILE_EDITOR_CAPTURE theme=\(name) actual_width=\(captureAfter.bounds.width) actual_height=\(captureAfter.bounds.height) path=\(path.path)")
        }
    }
}
