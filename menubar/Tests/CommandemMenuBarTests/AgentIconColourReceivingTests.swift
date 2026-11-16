import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual native identity ink/cache receivers. Private preconfigured prefs,
/// authored opaque grounds and existing image APIs; no probe or provider.
@MainActor
final class AgentIconColourReceivingTests: XCTestCase {
    private enum Invalid: Error { case nativeHost, opaqueGround, glyph }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
    }
    private func views(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap(views) }
    private func theme(dark: Bool) -> LoadedTheme {
        let ground = dark ? "#242832" : "#f7f5ef", foreground = dark ? "#eeeeee" : "#222222"
        let syntax = SyntaxColors(comment: foreground, string: foreground, keyword: foreground,
            number: foreground, function: foreground, type: foreground, variable: foreground, constant: foreground)
        return LoadedTheme(name: "Agent ink fixture", appearance: dark ? "dark" : "light",
            background: ground, foreground: foreground, accent: dark ? "#80b9ed" : "#245b98",
            editorBackground: ground, editorForeground: foreground,
            terminalBackground: ground, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: ground, surface: ground, elevated: ground, sidebar: ground, inset: ground), chrome: nil)
    }
    private func withHost<R>(dark: Bool, level: ChatColourLevel, items: [ChatTabStrip.Item], width: CGFloat = 2000,
                            _ body: (NSView, ChatTabBarContainerView, ChatTabBarView, NSColor, NSColor) throws -> R) throws -> R {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let authored = theme(dark: dark)
        ThemeStore.verificationOverride = authored
        let defaults = TestPrefsOverride.defaults
        defaults.set(dark ? "dark" : "light", forKey: ThemePrefs.modeKey)
        defaults.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
        guard defaults.string(forKey: TranscriptLookPrefs.colourKey) == level.rawValue,
              ThemeStore.current == authored else {
            XCTFail("INSTRUMENT_INVALID: private preconfigured colour/theme inputs were not installed")
            throw Invalid.nativeHost
        }
        let background = try XCTUnwrap(NSColor(hex: authored.background)), accent = try XCTUnwrap(NSColor(hex: authored.accent))
        let host = NSHostingView(rootView: ChatTabBarHost(items: items, selected: 0,
            paneKey: "agent-ink-owned-fixture", onSelect: { _ in }, onClose: { _ in }, onAdd: {},
            closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            .defaultAppStorage(defaults).frame(width: width, height: 72)
            .background(Color(nsColor: background)))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 72)
        let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000)); window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let deadline = ContinuousClock.now.advanced(by: .seconds(3))
        var received: (ChatTabBarContainerView, ChatTabBarView, NSColor)?
        repeat {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            let descendants = views(host)
            if let container = descendants.compactMap({ $0 as? ChatTabBarContainerView }).first,
               let bar = descendants.compactMap({ $0 as? ChatTabBarView }).first,
               items.allSatisfy({ bar.chipView(for: $0.id) != nil }),
               let track = bar.subviews.compactMap({ $0 as? ToolbarGlassTrackView }).first, !track.isHidden,
               let value = track.layer?.backgroundColor, value.alpha >= 0.999, let ground = NSColor(cgColor: value) {
                var matches = false
                window.effectiveAppearance.performAsCurrentDrawingAppearance { matches = self.distance(ground, background) < 0.025 }
                if matches { received = (container, bar, ground); break }
            }
            RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.01))
        } while ContinuousClock.now < deadline
        guard let (container, bar, ground) = received else {
            XCTFail("INSTRUMENT_INVALID: actual native bar/items/opaque authored glass ground did not mount")
            throw Invalid.nativeHost
        }
        var result: Result<R, Error>!
        window.effectiveAppearance.performAsCurrentDrawingAppearance {
            result = Result { try body(host, container, bar, ground, accent) }
        }
        return try result.get()
    }
    private func identityView(_ chip: ChatTabChipView) throws -> NSImageView {
        let identity = try XCTUnwrap(chip.identityImageForTesting)
        return try XCTUnwrap(chip.subviews.compactMap { $0 as? NSImageView }.first { $0.image === identity },
            "INSTRUMENT_INVALID: existing actual identity view must own the observed cache image")
    }
    private func distance(_ a: NSColor, _ b: NSColor) -> CGFloat {
        let x = TranscriptContrast.rgb(a), y = TranscriptContrast.rgb(b)
        return abs(x.r - y.r) + abs(x.g - y.g) + abs(x.b - y.b)
    }
    private func backdrop(selected: Bool, ground: NSColor, accent: NSColor) -> NSColor {
        let fill = ToolbarChromeChip.fill(selected: selected, style: .glass, accent: accent)
        return TranscriptContrast.blend(fill, over: ground, alpha: fill.alphaComponent)
    }
    private func painted(_ tint: NSColor, on ground: NSColor) -> NSColor {
        TranscriptContrast.blend(tint, over: ground, alpha: tint.alphaComponent)
    }
    private var providers: [ChatTabStrip.Item] {
        AgentIconKind.allCases.enumerated().map { index, kind in
            .init(id: index, title: kind.displayName, agent: kind == .acp ? "acp:fixture" : kind.rawValue,
                  busy: false, modelLabel: kind == .local ? "qwen3:8b" : nil)
        }
    }

    func testBalancedAndVividTintActualNativeMarksAtThreeToOne() throws {
        for dark in [false, true] { for level in [ChatColourLevel.balanced, .vivid] {
            try withHost(dark: dark, level: level, items: providers) { _, _, bar, ground, accent in
                let palette = TranscriptPalette.current(dark: dark)
                for item in self.providers {
                    let chip = try XCTUnwrap(bar.chipView(for: item.id))
                    let bg = self.backdrop(selected: item.id == 0, ground: ground, accent: accent)
                    if AgentIconKind.resolve(item.agent) == .gemini {
                        try self.assertNativeGradient(chip, background: bg, dark: dark, level: level, accent: accent, selected: item.id == 0)
                        continue
                    }
                    let tint = try XCTUnwrap(try self.identityView(chip).contentTintColor)
                    let actual = self.painted(tint, on: bg)
                    let expected = legible(palette.color(palette.agent(named: AgentIconKind.resolve(item.agent).rawValue)), on: bg, min: 3)
                    XCTAssertLessThan(self.distance(actual, expected), 0.025,
                        "Actual native identity must receive agent palette ink: agent=\(item.agent) level=\(level) dark=\(dark)")
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(actual, bg), 3,
                        "Contrast is measured on the actual opaque native track plus selected/unselected chip fill")
                }
            }
        } }
    }

    // Hue-family assay after the existing lightness fitter, never raw RGB
    // equality. Fully opaque pixels also retain the original >=3 contrast gate.
    private func gradientPixels(_ image: NSImage) throws -> [NSColor] {
        let bitmap = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(image.tiffRepresentation)))
        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0,
              bitmap.pixelsWide <= 128, bitmap.pixelsHigh <= 128 else { throw Invalid.glyph }
        return try ProviderRasterReceivingPixels.colors(bitmap, alpha: 0.995)
    }
    private func hue(_ color: NSColor) -> CGFloat? {
        let c = TranscriptContrast.rgb(color), top = max(c.r, max(c.g, c.b)), low = min(c.r, min(c.g, c.b))
        let delta = top - low
        guard delta > 0.08 else { return nil }
        let sector: CGFloat
        if top == c.r { sector = (c.g - c.b) / delta }
        else if top == c.g { sector = (c.b - c.r) / delta + 2 }
        else { sector = (c.r - c.g) / delta + 4 }
        let value = sector * 60
        return value < 0 ? value + 360 : value
    }
    private func containsFourHueFamilies(_ pixels: [NSColor], references: [NSColor]) -> Bool {
        let hues = pixels.compactMap(hue)
        return references.allSatisfy { color in
            guard let target = hue(color) else { return false }
            return hues.contains { actual in let d = abs(actual - target); return min(d, 360 - d) <= 12 }
        }
    }
    private func referenceGradient(_ colors: [NSColor]) -> NSImage {
        NSImage(size: NSSize(width: 32, height: 16), flipped: false) { rect in
            NSGradient(colors: colors)?.draw(in: rect, angle: 0)
            return true
        }
    }
    private func assertNativeGradient(_ chip: ChatTabChipView, background: NSColor, dark: Bool,
                                      level: ChatColourLevel, accent: NSColor, selected: Bool) throws {
        let identity = try identityView(chip), image = try XCTUnwrap(identity.image)
        let stops = try ["4285F4", "EA4335", "FBBC04", "34A853"].map { try XCTUnwrap(NSColor(hex: $0)) }
            .map { legible($0, on: background, min: 3) }
        let known = try gradientPixels(referenceGradient(stops))
        let solid = try gradientPixels(referenceGradient([stops[0], stops[0]]))
        guard containsFourHueFamilies(known, references: stops), !containsFourHueFamilies(solid, references: stops) else {
            XCTFail("INSTRUMENT_INVALID: independent four-stop and solid controls must discriminate")
            throw Invalid.glyph
        }
        XCTAssertNil(identity.contentTintColor, "A template tint would flatten the prepared gradient")
        XCTAssertFalse(image.isTemplate)
        let pixels = try gradientPixels(image)
        XCTAssertGreaterThan(pixels.count, 4, "Actual cached glyph must deliver opaque ink")
        XCTAssertTrue(containsFourHueFamilies(pixels, references: stops), "Actual native cached glyph must deliver all four fitted hue families")
        // The minimum is equivalent to requiring every admitted opaque pixel
        // to reach3, while one failure retains the actual cause instead of
        // thousands of duplicate per-pixel assertion lines.
        let measured = pixels.map { (color: $0, ratio: TranscriptContrast.ratio($0, background)) }
        let worst = try XCTUnwrap(measured.min { $0.ratio < $1.ratio })
        let nonFinite = measured.filter { !$0.ratio.isFinite }.count
        let bad = measured.filter { !$0.ratio.isFinite || $0.ratio < 3 }.count
        func rgba(_ color: NSColor) -> [CGFloat] {
            let value = TranscriptContrast.rgb(color)
            return [value.r, value.g, value.b, color.alphaComponent]
        }
        let repSpace = (image.representations.first as? NSBitmapImageRep)?.colorSpaceName.rawValue ?? "not-bitmap"
        print("NATIVE_GRADIENT_CONTRAST dark=\(dark) level=\(level.rawValue) selected=\(selected) opaque=\(pixels.count) bad=\(bad) nonfinite=\(nonFinite) min=\(worst.ratio) ground=\(rgba(background)) worst=\(rgba(worst.color)) fittedStops=\(stops.map(rgba)) repSpace=\(repSpace)")
        XCTAssertEqual(nonFinite, 0, "Every admitted opaque pixel must have a finite contrast")
        XCTAssertGreaterThanOrEqual(worst.ratio, 3,
            "Every admitted opaque gradient pixel must reach3; bad=\(bad)/\(pixels.count)")
        let table = AgentIconColours.resolve(level: level, style: .glass, dark: dark, accent: accent)
        XCTAssertTrue(image === table.gradientImage(for: .gemini, selected: selected),
                      "Actual native image must belong to the bounded shared table")
    }

    func testGeminiSelectionAndOffReuseCachedImagesAndMountedChip() throws {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Claude", agent: "claude", busy: false),
            .init(id: 1, title: "Gemini", agent: "gemini", busy: false),
        ]
        try withHost(dark: false, level: .balanced, items: items) { host, _, bar, ground, accent in
            let chip = try XCTUnwrap(bar.chipView(for: 1)), identity = try self.identityView(chip)
            let original = try XCTUnwrap(identity.image)
            let count = AgentIconImages.gradientCreationCountForTesting
            for (level, selected) in [(ChatColourLevel.balanced, 1), (.off, 0), (.balanced, 0), (.balanced, 1), (.balanced, 0)] {
                self.applyColours(bar, items: items, selected: selected, level: level, accent: accent, dark: false)
                host.layoutSubtreeIfNeeded()
                XCTAssertTrue(bar.chipView(for: 1) === chip)
                XCTAssertTrue(try self.identityView(chip) === identity)
                let table = AgentIconColours.resolve(level: level, style: .glass, dark: false, accent: accent)
                if level == .off {
                    XCTAssertTrue(identity.image === AgentIconImages.image(for: .gemini))
                    XCTAssertNotNil(identity.contentTintColor)
                } else {
                    XCTAssertTrue(identity.image === table.gradientImage(for: .gemini, selected: selected == 1))
                    XCTAssertNil(identity.contentTintColor)
                    try self.assertNativeGradient(chip,
                        background: self.backdrop(selected: selected == 1, ground: ground, accent: accent),
                        dark: false, level: level, accent: accent, selected: selected == 1)
                    if selected == 0 { XCTAssertTrue(identity.image === original) }
                }
            }
            XCTAssertEqual(AgentIconImages.gradientCreationCountForTesting, count,
                           "Selection/Off changes reuse the warmed two-image table")
        }
    }

    func testOffAndOtherCalmMarksStayNeutralWhileGeminiKeepsItsCachedGradient() throws {
        for dark in [false, true] { for level in [ChatColourLevel.calm, .off] {
            try withHost(dark: dark, level: level, items: providers) { _, _, bar, ground, accent in
                for item in self.providers {
                    let chip = try XCTUnwrap(bar.chipView(for: item.id))
                    let bg = self.backdrop(selected: item.id == 0, ground: ground, accent: accent)
                    if level == .calm && item.agent == "gemini" {
                        XCTAssertNil(try self.identityView(chip).contentTintColor)
                        try self.assertNativeGradient(chip, background: bg, dark: dark,
                            level: level, accent: accent, selected: item.id == 0)
                        continue
                    }
                    let tint = try XCTUnwrap(try self.identityView(chip).contentTintColor)
                    let neutral = self.painted(NSColor.secondaryLabelColor, on: bg)
                    let expected = legible(neutral, on: bg, min: 3)
                    XCTAssertLessThan(self.distance(self.painted(tint, on: bg), expected), 0.025)
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(self.painted(tint, on: bg), bg), 3)
                }
            }
        } }
    }

    func testConfiguredLocalReusesCPUWhileMissingModelHasHollowTemplate() throws {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "qwen3:8b", agent: "local", busy: false, modelLabel: "qwen3:8b"),
            .init(id: 1, title: "deepseek-r1:14b", agent: "local", busy: false, modelLabel: "deepseek-r1:14b"),
            .init(id: 2, title: "Local (no model)", agent: "local", busy: false),
        ]
        try withHost(dark: false, level: .calm, items: items) { _, _, bar, _, _ in
            let images = try items.map { try XCTUnwrap(bar.chipView(for: $0.id)?.identityImageForTesting) }
            XCTAssertTrue(images[0] === images[1], "Different known models must share the existing processor cache")
            XCTAssertTrue(images[0] === AgentIconImages.image(for: .local), "Do not allocate a second normal Local CPU")
            XCTAssertFalse(images[0] === images[2], "No-model is a distinct cached hollow processor, never a tiny L")
            XCTAssertNotEqual(images[0].tiffRepresentation, images[2].tiffRepresentation)
            for (item, image) in zip(items, images) {
                XCTAssertTrue(image === AgentIconImages.image(for: item), "Native consumer and item-aware shared source must agree")
                XCTAssertTrue(image.isTemplate); XCTAssertEqual(image.size, NSSize(width: 16, height: 16))
                XCTAssertEqual(try XCTUnwrap(bar.chipView(for: item.id)).identityFrameForTesting.size, NSSize(width: 14, height: 14))
                XCTAssertGreaterThanOrEqual(max(try self.inkBounds(image).width, try self.inkBounds(image).height), 12)
            }
        }
    }

    private func inkBounds(_ image: NSImage) throws -> CGRect {
        let bytes = try XCTUnwrap(image.tiffRepresentation), bitmap = try XCTUnwrap(NSBitmapImageRep(data: bytes))
        guard bitmap.pixelsWide > 0, bitmap.pixelsWide <= 128, bitmap.pixelsHigh > 0, bitmap.pixelsHigh <= 128,
              image.size.width > 0, image.size.height > 0 else {
            XCTFail("INSTRUMENT_INVALID: shared icon representation outside bounded optical receiver")
            throw Invalid.glyph
        }
        var rect: CGRect?
        for y in 0..<bitmap.pixelsHigh { for x in 0..<bitmap.pixelsWide {
            if (bitmap.colorAt(x: x, y: y)?.alphaComponent ?? 0) > 0.25 {
                let pixel = CGRect(x: x, y: y, width: 1, height: 1)
                rect = rect.map { $0.union(pixel) } ?? pixel
            }
        } }
        guard let rect else { return .zero }
        return CGRect(x: rect.minX * image.size.width / CGFloat(bitmap.pixelsWide),
                      y: rect.minY * image.size.height / CGFloat(bitmap.pixelsHigh),
                      width: rect.width * image.size.width / CGFloat(bitmap.pixelsWide),
                      height: rect.height * image.size.height / CGFloat(bitmap.pixelsHigh))
    }
    private func oldQuestionRaster() -> NSImage {
        NSImage(size: NSSize(width: 16, height: 16), flipped: false) { rect in
            let text = "?" as NSString
            let attributes: [NSAttributedString.Key: Any] = [.font: NSFont.monospacedSystemFont(ofSize: 11, weight: .semibold), .foregroundColor: NSColor.black]
            let size = text.size(withAttributes: attributes)
            text.draw(at: NSPoint(x: rect.midX - size.width / 2, y: rect.midY - size.height / 2), withAttributes: attributes)
            return true
        }
    }
    func testUnknownIsAnActualOpticalQuestionGlyphRatherThanTinyRasterMonogram() throws {
        let items: [ChatTabStrip.Item] = [.init(id: 0, title: "Unknown", agent: "unknown", busy: false)]
        try withHost(dark: false, level: .calm, items: items) { _, _, bar, _, _ in
            let image = try XCTUnwrap(bar.chipView(for: 0)?.identityImageForTesting)
            XCTAssertTrue(image === AgentIconImages.image(for: .unknown))
            XCTAssertTrue(image.isTemplate); XCTAssertEqual(image.size, NSSize(width: 16, height: 16))
            XCTAssertNotEqual(image.tiffRepresentation, self.oldQuestionRaster().tiffRepresentation)
            let bounds = try self.inkBounds(image)
            XCTAssertGreaterThanOrEqual(max(bounds.width, bounds.height), 12, "Allocated frame alone does not prove a full optical mark")
            XCTAssertLessThanOrEqual(max(bounds.width, bounds.height), 14.5)
            XCTAssertGreaterThanOrEqual(min(bounds.width, bounds.height), 4)
        }
    }

    func testActualOverflowUsesTheSameItemAwareLocalTemplate() throws {
        let items: [ChatTabStrip.Item] = (0..<12).map { id in
            .init(id: id, title: id % 3 == 2 ? "Local (no model)" : "Local fixture model \(id)",
                  agent: "local", busy: false, modelLabel: id % 3 == 2 ? nil : "fixture:\(id)")
        }
        try withHost(dark: false, level: .calm, items: items, width: 220) { _, container, bar, _, _ in
            guard container.overflowing else { XCTFail("INSTRUMENT_INVALID: actual overflow must be delivered"); throw Invalid.nativeHost }
            let menu = container.overflowMenuForTesting
            guard menu.items.contains(where: { ($0.representedObject as? Int).map { $0 % 3 == 2 } ?? false }) else {
                XCTFail("INSTRUMENT_INVALID: actual hidden cohort must contain a no-model item"); throw Invalid.nativeHost
            }
            for entry in menu.items {
                let id = try XCTUnwrap(entry.representedObject as? Int), item = try XCTUnwrap(items.first { $0.id == id })
                XCTAssertTrue(entry.image === AgentIconImages.image(for: item))
                XCTAssertTrue(entry.image === bar.chipView(for: id)?.identityImageForTesting)
                XCTAssertEqual(entry.toolTip, item.helpText)
            }
        }
    }

    func testRepeatedIdentityLookupAndEqualNativeApplyCreateNoTemplates() throws {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "qwen3:8b", agent: "local", busy: false, modelLabel: "qwen3:8b"),
            .init(id: 1, title: "Local (no model)", agent: "local", busy: false),
        ]
        try withHost(dark: false, level: .calm, items: items) { _, _, bar, _, accent in
            for kind in AgentIconKind.allCases { _ = AgentIconImages.image(for: kind) }
            let normal = try XCTUnwrap(bar.chipView(for: 0)?.identityImageForTesting)
            let missing = try XCTUnwrap(bar.chipView(for: 1)?.identityImageForTesting)
            let before = AgentIconImages.creationCountForTesting
            for index in 0..<1000 {
                var item = items[0]; item.modelLabel = "fixture:\(index)"
                XCTAssertTrue(AgentIconImages.image(for: item) === normal)
                XCTAssertTrue(AgentIconImages.image(for: items[1]) === missing)
            }
            XCTAssertEqual(AgentIconImages.creationCountForTesting, before)
            let lookupBefore = AgentIconImages.lookupCountForTesting
            bar.apply(items: items, selected: 0, paneKey: "agent-ink-owned-fixture", accent: accent,
                style: .glass, dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            XCTAssertEqual(AgentIconImages.creationCountForTesting, before)
            XCTAssertEqual(AgentIconImages.lookupCountForTesting, lookupBefore, "Equal native value/callback update does no image work")
        }
    }

    func testFileAndRoleArtworkKeepTheirOwnIdentity() throws {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "fixture.swift", agent: "", busy: false, filePath: "fixture.swift"),
            .init(id: 1, title: "Planner", agent: "claude", busy: false, roleID: "planner"),
            .init(id: 2, title: "second.swift", agent: "", busy: false, filePath: "second.swift"),
        ]
        for level in [ChatColourLevel.off, .vivid] {
            try withHost(dark: false, level: level, items: items) { _, _, bar, _, _ in
                let file = try XCTUnwrap(bar.chipView(for: 0)?.identityImageForTesting)
                let secondFile = try XCTUnwrap(bar.chipView(for: 2)?.identityImageForTesting)
                XCTAssertTrue(file === secondFile, "Both actual file chips retain the shared file identity cache")
                let fileView = try self.identityView(try XCTUnwrap(bar.chipView(for: 0)))
                // Native SF images carry alignment insets: measured12x12 slot,
                // frame12x19 with top4/bottom3. Preserve the actual layout contract.
                XCTAssertEqual(fileView.alignmentRect(forFrame: fileView.frame).size, NSSize(width: 12, height: 12))
                let role = try XCTUnwrap(bar.chipView(for: 1)?.identityImageForTesting)
                XCTAssertFalse(role.isTemplate, "Role/owner artwork must not become a flat provider template")
                XCTAssertEqual(try XCTUnwrap(bar.chipView(for: 1)).identityFrameForTesting.size, NSSize(width: 20, height: 20))
            }
        }
    }

    /// Receiving diagnosis only: does not replace any original target/assertion.
    /// Observe the same mounted host before/after a bounded ordinary layout drain.
    func testDiagnosticActualIdentityAlignmentFramesAndCachedOpticalInk() throws {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "fixture.swift", agent: "", busy: false, filePath: "fixture.swift"),
            .init(id: 1, title: "Planner", agent: "claude", busy: true, roleID: "planner"),
        ] + AgentIconKind.allCases.enumerated().map { index, kind in
            .init(id: index + 2, title: kind.displayName,
                  agent: kind == .acp ? "acp:fixture" : kind.rawValue,
                  busy: true, modelLabel: kind == .local ? "qwen3:8b" : nil)
        }
        try withHost(dark: false, level: .calm, items: items, width: 2400) { host, container, bar, _, _ in
            func rect(_ value: CGRect) -> [CGFloat] { [value.minX, value.minY, value.width, value.height] }
            func size(_ value: CGSize) -> [CGFloat] { [value.width, value.height] }
            func pointer(_ value: AnyObject) -> String { String(describing: ObjectIdentifier(value)) }
            func target(_ value: Any?) -> String {
                guard let value else { return "nil" }
                return String(describing: type(of: value)) + ":" + pointer(value as AnyObject)
            }
            func constraint(_ c: NSLayoutConstraint) -> [String: Any] {
                ["first": target(c.firstItem), "firstAttribute": c.firstAttribute.rawValue,
                 "second": target(c.secondItem), "secondAttribute": c.secondAttribute.rawValue,
                 "relation": c.relation.rawValue, "multiplier": c.multiplier,
                 "constant": c.constant, "priority": c.priority.rawValue, "active": c.isActive]
            }
            let origin = ContinuousClock.now
            let identities = try items.map { try XCTUnwrap(bar.chipView(for: $0.id)?.identityImageForTesting) }
            @MainActor func record(_ phase: String) throws {
                var chips: [[String: Any]] = []
                for (item, image) in zip(items, identities) {
                    let chip = try XCTUnwrap(bar.chipView(for: item.id))
                    let identity = try self.identityView(chip)
                    XCTAssertTrue(chip.identityImageForTesting === image, "INSTRUMENT_INVALID: same mounted identity changed during passive diagnosis")
                    let imageViews = chip.subviews.compactMap { $0 as? NSImageView }
                    let native = imageViews.map { view -> [String: Any] in
                        let inset = view.alignmentRectInsets
                        let constraints = (chip.constraints + view.constraints).filter {
                            ($0.firstItem as? NSView) === view || ($0.secondItem as? NSView) === view
                        }
                        return ["class": String(describing: type(of: view)), "object": pointer(view),
                            "identity": view === identity, "hidden": view.isHidden,
                            "frame": rect(view.frame), "bounds": rect(view.bounds),
                            "alignmentRect": rect(view.alignmentRect(forFrame: view.frame)),
                            "alignmentInsets": [inset.top, inset.left, inset.bottom, inset.right],
                            "intrinsic": size(view.intrinsicContentSize), "fitting": size(view.fittingSize),
                            "horizontalAmbiguous": view.hasAmbiguousLayout,
                            "needsLayout": view.needsLayout,
                            "imageSize": view.image.map { size($0.size) } ?? [],
                            "constraints": constraints.prefix(16).map(constraint)]
                    }
                    let imageBounds = try self.inkBounds(image)
                    let reps = image.representations.prefix(4).map { rep -> [String: Any] in
                        ["class": String(describing: type(of: rep)), "pixels": [rep.pixelsWide, rep.pixelsHigh],
                         "logicalSize": size(rep.size)]
                    }
                    chips.append(["id": item.id, "agent": item.agent, "role": item.roleID ?? "none",
                        "file": item.filePath != nil, "chipObject": pointer(chip),
                        "chipFrame": rect(chip.frame), "chipBounds": rect(chip.bounds),
                        "chipFitting": size(chip.fittingSize), "chipAmbiguous": chip.hasAmbiguousLayout,
                        "identityObject": pointer(image), "identitySize": size(image.size),
                        "identityTemplate": image.isTemplate, "identityInkAtAlpha025": rect(imageBounds),
                        "representations": reps, "imageViews": native])
                }
                let elapsed = origin.duration(to: ContinuousClock.now).components
                let packet: [String: Any] = ["diagnostic": "owned-native-icon-layout-v1", "phase": phase,
                    "elapsedSeconds": Double(elapsed.seconds) + Double(elapsed.attoseconds) / 1e18,
                    "hostFrame": rect(host.frame), "containerFrame": rect(container.frame), "barFrame": rect(bar.frame),
                    "windowVisible": host.window?.isVisible ?? false, "windowKey": host.window?.isKeyWindow ?? false,
                    "windowMain": host.window?.isMainWindow ?? false,
                    "appearance": host.window?.effectiveAppearance.name.rawValue ?? "none", "chips": chips]
                let data = try JSONSerialization.data(withJSONObject: packet, options: [.sortedKeys])
                FileHandle.standardError.write(Data("ICON-LAYOUT-DIAGNOSTIC ".utf8) + data + Data("\n".utf8))
            }
            try record("same-initial-admission")
            for (name, delay) in [("after-100ms-ordinary-layout", 0.1), ("after-1000ms-ordinary-layout", 1.0)] {
                let deadline = origin.advanced(by: .milliseconds(Int64(delay * 1000)))
                repeat {
                    host.layoutSubtreeIfNeeded()
                    host.window?.displayIfNeeded()
                    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.01))
                } while ContinuousClock.now < deadline
                try record(name)
            }
        }
    }

    private func colourItems() -> [ChatTabStrip.Item] {
        [.init(id: 0, title: "Plan", agent: "claude", busy: false),
         .init(id: 1, title: "Build", agent: "codex", busy: false)]
    }
    private func applyColours(_ bar: ChatTabBarView, items: [ChatTabStrip.Item], selected: Int,
                              level: ChatColourLevel, accent: NSColor, dark: Bool,
                              style: ToolbarChromeStyle = .glass) {
        bar.apply(items: items, selected: selected, paneKey: "agent-ink-owned-fixture", accent: accent,
            style: style, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
            closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            colourLevel: level)
    }
    private func assertNativeInk(_ bar: ChatTabBarView, items: [ChatTabStrip.Item], selected: Int,
                                 level: ChatColourLevel, accent: NSColor, dark: Bool, ground: NSColor,
                                 style: ToolbarChromeStyle = .glass, file: StaticString = #filePath, line: UInt = #line) throws {
        let palette = TranscriptPalette.current(dark: dark)
        for item in items {
            let chip = try XCTUnwrap(bar.chipView(for: item.id), file: file, line: line)
            let actual = try XCTUnwrap(try identityView(chip).contentTintColor, file: file, line: line)
            let fill = ToolbarChromeChip.fill(selected: item.id == selected, style: style, accent: accent)
            let background = TranscriptContrast.blend(fill, over: ground, alpha: fill.alphaComponent)
            let seed = level == .off || level == .calm
                ? painted(.secondaryLabelColor, on: background)
                : palette.color(palette.agent(named: item.agent))
            let expected = legible(seed, on: background, min: 3)
            XCTAssertLessThan(distance(painted(actual, on: background), expected), 0.025,
                "Actual mounted identity must repaint on its current style/selection ground", file: file, line: line)
            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(painted(actual, on: background), background), 3,
                file: file, line: line)
        }
    }
    func testActualColourOnlyAndSelectionApplyPreserveMountedIdentity() throws {
        let items = colourItems()
        for dark in [false, true] {
            try withHost(dark: dark, level: .calm, items: items) { host, _, bar, ground, accent in
                let chips = try items.map { try XCTUnwrap(bar.chipView(for: $0.id)) }
                let images = try chips.map { try XCTUnwrap($0.identityImageForTesting) }
                let creations = AgentIconImages.creationCountForTesting
                for (level, selected) in [(ChatColourLevel.vivid, 1), (.off, 0), (.balanced, 0), (.calm, 1)] {
                    self.applyColours(bar, items: items, selected: selected, level: level, accent: accent, dark: dark)
                    host.layoutSubtreeIfNeeded()
                    for (index, item) in items.enumerated() {
                        XCTAssertTrue(bar.chipView(for: item.id) === chips[index], "A colour/selection-only request must keep its native drag source")
                        XCTAssertTrue(bar.chipView(for: item.id)?.identityImageForTesting === images[index])
                    }
                    try self.assertNativeInk(bar, items: items, selected: selected, level: level,
                        accent: accent, dark: dark, ground: ground)
                }
                XCTAssertEqual(AgentIconImages.creationCountForTesting, creations)
            }
        }
    }
    func testSameActualHostRepaintsWhenOnlyImportedThemeGroundChanges() throws {
        let items = colourItems()
        for dark in [false, true] {
            try withHost(dark: dark, level: .vivid, items: items) { host, _, bar, initialGround, accent in
                let chips = try items.map { try XCTUnwrap(bar.chipView(for: $0.id)) }
                self.applyColours(bar, items: items, selected: 0, level: .vivid, accent: accent, dark: dark)
                try self.assertNativeInk(bar, items: items, selected: 0, level: .vivid,
                    accent: accent, dark: dark, ground: initialGround)
                let prior = try XCTUnwrap(ThemeStore.current)
                let nextHex = dark ? "#eee8dd" : "#20242d"
                let nextGround = try XCTUnwrap(NSColor(hex: nextHex))
                ThemeStore.verificationOverride = LoadedTheme(name: prior.name, appearance: prior.appearance,
                    background: nextHex, foreground: prior.foreground, accent: prior.accent,
                    editorBackground: prior.editorBackground, editorForeground: prior.editorForeground,
                    terminalBackground: prior.terminalBackground, terminalForeground: prior.terminalForeground,
                    ansi: prior.ansi, status: prior.status, syntax: prior.syntax,
                    surfaces: ThemeSurfaces(base: nextHex, surface: nextHex, elevated: nextHex, sidebar: nextHex, inset: nextHex), chrome: prior.chrome)
                self.applyColours(bar, items: items, selected: 0, level: .vivid, accent: accent, dark: dark)
                host.layoutSubtreeIfNeeded()
                let track = try XCTUnwrap(bar.subviews.compactMap { $0 as? ToolbarGlassTrackView }.first)
                let groundCG = try XCTUnwrap(track.layer?.backgroundColor)
                let ground = try XCTUnwrap(NSColor(cgColor: groundCG))
                guard ground.alphaComponent >= 0.999, self.distance(ground, nextGround) < 0.025 else {
                    XCTFail("INSTRUMENT_INVALID: same actual native track did not receive the authored changed ground")
                    throw Invalid.nativeHost
                }
                for (index, item) in items.enumerated() { XCTAssertTrue(bar.chipView(for: item.id) === chips[index]) }
                try self.assertNativeInk(bar, items: items, selected: 0, level: .vivid,
                    accent: accent, dark: dark, ground: ground)
            }
        }
    }
    func testRealOwnedPressRepaintsPaletteOnMountedStyleBeforeDeferredRelease() throws {
        let items = colourItems()
        for dark in [false, true] {
            try withHost(dark: dark, level: .calm, items: items) { host, _, bar, ground, accent in
                let window = try XCTUnwrap(host.window), pressed = try XCTUnwrap(bar.chipView(for: 0))
                let image = try XCTUnwrap(pressed.identityImageForTesting)
                let point = pressed.convert(NSPoint(x: pressed.bounds.midX, y: pressed.bounds.midY), to: nil)
                let down = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: point,
                    modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                    eventNumber: 1, clickCount: 1, pressure: 1))
                let up = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseUp, location: point,
                    modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
                    eventNumber: 2, clickCount: 1, pressure: 0))
                pressed.mouseDown(with: down)
                var released = false
                defer { if !released { pressed.mouseUp(with: up) } }
                // Deliver the actual style request first, then palette on the
                // already pending branch, so palette-before-style cannot mask it.
                self.applyColours(bar, items: items, selected: 0, level: .calm, accent: accent, dark: dark, style: .underline)
                self.applyColours(bar, items: items, selected: 0, level: .vivid, accent: accent, dark: dark, style: .underline)
                host.layoutSubtreeIfNeeded()
                let track = try XCTUnwrap(bar.subviews.compactMap { $0 as? ToolbarGlassTrackView }.first)
                guard bar.chipView(for: 0) === pressed, !track.isHidden else {
                    XCTFail("INSTRUMENT_INVALID: actual press did not keep the old glass-style chip mounted")
                    throw Invalid.nativeHost
                }
                try self.assertNativeInk(bar, items: items, selected: 0, level: .vivid,
                    accent: accent, dark: dark, ground: ground, style: .glass)
                pressed.mouseUp(with: up); released = true
                host.layoutSubtreeIfNeeded()
                guard track.isHidden, let after = bar.chipView(for: 0), after !== pressed else {
                    XCTFail("INSTRUMENT_INVALID: actual mouseUp did not deliver the deferred underline rebuild")
                    throw Invalid.nativeHost
                }
                XCTAssertTrue(after.identityImageForTesting === image)
                try self.assertNativeInk(bar, items: items, selected: 0, level: .vivid,
                    accent: accent, dark: dark, ground: ground, style: .underline)
            }
        }
    }
}
