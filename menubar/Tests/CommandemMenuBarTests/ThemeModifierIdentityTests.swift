import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Regression instrument first run against unchanged production wrappers.
/// Nil->authored->nil convicted the conditional wrappers independently;
/// authored->authored and revision-only opposite controls remained green.
@MainActor
final class ThemeModifierIdentityTests: XCTestCase {
    private enum Kind: String, CaseIterable { case foreground, surface, shapedSurface, list }
    private final class NativeProbeView: NSView {}
    private struct NativeProbe: NSViewRepresentable {
        func makeNSView(context: Context) -> NativeProbeView { NativeProbeView() }
        func updateNSView(_ view: NativeProbeView, context: Context) {}
    }
    private struct Leaf: View {
        let kind: Kind
        @ThemeGeneration private var revision
        var body: some View {
            let _ = revision
            switch kind {
            case .foreground:
                NativeProbe().frame(height: 32).themedForeground()
            case .surface:
                NativeProbe().frame(height: 32).themedSurface(.base, fallback: .regularMaterial)
            case .shapedSurface:
                NativeProbe().frame(height: 32).themedSurface(.base, fallback: .regularMaterial,
                                                            in: RoundedRectangle(cornerRadius: 8))
            case .list:
                List { NativeProbe().frame(height: 32) }
                    .listStyle(.plain).themedListBackground(.surface)
            }
        }
    }
    private struct Harness: View {
        let kind: Kind
        let varyIsolatedHostKey: Bool
        @ThemeGeneration private var revision
        var body: some View {
            IsolatedHost(key: varyIsolatedHostKey ? revision : 0) {
                Leaf(kind: kind)
            }
        }
    }
    private func palette(_ name: String, background: String) -> LoadedTheme {
        LoadedTheme(name: name, appearance: "dark", background: background,
            foreground: "#D7E2F1", accent: "#4B8ADD", editorBackground: background,
            editorForeground: "#D7E2F1", terminalBackground: background, terminalForeground: "#D7E2F1",
            ansi: Array(repeating: "#D7E2F1", count: 16), status: nil,
            syntax: .init(comment: "#8090A0", string: "#D7E2F1", keyword: "#D7E2F1", number: "#D7E2F1",
                          function: "#D7E2F1", type: "#D7E2F1", variable: "#D7E2F1", constant: "#D7E2F1"),
            surfaces: .init(base: background, surface: background, elevated: background,
                            sidebar: background, inset: background), chrome: nil)
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func service(_ host: NSView) async throws {
        for _ in 0..<4 {
            host.layoutSubtreeIfNeeded(); host.displayIfNeeded()
            try await Task.sleep(nanoseconds: 25_000_000)
        }
    }
    private func currentProbe(_ host: NSView) async throws -> NativeProbeView {
        for _ in 0..<200 {
            let probes = descendants(host).compactMap { $0 as? NativeProbeView }
            if probes.count == 1 { return probes[0] }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw ThemePreviewSession.Failure("INVALID: exactly one native identity probe was not mounted")
    }
    func testEachWrapperSeparatesGenerationOnlyFromPaletteBranchSwitches() async throws {
        _ = NSApplication.shared
        XCTAssertNil(ThemeStore.verificationOverride, "Real preview must not be shadowed by a verification palette")
        let token = ThemeStore.acquirePreview()
        defer { ThemeStore.releasePreview(token) }
        XCTAssertTrue(ThemeStore.ownsPreview(token))
        var observations: [[String: Any]] = []
        for kind in Kind.allCases {
            for varyKey in [false, true] {
                XCTAssertTrue(ThemeStore.publishPreview(token, theme: nil))
                let host = NSHostingView(rootView: Harness(kind: kind, varyIsolatedHostKey: varyKey))
                host.frame = NSRect(x: 0, y: 0, width: 400, height: 240)
                let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false; window.contentView = host; window.orderFront(nil)
                defer { window.contentView = nil; window.orderOut(nil); window.close() }
                try await service(host)
                let original = try await currentProbe(host)
                func record(_ stage: String, _ probe: NativeProbeView) {
                    observations.append(["wrapper": kind.rawValue, "vary_host_key": varyKey,
                        "stage": stage, "native_id": String(describing: ObjectIdentifier(probe)),
                        "root_host_id": String(describing: ObjectIdentifier(host)),
                        "current_palette": ThemeStore.current?.name ?? "nil",
                        "revision": ThemePreviewRevision.shared.value])
                }
                record("initial-nil", original)
                XCTAssertTrue(ThemeStore.publishPreview(token, theme: nil))
                try await service(host)
                let generationOnly = try await currentProbe(host)
                record("generation-only-nil", generationOnly)
                XCTAssertTrue(generationOnly === original, "\(kind.rawValue), varyKey=\(varyKey): generation-only must preserve native identity")

                XCTAssertTrue(ThemeStore.publishPreview(token, theme: palette("A", background: "#142033")))
                try await service(host)
                let authoredA = try await currentProbe(host)
                record("nil-to-authored-A", authoredA)
                XCTAssertTrue(authoredA === original, "\(kind.rawValue), varyKey=\(varyKey): nil-to-authored changed native identity")

                XCTAssertTrue(ThemeStore.publishPreview(token, theme: palette("B", background: "#233143")))
                try await service(host)
                let authoredB = try await currentProbe(host)
                record("authored-A-to-B", authoredB)
                XCTAssertTrue(authoredB === authoredA, "\(kind.rawValue), varyKey=\(varyKey): same-branch palette change must preserve identity")

                XCTAssertTrue(ThemeStore.publishPreview(token, theme: nil))
                try await service(host)
                let restored = try await currentProbe(host)
                record("authored-to-nil", restored)
                XCTAssertTrue(restored === original, "\(kind.rawValue), varyKey=\(varyKey): return to nil changed native identity")
            }
        }
        let json = try JSONSerialization.data(withJSONObject: observations, options: [.sortedKeys])
        print("THEME_MODIFIER_IDENTITY_OBSERVATIONS", String(decoding: json, as: UTF8.self))
    }
}
