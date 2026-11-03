import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Source-only prepared instrument. A missing native/AX target, failed
/// reference render, or broken local control is INVALID, not badge absence.
@MainActor
final class NewsBadgeMountedTests: XCTestCase {
    private struct InvalidInstrument: Error, CustomStringConvertible {
        let description: String
    }

    // Instance-local only: alpha readback still uses the common capture path
    // when ordinary test callers do not request persistent evidence.
    private var ownedAlphaCaptureDirectory: URL?

    private struct Pixels {
        let red: Int
        let contrast: Double
        let bitmap: NSBitmapImageRep
        let whiteContrast: Double
        let blackContrast: Double
    }

    private final class Mount {
        let window: NSWindow
        let host: NSHostingView<AnyView>
        let requestedAppearance: NSAppearance.Name

        init(_ view: AnyView, width: CGFloat, height: CGFloat, appearance: NSAppearance.Name = .aqua) {
            _ = NSApplication.shared
            requestedAppearance = appearance
            host = NSHostingView(rootView: view)
            host.frame = NSRect(x: 0, y: 0, width: width, height: height)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                              styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.appearance = NSAppearance(named: appearance)
            window.contentView = host
            // Only this offscreen test window; no activation or global input.
            window.setIsVisible(true)
            settle()
        }

        func settle() {
            RunLoop.main.run(until: Date().addingTimeInterval(0.15))
            host.layoutSubtreeIfNeeded()
        }

