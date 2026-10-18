import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChromePaletteAndTrackTests: XCTestCase {
    private let standard = ChromeAccessibility(reduceTransparency: false, increaseContrast: false)

    private func nativeGround(under name: NSAppearance.Name) throws -> NSColor {
        let appearance = try XCTUnwrap(NSAppearance(named: name))
        var result: NSColor?
        appearance.performAsCurrentDrawingAppearance {
            result = NSColor.controlBackgroundColor.usingColorSpace(.sRGB)
        }
        return try XCTUnwrap(result)
    }

    private func assertSameColor(_ actual: NSColor, _ expected: NSColor,
                                 file: StaticString = #filePath, line: UInt = #line) throws {
        let a = try XCTUnwrap(actual.usingColorSpace(.sRGB), file: file, line: line)
        let e = try XCTUnwrap(expected.usingColorSpace(.sRGB), file: file, line: line)
        XCTAssertEqual(a.redComponent, e.redComponent, accuracy: 0.00001, file: file, line: line)
        XCTAssertEqual(a.greenComponent, e.greenComponent, accuracy: 0.00001, file: file, line: line)
        XCTAssertEqual(a.blueComponent, e.blueComponent, accuracy: 0.00001, file: file, line: line)
        XCTAssertEqual(a.alphaComponent, e.alphaComponent, accuracy: 0.00001, file: file, line: line)
    }

    private func theme(surface: String? = "#203040", background: String = "#102030") -> LoadedTheme {
        LoadedTheme(name: "Synthetic chrome", appearance: "dark", background: background,
            foreground: "#eeeeee", accent: "#ff0066", editorBackground: background,
            editorForeground: "#eeeeee", terminalBackground: background,
            terminalForeground: "#eeeeee", ansi: Array(repeating: "#000000", count: 16),
            status: nil, syntax: SyntaxColors(comment: "#eeeeee", string: "#eeeeee",
                keyword: "#eeeeee", number: "#eeeeee", function: "#eeeeee",
                type: "#eeeeee", variable: "#eeeeee", constant: "#eeeeee"),
            surfaces: surface.map { ThemeSurfaces(base: background, surface: $0,
                elevated: "#405060", sidebar: "#112233", inset: "#010203") }, chrome: nil)
    }

    func testNilThemeUsesIntendedNativeGroundDespiteOppositeAmbientAppearance() throws {
        let light = try nativeGround(under: .aqua)
        let dark = try nativeGround(under: .darkAqua)
        // Opposite control: a platform/environment where these resolve equal
        // cannot discriminate wrong-appearance resolution and must fail readiness.
        XCTAssertNotEqual(light, dark, "native light/dark control must discriminate")
        for requestedDark in [false, true] {
            let intended: NSAppearance.Name = requestedDark ? .darkAqua : .aqua
            let opposite: NSAppearance.Name = requestedDark ? .aqua : .darkAqua
            let ambient = try XCTUnwrap(NSAppearance(named: opposite))
            var actual: ChromePaint?
            ambient.performAsCurrentDrawingAppearance {
                actual = ChromePalette.resolve(theme: nil, dark: requestedDark,
                                               accessibility: standard)
            }
            let paint = try XCTUnwrap(actual)
            XCTAssertEqual(paint.appearanceName, intended)
            try assertSameColor(paint.ground, requestedDark ? dark : light)
            XCTAssertNotEqual(paint.ground, requestedDark ? light : dark)
            print("chrome_native_ground requested=\(intended.rawValue) delivered_ambient=\(opposite.rawValue) result=\(paint.ground)")
        }
    }

    func testAuthoredSurfaceAndInvalidOrAbsentSurfaceFallbackUseRealResolver() throws {
        let authored = ChromePalette.resolve(theme: theme(), dark: true, accessibility: standard)
        let base = try XCTUnwrap(NSColor(hex: "#102030"))
        let surface = try XCTUnwrap(NSColor(hex: "#203040"))
        XCTAssertNotEqual(base, surface, "fixture must distinguish surface from fallback base")
        try assertSameColor(authored.ground, surface)
        XCTAssertTrue(authored.opaque)
        for candidate in [theme(surface: "invalid"), theme(surface: nil)] {
            let fallback = ChromePalette.resolve(theme: candidate, dark: true, accessibility: standard)
            try assertSameColor(fallback.ground, base)
            XCTAssertTrue(fallback.opaque)
            XCTAssertNotEqual(fallback.ground, authored.ground)
        }
        let invalid = ChromePalette.resolve(theme: theme(surface: "invalid", background: "invalid"),
                                           dark: false, accessibility: standard)
        try assertSameColor(invalid.ground, nativeGround(under: .aqua))
        XCTAssertFalse(invalid.opaque)
    }

    func testContrastAndOpaqueFlagsHaveDistinctResolverOutcomes() throws {
        let plain = ChromePalette.resolve(theme: nil, dark: true, accessibility: standard)
        let accessible = ChromePalette.resolve(theme: nil, dark: true,
            accessibility: ChromeAccessibility(reduceTransparency: true, increaseContrast: true))
        XCTAssertFalse(plain.opaque)
        XCTAssertTrue(accessible.opaque)
        XCTAssertEqual(accessible.appearanceName, .accessibilityHighContrastDarkAqua)
        XCTAssertGreaterThan(accessible.borderWidth, plain.borderWidth)
        XCTAssertGreaterThan(accessible.border.alphaComponent, plain.border.alphaComponent)
        try assertSameColor(accessible.ground, plain.ground)
    }

    func testActualOpaqueTrackHidesMaterialAndPaintsAuthoredGround() throws {
        let previous = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = theme()
        defer { ThemeStore.verificationOverride = previous }
        let track = ToolbarGlassTrackView(frame: NSRect(x: 0, y: 0, width: 320, height: 80))
        track.update(accent: .systemGreen, dark: true,
            accessibility: ChromeAccessibility(reduceTransparency: true, increaseContrast: true))
        track.layoutSubtreeIfNeeded()
        let actual = try XCTUnwrap(track.layer?.backgroundColor)
        XCTAssertEqual(actual.alpha, 1, accuracy: 0.00001,
                       "inspect the rendered root, not a hidden effect backing")
        let rootColor = try XCTUnwrap(NSColor(cgColor: actual))
        try assertSameColor(rootColor, XCTUnwrap(NSColor(hex: "#203040")))
        if #available(macOS 26, *) {
            let material = try XCTUnwrap(track.subviews.compactMap { $0 as? NSGlassEffectView }.first)
            XCTAssertTrue(material.isHidden)
        } else {
            let material = try XCTUnwrap(track.subviews.compactMap { $0 as? NSVisualEffectView }.first)
            XCTAssertTrue(material.isHidden)
        }
        XCTAssertNil(track.hitTest(NSPoint(x: 20, y: 20)))
    }

    func testFixedComposerRadiusSurvivesResizeWithoutMovingItsAllocatedOrigin() throws {
        let track = ToolbarGlassTrackView(frame: NSRect(x: 19, y: 23, width: 320, height: 64))
        track.setCornerRadius(12)
        for height in [CGFloat(64), CGFloat(180)] {
            track.frame.size.height = height
            track.needsLayout = true
            track.layoutSubtreeIfNeeded()
            XCTAssertEqual(track.frame.origin, NSPoint(x: 19, y: 23),
                           "internal layout must not reassign SwiftUI-owned frame origin")
            XCTAssertEqual(try XCTUnwrap(track.layer?.cornerRadius), 12, accuracy: 0.00001)
            if #available(macOS 26, *) {
                let material = try XCTUnwrap(track.subviews.compactMap { $0 as? NSGlassEffectView }.first)
                XCTAssertEqual(material.cornerRadius, 12, accuracy: 0.00001)
                XCTAssertEqual(material.frame, track.bounds)
            } else {
                let material = try XCTUnwrap(track.subviews.compactMap { $0 as? NSVisualEffectView }.first)
                XCTAssertEqual(try XCTUnwrap(material.layer?.cornerRadius), 12, accuracy: 0.00001)
                XCTAssertEqual(material.frame, track.bounds)
            }
        }
        // Known different valid mode: retain the original capsule policy.
        let capsule = ToolbarGlassTrackView(frame: NSRect(x: 0, y: 0, width: 320, height: 34))
        capsule.needsLayout = true
        capsule.layoutSubtreeIfNeeded()
        XCTAssertEqual(try XCTUnwrap(capsule.layer?.cornerRadius), 17, accuracy: 0.00001)
        XCTAssertNotEqual(capsule.layer?.cornerRadius, track.layer?.cornerRadius)
    }
    func testAuthoredTrackUsesExactSurfaceAndResetRestoresNativeMaterial() throws {
        guard !NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency else {
            throw XCTSkip("native-material opposite control requires system transparency")
        }
        let previous = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = previous }
        XCTAssertNil(ThemeStore.current, "isolated test support must have no active theme")
        let track = ToolbarGlassTrackView(frame: NSRect(x: 0, y: 0, width: 320, height: 34))
        func materialIsHidden() throws -> Bool {
            if #available(macOS 26, *) {
                return try XCTUnwrap(track.subviews.compactMap { $0 as? NSGlassEffectView }.first).isHidden
            }
            return try XCTUnwrap(track.subviews.compactMap { $0 as? NSVisualEffectView }.first).isHidden
        }
        track.update(accent: .systemBlue, dark: true, accessibility: standard)
        XCTAssertFalse(try materialIsHidden(), "nil-theme native glass is the opposite control")
        XCTAssertEqual(try XCTUnwrap(track.layer?.backgroundColor).alpha, 0)
        for hex in ["#203040", "#902030"] {
            ThemeStore.verificationOverride = theme(surface: hex)
            track.update(accent: .systemBlue, dark: true, accessibility: standard)
            let ground = try XCTUnwrap(track.layer?.backgroundColor)
            XCTAssertEqual(ground.alpha, 1, "authored theme must own the painted ground")
            try assertSameColor(XCTUnwrap(NSColor(cgColor: ground)), XCTUnwrap(NSColor(hex: hex)))
            XCTAssertTrue(try materialIsHidden(), "native material must not recolor authored surfaces")
            // Existing explicit accessibility rendering is a healthy actual-ground control.
            track.update(accent: .systemBlue, dark: true,
                accessibility: ChromeAccessibility(reduceTransparency: true, increaseContrast: false))
            try assertSameColor(XCTUnwrap(NSColor(cgColor: XCTUnwrap(track.layer?.backgroundColor))),
                                XCTUnwrap(NSColor(hex: hex)))
        }
        ThemeStore.verificationOverride = nil
        track.update(accent: .systemBlue, dark: true, accessibility: standard)
        XCTAssertFalse(try materialIsHidden(), "reset must restore the native material on the same view")
        XCTAssertEqual(try XCTUnwrap(track.layer?.backgroundColor).alpha, 0)
    }

}
