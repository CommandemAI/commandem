import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Nonvisual semantic comparison only. No NSWindow, screen capture, material,
/// AppKit controls, global activation, disk theme write or native-parity claim.
@MainActor
final class ThemeForegroundImageRendererTests: XCTestCase {
    private enum Inheritance: String, CaseIterable { case blue, gradient, legacyGreen }
    private enum Implementation { case original, actual, wrongRed }
    private struct Glyphs: View {
        var body: some View {
            HStack(spacing: 8) {
                Rectangle().foregroundStyle(.primary)
                Rectangle().foregroundStyle(.secondary)
                Rectangle().foregroundStyle(.tertiary)
            }
            .frame(width: 136, height: 32)
            .padding(.horizontal, 16).padding(.vertical, 8)
        }
    }
    private struct Comparison: View {
        let implementation: Implementation
        let inherited: Inheritance
        let authored: Color?
        @ViewBuilder private var foreground: some View {
            switch implementation {
            case .actual: Glyphs().themedForeground()
            case .original:
                if let authored { Glyphs().foregroundStyle(authored) }
                else { Glyphs() }
            case .wrongRed: Glyphs().foregroundStyle(.red)
            }
        }
        @ViewBuilder var body: some View {
            switch inherited {
            case .blue: foreground.foregroundStyle(.blue)
            case .gradient:
                foreground.foregroundStyle(LinearGradient(colors: [.pink, .cyan], startPoint: .leading, endPoint: .trailing))
            case .legacyGreen: foreground.foregroundColor(.green)
            }
        }
    }
    private struct Pixels {
        let width: Int
        let height: Int
        let rgb: [UInt8]
    }
    private func render(_ implementation: Implementation, inherited: Inheritance,
                        authored: Color?, dark: Bool) throws -> Pixels {
        let view = Comparison(implementation: implementation, inherited: inherited, authored: authored)
            .environment(\.colorScheme, dark ? .dark : .light)
            .frame(width: 168, height: 48)
            .background(dark ? Color.black : Color.white)
        let renderer = ImageRenderer(content: view)
        renderer.scale = 1
        renderer.isOpaque = true
        let image = try XCTUnwrap(renderer.cgImage, "INVALID: ImageRenderer produced no image")
        let bitmap = NSBitmapImageRep(cgImage: image)
        XCTAssertEqual(bitmap.pixelsWide, 168)
        XCTAssertEqual(bitmap.pixelsHigh, 48)
        var values: [UInt8] = []
        for y in 0..<bitmap.pixelsHigh {
            for x in 0..<bitmap.pixelsWide {
                let c = try XCTUnwrap(bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
                for value in [c.redComponent, c.greenComponent, c.blueComponent] {
                    values.append(UInt8(max(0, min(255, (value * 255).rounded()))))
                }
            }
        }
        return Pixels(width: bitmap.pixelsWide, height: bitmap.pixelsHigh, rgb: values)
    }
    private func delta(_ lhs: Pixels, _ rhs: Pixels) throws -> (max: Int, changed: Int) {
        XCTAssertEqual(lhs.width, rhs.width); XCTAssertEqual(lhs.height, rhs.height)
        guard lhs.rgb.count == rhs.rgb.count else { throw ThemePreviewSession.Failure("INVALID: render dimensions differ") }
        var maximum = 0, changed = 0
        for (a, b) in zip(lhs.rgb, rhs.rgb) {
            let difference = abs(Int(a) - Int(b)); maximum = max(maximum, difference)
            if difference != 0 { changed += 1 }
        }
        return (maximum, changed)
    }
    /// Prospective supported visual contract, distinct from the retained
    /// exact-raster hypothesis. Only nil inherited gradients get this bound.
    private func supports(_ difference: (max: Int, changed: Int), total: Int,
                          inherited: Inheritance, authored: Bool) -> Bool {
        if !authored && inherited == .gradient {
            return total == 24_192 && difference.max <= 3 && difference.changed <= 241
        }
        return difference.max == 0 && difference.changed == 0
    }

    private func qualifySupportedBounds() throws {
        let original = Pixels(width: 168, height: 48, rgb: Array(repeating: 0, count: 24_192))
        func mutated(channels: Int, value: UInt8) -> Pixels {
            var rgb = original.rgb
            for index in 0..<channels { rgb[index] = value }
            return Pixels(width: original.width, height: original.height, rgb: rgb)
        }
        let amplitude = try delta(original, mutated(channels: 1, value: 4))
        let fraction = try delta(original, mutated(channels: 242, value: 1))
        let permitted = try delta(original, mutated(channels: 224, value: 3))
        XCTAssertFalse(supports(amplitude, total: original.rgb.count, inherited: .gradient, authored: false),
                       "Bound instrument must reject one channel beyond the amplitude limit")
        XCTAssertFalse(supports(fraction, total: original.rgb.count, inherited: .gradient, authored: false),
                       "Bound instrument must independently reject the changed-channel limit")
        XCTAssertTrue(supports(permitted, total: original.rgb.count, inherited: .gradient, authored: false),
                      "Bound instrument must admit the explicitly documented nil-gradient allowance")
        XCTAssertFalse(supports(permitted, total: original.rgb.count, inherited: .blue, authored: false),
                       "Solid inheritance must not receive a gradient allowance")
        XCTAssertFalse(supports(permitted, total: original.rgb.count, inherited: .gradient, authored: true),
                       "Authored colors must not receive a gradient allowance")
    }
    private func palette() -> LoadedTheme {
        let foreground = "#D7A928", background = "#142033"
        return LoadedTheme(name: "Synthetic Renderer", appearance: "dark", background: background,
            foreground: foreground, accent: "#4C8DEA", editorBackground: background,
            editorForeground: foreground, terminalBackground: background, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil,
            syntax: .init(comment: foreground, string: foreground, keyword: foreground, number: foreground,
                          function: foreground, type: foreground, variable: foreground, constant: foreground),
            surfaces: .init(base: background, surface: background, elevated: background,
                            sidebar: background, inset: background), chrome: nil)
    }
    private func check(inheritances: [Inheritance], appearances: [Bool]) throws {
        guard ThemeStore.verificationOverride == nil else {
            throw ThemePreviewSession.Failure("INVALID: verificationOverride shadows real preview")
        }
        let token = ThemeStore.acquirePreview()
        defer { ThemeStore.releasePreview(token) }
        guard ThemeStore.ownsPreview(token) else { throw ThemePreviewSession.Failure("INVALID: preview lease refused") }
        try qualifySupportedBounds()
        let exactDiagnostic = ProcessInfo.processInfo.environment["COMMANDEM_THEME_RENDERER_EXACT_DIAGNOSTIC"] == "1"
        var rows: [[String: Any]] = []
        for dark in appearances {
            for authored in [false, true] {
                let theme: LoadedTheme? = authored ? palette() : nil
                guard ThemeStore.publishPreview(token, theme: theme) else {
                    throw ThemePreviewSession.Failure("INVALID: preview delivery refused")
                }
                let color = theme.map { Color(hex: $0.foreground) }
                for inherited in inheritances {
                    let baseline = try render(.original, inherited: inherited, authored: color, dark: dark)
                    let duplicate = try render(.original, inherited: inherited, authored: color, dark: dark)
                    let actual = try render(.actual, inherited: inherited, authored: color, dark: dark)
                    let wrong = try render(.wrongRed, inherited: inherited, authored: color, dark: dark)
                    let noise = try delta(baseline, duplicate), comparison = try delta(baseline, actual)
                    let discriminator = try delta(baseline, wrong)
                    let label = "\(dark ? "dark" : "light")/\(authored ? "authored" : "nil")/\(inherited.rawValue)"
                    let supported = supports(comparison, total: baseline.rgb.count, inherited: inherited, authored: authored)
                    rows.append(["case": label, "exact_diagnostic_enabled": exactDiagnostic,
                                 "exact_hypothesis_pass": comparison.changed == 0,
                                 "supported_visual_contract_pass": supported, "total_rgb_channels": baseline.rgb.count,
                                 "old_old_max_rgb8_delta": noise.max,
                                 "old_actual_max_rgb8_delta": comparison.max, "old_actual_changed_channels": comparison.changed,
                                 "wrong_red_max_rgb8_delta": discriminator.max, "wrong_red_changed_channels": discriminator.changed])
                    XCTAssertEqual(noise.changed, 0, "INVALID nondeterministic renderer: \(label)")
                    XCTAssertGreaterThan(discriminator.max, 32, "INVALID wrong-red detector: \(label)")
                    XCTAssertGreaterThan(discriminator.changed, 200, "INVALID weak discriminator: \(label)")
                    XCTAssertFalse(supports(discriminator, total: baseline.rgb.count, inherited: inherited, authored: authored),
                                   "Supported contract must reject actual wrong-red rendering: \(label)")
                    if exactDiagnostic {
                        XCTAssertEqual(comparison.changed, 0, "Exact hypothesis remains separate: \(label), maximum RGB8 delta \(comparison.max)")
                    } else {
                        XCTAssertTrue(supported, "Supported native-visual prerequisite failed: \(label), max \(comparison.max), channels \(comparison.changed)")
                    }
                }
            }
        }
        let data = try JSONSerialization.data(withJSONObject: rows, options: [.prettyPrinted, .sortedKeys])
        if let directory = ProcessInfo.processInfo.environment["COMMANDEM_THEME_RENDERER_DIR"] {
            let url = URL(fileURLWithPath: directory, isDirectory: true)
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
            try data.write(to: url.appendingPathComponent(appearances.count == 1 ? "sample.json" : "matrix.json"), options: .atomic)
        }
    }
    private enum IsolationArm: String, CaseIterable {
        case original, nilSetter, environmentTransform, environmentDirect
        case setterTransform, setterDirect, actual, wrongRed
    }
    private struct IsolationInnerDirect: ViewModifier {
        let original: EnvironmentValues?
        @Environment(\.self) private var current
        func body(content: Content) -> some View {
            content.environment(\.self, original ?? current)
        }
    }
    private struct IsolationRestore: ViewModifier {
        let direct: Bool
        let setter: Bool
        @Environment(\.self) private var inherited
        @ViewBuilder func body(content: Content) -> some View {
            if setter {
                if direct {
                    content.modifier(IsolationInnerDirect(original: inherited)).foregroundColor(nil)
                } else {
                    content.transformEnvironment(\.self) { $0 = inherited }.foregroundColor(nil)
                }
            } else if direct {
                content.environment(\.self, inherited)
            } else {
                content.transformEnvironment(\.self) { $0 = inherited }
            }
        }
    }
    private struct IsolationComparison: View {
        let arm: IsolationArm
        let inherited: Inheritance
        @ViewBuilder private var foreground: some View {
            switch arm {
            case .original: Glyphs()
            case .nilSetter: Glyphs().foregroundColor(nil)
            case .environmentTransform: Glyphs().modifier(IsolationRestore(direct: false, setter: false))
            case .environmentDirect: Glyphs().modifier(IsolationRestore(direct: true, setter: false))
            case .setterTransform: Glyphs().modifier(IsolationRestore(direct: false, setter: true))
            case .setterDirect: Glyphs().modifier(IsolationRestore(direct: true, setter: true))
            case .actual: Glyphs().themedForeground()
            case .wrongRed: Glyphs().foregroundStyle(.red)
            }
        }
        @ViewBuilder var body: some View {
            switch inherited {
            case .blue: foreground.foregroundStyle(.blue)
            case .gradient:
                foreground.foregroundStyle(LinearGradient(colors: [.pink, .cyan], startPoint: .leading, endPoint: .trailing))
            case .legacyGreen: foreground.foregroundColor(.green)
            }
        }
    }
    private func renderIsolation(_ arm: IsolationArm, inherited: Inheritance) throws -> Pixels {
        let view = IsolationComparison(arm: arm, inherited: inherited)
            .environment(\.colorScheme, .light)
            .frame(width: 168, height: 48).background(Color.white)
        let renderer = ImageRenderer(content: view)
        renderer.scale = 1; renderer.isOpaque = true
        let image = try XCTUnwrap(renderer.cgImage, "INVALID isolation: ImageRenderer produced no image")
        let bitmap = NSBitmapImageRep(cgImage: image)
        XCTAssertEqual(bitmap.pixelsWide, 168); XCTAssertEqual(bitmap.pixelsHigh, 48)
        var values: [UInt8] = []
        for y in 0..<bitmap.pixelsHigh {
            for x in 0..<bitmap.pixelsWide {
                let color = try XCTUnwrap(bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB))
                for value in [color.redComponent, color.greenComponent, color.blueComponent] {
                    values.append(UInt8(max(0, min(255, (value * 255).rounded()))))
                }
            }
        }
        return Pixels(width: bitmap.pixelsWide, height: bitmap.pixelsHigh, rgb: values)
    }
    /// Instrument mode only: measured nonzero arms are findings, never product
    /// equivalence PASS. Default sample/matrix assertions below stay unchanged.
    private func diagnoseNilForegroundMechanism() throws {
        guard ThemeStore.verificationOverride == nil else {
            throw ThemePreviewSession.Failure("INVALID isolation: verification override shadows real preview")
        }
        let token = ThemeStore.acquirePreview()
        defer { ThemeStore.releasePreview(token) }
        guard ThemeStore.ownsPreview(token), ThemeStore.publishPreview(token, theme: nil), ThemeStore.current == nil else {
            throw ThemePreviewSession.Failure("INVALID isolation: nil preview delivery refused")
        }
        var rows: [[String: Any]] = []
        for inherited in Inheritance.allCases {
            let original = try renderIsolation(.original, inherited: inherited)
            let duplicate = try renderIsolation(.original, inherited: inherited)
            let wrong = try renderIsolation(.wrongRed, inherited: inherited)
            let noise = try delta(original, duplicate), discriminator = try delta(original, wrong)
            XCTAssertEqual(noise.changed, 0, "INVALID isolation: original-original nondeterministic")
            XCTAssertGreaterThan(discriminator.max, 32, "INVALID isolation: wrongRed not discriminated")
            XCTAssertGreaterThan(discriminator.changed, 200, "INVALID isolation: weak wrongRed discriminator")
            for arm in IsolationArm.allCases where arm != .original && arm != .wrongRed {
                let comparison = try delta(original, renderIsolation(arm, inherited: inherited))
                rows.append(["context": inherited.rawValue, "arm": arm.rawValue,
                    "nil_preview_delivered": true, "old_old_max_rgb8_delta": noise.max,
                    "old_old_changed_channels": noise.changed,
                    "old_arm_max_rgb8_delta": comparison.max, "old_arm_changed_channels": comparison.changed,
                    "wrong_red_max_rgb8_delta": discriminator.max, "wrong_red_changed_channels": discriminator.changed])
            }
        }
        let directory = try XCTUnwrap(ProcessInfo.processInfo.environment["COMMANDEM_THEME_RENDERER_DIR"])
        let url = URL(fileURLWithPath: directory, isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        let data = try JSONSerialization.data(withJSONObject: rows, options: [.prettyPrinted, .sortedKeys])
        try data.write(to: url.appendingPathComponent("isolation.json"), options: .atomic)
    }

    func testSampleNilAndAuthoredAgainstInheritedBlueWithWrongRed() throws {
        if ProcessInfo.processInfo.environment["COMMANDEM_THEME_RENDERER_ISOLATION"] == "1" {
            try diagnoseNilForegroundMechanism()
            return
        }
        // Include the previously failing nil-gradient seam before any matrix/native expansion.
        try check(inheritances: [.blue, .gradient, .legacyGreen], appearances: [false])
    }
    func testExpandedInheritanceAndHierarchyMatrix() throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_THEME_RENDERER_SAMPLE_QUALIFIED"] == "1" else {
            throw XCTSkip("Run and grade sample plus wrong-red discriminator first")
        }
        try check(inheritances: Inheritance.allCases, appearances: [false, true])
    }
}