        func close() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
        }
    }

    private func require(_ value: Bool, _ reason: String) throws {
        guard value else { throw InvalidInstrument(description: "INSTRUMENT: " + reason) }
    }

    private func views(_ root: NSView) -> [NSView] {
        [root] + root.subviews.flatMap(views)
    }

    // Product tab ordinals follow the enum used by the actual native picker.
    private func index(of tab: RoadmapTab) -> Int {
        RoadmapTab.allCases.firstIndex(of: tab)!
    }

    private func picker(_ mount: Mount) throws -> NSSegmentedControl {
        let tabs = RoadmapTab.allCases
        let candidates = views(mount.host).compactMap { $0 as? NSSegmentedControl }.filter { control in
            !control.isHiddenOrHasHiddenAncestor && control.segmentCount == tabs.count
                && tabs.enumerated().allSatisfy { index, tab in
                    tab == .news ? (control.label(forSegment: index)?.hasPrefix(tab.label) ?? false)
                        : control.label(forSegment: index) == tab.label
                }
        }
        try require(candidates.count == 1, "one actual visible Roadmap native Picker required")
        let control = candidates[0]
        let frame = mount.host.convert(control.bounds, from: control)
        try require(control.isEnabled && frame.width > 0 && frame.height > 0,
                    "native Picker must be enabled and have nonzero geometry")
        try require(frame.width <= 320.5 && mount.host.bounds.contains(frame),
                    "native Picker must remain inside its 320-point allocation")
        return control
    }

    private func newsRectangle(_ control: NSSegmentedControl, mount: Mount) throws -> NSRect {
        let label = control.label(forSegment: index(of: .news))
        var queue: [Any] = control.accessibilityChildren() ?? []
        var seen = Set<ObjectIdentifier>()
        var frames: [NSRect] = []
        var visited = 0
        while !queue.isEmpty && visited < 100 {
            let node = queue.removeFirst()
            guard let object = node as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted,
                  let accessible = object as? any NSAccessibilityProtocol else { continue }
            visited += 1
            if accessible.accessibilityLabel() == label {
                let screen = accessible.accessibilityFrame()
                let local = mount.host.convert(mount.window.convertFromScreen(screen), from: nil)
                if local.width > 0 && local.height > 0 { frames.append(local) }
            }
            queue.append(contentsOf: accessible.accessibilityChildren() ?? [])
        }
        try require(queue.isEmpty, "bounded native segment AX census did not close")
        try require(frames.count == 1, "one actual News AX segment rectangle required; no thirds fallback")
        let frame = frames[0]
        let controlFrame = mount.host.convert(control.bounds, from: control)
        try require(mount.host.bounds.contains(frame) && controlFrame.intersects(frame),
                    "News AX rectangle must be visible inside this owned host/native Picker")
        return frame
    }

    private func pixels(_ host: NSView, rectangle: NSRect, captureName: String? = nil) throws -> Pixels {
        guard let bitmap = host.bitmapImageRepForCachingDisplay(in: rectangle) else {
            throw InvalidInstrument(description: "INSTRUMENT: no process-local bitmap")
        }
        host.cacheDisplay(in: rectangle, to: bitmap)
        try require(bitmap.pixelsWide > 0 && bitmap.pixelsHigh > 0, "empty bitmap")
        var red = 0
        var darkest = 1.0, lightest = 0.0
        var blackDarkest = 1.0, blackLightest = 0.0
        for y in 0..<bitmap.pixelsHigh {
            for x in 0..<bitmap.pixelsWide {
                guard let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else {
                    throw InvalidInstrument(description: "INSTRUMENT: RGB conversion failed")
                }
                let r = Double(color.redComponent), g = Double(color.greenComponent)
                let b = Double(color.blueComponent)
                // Content liveness only, over both reference backgrounds.
                // Raw alpha/PNG and the red detector remain unchanged.
                let a = Double(color.alphaComponent)
                let whiteR = r * a + (1 - a)
                let whiteG = g * a + (1 - a)
                let whiteB = b * a + (1 - a)
                let luminance = (whiteR + whiteG + whiteB) / 3
                darkest = min(darkest, luminance)
                lightest = max(lightest, luminance)
                let blackLuminance = (r * a + g * a + b * a) / 3
                blackDarkest = min(blackDarkest, blackLuminance)
                blackLightest = max(blackLightest, blackLuminance)
                if color.alphaComponent > 0.8 && r > 0.65 && g < 0.45 && b < 0.45 && r > g + 0.25 {
                    red += 1
                }
            }
        }
        let whiteContrast = lightest - darkest
        let blackContrast = blackLightest - blackDarkest
        let result = Pixels(red: red, contrast: max(whiteContrast, blackContrast), bitmap: bitmap,
                            whiteContrast: whiteContrast, blackContrast: blackContrast)
        // Opposed observer controls retain the exact raw bitmap even when
        // blankness is refused; ordinary semantic captures keep their names.
        if let captureName { try captureIfRequested(result, name: captureName) }
        try require(result.contrast > 0.05, "uniform/blank target render cannot prove badge absence")
        return result
    }

    private func captureIfRequested(_ value: Pixels, name: String) throws {
        let configured = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_BADGE_CAPTURE_DIR"]
        guard let root = configured.map({ URL(fileURLWithPath: $0, isDirectory: true) })
            ?? ownedAlphaCaptureDirectory else { return }
        // Configured evidence remains persistent. The alpha method alone may
        // supply its own private temporary root, removed by its scoped defer.
        let attributes = try FileManager.default.attributesOfItem(atPath: root.path)
        try require(attributes[.type] as? FileAttributeType == .typeDirectory,
                    "capture directory must be an existing non-symlink directory")
        let permissions = (attributes[.posixPermissions] as? NSNumber)?.intValue ?? 0
        try require(permissions & 0o077 == 0, "capture directory must be private")
        guard let png = value.bitmap.representation(using: .png, properties: [:]) else {
            throw InvalidInstrument(description: "INSTRUMENT: PNG conversion failed")
        }
        let path = root.appendingPathComponent(name + ".png")
        try png.write(to: path, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }

    private var fixtureThemes: [(name: String, appearance: NSAppearance.Name, scheme: ColorScheme)] {
        [("light", .aqua, .light), ("dark", .darkAqua, .dark)]
    }

    private func record(_ marker: String, _ value: [String: Any]) throws {
        print(marker + " " + String(decoding:
            try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self))
    }

    private func appearanceFacts(_ mount: Mount, control: NSView? = nil) -> [String: Any] {
        ["requested": mount.requestedAppearance.rawValue,
         "window": mount.window.effectiveAppearance.name.rawValue,
         "host": mount.host.effectiveAppearance.name.rawValue,
         "control": control?.effectiveAppearance.name.rawValue ?? "not-applicable"]
    }

    private func requireAppearance(_ mount: Mount, control: NSView? = nil) throws {
        let choices: [NSAppearance.Name] = [.aqua, .darkAqua]
        try require(mount.window.effectiveAppearance.bestMatch(from: choices) == mount.requestedAppearance
                    && mount.host.effectiveAppearance.bestMatch(from: choices) == mount.requestedAppearance,
                    "requested window/host appearance was not delivered")
        if let control {
            try require(control.effectiveAppearance.bestMatch(from: choices) == mount.requestedAppearance,
                        "requested native control appearance was not delivered")
        }
    }

    private func referenceControls() throws {
        for theme in fixtureThemes {
            for count in [0, 3] {
                let mount = Mount(AnyView(NotificationBadgeIcon(count: count, active: false)
                    .padding(20).background(theme.name == "dark" ? Color.black : Color.white)
                    .environment(\.colorScheme, theme.scheme)), width: 80, height: 72, appearance: theme.appearance)
                defer { mount.close() }
                try requireAppearance(mount)
                let sample = try pixels(mount.host, rectangle: mount.host.bounds)
                try require(count == 0 ? sample.red == 0 : sample.red > 8,
                            "actual NotificationBadgeIcon opposed render control failed")
                let name = "reference-\(theme.name)-count-\(count)"
                try captureIfRequested(sample, name: name)
                try record("NEWS_BADGE_REFERENCE", ["theme": theme.name, "count": count,
                    "redPixels": sample.red, "livenessContrast": sample.contrast,
                    "appearance": appearanceFacts(mount), "canvas": theme.name == "dark" ? "black" : "white"])
            }
        }
    }

    private struct BadgeAX {
        let label: String?
        let value: String?
        let frame: NSRect
    }

    private struct NewsAX {
        let label: String
        let value: Int?
        let role: String
        let badges: [BadgeAX]
    }

    private func newsAccessibility(_ control: NSSegmentedControl, mount: Mount) throws -> NewsAX {
        var queue: [Any] = control.accessibilityChildren() ?? []
        var seen = Set<ObjectIdentifier>(), normal: [(String, Int?, String)] = []
        var badges: [BadgeAX] = []
        var visited = 0
        while !queue.isEmpty && visited < 100 {
            let node = queue.removeFirst()
            guard let object = node as? NSObject, seen.insert(ObjectIdentifier(object)).inserted,
                  let ax = object as? any NSAccessibilityProtocol else { continue }
            visited += 1
            let role = ax.accessibilityRole()?.rawValue ?? ""
            if role == NSAccessibility.Role.radioButton.rawValue,
               ax.accessibilityLabel() == control.label(forSegment: index(of: .news)) {
                normal.append((ax.accessibilityLabel() ?? "", (ax.accessibilityValue() as? NSNumber)?.intValue, role))
            }
            if role == NSAccessibility.Role.staticText.rawValue {
                let frame = mount.host.convert(mount.window.convertFromScreen(ax.accessibilityFrame()), from: nil)
                badges.append(BadgeAX(label: ax.accessibilityLabel(), value: ax.accessibilityValue() as? String, frame: frame))
            }
            queue.append(contentsOf: ax.accessibilityChildren() ?? [])
        }
        try require(queue.isEmpty && normal.count == 1, "bounded normal News AX radio child required")
        return NewsAX(label: normal[0].0, value: normal[0].1, role: normal[0].2, badges: badges)
    }

    private func localSelectionChecks(_ mount: Mount, defaults: UserDefaults, project: String) throws {
        var control = try picker(mount)
        control.selectedSegment = index(of: .campaigns)
        try require(control.sendAction(control.action, to: control.target), "native selection target/action refused")
        mount.settle()
        control = try picker(mount)
        try require(control.selectedSegment == index(of: .campaigns), "Campaigns native selection did not persist")
        let stored = defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
        try require(RoadmapTabPrefs.parse(stored)[project] == .campaigns,
                    "native action did not write the existing saved-choice map")
        // Explicit native target/action compatibility. The offscreen synthetic
        // key probe did not establish keyboard handling; physical keys remain UNVERIFIED.
        control.selectedSegment = index(of: .news)
        try require(control.sendAction(control.action, to: control.target), "native News target/action refused")
        mount.settle()
        let selected = try picker(mount)
        try require(selected.selectedSegment == index(of: .news), "native News action did not persist selection")
        let after = defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
        try require(RoadmapTabPrefs.parse(after)[project] == .news,
                    "native News action did not use the existing saved-choice path")
        try require(ProjectNewsLastRead.get(project) != nil,
                    "intentional News selection did not preserve the existing mark-viewed path")
        let ax = try newsAccessibility(selected, mount: mount)
        try require(ax.label == "News" && ax.value == 1 && ax.badges.isEmpty,
                    "zero-count native News AX selection must remain intact")
    }

    func testActualNewsPickerHasSeparateUnreadBadge() throws {
        try referenceControls()
        var observed: [(count: Int, width: Int, theme: String, label: String,
                        pixels: Pixels, segment: NSRect, ax: NewsAX, selected: Int)] = []
        for width in [320, 560] {
            for theme in fixtureThemes {
                for count in [0, 3, 120] {
                    let suite = "news-badge-mounted-" + UUID().uuidString
                    guard let defaults = UserDefaults(suiteName: suite) else {
                        throw InvalidInstrument(description: "INSTRUMENT: isolated defaults unavailable")
                    }
                    let previous = TestPrefsOverride.active
                    TestPrefsOverride.active = defaults
                    ProjectNewsLastRead.resetForTesting()
                    let project = "synthetic-news-badge-" + UUID().uuidString
                    defaults.set("list", forKey: "commandem.roadmapPhaseView")
                    defaults.set("missions", forKey: RoadmapTabPrefs.defaultTabKey)
                    let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                               synchronizeManifestPreferences: false)
                    model.commandemPath = nil
                    let preview = RoadmapPreview(missions: [], passed: 0, total: 0, failing: [])
                    let mount = Mount(AnyView(RoadmapView(project: project, model: model, preview: preview,
                                                        previewTab: .missions, previewNewsUnreadCount: count)
                        .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)
                        .environment(\.colorScheme, theme.scheme)), width: CGFloat(width), height: 700,
                                      appearance: theme.appearance)
                    defer {
                        mount.close()
                        ProjectNewsLastRead.resetForTesting()
                        XCTAssertNil(ProjectNewsLastRead.pendingForTesting(project))
                        TestPrefsOverride.active = previous
                        defaults.removePersistentDomain(forName: suite)
                    }
                    let control = try picker(mount)
                    try requireAppearance(mount, control: control)
                    let label = control.label(forSegment: index(of: .news)) ?? ""
                    try require(label == "News" || label == "News \(count)", "unexpected actual News native label")
                    try require(control.selectedSegment == index(of: .missions), "synthetic fixture must start on Missions")
                    try require(ProjectNewsLastRead.get(project) == nil, "render alone marked News viewed")
                    let segment = try newsRectangle(control, mount: mount)
                    let ax = try newsAccessibility(control, mount: mount)
                    let region = segment.insetBy(dx: -6, dy: -8).intersection(mount.host.bounds)
                    let sample = try pixels(mount.host, rectangle: region)
                    if count == 0 {
                        try require(label == "News" && sample.red == 0 && ax.badges.isEmpty && ax.value == 0,
                                    "zero-count healthy control has a badge or lost native AX selection")
                        try localSelectionChecks(mount, defaults: defaults, project: project)
                    }
                    let name = "news-w\(width)-\(theme.name)-count-\(count)"
                    try captureIfRequested(sample, name: name)
                    let badgeFacts: [[String: Any]] = ax.badges.map {
                        ["label": $0.label as Any? ?? NSNull(), "value": $0.value as Any? ?? NSNull(),
                         "frame": NSStringFromRect($0.frame)]
                    }
                    try record("NEWS_BADGE_TARGET", ["width": width, "theme": theme.name, "count": count,
                        "nativeLabel": label, "normalNewsAXLabel": ax.label, "normalNewsAXValue": ax.value as Any? ?? NSNull(),
                        "normalNewsAXRole": ax.role, "badgeAX": badgeFacts, "segment": NSStringFromRect(segment),
                        "crop": NSStringFromRect(region), "redPixels": sample.red, "livenessContrast": sample.contrast,
                        "whiteContrast": sample.whiteContrast, "blackContrast": sample.blackContrast,
                        "appearance": appearanceFacts(mount, control: control), "nativeActionsChecked": count == 0,
                        "expectedGlyphForRootImageReview": count > 0 ? NotificationBadgeIcon.label(for: count) : "none",
                        "physicalKeys": "UNVERIFIED"])
                    observed.append((count, width, theme.name, label, sample, segment, ax, control.selectedSegment))
                }
            }
        }
        for value in observed where value.count > 0 {
            // Eight intended baseline visual REDs, only after every observer,
            // target matrix and zero-count native action control has completed.
            XCTAssertGreaterThan(value.pixels.red, 8,
                "News \(value.count) must have a separate red unread badge; plain inline count text is not a badge (w\(value.width), \(value.theme))")
            if value.pixels.red > 8 {
                XCTAssertEqual(value.label, "News", "The badge replaces the inline numeric suffix")
                XCTAssertEqual(value.ax.label, "News")
                XCTAssertEqual(value.ax.value, value.selected == index(of: .news) ? 1 : 0, "Native radio selected value stays numeric")
                XCTAssertEqual(value.ax.badges.count, 1, "Exactly one native staticText badge is exposed")
                if value.ax.badges.count == 1 {
                    let badge = value.ax.badges[0]
                    XCTAssertNil(badge.label, "Badge value must not collide with the normal News label")
                    XCTAssertEqual(badge.value, "News, \(value.count) new", "AX announces the full unread count")
                    XCTAssertTrue(badge.frame.width > 0 && badge.frame.height > 0
                        && value.segment.insetBy(dx: -0.5, dy: -0.5).contains(badge.frame),
                        "Native badge AX paint frame must fit the actual News segment")
                }
            }
        }
        // Root reviews the actual images for 3/99+, bounds and light/dark
        // legibility. Observer liveness is not a WCAG or keyboard claim.
    }

    func testAlphaAwareObserverRejectsTransparentBlankAndAcceptsInk() throws {
        let directory: String
        let ownedRoot: URL?
        if let configured = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_BADGE_CAPTURE_DIR"] {
            directory = configured
            ownedRoot = nil
        } else {
            let root = FileManager.default.temporaryDirectory.appendingPathComponent(
                "commandem-news-alpha-" + UUID().uuidString, isDirectory: true)
            try require(!FileManager.default.fileExists(atPath: root.path), "owned alpha temporary path already exists")
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            ownedRoot = root
            ownedAlphaCaptureDirectory = root
            directory = root.path
        }
        defer {
            ownedAlphaCaptureDirectory = nil
            if let root = ownedRoot {
                do {
                    try FileManager.default.removeItem(at: root)
                    XCTAssertFalse(FileManager.default.fileExists(atPath: root.path), "Owned alpha temporary capture remains")
                    print("NEWS_ALPHA_OWNED_CAPTURE_CLEANUP removed=true")
                } catch {
                    XCTFail("Owned alpha temporary capture cleanup failed: \(error)")
                }
            }
        }
        func record(_ value: [String: Any]) throws {
            print("NEWS_ALPHA_OBSERVER " + String(decoding:
                try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self))
        }
        func ranges(_ bitmap: NSBitmapImageRep) throws -> (alphaMin: Double, alphaMax: Double, rawContrast: Double, whiteContrast: Double, blackContrast: Double) {
            var alphaMin = 1.0, alphaMax = 0.0, low = 1.0, high = 0.0
            var whiteLow = 1.0, whiteHigh = 0.0, blackLow = 1.0, blackHigh = 0.0
            for y in 0..<bitmap.pixelsHigh {
                for x in 0..<bitmap.pixelsWide {
                    guard let c = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else {
                        throw InvalidInstrument(description: "INSTRUMENT: alpha-control RGB read failed")
                    }
                    alphaMin = min(alphaMin, Double(c.alphaComponent))
                    alphaMax = max(alphaMax, Double(c.alphaComponent))
                    let rgb = Double(c.redComponent + c.greenComponent + c.blueComponent) / 3
                    low = min(low, rgb); high = max(high, rgb)
                    let a = Double(c.alphaComponent)
                    let white = rgb * a + (1 - a), black = rgb * a
                    whiteLow = min(whiteLow, white); whiteHigh = max(whiteHigh, white)
                    blackLow = min(blackLow, black); blackHigh = max(blackHigh, black)
                }
            }
            return (alphaMin, alphaMax, high - low, whiteHigh - whiteLow, blackHigh - blackLow)
        }
        final class AlphaPatch: NSView {
            var ink = false
            var whiteInk = false
            override var isOpaque: Bool { false }
            override func draw(_ dirtyRect: NSRect) {
                NSGraphicsContext.current?.cgContext.clear(bounds)
                if ink {
                    (whiteInk ? NSColor.white : NSColor.black).withAlphaComponent(0.65).setFill()
                    NSBezierPath(rect: bounds.insetBy(dx: 12, dy: 10)).fill()
                }
            }
        }
        func nativeSample(ink: Bool, whiteInk: Bool = false) -> (NSWindow, AlphaPatch) {
            _ = NSApplication.shared
            let view = AlphaPatch(frame: NSRect(x: 0, y: 0, width: 80, height: 64))
            view.ink = ink
            view.whiteInk = whiteInk
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 80, height: 64),
                                  styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = view
            window.setIsVisible(true)
            RunLoop.main.run(until: Date().addingTimeInterval(0.15))
            view.layoutSubtreeIfNeeded()
            return (window, view)
        }
        let (blankWindow, blankView) = nativeSample(ink: false)
        defer { blankWindow.orderOut(nil); blankWindow.contentView = nil }
        var blankRefused = false
        do {
            _ = try pixels(blankView, rectangle: blankView.bounds, captureName: "alpha-transparent-blank")
        } catch let error as InvalidInstrument {
            try require(error.description == "INSTRUMENT: uniform/blank target render cannot prove badge absence",
                        "blank control failed for a different instrument reason")
            blankRefused = true
        }
        try require(blankRefused, "transparent blank was accepted as visible content")
        // Read the PNG written by the common measure/capture path before its
        // expected refusal, rather than introducing a second blank renderer.
        let blankURL = URL(fileURLWithPath: directory).appendingPathComponent("alpha-transparent-blank.png")
        let blankBitmap = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: blankURL)))
        let blankRanges = try ranges(blankBitmap)
        try require(blankRanges.alphaMax == 0, "blank control did not capture transparent pixels")
        try record(["kind": "transparent-blank", "refused": blankRefused,
                    "rawAlphaMax": blankRanges.alphaMax, "rawContrast": blankRanges.rawContrast])

        let (inkWindow, inkView) = nativeSample(ink: true)
        defer { inkWindow.orderOut(nil); inkWindow.contentView = nil }
        let ink = try pixels(inkView, rectangle: inkView.bounds, captureName: "alpha-black-ink")
        let inkRanges = try ranges(ink.bitmap)
        try require(inkRanges.alphaMin == 0 && inkRanges.alphaMax > 0.5 && inkRanges.alphaMax < 0.8
                    && inkRanges.rawContrast < 0.000001 && ink.red == 0 && ink.contrast > 0.5,
                    "black varying-alpha control did not discriminate old RGB-only contrast")
        try record(["kind": "black-alpha-ink", "accepted": true, "rawAlphaMin": inkRanges.alphaMin,
                    "rawAlphaMax": inkRanges.alphaMax, "rawContrast": inkRanges.rawContrast,
                    "whiteContrast": ink.contrast, "redPixels": ink.red])

        let (whiteWindow, whiteView) = nativeSample(ink: true, whiteInk: true)
        defer { whiteWindow.orderOut(nil); whiteWindow.contentView = nil }
        let whiteInk = try pixels(whiteView, rectangle: whiteView.bounds, captureName: "alpha-white-ink")
        let whiteURL = URL(fileURLWithPath: directory).appendingPathComponent("alpha-white-ink.png")
        let whiteBitmap = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: whiteURL)))
        let whiteRanges = try ranges(whiteBitmap)
        try require(whiteRanges.alphaMin == 0 && whiteRanges.alphaMax > 0.5 && whiteRanges.alphaMax < 0.8
                    && whiteRanges.whiteContrast < 0.000001 && whiteRanges.blackContrast > 0.5
                    && whiteInk.red == 0 && whiteInk.contrast > 0.5
                    && abs(whiteInk.whiteContrast - whiteRanges.whiteContrast) < 0.000001
                    && abs(whiteInk.blackContrast - whiteRanges.blackContrast) < 0.000001,
                    "actual white varying-alpha control did not discriminate the complementary background")
        try record(["kind": "white-alpha-ink", "accepted": true, "rawReadback": true,
                    "rawAlphaMin": whiteRanges.alphaMin, "rawAlphaMax": whiteRanges.alphaMax,
                    "whiteContrast": whiteRanges.whiteContrast, "blackContrast": whiteRanges.blackContrast,
                    "redPixels": whiteInk.red])

        let badge = Mount(AnyView(NotificationBadgeIcon(count: 3, active: false)
            .padding(20).background(Color.white)), width: 80, height: 72)
        defer { badge.close() }
        let red = try pixels(badge.host, rectangle: badge.host.bounds, captureName: "alpha-red-badge")
        let redRanges = try ranges(red.bitmap)
        try require(red.red > 8 && red.contrast > 0.05 && redRanges.alphaMin > 0.99,
                    "opaque red badge positive changed under the alpha-aware observer")
        try record(["kind": "opaque-red-badge", "accepted": true, "redPixels": red.red,
                    "whiteContrast": red.contrast, "rawAlphaMin": redRanges.alphaMin])
        print("NEWS_ALPHA_OBSERVER_CLOSED controls=4")
    }
}
