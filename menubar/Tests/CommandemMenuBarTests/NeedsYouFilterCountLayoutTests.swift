import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Healthy count-fit receiving supplement. This exercises the actual header,
/// with labels from the real project projection, not a replacement layout.
@MainActor
final class NeedsYouFilterCountLayoutTests: XCTestCase {
    private final class Selection { var value = 0 }
    private enum NativeAdmission: Error { case unavailable, disabled, actionRefused }

    /// Traverse only the local accessibility graph. Walking NSView.subviews here
    /// would reintroduce ViewThatFits' retained, unselected native candidates.
    private func nativeNodes(_ root: NSView) throws -> [AnyObject] {
        var queue: [AnyObject] = [root], result: [AnyObject] = []
        var seen = Set<ObjectIdentifier>()
        while !queue.isEmpty && seen.count < 2048 {
            let object = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += (accessible.accessibilityChildren() ?? []).map { $0 as AnyObject }
                queue += (accessible.accessibilityChildrenInNavigationOrder() ?? []).map { $0 as AnyObject }
            } else {
                queue += (object.accessibilityChildren?() ?? []).map { $0 as AnyObject }
                queue += (object.accessibilityChildrenInNavigationOrder?() ?? []).map { $0 as AnyObject }
            }
        }
        guard queue.isEmpty, result.count > 1 else {
            XCTFail("INSTRUMENT_INVALID: owned native accessibility graph unavailable or exceeded bound")
            throw NativeAdmission.unavailable
        }
        return result
    }
    private func identifier(_ node: AnyObject) -> String? {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityIdentifier() }
        return node.accessibilityIdentifier?()
    }
    private func role(_ node: AnyObject) -> NSAccessibility.Role? {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityRole() }
        return node.accessibilityRole?()
    }
    private func nativeFrame(_ node: AnyObject) -> CGRect {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityFrame() }
        return node.accessibilityFrame?() ?? .zero
    }
    private func press(_ node: AnyObject) throws {
        let enabled: Bool, delivered: Bool
        if let a = node as? any NSAccessibilityProtocol {
            enabled = a.isAccessibilityEnabled()
            guard enabled else {
                XCTFail("INSTRUMENT_INVALID: owned native segment disabled")
                throw NativeAdmission.disabled
            }
            delivered = a.accessibilityPerformPress()
        } else {
            enabled = node.isAccessibilityEnabled?() ?? false
            guard enabled else {
                XCTFail("INSTRUMENT_INVALID: owned native segment disabled")
                throw NativeAdmission.disabled
            }
            delivered = node.accessibilityPerformPress?() ?? false
        }
        guard delivered else {
            XCTFail("INSTRUMENT_INVALID: owned native segment refused direct accessibility action")
            throw NativeAdmission.actionRefused
        }
    }
    private func nativeFilter(_ host: NSView) throws -> [AnyObject] {
        let nodes = try nativeNodes(host)
        guard nodes.contains(where: { identifier($0) == "commandcenter.sidebar.filter" }) else {
            print("NEEDS_FILTER_MISSING_ID_NATIVE " + nodes.map { "class=\(String(describing: type(of: $0))),role=\(role($0)?.rawValue ?? "nil"),id=\(identifier($0) ?? "nil")" }.joined(separator: ";"))
            XCTFail("INSTRUMENT_INVALID: owned native filter not exposed")
            throw NativeAdmission.unavailable
        }
        return nodes
    }

    func testAllSegmentsAndIconTargetsFitAt258WithCountedNeedsAndActive() throws {
        _ = NSApplication.shared
        for count in [0, 1, 12, 128] {
            let registered = try (0..<count).map { index in
                let object: [String: String] = ["name": "Count-\(index)", "working_dir": "/fixture/count-\(index)"]
                return try JSONDecoder().decode(CommandemProject.self,
                    from: JSONSerialization.data(withJSONObject: object))
            }
            let summary = NeedsYouSummary(items: registered.enumerated().map {
                NeedsYouItem(id: "count:\($0.offset)", kind: .other, project: $0.element.name, reason: "Fixture decision")
            }, phase: .ok)
            let projection = NeedsYouProjectProjection.build(summary: summary, registered: registered,
                visibleNames: Set(registered.map(\.name)), fallback: [], cachedWorkbenchParents: [:])
            XCTAssertEqual(projection.projectCount, count)
            XCTAssertEqual(projection.filterLabel, "Waiting on you (\(count))")
            for scheme in [ColorScheme.light, .dark] {
                let theme = scheme == .light ? "light" : "dark"
                var frames: [String: CGRect] = [:]
                var captions: [(String, String, CGRect)] = []
                let previousCaptionSink = SidebarFilterProbe.captionSink
                SidebarFilterProbe.captionSink = { if captions.count < 4096 { captions.append(($0, $1, $2)) } }
                defer { SidebarFilterProbe.captionSink = previousCaptionSink }
                let previousSink = SidebarFilterProbe.sink
                SidebarFilterProbe.sink = { frames[$0] = $1 }
                defer { SidebarFilterProbe.sink = previousSink }
                let selection = Selection()
                let host = NSHostingView(rootView: AnyView(
                    SidebarFilterHeader(selection: Binding(get: { selection.value }, set: { selection.value = $0 }), options: [
                        SidebarFilterOption(value: 0, label: "All", id: "count.all"),
                        SidebarFilterOption(value: 1, label: projection.filterLabel, id: "count.needs",
                                            shortLabel: projection.shortFilterLabel, compactLabel: "Needs you \(count)"),
                        SidebarFilterOption(value: 2, label: "Active (\(count))", id: "count.active",
                                            shortLabel: "Active \(count)", compactLabel: "Active \(count)"),
                    ]) {
                        Button {} label: { Image(systemName: "rectangle.3.group") }
                            .sidebarIconHit()
                        Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                            .menuStyle(.borderlessButton).fixedSize().sidebarIconHit()
                    }
                    .buttonStyle(.borderless).font(.body)
                    .frame(width: 258)
                    .environment(\.colorScheme, scheme)
                .environment(\.accessibilityEnabled, true)
                    .background(Color(nsColor: .windowBackgroundColor))))
                let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 258, height: 80),
                    styleMask: .borderless, backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false; window.animationBehavior = .none
                window.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
                host.appearance = window.appearance
                host.frame = NSRect(x: 0, y: 0, width: 258, height: 80)
                window.contentView = host
                window.orderFront(nil) // Owned offscreen window only; never key or active.
                defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
                host.layoutSubtreeIfNeeded()
                let height = host.fittingSize.height
                host.frame.size.height = height; window.setContentSize(NSSize(width: 258, height: height))
                host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                let tag = "count=\(count) theme=\(theme) frames=\(frames)"
                for key in ["segment.0", "segment.1", "segment.2", "trailing"] {
                    let frame = frames[key] ?? .zero
                    XCTAssertGreaterThan(frame.width, 0, "all counted segments must remain visible: \(key) \(tag)")
                    XCTAssertGreaterThan(frame.height, 0, tag)
                    XCTAssertGreaterThanOrEqual(frame.minX, SidebarFilterMetrics.inset - 0.5, tag)
                    XCTAssertLessThanOrEqual(frame.maxX, 258 - SidebarFilterMetrics.inset + 0.5, tag)
                }
                let filter = frames["filter"] ?? .zero, trailing = frames["trailing"] ?? .zero
                let native = try nativeFilter(host)
                XCTAssertFalse(native.contains { identifier($0) == "commandcenter.sidebar.filter" && role($0) == .popUpButton },
                               "all three counted segments, never the menu tier at258pt: \(tag)")
                let screenContent = window.convertToScreen(host.convert(host.bounds, to: nil))
                // These are actual selected accessibility buttons, not the fitter's
                // shared frame receipts. Prove each real action changes its Binding.
                for index in [1, 2, 0] {
                    let currentNative = try nativeFilter(host)
                    let matches = currentNative.filter { identifier($0) == ["count.all", "count.needs", "count.active"][index] && role($0) == .button }
                    XCTAssertEqual(matches.count, 1, "exactly one actual selected native segment: index=\(index) \(tag)")
                    if let segment = matches.first, matches.count == 1 {
                        let frame = nativeFrame(segment)
                        XCTAssertGreaterThan(frame.width, 0, "native segment has actual bounds: \(tag)")
                        XCTAssertGreaterThan(frame.height, 0, "native segment has actual bounds: \(tag)")
                        XCTAssertTrue(screenContent.insetBy(dx: -0.5, dy: -0.5).contains(frame),
                                      "actual native segment stays in owned sidebar: \(frame) \(tag)")
                        try press(segment)
                        XCTAssertEqual(selection.value, index, "actual selected native button delivered its own action: \(tag)")
                        host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                        if index == 1 {
                            let selected = try nativeFilter(host).filter { identifier($0) == "count.needs" && role($0) == .button }
                            guard selected.count == 1, let actual = selected.first else {
                                XCTFail("INSTRUMENT_INVALID: exactly one selected counted Needs segment required")
                                throw NativeAdmission.unavailable
                            }
                            let caption = try selectedCaption(id: "count.needs", node: actual, window: window, receipts: captions)
                            XCTAssertTrue([projection.filterLabel, "Needs you \(count)"].contains(caption),
                                "At258pt retain full Needs you plus count; never accept abbreviated \(caption)")
                            print("NEEDS_FULL_LABEL width=258 count=\(count) theme=\(theme) actual_caption=\(caption)")
                        }
                    }
                }
                print("NEEDS_FILTER_NATIVE_SEGMENTS count=\(count) theme=\(theme) requested_actions=1,2,0")
                XCTAssertLessThanOrEqual(filter.maxX, trailing.minX - 1, "filter cannot overlap the two icon targets: \(tag)")
                XCTAssertEqual(trailing.width, 2 * SidebarFilterMetrics.iconHit + SidebarFilterMetrics.iconGap,
                               accuracy: 0.5, "two existing24pt hit targets: \(tag)")
                XCTAssertLessThan(height, 44, "one sidebar header row: \(tag)")
                if let folder = ProcessInfo.processInfo.environment["COMMANDEM_AUDIT_SNAPSHOT_DIR"] {
                    try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: true,
                        attributes: [.posixPermissions: 0o700])
                    let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                    host.cacheDisplay(in: host.bounds, to: bitmap)
                    try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                        .write(to: URL(fileURLWithPath: folder).appendingPathComponent("needs-filter-258-\(count)-\(theme).png"))
                }
            }
        }
    }
    /// Opposing native instrument control: this deliberately narrow fixture
    /// must expose the actual popup and no actionable segmented candidates.
    func testForcedNarrowPopupCannotPassTheWideCountedSegmentGate() throws {
        _ = NSApplication.shared
        for scheme in [ColorScheme.light, .dark] {
            let theme = scheme == .light ? "light" : "dark"
            var frames: [String: CGRect] = [:]
            let previousSink = SidebarFilterProbe.sink
            SidebarFilterProbe.sink = { frames[$0] = $1 }
            defer { SidebarFilterProbe.sink = previousSink }
            let host = NSHostingView(rootView: AnyView(
                SidebarFilterHeader(selection: Binding.constant(0), options: [
                    SidebarFilterOption(value: 0, label: "All", id: "narrow.all"),
                    SidebarFilterOption(value: 1, label: "Needs you (128)", id: "narrow.needs", shortLabel: "Needs 128"),
                    SidebarFilterOption(value: 2, label: "Active (128)", id: "narrow.active", shortLabel: "Active 128"),
                ]) {
                    Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                    Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                        .menuStyle(.borderlessButton).fixedSize().sidebarIconHit()
                }
                .buttonStyle(.borderless).font(.body).frame(width: 220)
                .environment(\.colorScheme, scheme)
                .environment(\.accessibilityEnabled, true)
                .background(Color(nsColor: .windowBackgroundColor))))
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 220, height: 80),
                styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none
            window.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
            host.appearance = window.appearance
            host.frame = NSRect(x: 0, y: 0, width: 220, height: 80); window.contentView = host
            window.orderFront(nil) // Owned offscreen window only.
            defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
            host.layoutSubtreeIfNeeded()
            let height = host.fittingSize.height
            host.frame.size.height = height; window.setContentSize(NSSize(width: 220, height: height))
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            let filter = frames["filter"] ?? .zero, trailing = frames["trailing"] ?? .zero
            let tag = "narrow-popup theme=\(theme) frames=\(frames)"
            XCTAssertGreaterThan(filter.width, 0, "INSTRUMENT_INVALID: actual narrow filter absent: \(tag)")
            // Native Picker exposes the selected option's identifier on its
            // actual popup cell, rather than the SwiftUI container identifier.
            // This exact shape was received in the owned local AX diagnostic.
            let native = try nativeNodes(host)
            let popups = native.filter { identifier($0) == "narrow.all" && role($0) == .popUpButton }
            XCTAssertEqual(popups.count, 1, "opposite reaches the actual native popup tier: \(tag)")
            let segments = native.filter { ["narrow.all", "narrow.needs", "narrow.active"].contains(identifier($0) ?? "") && role($0) == .button }
            XCTAssertTrue(segments.isEmpty, "retained fitting candidates must not be exposed as selected native buttons")
            let wideWouldAccept = popups.isEmpty && segments.count == 3
            XCTAssertFalse(wideWouldAccept, "actual popup cannot qualify as three visible segments")
            XCTAssertLessThanOrEqual(trailing.maxX, 220 - SidebarFilterMetrics.inset + 0.5, tag)
            print("NEEDS_FILTER_OPPOSITE native_popup_count=\(popups.count) native_segment_count=\(segments.count) " + tag)
            if let folder = ProcessInfo.processInfo.environment["COMMANDEM_AUDIT_SNAPSHOT_DIR"] {
                try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: true,
                    attributes: [.posixPermissions: 0o700])
                let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                host.cacheDisplay(in: host.bounds, to: bitmap)
                try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                    .write(to: URL(fileURLWithPath: folder).appendingPathComponent("needs-filter-220-128-\(theme).png"))
            }
        }
    }
    /// A retained fitting candidate is not a publication witness: match ONLY the
    /// actual native button's window frame, and refuse ambiguous text receipts.
    private func selectedCaption(id: String, node: AnyObject, window: NSWindow,
                                 receipts: [(String, String, CGRect)]) throws -> String {
        let frame = window.convertFromScreen(nativeFrame(node))
        let matching = receipts.filter { value in
            value.0 == id && abs(value.2.minX - frame.minX) <= 0.5
                && abs(value.2.minY - frame.minY) <= 0.5
                && abs(value.2.width - frame.width) <= 0.5 && abs(value.2.height - frame.height) <= 0.5
        }
        let labels = Set(matching.map { $0.1 })
        guard labels.count == 1, let label = labels.first else {
            XCTFail("INSTRUMENT_INVALID: selected native caption receipt absent/ambiguous id=\(id) frame=\(frame) labels=\(labels)")
            throw NativeAdmission.unavailable
        }
        return label
    }

    func testNarrowTierMayAbbreviateNeedsOnlyWhenTheFullWordsDoNotFit() throws {
        _ = NSApplication.shared
        let labels = ["All", "Needs you 128", "Active 128"], short = ["All", "Needs 128", "Active 128"]
        func required(_ texts: [String], padding: CGFloat) -> CGFloat {
            // Measure the REAL isolated renderer's ideal width, including native
            // Button/SwiftUI layout; NSFont glyph sums omit that intrinsic cost.
            let previousFrames = SidebarFilterProbe.sink, previousCaptions = SidebarFilterProbe.captionSink
            SidebarFilterProbe.sink = nil; SidebarFilterProbe.captionSink = nil
            defer { SidebarFilterProbe.sink = previousFrames; SidebarFilterProbe.captionSink = previousCaptions }
            let options = texts.enumerated().map {
                SidebarFilterOption(value: $0.offset, label: $0.element, id: "measure.\($0.offset)")
            }
            let measurement = NSHostingView(rootView:
                CompactSegmentedFilter(selection: Binding.constant(1), options: options, padding: padding, short: false)
                    .buttonStyle(.borderless).font(.body).fixedSize())
            return measurement.fittingSize.width
        }
        let full = required(labels, padding: 2), abbreviated = required(short, padding: 4)
        let chrome = 2 * SidebarFilterMetrics.inset + SidebarFilterMetrics.filterGap
            + 2 * SidebarFilterMetrics.iconHit + SidebarFilterMetrics.iconGap
        let width = chrome + (full + abbreviated) / 2
        guard full > abbreviated + 1, width < 258 else {
            XCTFail("INSTRUMENT_INVALID: renderer widths do not admit a discriminating narrow full/short interval")
            throw NativeAdmission.unavailable
        }
        for scheme in [ColorScheme.light, .dark] {
            var captions: [(String, String, CGRect)] = [], frames: [String: CGRect] = [:]
            let oldCaption = SidebarFilterProbe.captionSink, oldFrames = SidebarFilterProbe.sink
            SidebarFilterProbe.captionSink = { if captions.count < 4096 { captions.append(($0, $1, $2)) } }
            SidebarFilterProbe.sink = { frames[$0] = $1 }
            defer { SidebarFilterProbe.captionSink = oldCaption; SidebarFilterProbe.sink = oldFrames }
            let selection = Selection(); selection.value = 1
            let host = NSHostingView(rootView: AnyView(
                SidebarFilterHeader(selection: Binding(get: { selection.value }, set: { selection.value = $0 }), options: [
                    SidebarFilterOption(value: 0, label: "All", id: "short.all"),
                    SidebarFilterOption(value: 1, label: "Needs you (128)", id: "short.needs", shortLabel: "Needs 128", compactLabel: "Needs you 128"),
                    SidebarFilterOption(value: 2, label: "Active (128)", id: "short.active", shortLabel: "Active 128", compactLabel: "Active 128"),
                ]) {
                    Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                    Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                        .menuStyle(.borderlessButton).fixedSize().sidebarIconHit()
                }
                .buttonStyle(.borderless).font(.body).frame(width: width)
                .environment(\.colorScheme, scheme).environment(\.accessibilityEnabled, true)
                .background(Color(nsColor: .windowBackgroundColor))))
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 80), styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none
            window.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua); host.appearance = window.appearance
            host.frame = NSRect(x: 0, y: 0, width: width, height: 80); window.contentView = host; window.orderFront(nil)
            defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            let nodes = try nativeFilter(host)
            let selected = nodes.filter { identifier($0) == "short.needs" && role($0) == .button }
            guard selected.count == 1, let needs = selected.first else {
                XCTFail("INSTRUMENT_INVALID: narrow opposite must reach an actual segmented Needs button")
                throw NativeAdmission.unavailable
            }
            XCTAssertEqual(try selectedCaption(id: "short.needs", node: needs, window: window, receipts: captions), "Needs 128")
            let physical = window.convertToScreen(host.convert(host.bounds, to: nil))
            for id in ["short.all", "short.needs", "short.active"] {
                let matches = nodes.filter { identifier($0) == id && role($0) == .button }
                XCTAssertEqual(matches.count, 1)
                if let node = matches.first { XCTAssertTrue(physical.insetBy(dx: -0.5, dy: -0.5).contains(nativeFrame(node))) }
            }
            let trailing = frames["trailing"] ?? .zero
            XCTAssertEqual(trailing.width, 2 * SidebarFilterMetrics.iconHit + SidebarFilterMetrics.iconGap, accuracy: 0.5)
            XCTAssertLessThanOrEqual(trailing.maxX, width - SidebarFilterMetrics.inset + 0.5)
            XCTAssertEqual(selection.value, 1)
            print("NEEDS_SHORT_LABEL width=\(width) full_required=\(full) short_required=\(abbreviated) actual_caption=Needs128")
        }
    }

}
