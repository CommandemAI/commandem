#if DEBUG
import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OverviewPolishReceivingTests: XCTestCase {
    private enum Invalid: Error { case layout }
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect { rect }
    }
    private func mount(model: ProjectOverviewModel, width: CGFloat = 700, dark: Bool = true,
                       level: ChatColourLevel = .vivid, name: String, captureCount: Bool = false, outputDirectory: URL? = nil, theme: LoadedTheme? = nil,
                       receive: (NSBitmapImageRep, [String: CGRect]) throws -> Void) async throws {
        _ = NSApplication.shared
        let suite = "OverviewPolishReceivingTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let oldPrefs = TestPrefsOverride.active, oldTheme = ThemeStore.verificationOverride
        TestPrefsOverride.active = defaults
        if let theme { ThemeStore.verificationOverride = theme }
        defer { TestPrefsOverride.active = oldPrefs; ThemeStore.verificationOverride = oldTheme; defaults.removePersistentDomain(forName: suite) }
        let palette = TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: theme))
        let appearance = OverviewAppearance.cached(palette: palette, level: level)
        var frames: [String: CGRect] = [:]
        let host = NSHostingView(rootView: AnyView(ProjectOverviewContent(model: model, width: width,
            appearanceOverride: appearance).equatable()
            .defaultAppStorage(defaults)
            .environment(\.overviewFrameReceiver, { frames = $0 })
            .environment(\.accessibilityEnabled, true)
            .environment(\.colorScheme, dark ? .dark : .light)
            .fixedSize(horizontal: false, vertical: true)
            .frame(width: width, height: 4096, alignment: .top)
            .background(Color(nsColor: palette.background))))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 4096)
        let window = OwnedWindow(contentRect: NSRect(x: -20000, y: -20000, width: width, height: 4096),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = host; window.orderFront(nil)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        let needed = ["header", "needs", "agents", "vitals", "missions", "activity", "changes", "health"]
        let deadline = ContinuousClock.now.advanced(by: .seconds(3))
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            if needed.allSatisfy({ (frames[$0]?.width ?? 0) > 0 && (frames[$0]?.height ?? 0) > 0 }) { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        guard needed.allSatisfy({ (frames[$0]?.width ?? 0) > 0 && (frames[$0]?.height ?? 0) > 0 }) else {
            XCTFail("INSTRUMENT_INVALID: actual Overview sections missing native layout \(frames)"); throw Invalid.layout
        }
        let contentHeight = ceil(try XCTUnwrap(frames["health"]).maxY + Space.md)
        guard contentHeight > 0 && contentHeight <= host.bounds.height else {
            XCTFail("INSTRUMENT_INVALID: measured Overview content exceeds owned4096pt canvas")
            throw Invalid.layout
        }
        // Capture the entire measured component through its final Health
        // section, never an arbitrary viewport or a screen rectangle.
        let capture = NSRect(x: 0, y: 0, width: width, height: contentHeight)
        let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: capture))
        image.size = capture.size
        window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: capture, to: image) }
        // Store original component image before any desired-layout assertion.
        if let out = outputDirectory?.path ?? ProcessInfo.processInfo.environment["COMMANDEM_OVERVIEW_COMPONENT_DIR"] {
            guard out.hasPrefix("/tmp/") || out.hasPrefix("/private/tmp/") else { throw Invalid.layout }
            let attrs = try FileManager.default.attributesOfItem(atPath: out)
            guard attrs[.type] as? FileAttributeType == .typeDirectory,
                  (attrs[.posixPermissions] as? NSNumber)?.intValue == 0o700,
                  (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == getuid() else { throw Invalid.layout }
            let folder = URL(fileURLWithPath: out)
            let data = try XCTUnwrap(image.representation(using: .png, properties: [:]))
            try data.write(to: folder.appendingPathComponent(name + ".png"), options: .withoutOverwriting)
            let rows = frames.mapValues(NSStringFromRect)
            let record: [String: Any] = ["componentOnly": true, "name": name, "frames": rows,
                "paletteKey": palette.key, "typedLevel": level.rawValue,
                "offIsLegacyTypedFixture": level == .off, "widthPoints": width, "heightPoints": contentHeight,
                "pixelsWide": image.pixelsWide, "pixelsHigh": image.pixelsHigh]
            try JSONSerialization.data(withJSONObject: record, options: [.prettyPrinted, .sortedKeys])
                .write(to: folder.appendingPathComponent(name + ".json"), options: .withoutOverwriting)
        }
        if captureCount, case .ok(let needs) = model.needsYou {
            let screen = window.convertToScreen(host.convert(host.bounds, to: nil))
            let needsFrame = try XCTUnwrap(frames["needs"])
            let countFrames = try nativeCountFrames(host: host, screen: screen, scope: needsFrame, count: needs.count)
            guard let count = countFrames.max(by: { $0.height < $1.height }) else {
                XCTFail("INSTRUMENT_INVALID: actual nonempty needs count did not publish a native text frame")
                throw Invalid.layout
            }
            frames["native.needs.count"] = count
            print("OVERVIEW_ACTUAL_NEEDS_COUNT frame=\(count) count=\(needs.count)")
        }
        try receive(image, frames)
    }
    private func nativeCountFrames(host: NSView, screen: CGRect, scope: CGRect, count: Int) throws -> [CGRect] {
        var queue: [AnyObject] = [host], seen = Set<ObjectIdentifier>(), countFrames: [CGRect] = []
        while !queue.isEmpty && seen.count < 2048 {
            let node = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            if let a = node as? any NSAccessibilityProtocol {
                queue += (a.accessibilityChildren() ?? []).map { $0 as AnyObject }
                queue += (a.accessibilityChildrenInNavigationOrder() ?? []).map { $0 as AnyObject }
                let label = a.accessibilityLabel() ?? a.accessibilityTitle() ?? ""
                if a.accessibilityRole() == .staticText && label == "\(count)" {
                    let rect = a.accessibilityFrame()
                    let local = CGRect(x: rect.minX - screen.minX, y: screen.maxY - rect.maxY,
                                       width: rect.width, height: rect.height)
                    if local.width > 0 && local.height > 0 && scope.contains(CGPoint(x: local.midX, y: local.midY)) {
                        countFrames.append(local)
                    }
                }
            } else {
                // Actual SwiftUI.AccessibilityNode publishes its public
                // selectors without formal NSAccessibilityProtocol conformance.
                if let object = node as? NSObject {
                    let selector = NSSelectorFromString("accessibilityValue")
                    let value = object.responds(to: selector)
                        ? object.perform(selector)?.takeUnretainedValue() as? String : nil
                    if let role: NSAccessibility.Role = node.accessibilityRole?(), role == .staticText,
                       value == "\(count)", let rect: NSRect = node.accessibilityFrame?() {
                        let local = CGRect(x: rect.minX - screen.minX, y: screen.maxY - rect.maxY,
                                           width: rect.width, height: rect.height)
                        if local.width > 0 && local.height > 0 && scope.contains(CGPoint(x: local.midX, y: local.midY)) {
                            countFrames.append(local)
                        }
                    }
                }
                queue += (node.accessibilityChildren?() ?? []).map { $0 as AnyObject }
                queue += (node.accessibilityChildrenInNavigationOrder?() ?? []).map { $0 as AnyObject }
            }
        }
        guard queue.isEmpty else {
            XCTFail("INSTRUMENT_INVALID: owned native count AX tree exceeded2048 identities")
            throw Invalid.layout
        }
        return countFrames
    }
    func testStandaloneHomeCountBadgePublishesItsActualSmallTextFrame() async throws {
        _ = NSApplication.shared
        let suite = "OverviewNativeCountCalibration.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let oldPrefs = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = oldPrefs; defaults.removePersistentDomain(forName: suite) }
        let host = NSHostingView(rootView: AnyView(HomeCountBadge(count: 42, tone: .needsYou)
            .defaultAppStorage(defaults)
            .environment(\.accessibilityEnabled, true)
            .frame(width: 200, height: 80)
            .background(Color(nsColor: .windowBackgroundColor))))
        host.frame = NSRect(x: 0, y: 0, width: 200, height: 80)
        let window = OwnedWindow(contentRect: NSRect(x: -20000, y: -20000, width: 200, height: 80),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: .darkAqua)
        window.contentView = host; window.orderFront(nil)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        let screen = window.convertToScreen(host.convert(host.bounds, to: nil))
        let deadline = ContinuousClock.now.advanced(by: .seconds(3))
        var actualFrames: [CGRect] = []
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            actualFrames = try nativeCountFrames(host: host, screen: screen, scope: host.bounds, count: 42)
            if actualFrames.count == 1 { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        guard actualFrames.count == 1, let frame = actualFrames.first,
              frame.width > 0, frame.height > 0 else {
            XCTFail("INSTRUMENT_INVALID: actual standalone HomeCountBadge42 did not publish one owned text frame")
            throw Invalid.layout
        }
        let wrongCount = try nativeCountFrames(host: host, screen: screen, scope: host.bounds, count: 99)
        XCTAssertTrue(wrongCount.isEmpty, "The same native reader must discriminate exact42 from absent99")
        let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: frame))
        image.size = frame.size
        window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: frame, to: image) }
        guard image.pixelsWide > 0, image.pixelsHigh > 0 else {
            XCTFail("INSTRUMENT_INVALID: standalone count native raster has no pixels"); throw Invalid.layout
        }
        var low: CGFloat = 1, high: CGFloat = 0
        for y in 0..<image.pixelsHigh {
            for x in 0..<image.pixelsWide {
                let colour = try XCTUnwrap(image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
                let rgb = TranscriptContrast.rgb(colour)
                let brightness = (rgb.r + rgb.g + rgb.b) / 3
                low = min(low, brightness); high = max(high, brightness)
            }
        }
        guard high - low > 0.1 else {
            XCTFail("INSTRUMENT_INVALID: standalone native42 frame has no discriminating painted content")
            throw Invalid.layout
        }
        print("OVERVIEW_STANDALONE_NATIVE_COUNT count=42 frame=\(frame) pixels=\(image.pixelsWide)x\(image.pixelsHigh) spread=\(high-low) opposite99=\(wrongCount.count)")
        XCTAssertLessThan(frame.height, 24,
            "Shared HomeCountBadge is the actual small-text healthy opposite; Overview primary figure alone changes")
    }
    // 16a1206e6 (docs/project-dashboard.md) puts the vitals tiles right under the
    // header, then Needs you, Agents and Missions; the old order had the tiles third.
    func testActualVitalsThenNeedsThenAgentsThenMissionsAtNarrowAndWideWidths() async throws {
        let model = try OverviewPolishFixtures.model(.needsYou)
        XCTAssertEqual(model.tiles.count, 6)
        for width in [CGFloat(700), CGFloat(980)] {
            try await mount(model: model, width: width, name: "baseline-or-fixed-order-\(Int(width))") { _, f in
                XCTAssertLessThan(try XCTUnwrap(f["vitals"]).maxY, try XCTUnwrap(f["needs"]).minY + 1,
                                  "OVERVIEW_ORDER: the vitals tiles lead the page")
                XCTAssertLessThan(try XCTUnwrap(f["needs"]).maxY, try XCTUnwrap(f["agents"]).minY + 1,
                                  "OVERVIEW_PRIORITY_ORDER: owner actions precede agents")
                XCTAssertLessThan(try XCTUnwrap(f["agents"]).maxY, try XCTUnwrap(f["missions"]).minY + 1)
            }
        }
    }
    func testSuccessfulEmptyNeedsIsQuietAndUnavailableIsNotAnAllClear() async throws {
        let busy = try OverviewPolishFixtures.model(.needsYou)
        let healthy = try OverviewPolishFixtures.model(.healthy)
        let unknown = try OverviewPolishFixtures.model(.noData)
        guard case .ok(let rows) = healthy.needsYou else { return XCTFail("Healthy fixture did not deliver known empty needs") }
        XCTAssertTrue(rows.isEmpty)
        guard case .unavailable(let reason) = unknown.needsYou else { return XCTFail("No-data fixture must remain unavailable") }
        XCTAssertFalse(reason.isEmpty)
        XCTAssertTrue(unknown.tiles.allSatisfy(\.unknown))
        var full: CGFloat = 0, quiet: CGFloat = 0
        try await mount(model: busy, name: "needs-nonempty") { _, f in full = try XCTUnwrap(f["needs"]).height }
        try await mount(model: healthy, name: "needs-empty") { _, f in quiet = try XCTUnwrap(f["needs"]).height }
        XCTAssertLessThan(quiet, full)
        XCTAssertLessThan(quiet, 52, "Known empty needs is one quiet line, not an empty card")
    }
    private func receivedSurfaceSwatches(card: NSColor, elevated: NSColor) throws -> (NSColor, NSColor) {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: HStack(spacing: 0) {
            Color(nsColor: card).frame(width: 96, height: 64)
            Color(nsColor: elevated).frame(width: 96, height: 64)
        }.frame(width: 192, height: 64).preferredColorScheme(.dark))
        host.frame = NSRect(x: 0, y: 0, width: 192, height: 64)
        let window = OwnedWindow(contentRect: NSRect(x: -20000, y: -20000, width: 192, height: 64),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: .darkAqua); window.contentView = host; window.orderFront(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
        let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        image.size = host.bounds.size
        window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: image) }
        guard WindowSelfCapture.opaqueSampleFraction(image) >= 0.99 else {
            XCTFail("INSTRUMENT_INVALID: native surface calibration did not paint opaque swatches"); throw Invalid.layout
        }
        // Existing tested reader preserves the captured PNG's embedded profile.
        // NSBitmapImageRep.colorAt treats monitor-profile captures as Generic RGB.
        let data = try XCTUnwrap(image.representation(using: .png, properties: [:]))
        let raster = try ThemeCaptureRaster(data: data)
        let leftBytes = try raster.rgba8(x: image.pixelsWide / 4, y: image.pixelsHigh / 2)
        let rightBytes = try raster.rgba8(x: image.pixelsWide * 3 / 4, y: image.pixelsHigh / 2)
        let left = NSColor(srgbRed: CGFloat(leftBytes[0]) / 255, green: CGFloat(leftBytes[1]) / 255,
            blue: CGFloat(leftBytes[2]) / 255, alpha: CGFloat(leftBytes[3]) / 255)
        let right = NSColor(srgbRed: CGFloat(rightBytes[0]) / 255, green: CGFloat(rightBytes[1]) / 255,
            blue: CGFloat(rightBytes[2]) / 255, alpha: CGFloat(rightBytes[3]) / 255)
        if let raw = ProcessInfo.processInfo.environment["COMMANDEM_OVERVIEW_COMPONENT_DIR"] {
            let attrs = try FileManager.default.attributesOfItem(atPath: raw)
            guard attrs[.type] as? FileAttributeType == .typeDirectory,
                (attrs[.posixPermissions] as? NSNumber)?.intValue == 0o700,
                (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == getuid() else { throw Invalid.layout }
            try data.write(to: URL(fileURLWithPath: raw).appendingPathComponent("surface-calibration-card-left-elevated-right.png"), options: .withoutOverwriting)
        }
        return (left, right)
    }
    func testActualTileSurfaceUsesTheTranscriptCardGround() async throws {
        let model = try OverviewPolishFixtures.model(.needsYou)
        let base = "#101820", elevated = "#D060A0", ink = "#E8F1DA", accent = "#71C4E8"
        let syntax = SyntaxColors(comment: ink, string: ink, keyword: ink, number: ink,
            function: ink, type: ink, variable: ink, constant: ink)
        let theme = LoadedTheme(name: "Owned separated Overview surfaces", appearance: "dark",
            background: base, foreground: ink, accent: accent, editorBackground: base, editorForeground: ink,
            terminalBackground: base, terminalForeground: ink, ansi: Array(repeating: ink, count: 16),
            status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: base, surface: base, elevated: elevated, sidebar: base, inset: base), chrome: nil)
        let palette = TranscriptPalette(.init(dark: true, accent: .systemPurple, status: .standard, theme: theme))
        let expectedElevated = try XCTUnwrap(NSColor(hex: elevated))
        let (receivedCard, receivedElevated) = try receivedSurfaceSwatches(card: palette.cardBackground, elevated: expectedElevated)
        func distance(_ a: NSColor, _ b: NSColor) -> CGFloat {
            let x = TranscriptContrast.rgb(a), y = TranscriptContrast.rgb(b)
            return abs(x.r - y.r) + abs(x.g - y.g) + abs(x.b - y.b)
        }
        let separation = distance(receivedCard, receivedElevated)
        print("OVERVIEW_SURFACE_CALIBRATION card=\(TranscriptContrast.rgb(receivedCard)) elevated=\(TranscriptContrast.rgb(receivedElevated)) separation=\(separation)")
        guard separation > 0.5, distance(receivedCard, palette.cardBackground) < 0.08,
              distance(receivedElevated, expectedElevated) < 0.08 else {
            XCTFail("INSTRUMENT_INVALID: owned imported-surface reference swatches did not discriminate"); throw Invalid.layout
        }
        // Both actual legacy theme and proposed appearanceOverride consume this
        // SAME owned theme. Keep the original tolerance, rather than fitting it
        // after seeing the non-discriminating plain-palette baseline.
        try await mount(model: model, name: "tile-ground-separated-imported-before-or-after", theme: theme) { image, frames in
            let rect = try XCTUnwrap(frames["tile.checks"])
            let sx = CGFloat(image.pixelsWide) / 700
            let sy = CGFloat(image.pixelsHigh) / image.size.height
            let png = try XCTUnwrap(image.representation(using: .png, properties: [:]))
            let raster = try ThemeCaptureRaster(data: png)
            let bytes = try raster.rgba8(x: Int((rect.maxX - 18) * sx), y: Int((rect.minY + 16) * sy))
            let painted = NSColor(srgbRed: CGFloat(bytes[0]) / 255, green: CGFloat(bytes[1]) / 255,
                blue: CGFloat(bytes[2]) / 255, alpha: CGFloat(bytes[3]) / 255)
            let cardDistance = distance(painted, receivedCard), elevatedDistance = distance(painted, receivedElevated)
            print("OVERVIEW_CARD_GROUND actual=\(TranscriptContrast.rgb(painted)) cardDistance=\(cardDistance) legacyElevatedDistance=\(elevatedDistance)")
            XCTAssertLessThan(cardDistance, 0.08, "OVERVIEW_CARD_GROUND: actual tile uses the received shared card token, not the distinct legacy elevated ground")
        }
    }
    func testActualNonemptyNeedsCountHasPrimaryHierarchy() async throws {
        let model = try OverviewPolishFixtures.model(.needsYou)
        try await mount(model: model, name: "actual-needs-count", captureCount: true) { _, frames in
            let rect = try XCTUnwrap(frames["native.needs.count"])
            XCTAssertGreaterThanOrEqual(rect.height, 24,
                "OVERVIEW_COUNT_HIERARCHY: owner-facing count is a primary figure, not a small chip")
        }
    }
    func testLiveLevelAndAppearanceReachTheExistingEquatableContent() async throws {
        _ = NSApplication.shared
        let suite = "OverviewPolishLiveDelivery.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let oldPrefs = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = oldPrefs; defaults.removePersistentDomain(forName: suite) }
        defaults.set(ChatColourLevel.vivid.rawValue, forKey: TranscriptLookPrefs.colourKey)
        defaults.set(AccentChoice.purple.rawValue, forKey: ThemePrefs.accentKey)
        let model = try OverviewPolishFixtures.model(.healthy)
        var frames: [String: CGRect] = [:]
        // Root/model never reassigned: only the existing preferences and native
        // window appearance change below the same equatable content value.
        let host = NSHostingView(rootView: ProjectOverviewContent(model: model, width: 700).equatable()
            .defaultAppStorage(defaults).environment(\.overviewFrameReceiver, { frames = $0 })
            .fixedSize(horizontal: false, vertical: true)
            .frame(width: 700, height: 4096, alignment: .top)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 4096)
        let window = OwnedWindow(contentRect: NSRect(x: -20000, y: -20000, width: 700, height: 4096),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: .darkAqua); window.contentView = host; window.orderFront(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        func receives(_ level: ChatColourLevel, dark: Bool, accentName: String) async throws -> Bool {
            let deadline = ContinuousClock.now.advanced(by: .seconds(3))
            let palette = TranscriptPalette.current(dark: dark, accentName: accentName)
            let expected = TranscriptContrast.rgb(legible(palette.color(level.atLeast(.balanced) ? .heading : .ink), on: palette.cardBackground))
            var hadFrame = false
            while ContinuousClock.now < deadline {
                host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                if let header = frames["header"], header.width > 0 && header.height > 0 {
                    hadFrame = true
                    let rect = CGRect(x: header.minX, y: header.minY,
                                      width: min(75, header.width), height: header.height)
                    let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: rect))
                    image.size = rect.size
                    window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: rect, to: image) }
                    let png = try XCTUnwrap(image.representation(using: .png, properties: [:]))
                    let raster = try ThemeCaptureRaster(data: png)
                    var matching = 0
                    for y in 0..<image.pixelsHigh { for x in 0..<image.pixelsWide {
                        let bytes = try raster.rgba8(x: x, y: y)
                        let rgb = (r: CGFloat(bytes[0]) / 255, g: CGFloat(bytes[1]) / 255, b: CGFloat(bytes[2]) / 255)
                        if abs(rgb.r - expected.r) + abs(rgb.g - expected.g) + abs(rgb.b - expected.b) < 0.12 { matching += 1 }
                    } }
                    if matching > 3 {
                        print("OVERVIEW_LIVE_APPEARANCE level=\(level.rawValue) dark=\(dark) accent=\(accentName) matchingHeaderPixels=\(matching) rootReassigned=false")
                        return true
                    }
                }
                try await Task.sleep(for: .milliseconds(10))
            }
            guard hadFrame else { XCTFail("INSTRUMENT_INVALID: live header frame missing"); throw Invalid.layout }
            return false
        }
        let vivid = try await receives(.vivid, dark: true, accentName: AccentChoice.purple.rawValue)
        XCTAssertTrue(vivid, "OVERVIEW_APPEARANCE_DELIVERY: actual vivid heading must use the palette")
        let purple = TranscriptPalette.current(dark: true, accentName: AccentChoice.purple.rawValue)
        let orange = TranscriptPalette.current(dark: true, accentName: AccentChoice.orange.rawValue)
        let purpleInk = TranscriptContrast.rgb(legible(purple.color(.heading), on: purple.cardBackground))
        let orangeInk = TranscriptContrast.rgb(legible(orange.color(.heading), on: orange.cardBackground))
        XCTAssertGreaterThan(abs(purpleInk.r - orangeInk.r) + abs(purpleInk.g - orangeInk.g) + abs(purpleInk.b - orangeInk.b), 0.24,
            "INSTRUMENT_INVALID: private accent fixtures must be distinguishable after fitting")
        defaults.set(AccentChoice.orange.rawValue, forKey: ThemePrefs.accentKey)
        let accent = try await receives(.vivid, dark: true, accentName: AccentChoice.orange.rawValue)
        XCTAssertTrue(accent, "Actual leaf must receive a private selected-accent change through the same equatable content")
        defaults.set(ChatColourLevel.calm.rawValue, forKey: TranscriptLookPrefs.colourKey)
        let calm = try await receives(.calm, dark: true, accentName: AccentChoice.orange.rawValue)
        XCTAssertTrue(calm, "Actual leaf must receive a level change through equatable content")
        window.appearance = NSAppearance(named: .aqua)
        let light = try await receives(.calm, dark: false, accentName: AccentChoice.orange.rawValue)
        XCTAssertTrue(light, "Actual leaf must receive native appearance change without replacing its root/model")
    }
    func testOwnedTwentyFourCaseMatrix() async throws {
        let explicit = ProcessInfo.processInfo.environment["COMMANDEM_OVERVIEW_COMPONENT_DIR"]
        let output = explicit.map { URL(fileURLWithPath: $0, isDirectory: true) }
            ?? URL(fileURLWithPath: "/tmp", isDirectory: true).appendingPathComponent("overview-owned-matrix-" + UUID().uuidString, isDirectory: true)
        if explicit == nil {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
        }
        defer { if explicit == nil { try? FileManager.default.removeItem(at: output) } }
        var expected: [String] = []
        for state in OverviewPolishFixtures.State.allCases {
            let model = try OverviewPolishFixtures.model(state)
            for level in [ChatColourLevel.calm, .balanced, .vivid, .off] {
                for dark in [false, true] {
                    let name = "overview-\(state.rawValue)-\(level.rawValue)-\(dark ? "dark" : "light")"
                    expected += [name + ".png", name + ".json"]
                    try await mount(model: model, dark: dark, level: level, name: name, outputDirectory: output) { _, _ in }
                }
            }
        }
        let actual = try FileManager.default.contentsOfDirectory(atPath: output.path)
            .filter { $0.hasPrefix("overview-needs-you-") || $0.hasPrefix("overview-all-healthy-") || $0.hasPrefix("overview-no-data-") }
        XCTAssertEqual(actual.sorted(), expected.sorted(), "Owned matrix must execute and retain exactly24 PNG/JSON pairs before cleanup")
        XCTAssertEqual(expected.count, 48)
    }
}
#endif
