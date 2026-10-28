import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// EXTERNAL candidate comparison, not production adoption. Old and proposed
/// implementations share the same owned window, style context and geometry.
/// First run nil/light only; qualify its rendered control before expanding.
@MainActor
final class ThemeModifierSemanticPixelTests: XCTestCase {
    private enum Context: String { case inheritedStyle, inheritedLegacyColor, gradient, material }
    private final class MarkerView: NSView { var key = "" }
    private struct Marker: NSViewRepresentable {
        let key: String
        func makeNSView(context: NSViewRepresentableContext<Marker>) -> MarkerView { let view = MarkerView(); view.key = key; return view }
        func updateNSView(_ view: MarkerView, context: NSViewRepresentableContext<Marker>) { view.key = key }
    }
    private struct Glyphs: View {
        var body: some View {
            HStack(spacing: 12) {
                Rectangle().frame(width: 30, height: 24)
                Rectangle().foregroundStyle(.secondary).frame(width: 30, height: 24)
                Rectangle().foregroundStyle(.tertiary).frame(width: 30, height: 24)
                Text("Aa").font(.system(size: 17, weight: .medium))
                Image(systemName: "circle.fill").font(.system(size: 17))
            }
            .frame(width: 284, height: 48)
        }
    }
    private struct ForegroundBlock: View {
        let candidate: Bool
        let themeColor: Color?
        let mutant: Bool
        @ViewBuilder var body: some View {
            if mutant { Glyphs().foregroundStyle(.red) }
            else if candidate {
                // Actual adopted production helper, not a duplicate treatment.
                Glyphs().themedForeground()
            } else if let themeColor { Glyphs().foregroundStyle(themeColor) }
            else { Glyphs() }
        }
    }
    private struct Backdrop: View {
        var body: some View {
            HStack(spacing: 0) {
                Color(red: 0.2, green: 0.4, blue: 0.65)
                Color(red: 0.7, green: 0.45, blue: 0.2)
                Color(red: 0.4, green: 0.6, blue: 0.4)
            }
        }
    }
    private struct Cell: View {
        let context: Context
        let candidate: Bool
        let themeColor: Color?
        let mutant: Bool
        @ViewBuilder var body: some View {
            switch context {
            case .inheritedStyle:
                ForegroundBlock(candidate: candidate, themeColor: themeColor, mutant: mutant).foregroundStyle(.blue)
            case .inheritedLegacyColor:
                ForegroundBlock(candidate: candidate, themeColor: themeColor, mutant: mutant).foregroundColor(.green)
            case .gradient:
                ForegroundBlock(candidate: candidate, themeColor: themeColor, mutant: mutant)
                    .foregroundStyle(LinearGradient(colors: [.pink, .cyan], startPoint: .leading, endPoint: .trailing))
            case .material:
                ForegroundBlock(candidate: candidate, themeColor: themeColor, mutant: mutant)
                    .background(.regularMaterial)
                    .background(Backdrop())
            }
        }
    }
    private struct SurfaceCell: View {
        let candidate: Bool
        let shaped: Bool
        let color: Color?
        @ViewBuilder var body: some View {
            if shaped {
                if candidate {
                    Glyphs().themedSurface(.base, fallback: .regularMaterial,
                                          in: RoundedRectangle(cornerRadius: 8)).background(Backdrop())
                } else if let color {
                    Glyphs().background(color, in: RoundedRectangle(cornerRadius: 8)).background(Backdrop())
                } else {
                    Glyphs().background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8)).background(Backdrop())
                }
            } else if candidate {
                Glyphs().themedSurface(.base, fallback: .regularMaterial).background(Backdrop())
            } else if let color { Glyphs().background(color).background(Backdrop()) }
            else { Glyphs().background(.regularMaterial).background(Backdrop()) }
        }
    }
    private struct Composition: View {
        let dark: Bool
        let authored: Bool
        let oldCopyControl: Bool
        let phase: Int
        private var foreground: Color? { authored ? Color(hex: dark ? "#D7E2F1" : "#243048") : nil }
        private var surface: Color? { authored ? Color(hex: dark ? "#142033" : "#F7F2E4") : nil }
        private func paired<L: View, R: View>(_ label: String, @ViewBuilder left: () -> L, @ViewBuilder right: () -> R) -> some View {
            VStack(alignment: .leading, spacing: 3) {
                Text(label).font(.caption)
                HStack(spacing: 24) {
                    left().background(Marker(key: label + ".old"))
                    right().background(Marker(key: label + ".candidate"))
                }
            }
        }
        var body: some View {
            VStack(alignment: .leading, spacing: 10) {
                Text("Old implementation / candidate — synthetic semantic controls").font(.headline)
                ForEach([Context.inheritedStyle, .inheritedLegacyColor, .gradient, .material], id: \.rawValue) { context in
                    paired(context.rawValue) {
                        Cell(context: context, candidate: false, themeColor: foreground, mutant: false)
                    } right: {
                        Cell(context: context, candidate: !oldCopyControl, themeColor: foreground, mutant: false)
                    }
                }
                paired("surface") { SurfaceCell(candidate: false, shaped: false, color: surface) }
                    right: { SurfaceCell(candidate: !oldCopyControl, shaped: false, color: surface) }
                paired("shapedSurface") { SurfaceCell(candidate: false, shaped: true, color: surface) }
                    right: { SurfaceCell(candidate: !oldCopyControl, shaped: true, color: surface) }
                paired("knownWrongRed") {
                    Cell(context: .inheritedStyle, candidate: false, themeColor: foreground, mutant: false)
                } right: {
                    Cell(context: .inheritedStyle, candidate: phase > 0, themeColor: foreground, mutant: phase > 0)
                }
            }
            .padding(16)
            .frame(width: 624, height: 554, alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor))
            .preferredColorScheme(dark ? .dark : .light)
            .accessibilityIdentifier("semantic.observer.phase.\(phase)")
        }
    }
    private func fixturePalette(dark: Bool) -> LoadedTheme {
        let background = dark ? "#142033" : "#F7F2E4"
        let foreground = dark ? "#D7E2F1" : "#243048"
        return LoadedTheme(name: dark ? "Synthetic Dark" : "Synthetic Light", appearance: dark ? "dark" : "light",
            background: background, foreground: foreground, accent: "#4C8DEA", editorBackground: background,
            editorForeground: foreground, terminalBackground: background, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil,
            syntax: .init(comment: foreground, string: foreground, keyword: foreground, number: foreground,
                          function: foreground, type: foreground, variable: foreground, constant: foreground),
            surfaces: .init(base: background, surface: background, elevated: background, sidebar: background, inset: background),
            chrome: nil)
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func capture(window: NSWindow, host: NSView, output: URL, name: String) async throws
        -> (raster: ThemeCaptureRaster, frames: [String: NSRect]) {
        // Frozen 350ms service at each phase; never extend it to fit a result.
        for _ in 0..<14 {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            try await Task.sleep(nanoseconds: 25_000_000)
        }
        let captured = try WindowSelfCapture.captureLatest(window: window,
            supportDirectory: output.appendingPathComponent(name))
        guard captured.source == .windowServer else {
            throw ThemePreviewSession.Failure("INVALID semantic fixture: non-native capture")
        }
        let bytes = try Data(contentsOf: captured.url)
        let raster = try ThemeCaptureRaster(data: bytes)
        let scale = window.backingScaleFactor
        XCTAssertEqual(raster.width, Int((window.frame.width * scale).rounded()))
        XCTAssertEqual(raster.height, Int((window.frame.height * scale).rounded()))
        try bytes.write(to: output.appendingPathComponent(name + ".png"), options: .atomic)
        var frames: [String: NSRect] = [:]
        for marker in descendants(host).compactMap({ $0 as? MarkerView }) {
            guard frames[marker.key] == nil else {
                throw ThemePreviewSession.Failure("INVALID semantic fixture: duplicate marker")
            }
            frames[marker.key] = marker.convert(marker.bounds, to: nil)
        }
        return (raster, frames)
    }

    private func compare(_ before: ThemeCaptureRaster, _ after: ThemeCaptureRaster,
                         frame: NSRect, scale: CGFloat, windowHeight: CGFloat) throws
        -> (maximum: Int, changed: Int, samples: Int) {
        let width = Int((frame.width * scale).rounded()), height = Int((frame.height * scale).rounded())
        guard width > 200 && height > 30 else {
            throw ThemePreviewSession.Failure("INVALID semantic fixture: marker not delivered")
        }
        let px = Int((frame.minX * scale).rounded())
        let py = Int(((windowHeight - frame.maxY) * scale).rounded())
        var maximum = 0, changed = 0, samples = 0
        for y in stride(from: 2, to: height - 2, by: 2) {
            for x in stride(from: 2, to: width - 2, by: 2) {
                let a = try before.rgba8(x: px + x, y: py + y)
                let b = try after.rgba8(x: px + x, y: py + y)
                let delta = zip(a.prefix(3), b.prefix(3))
                    .map { abs(Int($0.0) - Int($0.1)) }.max() ?? 0
                maximum = max(maximum, delta); samples += 1
                if delta > 3 { changed += 1 }
            }
        }
        return (maximum, changed, samples)
    }

    func testOldAndCandidateSemanticPixelSampleWithWrongColorControl() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let directory = env["COMMANDEM_THEME_MODIFIER_PIXEL_DIR"] else {
            throw XCTSkip("Opt-in synthetic paired semantic-pixel qualification")
        }
        let expand = env["COMMANDEM_THEME_MODIFIER_PIXEL_SAMPLE_QUALIFIED"] == "1"
        let oldCopyControl = env["COMMANDEM_THEME_MODIFIER_OLD_COPY"] == "1"
        let configurations: [(dark: Bool, authored: Bool)] = expand
            ? [(false, false), (true, false), (false, true), (true, true)] : [(false, false)]
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
        _ = NSApplication.shared
        guard ThemeStore.verificationOverride == nil else {
            throw ThemePreviewSession.Failure("INVALID semantic fixture: verification override shadows actual production preview")
        }
        let token = ThemeStore.acquirePreview()
        defer { ThemeStore.releasePreview(token) }
        guard ThemeStore.ownsPreview(token) else {
            throw ThemePreviewSession.Failure("INVALID semantic fixture: preview lease refused")
        }
        var observations: [[String: Any]] = []
        for configuration in configurations {
            guard ThemeStore.publishPreview(token, theme: configuration.authored ? fixturePalette(dark: configuration.dark) : nil) else {
                throw ThemePreviewSession.Failure("INVALID semantic fixture: actual production preview was not delivered")
            }
            // Phase zero is ORIGINAL in both ordinary columns for every run.
            let host = NSHostingView(rootView: Composition(dark: configuration.dark,
                authored: configuration.authored, oldCopyControl: true, phase: 0))
            host.frame = NSRect(x: 0, y: 0, width: 624, height: 554)
            let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.hasShadow = false
            window.appearance = NSAppearance(named: configuration.dark ? .darkAqua : .aqua)
            window.contentView = host; window.orderFront(nil)
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            let originalWindowFrame = window.frame, scale = window.backingScaleFactor
            let name = "semantic-\(configuration.dark ? "dark" : "light")-\(configuration.authored ? "authored" : "nil")"
            let before = try await capture(window: window, host: host, output: output, name: name + "-original")
            // A real value update in the same host. OLD_COPY keeps both normal
            // branches original; only the wrong-red discriminator changes.
            host.rootView = Composition(dark: configuration.dark, authored: configuration.authored,
                oldCopyControl: oldCopyControl, phase: 1)
            let after = try await capture(window: window, host: host, output: output, name: name)
            XCTAssertEqual(window.frame, originalWindowFrame)
            XCTAssertEqual(window.backingScaleFactor, scale)
            XCTAssertEqual(before.raster.width, after.raster.width)
            XCTAssertEqual(before.raster.height, after.raster.height)
            for label in ["inheritedStyle", "inheritedLegacyColor", "gradient", "material", "surface", "shapedSurface", "knownWrongRed"] {
                let leftKey = label + ".old", rightKey = label + ".candidate"
                let left = try XCTUnwrap(before.frames[leftKey]), right = try XCTUnwrap(before.frames[rightKey])
                XCTAssertEqual(left, try XCTUnwrap(after.frames[leftKey]), "INVALID: left marker moved between phases")
                XCTAssertEqual(right, try XCTUnwrap(after.frames[rightKey]), "INVALID: right marker moved between phases")
                XCTAssertEqual(left.size, right.size)
                let control = try compare(before.raster, after.raster, frame: left,
                    scale: scale, windowHeight: originalWindowFrame.height)
                let candidate = try compare(before.raster, after.raster, frame: right,
                    scale: scale, windowHeight: originalWindowFrame.height)
                observations.append(["case": name, "pair": label, "old_copy_control": oldCopyControl,
                    "comparison": "same-coordinate temporal phase0 original versus phase1 original-or-candidate",
                    "maximum_rgb8_delta": candidate.maximum, "changed_over_three": candidate.changed,
                    "sample_count": candidate.samples, "unchanged_left_maximum_rgb8_delta": control.maximum,
                    "unchanged_left_changed_over_three": control.changed,
                    "old_frame": NSStringFromRect(left), "candidate_frame": NSStringFromRect(right)])
                XCTAssertLessThanOrEqual(control.maximum, 3, "INVALID: unchanged left temporal control failed")
                if label == "knownWrongRed" {
                    XCTAssertGreaterThan(candidate.maximum, 40, "Instrument must reject the actual wrong red fallback")
                    XCTAssertGreaterThan(Double(candidate.changed) / Double(candidate.samples), 0.02)
                } else {
                    XCTAssertLessThanOrEqual(candidate.maximum, 3,
                        "Preserve mismatch; no noise subtraction or threshold increase")
                }
            }
        }
        let data = try JSONSerialization.data(withJSONObject: observations, options: [.prettyPrinted, .sortedKeys])
        try data.write(to: output.appendingPathComponent("SEMANTIC_PIXELS.json"), options: .atomic)
    }
}
