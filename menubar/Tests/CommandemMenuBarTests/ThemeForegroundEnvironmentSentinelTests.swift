import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Pure environment propagation. Explicit fill deliberately removes foreground
/// semantics from the oracle. No native/window/material/performance claims.
@MainActor
final class ThemeForegroundEnvironmentSentinelTests: XCTestCase {
    private enum Mode { case original, actual, plain }
    private struct Sentinel: View {
        @Environment(\.isEnabled) var enabled
        @Environment(\.locale) var locale
        @Environment(\.colorScheme) var scheme
        var body: some View {
            Rectangle().fill(Color(red: enabled ? 0.8 : 0.2,
                green: locale.identifier == "fr_FR" ? 0.75 : 0.25,
                blue: scheme == .dark ? 0.9 : 0.1)).frame(width: 32, height: 16)
        }
    }
    private struct Probe: View {
        let mode: Mode
        let authored: Color?
        let nested: Bool
        @ViewBuilder private var child: some View {
            if nested {
                Sentinel().environment(\.isEnabled, true)
                    .environment(\.locale, Locale(identifier: "fr_FR"))
                    .environment(\.colorScheme, .light)
            } else { Sentinel() }
        }
        @ViewBuilder var body: some View {
            switch mode {
            case .actual: child.themedForeground()
            case .original:
                if let authored { child.foregroundStyle(authored) }
                else { child }
            case .plain: child
            }
        }
    }
    private func image(_ mode: Mode, authored: Color?, nested: Bool, wrongOuter: Bool = false) throws -> Data {
        let renderer = ImageRenderer(content: Probe(mode: mode, authored: authored, nested: nested)
            .environment(\.isEnabled, wrongOuter)
            .environment(\.locale, Locale(identifier: wrongOuter ? "fr_FR" : "en_US"))
            .environment(\.colorScheme, wrongOuter ? .light : .dark))
        renderer.scale = 1; renderer.isOpaque = true
        let image = try XCTUnwrap(renderer.cgImage, "INVALID missing sentinel render")
        XCTAssertEqual(image.width, 32); XCTAssertEqual(image.height, 16)
        return try XCTUnwrap(image.dataProvider?.data) as Data
    }
    private func palette() -> LoadedTheme {
        let foreground = "#D7A928", background = "#142033"
        return LoadedTheme(name: "Synthetic Sentinel", appearance: "dark", background: background,
            foreground: foreground, accent: "#4C8DEA", editorBackground: background,
            editorForeground: foreground, terminalBackground: background, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil,
            syntax: .init(comment: foreground, string: foreground, keyword: foreground, number: foreground,
                          function: foreground, type: foreground, variable: foreground, constant: foreground),
            surfaces: .init(base: background, surface: background, elevated: background,
                            sidebar: background, inset: background), chrome: nil)
    }
    func testOuterAndDescendantEnvironmentSurvivesRealPreviewTransitions() throws {
        guard ThemeStore.verificationOverride == nil else { throw ThemePreviewSession.Failure("INVALID verification override") }
        let token = ThemeStore.acquirePreview()
        defer { ThemeStore.releasePreview(token) }
        guard ThemeStore.ownsPreview(token) else { throw ThemePreviewSession.Failure("INVALID preview lease") }
        let expectedOuter = try image(.plain, authored: nil, nested: false)
        let expectedNested = try image(.plain, authored: nil, nested: true)
        XCTAssertNotEqual(expectedOuter, expectedNested, "INVALID sentinel does not discriminate descendant overrides")
        XCTAssertNotEqual(expectedOuter, try image(.plain, authored: nil, nested: false, wrongOuter: true),
                          "INVALID wrong-outer environment detector")
        for authored in [false, true, false] {
            let theme: LoadedTheme? = authored ? palette() : nil
            guard ThemeStore.publishPreview(token, theme: theme) else { throw ThemePreviewSession.Failure("INVALID preview delivery") }
            let color = theme.map { Color(hex: $0.foreground) }
            for nested in [false, true] {
                let expected = nested ? expectedNested : expectedOuter
                XCTAssertEqual(try image(.original, authored: color, nested: nested), expected,
                               "INVALID original baseline environment")
                XCTAssertEqual(try image(.actual, authored: color, nested: nested), expected,
                               "Theme helper changed nonforeground environment; authored=\(authored) nested=\(nested)")
            }
        }
    }
}
